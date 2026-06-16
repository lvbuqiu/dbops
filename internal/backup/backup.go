package backup

import (
	"archive/zip"
	"dbops/internal/config"
	"dbops/internal/logger"
	"dbops/internal/model"
	"dbops/internal/store"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/aws/aws-sdk-go/aws"
	"github.com/aws/aws-sdk-go/aws/credentials"
	"github.com/aws/aws-sdk-go/aws/session"
	"github.com/aws/aws-sdk-go/service/s3"
	"github.com/aws/aws-sdk-go/service/s3/s3manager"
	"github.com/robfig/cron/v3"
)

// ===================== 备份方法接口 =====================

// BackupMethod 备份方法抽象接口，xtrabackup / mysqldump 各自实现
type BackupMethod interface {
	Name() string                                          // "xtrabackup" / "mysqldump"
	BuildCmd(ds *model.Datasource, targetDir string) *exec.Cmd // 构建备份命令
	CheckAvailable() (bool, string)                        // 检查工具是否可用
}

// GetBackupMethod 根据名称获取备份方法实现
func GetBackupMethod(name string) (BackupMethod, error) {
	switch strings.ToLower(name) {
	case "xtrabackup":
		return &XtrabackupMethod{}, nil
	case "mysqldump":
		return &MysqldumpMethod{}, nil
	default:
		return nil, fmt.Errorf("不支持的备份方法: %s（可选: xtrabackup, mysqldump）", name)
	}
}

// ===================== XtraBackup 实现 =====================

type XtrabackupMethod struct{}

func (m *XtrabackupMethod) Name() string { return "xtrabackup" }

func (m *XtrabackupMethod) BuildCmd(ds *model.Datasource, targetDir string) *exec.Cmd {
	xtrabackupPath := config.Cfg.Backup.XtrabackupPath
	args := []string{
		"--backup",
		fmt.Sprintf("--target-dir=%s", targetDir),
		fmt.Sprintf("--host=%s", ds.Host),
		fmt.Sprintf("--port=%d", ds.Port),
		fmt.Sprintf("--user=%s", ds.Username),
		fmt.Sprintf("--password=%s", ds.Password),
		"--no-timestamp",
	}
	return exec.Command(xtrabackupPath, args...)
}

func (m *XtrabackupMethod) CheckAvailable() (bool, string) {
	path := config.Cfg.Backup.XtrabackupPath
	return checkBinary(path)
}

// ===================== Mysqldump 实现 =====================

type MysqldumpMethod struct{}

func (m *MysqldumpMethod) Name() string { return "mysqldump" }

func (m *MysqldumpMethod) BuildCmd(ds *model.Datasource, targetFile string) *exec.Cmd {
	mysqldumpPath := config.Cfg.Backup.MysqldumpPath
	args := []string{
		fmt.Sprintf("--host=%s", ds.Host),
		fmt.Sprintf("--port=%d", ds.Port),
		fmt.Sprintf("--user=%s", ds.Username),
		fmt.Sprintf("--password=%s", ds.Password),
		"--single-transaction",
		"--routines",
		"--triggers",
		"--events",
		"--hex-blob",
		"--skip-comments",
		"--result-file=" + targetFile,
	}

	// 数据库名未指定则备份所有库
	if ds.Database == "" {
		args = append(args, "--all-databases")
	} else {
		args = append(args, ds.Database)
	}

	return exec.Command(mysqldumpPath, args...)
}

func (m *MysqldumpMethod) CheckAvailable() (bool, string) {
	path := config.Cfg.Backup.MysqldumpPath
	return checkBinary(path)
}

// ===================== 备份入口 =====================

// RunBackup 异步执行一次全量备份
// method: "xtrabackup" / "mysqldump"
// 返回备份记录 ID，实际备份在 goroutine 中执行
func RunBackup(ds *model.Datasource, methodName string, retentionDays int, customDir string) (int, error) {
	method, err := GetBackupMethod(methodName)
	if err != nil {
		return 0, err
	}

	// 检查是否已有正在运行的备份
	runningList, err := store.GetRunningBackups()
	if err != nil {
		return 0, fmt.Errorf("查询运行中备份失败: %w", err)
	}
	for _, r := range runningList {
		if r.DatasourceID == ds.ID {
			return 0, fmt.Errorf("该数据源已有备份正在运行中（ID=%d），请等待完成后再试", r.ID)
		}
	}

	// 确定保留天数
	if retentionDays <= 0 {
		retentionDays = config.Cfg.Backup.RetentionDays
	}

	// 生成备份目标路径
	ts := time.Now().Format("20060102_150405")
	backupSubDir := fmt.Sprintf("%s_%s_%s", ds.Name, method.Name(), ts)

	// 使用该数据源独立配置的备份目录（优先 customDir，其次 local_dir，最后全局 backup_dir）
	var backupBaseDir string
	if customDir != "" {
		backupBaseDir = customDir
	} else {
		backupBaseDir = config.EffectiveBackupDir(ds.ID)
	}

	var backupPath string
	if method.Name() == "mysqldump" {
		// mysqldump 输出单个 .sql 文件
		backupPath = filepath.Join(backupBaseDir, backupSubDir+".sql")
	} else {
		// xtrabackup 输出目录
		backupPath = filepath.Join(backupBaseDir, backupSubDir)
	}

	// 创建备份记录
	rec := &model.BackupRecord{
		DatasourceID:   ds.ID,
		DatasourceName: ds.Name,
		Status:         "pending",
		BackupMethod:   method.Name(),
		BackupType:     "full",
		BackupPath:     backupPath,
		RetentionDays:  retentionDays,
	}
	if err := store.CreateBackupRecord(rec); err != nil {
		return 0, fmt.Errorf("创建备份记录失败: %w", err)
	}

	// 异步执行
	go executeBackup(rec, ds, method)

	return rec.ID, nil
}

// executeBackup 在 goroutine 中执行备份
func executeBackup(rec *model.BackupRecord, ds *model.Datasource, method BackupMethod) {
	now := time.Now()
	rec.Status = "running"
	rec.StartedAt = &now
	_ = store.UpdateBackupRecord(rec)

	// 判断是否为远程数据源（优先走 SSH 远程备份）
	if ds.IsRemote() && ds.SSHHasAuth() {
		executeBackupRemote(rec, ds, method)
		return
	}

	// === 本地备份流程 ===
	parentDir := filepath.Dir(rec.BackupPath)
	if err := os.MkdirAll(parentDir, 0755); err != nil {
		finishBackup(rec, 0, fmt.Errorf("创建备份目录失败: %w", err))
		return
	}

	cmd := method.BuildCmd(ds, rec.BackupPath)

	// 捕获 stderr 输出，用于精确诊断错误
	var stderrBuf strings.Builder
	cmd.Stdout = os.Stdout
	cmd.Stderr = &stderrBuf

	logger.Module("backup").Info().Msgf("开始备份: 方法=%s, 数据源=%s, 目标=%s\n", method.Name(), ds.Name, rec.BackupPath)
	startTime := time.Now()

	if err := cmd.Run(); err != nil {
		stderrMsg := strings.TrimSpace(stderrBuf.String())
		if stderrMsg != "" {
			err = fmt.Errorf("%s 执行失败: %w\n[stderr] %s", method.Name(), err, stderrMsg)
		}
		finishBackup(rec, 0, err)
		return
	}

	elapsed := time.Since(startTime)
	logger.Module("backup").Info().Msgf("备份完成: 方法=%s, 数据源=%s, 耗时=%s\n", method.Name(), ds.Name, elapsed.Round(time.Second))

	// 压缩备份为 zip
	zipPath := rec.BackupPath + ".zip"
	logger.Module("backup").Info().Msgf("开始压缩: %s\n", zipPath)
	if err := compressToZip(rec.BackupPath, zipPath); err != nil {
		// 压缩失败不视为备份失败，保留原始文件
		logger.Module("backup").Error().Msgf("压缩失败（保留原始文件）: %v\n", err)
		var size int64
		if method.Name() == "mysqldump" {
			size, _ = fileSize(rec.BackupPath)
		} else {
			size, _ = dirSize(rec.BackupPath)
		}
		finishBackup(rec, size, nil)
		return
	}

	// 删除原始文件/目录
	_ = os.RemoveAll(rec.BackupPath)

	// 更新路径和大小
	rec.BackupPath = zipPath
	size, _ := fileSize(zipPath)
	logger.Module("backup").Info().Msgf("压缩完成: 原始→%s, 压缩后=%s\n", zipPath, formatSize(size))

	// 判断是否需要上传到 OSS（使用全局 OSS 配置）
	abItem := config.GetAutoBackupItem(ds.ID)
	if abItem != nil && abItem.StorageType == "oss" {
		ossCfg := config.Cfg.Backup.GlobalOSS
		if ossCfg.Endpoint == "" || ossCfg.Bucket == "" {
			logger.Module("backup").Warn().Msgf("全局 OSS 配置不完整（endpoint=%q, bucket=%q），保留本地文件\n", ossCfg.Endpoint, ossCfg.Bucket)
		} else if ossCfg.AccessKey == "" || ossCfg.SecretKey == "" {
			logger.Module("backup").Warn().Msg("全局 OSS 配置不完整（缺少 AK/SK），保留本地文件")
		} else {
			logger.Module("backup").Info().Msg("存储类型为 OSS，开始上传...")
			ossURL, err := uploadToOSS(zipPath, rec, abItem)
			if err != nil {
				logger.Module("backup").Error().Msgf("OSS 上传失败（保留本地文件）: %v\n", err)
			} else {
				logger.Module("backup").Info().Msgf("OSS 上传成功: %s\n", ossURL)
				_ = os.Remove(zipPath)
				rec.BackupPath = ossURL
			}
		}
	}

	finishBackup(rec, size, nil)
}

// executeBackupRemote 通过 SSH 在远程源机器上执行备份
// 备份文件落地在源机器的 local_dir / backup_dir
func executeBackupRemote(rec *model.BackupRecord, ds *model.Datasource, method BackupMethod) {
	info, err := prepareRemoteBackup(ds, method, rec.BackupPath)
	if err != nil {
		finishBackup(rec, 0, err)
		return
	}

	startTime := time.Now()
	logger.Module("backup").Info().Msgf("开始远程备份: 方法=%s, 数据源=%s, 目标=%s (远程)\n", method.Name(), ds.Name, rec.BackupPath)

	if err := executeRemoteBackup(ds, info); err != nil {
		finishBackup(rec, 0, err)
		return
	}

	elapsed := time.Since(startTime)
	logger.Module("backup").Info().Msgf("远程备份完成: 方法=%s, 数据源=%s, 耗时=%s, 远程路径=%s",
		method.Name(), ds.Name, elapsed.Round(time.Second), rec.BackupPath)

	// 远程后处理：压缩→下载到本地→清理远程→OSS上传
	sshPostProcessRemote(rec, ds, method)
}

// finishBackup 完成备份，更新状态
func finishBackup(rec *model.BackupRecord, size int64, err error) {
	now := time.Now()
	rec.FinishedAt = &now
	rec.FileSize = size

	if err != nil {
		rec.Status = "failed"
		rec.ErrorMessage = err.Error()
		logger.Module("backup").Error().Msgf("备份失败: ID=%d, 错误=%v\n", rec.ID, err)

		// 清理失败的备份文件
		if rec.BackupPath != "" {
			_ = os.RemoveAll(rec.BackupPath)
		}
	} else {
		rec.Status = "success"
		logger.Module("backup").Info().Msgf("备份成功: ID=%d, 方法=%s, 大小=%s\n", rec.ID, rec.BackupMethod, formatSize(size))
	}

	_ = store.UpdateBackupRecord(rec)
}

// CleanExpiredBackups 清理过期备份（保留天数外）
func CleanExpiredBackups() (int, error) {
	expired, err := store.GetExpiredBackups()
	if err != nil {
		return 0, fmt.Errorf("查询过期备份失败: %w", err)
	}

	cleaned := 0
	for _, rec := range expired {
		logger.Module("cleanup").Info().Msgf("删除过期备份: ID=%d, 路径=%s, 保留=%d天\n", rec.ID, rec.BackupPath, rec.RetentionDays)

		if rec.BackupPath != "" {
			if strings.HasPrefix(rec.BackupPath, "s3://") {
				// OSS 备份：通过 S3 API 删除对象
				if err := deleteFromOSS(rec.BackupPath); err != nil {
					logger.Module("cleanup").Error().Msgf("OSS 删除失败: %v\n", err)
					continue
				}
			} else {
				// 判断是否为远程数据源的备份（路径在源机器上，需要用 SSH 删除）
				ds, _ := store.GetDatasourceByID(rec.DatasourceID)
				if ds != nil && ds.IsRemote() && ds.SSHHasAuth() {
					logger.Module("cleanup").Info().Msgf("远程备份，通过 SSH 删除: 主机=%s, 路径=%s\n", ds.SSHHost, rec.BackupPath)
					if err := sshRemoveRemote(ds, rec.BackupPath); err != nil {
						logger.Module("cleanup").Error().Msgf("远程删除备份文件失败: %v\n", err)
						continue
					}
				} else {
					if err := os.RemoveAll(rec.BackupPath); err != nil {
						logger.Module("cleanup").Error().Msgf("删除本地备份文件失败: %v\n", err)
						continue
					}
				}
			}
		}

		_ = store.DeleteBackupRecord(rec.ID)
		cleaned++
	}

	return cleaned, nil
}

// DeleteBackup 删除指定备份（文件 + 记录）
func DeleteBackup(id int) error {
	rec, err := store.GetBackupRecordByID(id)
	if err != nil {
		return err
	}
	if rec == nil {
		return fmt.Errorf("备份记录不存在")
	}

	if rec.Status == "running" {
		return fmt.Errorf("备份正在运行中，无法删除")
	}

	if rec.BackupPath != "" {
		if strings.HasPrefix(rec.BackupPath, "s3://") {
			if err := deleteFromOSS(rec.BackupPath); err != nil {
				logger.Module("cleanup").Error().Msgf("OSS 删除失败: %v\n", err)
			}
		} else {
			_ = os.RemoveAll(rec.BackupPath)
		}
	}

	return store.DeleteBackupRecord(id)
}

// ===================== 自动备份调度器（基于 Cron，每个数据源独立） =====================

var (
	autoBackupCron     *cron.Cron
	autoBackupEntryIDs = make(map[int]cron.EntryID) // datasource_id → cron EntryID
	autoBackupMu       sync.Mutex
)

// NextAutoBackupItem 下次自动备份时间信息
type NextAutoBackupItem struct {
	DatasourceID   int    `json:"datasource_id"`
	DatasourceName string `json:"datasource_name"`
	CronExpression string `json:"cron_expression"`
	NextRun        string `json:"next_run"`
}

// StartAutoBackupScheduler 启动自动备份 Cron 调度器（为每个启用的数据源注册独立 cron 条目）
func StartAutoBackupScheduler() {
	autoBackupCron = cron.New(cron.WithLocation(time.Local))

	for _, item := range config.Cfg.Backup.AutoBackup {
		if !item.Enabled || item.CronExpression == "" {
			continue
		}
		dsID := item.DatasourceID
		id, err := autoBackupCron.AddFunc(item.CronExpression, func() {
			runAutoBackup(dsID)
		})
		if err != nil {
			logger.Module("scheduler").Error().Msgf("数据源 %d Cron 注册失败: %v\n", dsID, err)
		} else {
			autoBackupEntryIDs[dsID] = id
			logger.Module("scheduler").Info().Msgf("数据源 %d 自动备份已启用: cron=%s\n", dsID, item.CronExpression)
		}
	}

	autoBackupCron.Start()
	logger.Module("scheduler").Info().Msgf("自动备份 Cron 调度器已启动，共 %d 个数据源\n", len(autoBackupEntryIDs))

	// 每日凌晨 3 点清理过期备份（全局，所有数据源统一处理）
	autoBackupCron.AddFunc("0 3 * * *", func() {
		logger.Module("scheduler").Info().Msg("开始每日过期备份清理...")
		n, err := CleanExpiredBackups()
		if err != nil {
			logger.Module("scheduler").Error().Msgf("过期备份清理失败: %v\n", err)
		} else if n > 0 {
			logger.Module("scheduler").Info().Msgf("过期备份清理完成，共清理 %d 条\n", n)
		}
	})
	logger.Module("scheduler").Info().Msg("过期备份清理任务已注册: 每日 03:00")
}

// StopAutoBackupScheduler 停止调度器
func StopAutoBackupScheduler() {
	autoBackupMu.Lock()
	defer autoBackupMu.Unlock()
	if autoBackupCron != nil {
		autoBackupCron.Stop()
		autoBackupCron = nil
		autoBackupEntryIDs = make(map[int]cron.EntryID)
	}
}

// ReloadAutoBackupSchedule 重新加载自动备份调度（配置变更后调用）
// 如果指定 datasourceID > 0，仅重载该数据源；否则重载全部
func ReloadAutoBackupSchedule(datasourceID int) {
	autoBackupMu.Lock()
	defer autoBackupMu.Unlock()

	if autoBackupCron == nil {
		logger.Module("scheduler").Warn().Msg("调度器未启动，跳过重载")
		return
	}

	if datasourceID > 0 {
		// 移除旧条目
		if oldID, ok := autoBackupEntryIDs[datasourceID]; ok {
			autoBackupCron.Remove(oldID)
			delete(autoBackupEntryIDs, datasourceID)
		}
		// 查找新配置
		for _, item := range config.Cfg.Backup.AutoBackup {
			if item.DatasourceID == datasourceID && item.Enabled && item.CronExpression != "" {
				id, err := autoBackupCron.AddFunc(item.CronExpression, func() {
					runAutoBackup(datasourceID)
				})
				if err != nil {
					logger.Module("scheduler").Error().Msgf("数据源 %d Cron 重载失败: %v\n", datasourceID, err)
					return
				}
				autoBackupEntryIDs[datasourceID] = id
				logger.Module("scheduler").Info().Msgf("数据源 %d 自动备份已更新: cron=%s\n", datasourceID, item.CronExpression)
				return
			}
		}
		logger.Module("scheduler").Info().Msgf("数据源 %d 自动备份已停用\n", datasourceID)
		return
	}

	// 重载全部：移除所有旧条目
	for dsID, id := range autoBackupEntryIDs {
		autoBackupCron.Remove(id)
		delete(autoBackupEntryIDs, dsID)
	}

	for _, item := range config.Cfg.Backup.AutoBackup {
		if !item.Enabled || item.CronExpression == "" {
			continue
		}
		dsID := item.DatasourceID
		id, err := autoBackupCron.AddFunc(item.CronExpression, func() {
			runAutoBackup(dsID)
		})
		if err != nil {
			logger.Module("scheduler").Error().Msgf("数据源 %d Cron 重载失败: %v\n", dsID, err)
			continue
		}
		autoBackupEntryIDs[dsID] = id
		logger.Module("scheduler").Info().Msgf("数据源 %d 自动备份已更新: cron=%s\n", dsID, item.CronExpression)
	}
	logger.Module("scheduler").Info().Msgf("自动备份已重载，共 %d 个数据源\n", len(autoBackupEntryIDs))
}

// GetNextAutoBackupTimes 返回所有已启用数据源的下次自动备份时间
func GetNextAutoBackupTimes() []NextAutoBackupItem {
	autoBackupMu.Lock()
	defer autoBackupMu.Unlock()

	var result []NextAutoBackupItem
	if autoBackupCron == nil {
		return result
	}

	for _, item := range config.Cfg.Backup.AutoBackup {
		if !item.Enabled {
			continue
		}
		entryID, ok := autoBackupEntryIDs[item.DatasourceID]
		if !ok {
			continue
		}
		entry := autoBackupCron.Entry(entryID)
		if !entry.Valid() {
			continue
		}
		t := entry.Next
		if t.IsZero() {
			t = entry.Schedule.Next(time.Now())
		}
		result = append(result, NextAutoBackupItem{
			DatasourceID:   item.DatasourceID,
			DatasourceName: item.DatasourceName,
			CronExpression: item.CronExpression,
			NextRun:        t.Format("2006-01-02 15:04:05"),
		})
	}
	return result
}

// ValidateCronExpression 校验 Cron 表达式是否合法（标准5段式: 分 时 日 月 周）
func ValidateCronExpression(expr string) error {
	parser := cron.NewParser(cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow)
	_, err := parser.Parse(expr)
	return err
}

// runAutoBackup Cron 触发时执行，dsID 为触发备份的数据源 ID
func runAutoBackup(dsID int) {
	// 从配置列表中查找该数据源的自动备份配置
	var item *config.AutoBackupItem
	for i := range config.Cfg.Backup.AutoBackup {
		if config.Cfg.Backup.AutoBackup[i].DatasourceID == dsID && config.Cfg.Backup.AutoBackup[i].Enabled {
			item = &config.Cfg.Backup.AutoBackup[i]
			break
		}
	}
	if item == nil {
		return
	}

	ds, err := store.GetDatasourceByID(dsID)
	if err != nil || ds == nil {
		logger.Module("scheduler").Error().Msgf("查询数据源失败: id=%d, err=%v\n", dsID, err)
		return
	}
	if ds.Type != "mysql" {
		return
	}

	logger.Module("scheduler").Info().Msgf("Cron 触发自动备份: 数据源=%s (id=%d), 方法=%s, cron=%s",
		ds.Name, dsID, item.Method, item.CronExpression)

	_, err = RunBackup(ds, item.Method, item.RetentionDays, "")
	if err != nil {
		logger.Module("scheduler").Error().Msgf("自动备份启动失败: %v\n", err)
	}
}

// ===================== 工具函数 =====================

// CheckAllMethods 检查所有备份方法可用性
func CheckAllMethods() map[string]ginCheckResult {
	results := make(map[string]ginCheckResult)
	for _, name := range []string{"xtrabackup", "mysqldump"} {
		method, err := GetBackupMethod(name)
		if err != nil {
			results[name] = ginCheckResult{Ready: false, Info: err.Error()}
			continue
		}
		ready, info := method.CheckAvailable()
		results[name] = ginCheckResult{Ready: ready, Info: info}
	}
	return results
}

type ginCheckResult struct {
	Ready bool   `json:"ready"`
	Info  string `json:"info"`
}

// ===================== 内部工具函数 =====================

func checkBinary(path string) (bool, string) {
	if path == "" {
		return false, "未配置路径"
	}
	if _, err := exec.LookPath(path); err != nil {
		return false, fmt.Sprintf("未找到: %s (%v)", path, err)
	}
	cmd := exec.Command(path, "--version")
	output, err := cmd.Output()
	if err != nil {
		return false, fmt.Sprintf("无法启动: %v", err)
	}
	return true, strings.TrimSpace(string(output))
}

func dirSize(path string) (int64, error) {
	var size int64
	err := filepath.Walk(path, func(_ string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if !info.IsDir() {
			size += info.Size()
		}
		return nil
	})
	return size, err
}

func fileSize(path string) (int64, error) {
	info, err := os.Stat(path)
	if err != nil {
		return 0, err
	}
	return info.Size(), nil
}

func formatSize(bytes int64) string {
	const unit = 1024
	if bytes < unit {
		return fmt.Sprintf("%d B", bytes)
	}
	div, exp := int64(unit), 0
	for n := bytes / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(bytes)/float64(div), "KMGTPE"[exp])
}

// compressToZip 将文件或目录压缩为 zip
func compressToZip(srcPath, zipPath string) error {
	f, err := os.Create(zipPath)
	if err != nil {
		return fmt.Errorf("创建 zip 文件失败: %w", err)
	}
	defer f.Close()

	w := zip.NewWriter(f)
	defer w.Close()

	info, err := os.Stat(srcPath)
	if err != nil {
		return fmt.Errorf("读取源路径失败: %w", err)
	}

	if info.IsDir() {
		// 压缩目录
		baseDir := filepath.Base(srcPath)
		return filepath.Walk(srcPath, func(path string, fi os.FileInfo, err error) error {
			if err != nil {
				return err
			}
			relPath, _ := filepath.Rel(srcPath, path)
			if relPath == "." {
				return nil
			}
			return addToZip(w, path, filepath.Join(baseDir, relPath), fi)
		})
	}

	// 压缩单个文件
	return addToZip(w, srcPath, filepath.Base(srcPath), info)
}

// addToZip 向 zip 写入一个文件或目录条目
func addToZip(w *zip.Writer, filePath, zipName string, fi os.FileInfo) error {
	if fi.IsDir() {
		_, err := w.Create(zipName + "/")
		return err
	}

	header, err := zip.FileInfoHeader(fi)
	if err != nil {
		return err
	}
	header.Name = zipName
	header.Method = zip.Deflate
	writer, err := w.CreateHeader(header)
	if err != nil {
		return err
	}

	src, err := os.Open(filePath)
	if err != nil {
		return err
	}
	defer src.Close()

	_, err = io.Copy(writer, src)
	return err
}

// ===================== OSS 上传 =====================

// uploadToOSS 将备份文件流式分段上传到 OSS（兼容 S3 协议：COS / OSS / MinIO / AWS S3）
// 使用 s3manager.Uploader 分段上传，内存恒定（~5-10MB），支持大文件
// 使用全局 OSS 配置
// 返回 OSS 访问 URL
func uploadToOSS(localPath string, rec *model.BackupRecord, abItem *config.AutoBackupItem) (string, error) {
	// 流式打开文件
	file, err := os.Open(localPath)
	if err != nil {
		return "", fmt.Errorf("打开备份文件失败: %w", err)
	}
	defer file.Close()

	// 获取文件大小
	fi, err := file.Stat()
	if err != nil {
		return "", fmt.Errorf("获取文件信息失败: %w", err)
	}
	fileSize := fi.Size()

	ossCfg := config.Cfg.Backup.GlobalOSS
	sess, err := createOSSSession(ossCfg)
	if err != nil {
		return "", fmt.Errorf("创建 OSS 会话失败: %w", err)
	}

	// 构造 OSS 对象路径: path_prefix/datasource_name/2006-01-02/xxx.zip
	dateDir := time.Now().Format("2006-01-02")
	objectKey := fmt.Sprintf("%s%s/%s/%s",
		abItem.OSSPathPrefix,
		strings.ReplaceAll(rec.DatasourceName, " ", "_"),
		dateDir,
		filepath.Base(localPath),
	)

	// 流式分段上传（内存恒定，大文件不会 OOM）
	uploader := s3manager.NewUploader(sess)
	_, err = uploader.Upload(&s3manager.UploadInput{
		Bucket:      aws.String(ossCfg.Bucket),
		Key:         aws.String(objectKey),
		Body:        file,
		ContentType: aws.String("application/zip"),
	})
	if err != nil {
		return "", fmt.Errorf("上传 OSS 失败: %w", err)
	}

	logger.Module("oss").Info().Msgf("上传完成: bucket=%s, key=%s, size=%d",
		ossCfg.Bucket, objectKey, fileSize)

	// 构造访问 URL
	ossURL := fmt.Sprintf("s3://%s/%s", ossCfg.Bucket, objectKey)
	return ossURL, nil
}

// ===================== 源机器直传 OSS =====================

// sshUploadDirectToOSS 在远程源机器上通过 curl + 预签名 URL 直接上传到 OSS
// 数据流：源机器 → OSS，完全不经过 dbops
func sshUploadDirectToOSS(ds *model.Datasource, remoteZipPath string, rec *model.BackupRecord, abItem *config.AutoBackupItem) (string, error) {
	ossCfg := config.Cfg.Backup.GlobalOSS
	// 构造 OSS 对象路径
	dateDir := time.Now().Format("2006-01-02")
	zipFileName := filepath.Base(remoteZipPath)
	objectKey := fmt.Sprintf("%s%s/%s/%s",
		abItem.OSSPathPrefix,
		strings.ReplaceAll(rec.DatasourceName, " ", "_"),
		dateDir,
		zipFileName,
	)

	// 生成预签名 PUT URL（30 分钟有效期，足够大文件上传）
	presignedURL, err := generatePresignedUploadURL(objectKey)
	if err != nil {
		return "", fmt.Errorf("生成预签名URL失败: %w", err)
	}

	logger.Module("ssh").Info().Msgf("预签名 URL 已生成: key=%s\n", objectKey)

	// SSH 连接到源机器，执行 curl 上传
	client, err := sshConnect(ds)
	if err != nil {
		return "", fmt.Errorf("SSH 连接失败: %w", err)
	}
	defer client.Close()

	// curl -X PUT -T 文件 -H 内容类型 预签名URL
	curlCmd := fmt.Sprintf("curl -fsS -X PUT -T '%s' -H 'Content-Type: application/zip' '%s' 2>&1",
		remoteZipPath, presignedURL)

	logger.Module("ssh").Info().Msgf("源机器直传 OSS: %s\n", curlCmd)
	startTime := time.Now()

	output, err := sshRunCommand(client, curlCmd)
	elapsed := time.Since(startTime)

	if err != nil {
		if output != "" {
			return "", fmt.Errorf("远程上传 OSS 失败 (耗时 %s): %w\n[response] %s",
				elapsed.Round(time.Second), err, strings.TrimSpace(output))
		}
		return "", fmt.Errorf("远程上传 OSS 失败 (耗时 %s): %w", elapsed.Round(time.Second), err)
	}

	logger.Module("ssh").Info().Msgf("OSS 直传完成: 耗时=%s\n", elapsed.Round(time.Second))

	ossURL := fmt.Sprintf("s3://%s/%s", ossCfg.Bucket, objectKey)
	return ossURL, nil
}

// generatePresignedUploadURL 生成 S3 预签名 PUT 上传 URL（使用全局 OSS 配置）
func generatePresignedUploadURL(objectKey string) (string, error) {
	ossCfg := config.Cfg.Backup.GlobalOSS
	sess, err := createOSSSession(ossCfg)
	if err != nil {
		return "", fmt.Errorf("创建 OSS 会话失败: %w", err)
	}

	client := s3.New(sess)
	req, _ := client.PutObjectRequest(&s3.PutObjectInput{
		Bucket:      aws.String(ossCfg.Bucket),
		Key:         aws.String(objectKey),
		ContentType: aws.String("application/zip"),
	})

	// 30 分钟有效期
	presignedURL, err := req.Presign(30 * time.Minute)
	if err != nil {
		return "", fmt.Errorf("生成预签名URL失败: %w", err)
	}

	return presignedURL, nil
}

// ===================== OSS 删除 =====================

// deleteFromOSS 从 OSS 删除对象，ossURL 格式: s3://bucket/objectKey
func deleteFromOSS(ossURL string) error {
	bucket, key := parseOSSUrl(ossURL)
	if bucket == "" || key == "" {
		return fmt.Errorf("无效的 OSS URL: %s", ossURL)
	}

	ossCfg := config.Cfg.Backup.GlobalOSS
	sess, err := createOSSSession(ossCfg)
	if err != nil {
		return fmt.Errorf("创建 OSS 会话失败: %w", err)
	}

	client := s3.New(sess)
	_, err = client.DeleteObject(&s3.DeleteObjectInput{
		Bucket: aws.String(bucket),
		Key:    aws.String(key),
	})
	if err != nil {
		return fmt.Errorf("OSS DeleteObject 失败 (bucket=%s, key=%s): %w", bucket, key, err)
	}

	logger.Module("oss").Info().Msgf("已删除对象: bucket=%s, key=%s\n", bucket, key)
	return nil
}

// parseOSSUrl 解析 s3://bucket/key 格式的 URL
func parseOSSUrl(ossURL string) (bucket, key string) {
	s := strings.TrimPrefix(ossURL, "s3://")
	if s == ossURL || s == "" {
		return "", ""
	}
	idx := strings.Index(s, "/")
	if idx < 0 {
		return s, ""
	}
	return s[:idx], s[idx+1:]
}

// createOSSSession 使用全局 OSS 配置创建 S3 会话
func createOSSSession(cfg config.OSSConfig) (*session.Session, error) {
	useSSL := strings.HasPrefix(cfg.Endpoint, "https")
	return session.NewSession(&aws.Config{
		Endpoint:         aws.String(cfg.Endpoint),
		Region:           aws.String(cfg.Region),
		Credentials:      credentials.NewStaticCredentials(cfg.AccessKey, cfg.SecretKey, ""),
		S3ForcePathStyle: aws.Bool(true),
		DisableSSL:       aws.Bool(!useSSL),
	})
}
