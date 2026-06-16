package backup

import (
	"dbops/internal/config"
	"dbops/internal/logger"
	"dbops/internal/model"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

// ===================== SSH 远程备份 =====================

// remoteBackupInfo 远程备份上下文
type remoteBackupInfo struct {
	ToolPath    string // 远程 mysqldump/xtrabackup 路径
	BackupPath  string // 远程备份目标路径
	ShellCmd    string // 完整的远程 shell 命令
	IsRemote    bool   // 是否为远程备份
}

// prepareRemoteBackup 为远程数据源准备备份命令
// 返回 nil 表示本地备份
func prepareRemoteBackup(ds *model.Datasource, method BackupMethod, backupPath string) (*remoteBackupInfo, error) {
	if !ds.IsRemote() || !ds.SSHHasAuth() {
		return nil, nil // 本地数据源
	}

	// 1. 建立 SSH 连接测试
	client, err := sshConnect(ds)
	if err != nil {
		return nil, fmt.Errorf("SSH 连接失败 (%s@%s:%d): %w", ds.SSHUser, ds.SSHHost, effectiveSSHPort(ds), err)
	}
	defer client.Close()

	// 2. 检测远程工具路径
	toolName := method.Name()
	remoteToolPath, err := sshDetectToolPath(client, toolName)
	if err != nil {
		return nil, fmt.Errorf("检测远程 %s 路径失败: %w", toolName, err)
	}
	logger.Module("ssh").Info().Msgf("远程 %s 路径: %s\n", toolName, remoteToolPath)

	info := &remoteBackupInfo{
		ToolPath:   remoteToolPath,
		BackupPath: backupPath,
		IsRemote:   true,
	}

	// 3. 构建远程 shell 命令（--host 改为 127.0.0.1，因为命令在源机器执行）
	info.ShellCmd = buildRemoteShellCmd(ds, method, backupPath, remoteToolPath)

	return info, nil
}

// executeRemoteBackup 通过 SSH 在远程机器上执行备份
func executeRemoteBackup(ds *model.Datasource, info *remoteBackupInfo) error {
	client, err := sshConnect(ds)
	if err != nil {
		return fmt.Errorf("SSH 连接失败: %w", err)
	}
	defer client.Close()

	// 1. 确保远程备份目录存在
	mkdirCmd := fmt.Sprintf("mkdir -p '%s'", filepath.ToSlash(filepath.Dir(info.BackupPath)))
	if _, err := sshRunCommand(client, mkdirCmd); err != nil {
		return fmt.Errorf("创建远程备份目录失败: %w", err)
	}

	// 2. 执行备份命令
	logger.Module("ssh").Info().Msgf("开始远程备份: %s@%s:%d, 命令=%s\n", ds.SSHUser, ds.SSHHost, effectiveSSHPort(ds), info.ShellCmd)
	startTime := time.Now()

	output, err := sshRunCommand(client, info.ShellCmd)
	elapsed := time.Since(startTime)

	if err != nil {
		if output != "" {
			err = fmt.Errorf("备份远程执行失败: %w\n[stderr] %s", err, output)
		}
		logger.Module("ssh").Error().Msgf("远程备份失败 (耗时 %s): %v\n", elapsed.Round(time.Second), err)
		return err
	}

	logger.Module("ssh").Info().Msgf("远程备份完成: 耗时=%s\n", elapsed.Round(time.Second))
	return nil
}

// ===================== SSH 连接 =====================

// effectiveSSHPort 返回有效的 SSH 端口，未配置则默认 22
func effectiveSSHPort(ds *model.Datasource) int {
	if ds.SSHPort > 0 {
		return ds.SSHPort
	}
	return 22
}

// sshConnect 建立 SSH 连接
func sshConnect(ds *model.Datasource) (*ssh.Client, error) {
	addr := fmt.Sprintf("%s:%d", ds.SSHHost, effectiveSSHPort(ds))

	// 认证方式：优先私钥，其次密码
	var authMethods []ssh.AuthMethod

	if ds.SSHKeyPath != "" {
		keyAuth, err := sshPublicKeyAuth(ds.SSHKeyPath)
		if err != nil {
			return nil, fmt.Errorf("读取 SSH 私钥失败: %w", err)
		}
		authMethods = append(authMethods, keyAuth)
	}

	if ds.SSHPassword != "" {
		authMethods = append(authMethods, ssh.Password(ds.SSHPassword))
	}

	if len(authMethods) == 0 {
		return nil, fmt.Errorf("SSH 认证凭据为空（需要密码或私钥）")
	}

	config := &ssh.ClientConfig{
		User:            ds.SSHUser,
		Auth:            authMethods,
		HostKeyCallback: ssh.InsecureIgnoreHostKey(), // 生产环境应使用已知 hosts
		Timeout:         15 * time.Second,
	}

	// 连接重试
	var client *ssh.Client
	var lastErr error
	for retry := 0; retry < 2; retry++ {
		client, lastErr = ssh.Dial("tcp", addr, config)
		if lastErr == nil {
			return client, nil
		}
		time.Sleep(1 * time.Second)
	}
	return nil, lastErr
}

// sshPublicKeyAuth 从文件加载 SSH 私钥
func sshPublicKeyAuth(keyPath string) (ssh.AuthMethod, error) {
	key, err := os.ReadFile(keyPath)
	if err != nil {
		return nil, err
	}
	signer, err := ssh.ParsePrivateKey(key)
	if err != nil {
		return nil, err
	}
	return ssh.PublicKeys(signer), nil
}

// sshRunCommand 在远程机器上执行命令并返回合并的 stdout+stderr
func sshRunCommand(client *ssh.Client, cmd string) (string, error) {
	session, err := client.NewSession()
	if err != nil {
		return "", fmt.Errorf("创建 SSH 会话失败: %w", err)
	}
	defer session.Close()

	var stdoutBuf, stderrBuf strings.Builder
	session.Stdout = &stdoutBuf
	session.Stderr = &stderrBuf

	err = session.Run(cmd)
	output := stdoutBuf.String()
	errOutput := stderrBuf.String()

	if err != nil {
		if errOutput != "" {
			return errOutput, err
		}
		if output != "" {
			return output, err
		}
		return "", err
	}

	if errOutput != "" {
		return errOutput, nil
	}
	return output, nil
}

// ===================== 远程工具检测 =====================

// sshDetectToolPath 在远程机器上检测工具的完整路径
// 依次尝试: which → type → 全局配置路径
func sshDetectToolPath(client *ssh.Client, toolName string) (string, error) {
	detectCmds := []string{
		fmt.Sprintf("which %s 2>/dev/null", toolName),
		fmt.Sprintf("command -v %s 2>/dev/null", toolName),
		fmt.Sprintf("type -p %s 2>/dev/null", toolName),
	}

	for _, cmd := range detectCmds {
		output, err := sshRunCommand(client, cmd)
		if err != nil {
			continue
		}
		output = strings.TrimSpace(output)
		if output != "" && !strings.HasPrefix(output, "which:") {
			return output, nil
		}
	}

	// 尝试常见路径
	commonPaths := []string{
		fmt.Sprintf("/usr/bin/%s", toolName),
		fmt.Sprintf("/usr/local/bin/%s", toolName),
		fmt.Sprintf("/opt/mysql/bin/%s", toolName),
	}

	for _, p := range commonPaths {
		checkCmd := fmt.Sprintf("test -x '%s' && echo 'OK' || echo 'NOT_FOUND'", p)
		output, err := sshRunCommand(client, checkCmd)
		if err != nil {
			continue
		}
		if strings.TrimSpace(output) == "OK" {
			return p, nil
		}
	}

	return "", fmt.Errorf("未找到远程命令 %s，请确认已安装并加入 PATH", toolName)
}

// ===================== 远程命令构建 =====================

// buildRemoteShellCmd 构建在远程机器上执行的备份 shell 命令
// 注意：host 改为 127.0.0.1（命令在源机器执行），通过 --result-file/--target-dir 指定远程路径
func buildRemoteShellCmd(ds *model.Datasource, method BackupMethod, targetPath, toolPath string) string {
	remotePath := filepath.ToSlash(targetPath)

	switch method.Name() {
	case "mysqldump":
		return buildMysqldumpRemoteCmd(ds, remotePath, toolPath)
	case "xtrabackup":
		return buildXtrabackupRemoteCmd(ds, remotePath, toolPath)
	default:
		return fmt.Sprintf("echo 'unknown method: %s'", method.Name())
	}
}

// buildMysqldumpRemoteCmd 构建远程 mysqldump 命令
func buildMysqldumpRemoteCmd(ds *model.Datasource, targetFile, toolPath string) string {
	// 使用单引号包裹密码等参数以防特殊字符
	args := []string{
		toolPath,
		fmt.Sprintf("--host=127.0.0.1"),
		fmt.Sprintf("--port=%d", ds.Port),
		fmt.Sprintf("--user=%s", ds.Username),
		fmt.Sprintf("--password=%s", shellQuote(ds.Password)),
		"--single-transaction",
		"--routines",
		"--triggers",
		"--events",
		"--hex-blob",
		"--skip-comments",
		fmt.Sprintf("--result-file=%s", shellQuote(targetFile)),
	}

	if ds.Database == "" {
		args = append(args, "--all-databases")
	} else {
		args = append(args, ds.Database)
	}

	// 设置默认字符集
	return fmt.Sprintf("%s --default-character-set=utf8mb4 2>&1", strings.Join(args, " "))
}

// buildXtrabackupRemoteCmd 构建远程 xtrabackup 命令
func buildXtrabackupRemoteCmd(ds *model.Datasource, targetDir, toolPath string) string {
	args := []string{
		toolPath,
		"--backup",
		fmt.Sprintf("--target-dir=%s", shellQuote(targetDir)),
		fmt.Sprintf("--host=127.0.0.1"),
		fmt.Sprintf("--port=%d", ds.Port),
		fmt.Sprintf("--user=%s", ds.Username),
		fmt.Sprintf("--password=%s", shellQuote(ds.Password)),
		"--no-timestamp",
	}

	return strings.Join(args, " ") + " 2>&1"
}

// shellQuote 对 shell 参数做简单转义（用单引号包裹，内容中的单引号转义）
func shellQuote(s string) string {
	escaped := strings.ReplaceAll(s, "'", `'\''`)
	return fmt.Sprintf("'%s'", escaped)
}

// ===================== SSH 连接测试 =====================

// ===================== SSH 远程后处理 =====================

// sshPostProcessRemote 远程备份完成后（方案B）：远程压缩→源机直传OSS→清理远程
// 备份文件始终留在源机器，不下载到 dbops；OSS 上传由源机器通过 presigned URL 直接完成
func sshPostProcessRemote(rec *model.BackupRecord, ds *model.Datasource, method BackupMethod) {
	remotePath := rec.BackupPath                                           // 远程原始备份（.sql 文件或 xtrabackup 目录）
	remoteZipPath := remotePath + ".zip"                                   // 远程压缩包路径
	isDir := method.Name() == "xtrabackup"

	logger.Module("ssh").Info().Msgf("开始远程后处理: 远程=%s, 压缩=%s, 是否目录=%v\n", remotePath, remoteZipPath, isDir)

	// 1. 在远程源机器上压缩
	if err := sshCompressOnRemote(ds, remotePath, remoteZipPath); err != nil {
		logger.Module("ssh").Error().Msgf("远程压缩失败（保留远程原始文件）: %v\n", err)
		finishBackup(rec, 0, err)
		return
	}

	// 2. 删除远程未压缩的原始文件/目录（压缩包已生成）
	_ = sshRemoveRemote(ds, remotePath)

	// 3. 尝试 OSS 直传（源机器 → OSS，不经过 dbops）
	abItem := config.GetAutoBackupItem(ds.ID)
	if abItem != nil && abItem.StorageType == "oss" && ossConfigValid() {
		logger.Module("ssh").Info().Msg("存储类型为 OSS，从源机器直传...")
		ossURL, err := sshUploadDirectToOSS(ds, remoteZipPath, rec, abItem)
		if err != nil {
			logger.Module("ssh").Error().Msgf("OSS 直传失败（保留远程压缩文件）: %v\n", err)
			rec.BackupPath = remoteZipPath // 保留远程 zip 路径
			finishBackup(rec, 0, nil)
			return
		}
		// OSS 上传成功，清理远程 zip，记录 s3:// 路径
		_ = sshRemoveRemote(ds, remoteZipPath)
		rec.BackupPath = ossURL
		logger.Module("ssh").Info().Msgf("OSS 直传完成: %s\n", ossURL)
		finishBackup(rec, 0, nil)
		return
	}

	// 没有 OSS 配置：保留远程压缩包
	rec.BackupPath = remoteZipPath
	logger.Module("ssh").Info().Msgf("远程备份已压缩: 远程=%s\n", remoteZipPath)
	finishBackup(rec, 0, nil)
}

// ===================== 远程压缩 =====================

// sshCompressOnRemote 通过 SSH 在远程源机器上压缩备份文件/目录
// remotePath: 原始备份路径（.sql 文件或 xtrabackup 目录）
// remoteZipPath: 远程压缩包目标路径
func sshCompressOnRemote(ds *model.Datasource, remotePath, remoteZipPath string) error {
	client, err := sshConnect(ds)
	if err != nil {
		return fmt.Errorf("SSH 连接失败: %w", err)
	}
	defer client.Close()

	parentDir := filepath.ToSlash(filepath.Dir(remotePath))
	baseName := filepath.Base(remotePath)
	remoteDir := filepath.ToSlash(filepath.Dir(remoteZipPath))

	// 确保远程压缩包所在目录存在
	if _, err := sshRunCommand(client, fmt.Sprintf("mkdir -p '%s'", remoteDir)); err != nil {
		return fmt.Errorf("创建远程压缩目录失败: %w", err)
	}

	// 在远程执行压缩（cd + zip -r 对目录和单文件都适用）
	cmd := fmt.Sprintf("cd %s && zip -r '%s' '%s' 2>&1",
		shellQuote(parentDir), shellQuote(remoteZipPath), shellQuote(baseName))

	logger.Module("ssh").Info().Msgf("远程压缩: %s\n", cmd)
	startTime := time.Now()

	output, err := sshRunCommand(client, cmd)
	elapsed := time.Since(startTime)

	if err != nil {
		if output != "" {
			return fmt.Errorf("远程压缩失败 (耗时 %s): %w\n[output] %s",
				elapsed.Round(time.Second), err, strings.TrimSpace(output))
		}
		return fmt.Errorf("远程压缩失败 (耗时 %s): %w", elapsed.Round(time.Second), err)
	}

	logger.Module("ssh").Info().Msgf("远程压缩完成: 耗时=%s\n", elapsed.Round(time.Second))
	return nil
}

// ===================== 远程清理 =====================

// sshRemoveRemote 通过 SSH 在远程源机器上删除文件/目录
func sshRemoveRemote(ds *model.Datasource, remotePath string) error {
	client, err := sshConnect(ds)
	if err != nil {
		return fmt.Errorf("SSH 连接失败: %w", err)
	}
	defer client.Close()

	cmd := fmt.Sprintf("rm -rf '%s'", remotePath)
	if _, err := sshRunCommand(client, cmd); err != nil {
		return fmt.Errorf("清理远程文件失败 (%s): %w", remotePath, err)
	}

	logger.Module("ssh").Info().Msgf("已清理远程文件: %s\n", remotePath)
	return nil
}

// ===================== OSS 直传（源机器 → OSS） =====================

// ossConfigValid 检查全局 OSS 配置是否完整
func ossConfigValid() bool {
	ossCfg := config.Cfg.Backup.GlobalOSS
	return ossCfg.Endpoint != "" && ossCfg.Bucket != "" &&
		ossCfg.AccessKey != "" && ossCfg.SecretKey != ""
}

// TestSSHConnection 测试 SSH 连接是否可达
func TestSSHConnection(ds *model.Datasource) error {
	if ds.SSHHost == "" {
		return fmt.Errorf("未配置 SSH 主机")
	}

	// 先测试 TCP 可达性
	addr := fmt.Sprintf("%s:%d", ds.SSHHost, effectiveSSHPort(ds))
	conn, err := net.DialTimeout("tcp", addr, 5*time.Second)
	if err != nil {
		return fmt.Errorf("SSH 端口不可达 (%s): %w", addr, err)
	}
	conn.Close()

	// 测试 SSH 认证
	client, err := sshConnect(ds)
	if err != nil {
		return err
	}
	defer client.Close()

	return nil
}

// CheckRemoteMethods 通过 SSH 检测远程机器上备份工具的可用性（短超时 8s）
func CheckRemoteMethods(ds *model.Datasource) map[string]ginCheckResult {
	results := map[string]ginCheckResult{
		"mysqldump":  {Ready: false, Info: "远程检测未执行"},
		"xtrabackup": {Ready: false, Info: "远程检测未执行"},
	}

	if !ds.SSHHasAuth() {
		return results
	}

	client, err := sshConnect(ds)
	if err != nil {
		for k := range results {
			results[k] = ginCheckResult{Ready: false, Info: "SSH 连接失败: " + err.Error()}
		}
		return results
	}
	defer client.Close()

	for _, toolName := range []string{"mysqldump", "xtrabackup"} {
		path, err := sshDetectToolPath(client, toolName)
		if err != nil {
			results[toolName] = ginCheckResult{Ready: false, Info: err.Error()}
		} else {
			results[toolName] = ginCheckResult{Ready: true, Info: path}
		}
	}

	return results
}
