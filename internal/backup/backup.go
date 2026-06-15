package backup

import (
	"archive/zip"
	"bytes"
	"dbops/internal/config"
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

	// 确保备份目录存在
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

	fmt.Printf("[备份] 开始备份: 方法=%s, 数据源=%s, 目标=%s\n", method.Name(), ds.Name, rec.BackupPath)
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
	fmt.Printf("[备份] 备份完成: 方法=%s, 数据源=%s, 耗时=%s\n", method.Name(), ds.Name, elapsed.Round(time.Second))

	// 压缩备份为 zip
	zipPath := rec.BackupPath + ".zip"
	fmt.Printf("[备份] 开始压缩: %s\n", zipPath)
	if err := compressToZip(rec.BackupPath, zipPath); err != nil {
		// 压缩失败不视为备份失败，保留原始文件
		fmt.Printf("[备份] 压缩失败（保留原始文件）: %v\n", err)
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
	fmt.Printf("[备份] 压缩完成: 原始→%s, 压缩后=%s\n", zipPath, formatSize(size))

	// 判断是否需要上传到 OSS（读取该数据源的独立存储配置）
	abItem := config.GetAutoBackupItem(ds.ID)
	if abItem != nil && abItem.StorageType == "oss" {
		if abItem.OSSEndpoint == "" || abItem.OSSBucket == "" {
			fmt.Printf("[备份] OSS 配置不完整（endpoint=%q, bucket=%q），保留本地文件\n", abItem.OSSEndpoint, abItem.OSSBucket)
		} else if abItem.OSSAccessKey == "" || abItem.OSSSecretKey == "" {
			fmt.Printf("[备份] OSS 配置不完整（缺少 AK/SK），保留本地文件\n")
		} else {
			fmt.Printf("[备份] 存储类型为 OSS，开始上传...\n")
			ossURL, err := uploadToOSS(zipPath, rec, abItem)
			if err != nil {
				fmt.Printf("[备份] OSS 上传失败（保留本地文件）: %v\n", err)
			} else {
				fmt.Printf("[备份] OSS 上传成功: %s\n", ossURL)
				_ = os.Remove(zipPath)
				rec.BackupPath = ossURL
			}
		}
	}

	finishBackup(rec, size, nil)
}

// finishBackup 完成备份，更新状态
func finishBackup(rec *model.BackupRecord, size int64, err error) {
	now := time.Now()
	rec.FinishedAt = &now
	rec.FileSize = size

	if err != nil {
		rec.Status = "failed"
		rec.ErrorMessage = err.Error()
		fmt.Printf("[备份] 备份失败: ID=%d, 错误=%v\n", rec.ID, err)

		// 清理失败的备份文件
		if rec.BackupPath != "" {
			_ = os.RemoveAll(rec.BackupPath)
		}
	} else {
		rec.Status = "success"
		fmt.Printf("[备份] 备份成功: ID=%d, 方法=%s, 大小=%s\n", rec.ID, rec.BackupMethod, formatSize(size))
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
		fmt.Printf("[清理] 删除过期备份: ID=%d, 路径=%s, 保留=%d天\n", rec.ID, rec.BackupPath, rec.RetentionDays)

		if rec.BackupPath != "" {
			if err := os.RemoveAll(rec.BackupPath); err != nil {
				fmt.Printf("[清理] 删除备份文件失败: %v\n", err)
				continue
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
		_ = os.RemoveAll(rec.BackupPath)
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
			fmt.Printf("[调度] 数据源 %d Cron 注册失败: %v\n", dsID, err)
		} else {
			autoBackupEntryIDs[dsID] = id
			fmt.Printf("[调度] 数据源 %d 自动备份已启用: cron=%s\n", dsID, item.CronExpression)
		}
	}

	autoBackupCron.Start()
	fmt.Printf("[调度] 自动备份 Cron 调度器已启动，共 %d 个数据源\n", len(autoBackupEntryIDs))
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
		fmt.Println("[调度] 调度器未启动，跳过重载")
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
					fmt.Printf("[调度] 数据源 %d Cron 重载失败: %v\n", datasourceID, err)
					return
				}
				autoBackupEntryIDs[datasourceID] = id
				fmt.Printf("[调度] 数据源 %d 自动备份已更新: cron=%s\n", datasourceID, item.CronExpression)
				return
			}
		}
		fmt.Printf("[调度] 数据源 %d 自动备份已停用\n", datasourceID)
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
			fmt.Printf("[调度] 数据源 %d Cron 重载失败: %v\n", dsID, err)
			continue
		}
		autoBackupEntryIDs[dsID] = id
		fmt.Printf("[调度] 数据源 %d 自动备份已更新: cron=%s\n", dsID, item.CronExpression)
	}
	fmt.Printf("[调度] 自动备份已重载，共 %d 个数据源\n", len(autoBackupEntryIDs))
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
		fmt.Printf("[调度] 查询数据源失败: id=%d, err=%v\n", dsID, err)
		return
	}
	if ds.Type != "mysql" {
		return
	}

	fmt.Printf("[调度] Cron 触发自动备份: 数据源=%s (id=%d), 方法=%s, cron=%s\n",
		ds.Name, dsID, item.Method, item.CronExpression)

	_, err = RunBackup(ds, item.Method, item.RetentionDays, "")
	if err != nil {
		fmt.Printf("[调度] 自动备份启动失败: %v\n", err)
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

// uploadToOSS 将备份文件上传到 OSS（兼容 S3 协议：COS / OSS / MinIO / AWS S3）
// 使用该数据源独立配置的 OSS 参数
// 返回 OSS 访问 URL
func uploadToOSS(localPath string, rec *model.BackupRecord, abItem *config.AutoBackupItem) (string, error) {
	// 读取本地文件
	fileData, err := os.ReadFile(localPath)
	if err != nil {
		return "", fmt.Errorf("读取备份文件失败: %w", err)
	}

	// 创建 S3 会话（兼容 COS/OSS/MinIO），使用该数据源自己的 OSS 配置
	useSSL := strings.HasPrefix(abItem.OSSEndpoint, "https")
	sess, err := session.NewSession(&aws.Config{
		Endpoint:         aws.String(abItem.OSSEndpoint),
		Region:           aws.String(abItem.OSSRegion),
		Credentials:      credentials.NewStaticCredentials(abItem.OSSAccessKey, abItem.OSSSecretKey, ""),
		S3ForcePathStyle: aws.Bool(true),
		DisableSSL:       aws.Bool(!useSSL),
	})
	if err != nil {
		return "", fmt.Errorf("创建 OSS 会话失败: %w", err)
	}
	client := s3.New(sess)

	// 构造 OSS 对象路径: path_prefix/datasource_name/2026-06-15/xxx.zip
	dateDir := time.Now().Format("2006-01-02")
	objectKey := fmt.Sprintf("%s%s/%s/%s",
		abItem.OSSPathPrefix,
		strings.ReplaceAll(rec.DatasourceName, " ", "_"),
		dateDir,
		filepath.Base(localPath),
	)

	// 上传到 OSS
	_, err = client.PutObject(&s3.PutObjectInput{
		Bucket:      aws.String(abItem.OSSBucket),
		Key:         aws.String(objectKey),
		Body:        bytes.NewReader(fileData),
		ContentType: aws.String("application/zip"),
	})
	if err != nil {
		return "", fmt.Errorf("上传 OSS 失败: %w", err)
	}

	fmt.Printf("[OSS] 上传完成: bucket=%s, key=%s, size=%d\n",
		abItem.OSSBucket, objectKey, len(fileData))

	// 构造访问 URL
	ossURL := fmt.Sprintf("s3://%s/%s", abItem.OSSBucket, objectKey)
	return ossURL, nil
}
