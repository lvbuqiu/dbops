package model

import "time"

// ===================== 用户模型 =====================

// User 用户
type User struct {
	ID        int       `json:"id"`
	Username  string    `json:"username"`
	Password  string    `json:"-"`       // bcrypt 哈希，JSON 中不暴露
	CreatedAt time.Time `json:"created_at"`
}

// ===================== 数据源模型 =====================

// Datasource 数据库连接配置
type Datasource struct {
	ID        int       `json:"id"`
	Name      string    `json:"name"`
	Type      string    `json:"type"`      // mysql / postgres
	Host      string    `json:"host"`
	Port      int       `json:"port"`
	Database  string    `json:"database"`  // 数据库名
	Username  string    `json:"username"`
	Password  string    `json:"password"` // 密码（加密存储，响应中会清除）
	CreatedBy string    `json:"created_by"` // 创建人
	CreatedAt time.Time `json:"created_at"`
	// SSH 远程执行配置（用于在源机器上执行备份，备份文件落地在源机器）
	SSHHost     string `json:"ssh_host,omitempty"`     // SSH 主机地址
	SSHPort     int    `json:"ssh_port,omitempty"`     // SSH 端口，默认 22
	SSHUser     string `json:"ssh_user,omitempty"`     // SSH 用户名
	SSHPassword string `json:"ssh_password,omitempty"` // SSH 密码（加密存储，响应中清除）
	SSHKeyPath  string `json:"ssh_key_path,omitempty"` // SSH 私钥路径（与密码二选一）
}

// IsRemote 判断是否为远程数据源（需通过SSH在源机执行备份）
func (ds *Datasource) IsRemote() bool {
	if ds.Host == "" || ds.Host == "localhost" || ds.Host == "127.0.0.1" || ds.Host == "::1" {
		return false
	}
	return ds.SSHHost != "" || ds.SSHUser != ""
}

// SSHHasAuth 判断 SSH 配置是否完整（有认证凭据）
func (ds *Datasource) SSHHasAuth() bool {
	return ds.SSHHost != "" && ds.SSHUser != "" && (ds.SSHPassword != "" || ds.SSHKeyPath != "")
}

// ===================== 审计日志模型 =====================

// AuditLog 操作审计日志
type AuditLog struct {
	ID             int       `json:"id"`
	Username       string    `json:"username"`
	Operation      string    `json:"operation"`       // SQL_EXECUTE / CONN_TEST
	DatasourceID   int       `json:"datasource_id"`
	DatasourceName string    `json:"datasource_name"`
	Detail         string    `json:"detail"`          // SQL 内容
	Success        bool      `json:"success"`
	CreatedAt      time.Time `json:"created_at"`
}

// ===================== 分页结果 =====================

// PageResult 分页查询结果
type PageResult struct {
	List  interface{} `json:"list"`
	Total int         `json:"total"`
	Page  int         `json:"page"`
	Size  int         `json:"size"`
}

// ===================== 备份记录模型 =====================

// BackupRecord 备份任务记录
type BackupRecord struct {
	ID             int        `json:"id"`
	DatasourceID   int        `json:"datasource_id"`
	DatasourceName string     `json:"datasource_name"`
	Status         string     `json:"status"`        // pending / running / success / failed
	BackupMethod   string     `json:"backup_method"` // xtrabackup / mysqldump
	BackupType     string     `json:"backup_type"`   // full / incremental
	BackupPath     string     `json:"backup_path"`
	FileSize       int64      `json:"file_size"`
	RetentionDays  int        `json:"retention_days"`
	ErrorMessage   string     `json:"error_message,omitempty"`
	StartedAt      *time.Time `json:"started_at,omitempty"`
	FinishedAt     *time.Time `json:"finished_at,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
}
