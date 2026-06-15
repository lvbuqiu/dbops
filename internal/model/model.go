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
