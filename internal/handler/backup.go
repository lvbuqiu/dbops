package handler

import (
	"dbops/internal/backup"
	"dbops/internal/config"
	"dbops/internal/model"
	"dbops/internal/store"
	"fmt"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
)

// ===================== 备份配置 =====================

// GetBackupConfig 获取备份系统配置
func GetBackupConfig(c *gin.Context) {
	methods := backup.CheckAllMethods()
	nextRuns := backup.GetNextAutoBackupTimes()

	// 为每个自动备份数据源附加工具可用性（含远程检测）
	dsToolStatus := make(map[int]gin.H)
	for _, item := range config.Cfg.Backup.AutoBackup {
		ds, err := store.GetDatasourceByID(item.DatasourceID)
		if err != nil || ds == nil {
			continue
		}
		status := gin.H{"is_remote": ds.IsRemote()}
		if ds.IsRemote() && ds.SSHHasAuth() {
			// 远程数据源：尝试 SSH 检测远程工具（短超时 5s），失败则标记 unknown
			rm := backup.CheckRemoteMethods(ds)
			status["mysqldump"] = gin.H{"ready": rm["mysqldump"].Ready, "info": rm["mysqldump"].Info}
			status["xtrabackup"] = gin.H{"ready": rm["xtrabackup"].Ready, "info": rm["xtrabackup"].Info}
		} else {
			// 本地数据源：使用本机检测结果
			status["mysqldump"] = gin.H{"ready": methods["mysqldump"].Ready, "info": methods["mysqldump"].Info}
			status["xtrabackup"] = gin.H{"ready": methods["xtrabackup"].Ready, "info": methods["xtrabackup"].Info}
		}
		dsToolStatus[item.DatasourceID] = status
	}

	resp := gin.H{
		"code":    0,
		"message": "ok",
		"data": gin.H{
			"backup_dir":       config.Cfg.Backup.BackupDir,
			"retention_days":   config.Cfg.Backup.RetentionDays,
			"global_oss":       config.Cfg.Backup.GlobalOSS,
			"auto_backup":      config.Cfg.Backup.AutoBackup,
			"next_runs":        nextRuns,
			"ds_tool_status":   dsToolStatus,
			"available_methods": map[string]interface{}{
				"xtrabackup": gin.H{
					"ready": methods["xtrabackup"].Ready,
					"info":  methods["xtrabackup"].Info,
				},
				"mysqldump": gin.H{
					"ready": methods["mysqldump"].Ready,
					"info":  methods["mysqldump"].Info,
				},
			},
		},
	}
	c.JSON(http.StatusOK, resp)
}

// UpdateAutoBackupConfigHandler 更新/新增单个数据源的自动备份调度配置
func UpdateAutoBackupConfigHandler(c *gin.Context) {
	var body config.AutoBackupItem
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 1, "message": "请求参数无效: " + err.Error()})
		return
	}

	// 校验
	if body.Enabled {
		if body.DatasourceID <= 0 {
			c.JSON(http.StatusBadRequest, gin.H{"code": 1, "message": "请选择备份数据源"})
			return
		}
		if body.CronExpression == "" {
			c.JSON(http.StatusBadRequest, gin.H{"code": 1, "message": "请设置 Cron 表达式（如 0 3 * * * = 每天03:00）"})
			return
		}
		if err := backup.ValidateCronExpression(body.CronExpression); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"code": 1, "message": "Cron 表达式无效: " + err.Error()})
			return
		}
		if body.Method != "mysqldump" && body.Method != "xtrabackup" {
			c.JSON(http.StatusBadRequest, gin.H{"code": 1, "message": "备份方法仅支持 mysqldump / xtrabackup"})
			return
		}
	}

	if err := config.UpdateAutoBackupConfig(body); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 1, "message": "更新配置失败: " + err.Error()})
		return
	}

	// 重载该数据源的调度条目
	backup.ReloadAutoBackupSchedule(body.DatasourceID)

	nextRuns := backup.GetNextAutoBackupTimes()
	msg := "自动备份配置已更新"
	for _, nr := range nextRuns {
		if nr.DatasourceID == body.DatasourceID {
			msg += "，下次执行: " + nr.NextRun
			break
		}
	}
	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": msg,
		"data":    gin.H{"next_runs": nextRuns},
	})

	_ = store.CreateAuditLog(&model.AuditLog{
		Username:  c.GetString("username"),
		Operation: "AUTO_BACKUP_CONFIG",
		Detail:    fmt.Sprintf("enabled=%v, datasource=%d, cron=%s, method=%s", body.Enabled, body.DatasourceID, body.CronExpression, body.Method),
		Success:   true,
	})
}

// DeleteAutoBackupConfigHandler 删除指定数据源的自动备份配置
func DeleteAutoBackupConfigHandler(c *gin.Context) {
	dsIDStr := c.Param("datasourceId")
	dsID, err := strconv.Atoi(dsIDStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 1, "message": "无效的数据源 ID"})
		return
	}

	if err := config.DeleteAutoBackupConfig(dsID); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 1, "message": "删除配置失败: " + err.Error()})
		return
	}

	backup.ReloadAutoBackupSchedule(dsID)

	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "自动备份配置已删除"})

	_ = store.CreateAuditLog(&model.AuditLog{
		Username:  c.GetString("username"),
		Operation: "AUTO_BACKUP_DELETE",
		Detail:    fmt.Sprintf("datasource=%d", dsID),
		Success:   true,
	})
}

// UpdateBackupConfigHandler 更新备份配置（backup_dir）
func UpdateBackupConfigHandler(c *gin.Context) {
	var body struct {
		BackupDir string `json:"backup_dir"`
	}
	if err := c.ShouldBindJSON(&body); err != nil || body.BackupDir == "" {
		c.JSON(http.StatusBadRequest, gin.H{"code": 1, "message": "请提供 backup_dir"})
		return
	}

	if err := config.UpdateBackupConfig(body.BackupDir); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 1, "message": "更新配置失败: " + err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "备份目录已更新，重启服务后生效"})

	// 审计日志
	_ = store.CreateAuditLog(&model.AuditLog{
		Username:  c.GetString("username"),
		Operation: "BACKUP_CONFIG_UPDATE",
		Detail:    "更新备份目录为: " + body.BackupDir,
		Success:   true,
	})
}

// ===================== 备份操作 =====================

// TriggerBackup 触发一次备份
func TriggerBackup(c *gin.Context) {
	dsIDStr := c.Param("id")
	dsID, err := strconv.Atoi(dsIDStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 1, "message": "无效的数据源 ID"})
		return
	}

	ds, err := store.GetDatasourceByID(dsID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 1, "message": "查询数据源失败: " + err.Error()})
		return
	}
	if ds == nil {
		c.JSON(http.StatusNotFound, gin.H{"code": 1, "message": "数据源不存在"})
		return
	}

	// 仅 MySQL 支持备份
	if ds.Type != "mysql" {
		c.JSON(http.StatusBadRequest, gin.H{"code": 1, "message": "仅 MySQL 数据源支持备份"})
		return
	}

	// 读取备份方法参数（默认 mysqldump）
	backupMethod := c.DefaultQuery("method", "mysqldump")
	if backupMethod != "xtrabackup" && backupMethod != "mysqldump" {
		c.JSON(http.StatusBadRequest, gin.H{"code": 1, "message": "备份方法仅支持: xtrabackup, mysqldump"})
		return
	}

	// 检查方法可用性
	method, err := backup.GetBackupMethod(backupMethod)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 1, "message": err.Error()})
		return
	}
	ready, info := method.CheckAvailable()
	if !ready {
		c.JSON(http.StatusBadRequest, gin.H{"code": 1, "message": backupMethod + " 不可用: " + info})
		return
	}

	// 读取保留天数参数
	retentionDays := 0
	if daysStr := c.Query("retention_days"); daysStr != "" {
		if d, parseErr := strconv.Atoi(daysStr); parseErr == nil {
			retentionDays = d
		}
	}

	// 读取自定义备份目录参数（如果前端传了则覆盖自动备份配置的目录）
	customBackupDir := c.Query("backup_dir")

	recID, err := backup.RunBackup(ds, backupMethod, retentionDays, customBackupDir)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 1, "message": err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": "备份任务已启动",
		"data":    gin.H{"id": recID, "method": backupMethod},
	})

	// 审计日志
	_ = store.CreateAuditLog(&model.AuditLog{
		Username:       c.GetString("username"),
		Operation:      "BACKUP_TRIGGER",
		DatasourceID:   ds.ID,
		DatasourceName: ds.Name,
		Detail:         "触发 " + backupMethod + " 全量备份",
		Success:        true,
	})
}

// ListBackups 获取备份记录列表
func ListBackups(c *gin.Context) {
	dsID := 0
	if dsIDStr := c.Query("datasource_id"); dsIDStr != "" {
		dsID, _ = strconv.Atoi(dsIDStr)
	}

	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	size, _ := strconv.Atoi(c.DefaultQuery("size", "20"))
	if page < 1 {
		page = 1
	}
	if size < 1 || size > 100 {
		size = 20
	}

	result, err := store.ListBackupRecords(dsID, page, size)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 1, "message": "查询备份记录失败: " + err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "ok", "data": result})
}

// GetBackupDetail 获取备份详情
func GetBackupDetail(c *gin.Context) {
	idStr := c.Param("backupId")
	id, err := strconv.Atoi(idStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 1, "message": "无效的备份 ID"})
		return
	}

	rec, err := store.GetBackupRecordByID(id)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 1, "message": "查询备份详情失败: " + err.Error()})
		return
	}
	if rec == nil {
		c.JSON(http.StatusNotFound, gin.H{"code": 1, "message": "备份记录不存在"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "ok", "data": rec})
}

// DeleteBackup 删除备份记录和文件
func DeleteBackup(c *gin.Context) {
	idStr := c.Param("backupId")
	id, err := strconv.Atoi(idStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 1, "message": "无效的备份 ID"})
		return
	}

	if err := backup.DeleteBackup(id); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 1, "message": "删除备份失败: " + err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "备份已删除"})
}

// TestSSHHandler 测试 SSH 连接
// POST /api/ssh/test
func TestSSHHandler(c *gin.Context) {
	var req struct {
		SSHHost     string `json:"ssh_host"`
		SSHPort     int    `json:"ssh_port"`
		SSHUser     string `json:"ssh_user"`
		SSHPassword string `json:"ssh_password"`
		SSHKeyPath  string `json:"ssh_key_path"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 1, "message": "参数错误: " + err.Error()})
		return
	}

	if req.SSHHost == "" {
		c.JSON(http.StatusBadRequest, gin.H{"code": 1, "message": "SSH 主机不能为空"})
		return
	}
	if req.SSHUser == "" {
		c.JSON(http.StatusBadRequest, gin.H{"code": 1, "message": "SSH 用户不能为空"})
		return
	}
	if req.SSHPassword == "" && req.SSHKeyPath == "" {
		c.JSON(http.StatusBadRequest, gin.H{"code": 1, "message": "需要提供 SSH 密码或私钥路径"})
		return
	}

	ds := &model.Datasource{
		SSHHost:     req.SSHHost,
		SSHPort:     req.SSHPort,
		SSHUser:     req.SSHUser,
		SSHPassword: req.SSHPassword,
		SSHKeyPath:  req.SSHKeyPath,
	}

	if err := backup.TestSSHConnection(ds); err != nil {
		c.JSON(http.StatusOK, gin.H{"code": 1, "message": "SSH 连接失败: " + err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "SSH 连接成功"})
}

// SaveGlobalOSSConfigHandler 保存全局 OSS 配置
func SaveGlobalOSSConfigHandler(c *gin.Context) {
	var body config.OSSConfig
	if err := c.ShouldBindJSON(&body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 1, "message": "请求参数无效: " + err.Error()})
		return
	}

	if err := config.SaveGlobalOSSConfig(body); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 1, "message": "保存全局 OSS 配置失败: " + err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "全局 OSS 配置已保存", "data": body})
}
