package store

import (
	"database/sql"
	"fmt"
	"time"

	"dbops/internal/config"
	"dbops/internal/crypto"
	"dbops/internal/model"

	_ "github.com/go-sql-driver/mysql"
	"golang.org/x/crypto/bcrypt"
)

// DB 全局数据库连接池
var DB *sql.DB

// ===================== 健康检查 =====================

// Ping 检测元数据库连通性
func Ping() error {
	if DB == nil {
		return fmt.Errorf("数据库未初始化")
	}
	return DB.Ping()
}

// ===================== 初始化 =====================

// Init 初始化数据库连接并执行建表迁移
// 参数 cfg：元数据库连接配置
func Init(cfg *config.MetaDBConfig) error {
	// 1. 先连接 MySQL（不指定数据库），创建元数据库
	setupDB, err := sql.Open("mysql", cfg.BaseDSN())
	if err != nil {
		return fmt.Errorf("打开数据库连接失败: %w", err)
	}
	defer setupDB.Close()

	if _, err := setupDB.Exec(fmt.Sprintf(
		"CREATE DATABASE IF NOT EXISTS `%s` CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci", cfg.Database,
	)); err != nil {
		return fmt.Errorf("创建元数据库失败: %w", err)
	}

	// 2. 连接到元数据库
	DB, err = sql.Open("mysql", cfg.DSN())
	if err != nil {
		return fmt.Errorf("打开元数据库连接失败: %w", err)
	}

	// 连接池配置
	DB.SetMaxOpenConns(25)
	DB.SetMaxIdleConns(5)
	DB.SetConnMaxLifetime(5 * time.Minute)

	if err = DB.Ping(); err != nil {
		return fmt.Errorf("数据库连接测试失败: %w", err)
	}

	if err = migrate(); err != nil {
		return fmt.Errorf("数据库迁移失败: %w", err)
	}

	return nil
}

// migrate 创建表和预置数据
func migrate() error {
	tables := []string{
		`CREATE TABLE IF NOT EXISTS users (
			id INT AUTO_INCREMENT PRIMARY KEY,
			username VARCHAR(64) NOT NULL UNIQUE,
			password VARCHAR(255) NOT NULL,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP
		) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`,

		`CREATE TABLE IF NOT EXISTS datasources (
			id INT AUTO_INCREMENT PRIMARY KEY,
			name VARCHAR(128) NOT NULL,
			type VARCHAR(32) NOT NULL DEFAULT 'mysql',
			host VARCHAR(255) NOT NULL,
			port INT NOT NULL DEFAULT 3306,
			database_name VARCHAR(128) NOT NULL,
			username VARCHAR(128) NOT NULL,
			password VARCHAR(255) NOT NULL,
			created_by VARCHAR(64) NOT NULL DEFAULT '',
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP
		) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`,

		`CREATE TABLE IF NOT EXISTS audit_logs (
			id INT AUTO_INCREMENT PRIMARY KEY,
			username VARCHAR(64) NOT NULL,
			operation VARCHAR(32) NOT NULL,
			datasource_id INT DEFAULT 0,
			datasource_name VARCHAR(128) DEFAULT '',
			detail TEXT,
			success TINYINT(1) DEFAULT 0,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP
		) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`,

		`CREATE TABLE IF NOT EXISTS backup_records (
			id INT AUTO_INCREMENT PRIMARY KEY,
			datasource_id INT NOT NULL,
			datasource_name VARCHAR(128) NOT NULL,
			status VARCHAR(32) NOT NULL DEFAULT 'pending',
			backup_method VARCHAR(32) NOT NULL DEFAULT 'xtrabackup',
			backup_type VARCHAR(32) NOT NULL DEFAULT 'full',
			backup_path VARCHAR(512) NOT NULL DEFAULT '',
			file_size BIGINT DEFAULT 0,
			retention_days INT NOT NULL DEFAULT 30,
			error_message TEXT,
			started_at DATETIME,
			finished_at DATETIME,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			INDEX idx_datasource_id (datasource_id),
			INDEX idx_status (status)
		) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4`,
	}

	for _, ddl := range tables {
		if _, err := DB.Exec(ddl); err != nil {
			return fmt.Errorf("建表失败: %w\nSQL: %s", err, ddl)
		}
	}

	// 预置管理员账号（仅当不存在时）
	seedAdmin()

	// 迁移明文密码 → 加密（仅首次处理存量数据）
	migratePasswords()

	// 补充 backup_method 列（向前兼容旧表结构）
	_, _ = DB.Exec(`ALTER TABLE backup_records ADD COLUMN backup_method VARCHAR(32) NOT NULL DEFAULT 'xtrabackup' AFTER status`)

	// SSH 字段迁移（增量），忽略「列已存在」错误
	migrateSSHColumns()

	return nil
}

// migrateSSHColumns 为 datasources 表添加 SSH 相关列（向前兼容旧表）
func migrateSSHColumns() {
	sshCols := []string{
		`ALTER TABLE datasources ADD COLUMN ssh_host VARCHAR(255) NOT NULL DEFAULT ''`,
		`ALTER TABLE datasources ADD COLUMN ssh_port INT NOT NULL DEFAULT 22`,
		`ALTER TABLE datasources ADD COLUMN ssh_user VARCHAR(128) NOT NULL DEFAULT ''`,
		`ALTER TABLE datasources ADD COLUMN ssh_password VARCHAR(255) NOT NULL DEFAULT ''`,
		`ALTER TABLE datasources ADD COLUMN ssh_key_path VARCHAR(512) NOT NULL DEFAULT ''`,
	}
	for _, ddl := range sshCols {
		_, _ = DB.Exec(ddl)
	}
}

// Close 关闭数据库连接
func Close() {
	if DB != nil {
		DB.Close()
	}
}

// ===================== 用户操作 =====================

// CreateUser 创建用户，返回新用户的 ID
func CreateUser(username, hashedPassword string) (int, error) {
	result, err := DB.Exec(
		"INSERT INTO users (username, password) VALUES (?, ?)",
		username, hashedPassword,
	)
	if err != nil {
		return 0, err
	}
	id, _ := result.LastInsertId()
	return int(id), nil
}

// GetUserByUsername 按用户名查找用户
func GetUserByUsername(username string) (*model.User, error) {
	u := &model.User{}
	err := DB.QueryRow(
		"SELECT id, username, password, created_at FROM users WHERE username = ?",
		username,
	).Scan(&u.ID, &u.Username, &u.Password, &u.CreatedAt)
	if err == sql.ErrNoRows {
		return nil, nil // 用户不存在
	}
	if err != nil {
		return nil, err
	}
	return u, nil
}

// GetUserByID 按 ID 查找用户
func GetUserByID(id int) (*model.User, error) {
	u := &model.User{}
	err := DB.QueryRow(
		"SELECT id, username, password, created_at FROM users WHERE id = ?",
		id,
	).Scan(&u.ID, &u.Username, &u.Password, &u.CreatedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return u, nil
}

// seedAdmin 预置管理员（仅当空库时）
func seedAdmin() {
	existing, _ := GetUserByUsername("admin")
	if existing != nil {
		return // 已有管理员，跳过
	}
	hash, _ := bcrypt.GenerateFromPassword([]byte("admin123"), bcrypt.DefaultCost)
	_, _ = CreateUser("admin", string(hash))
}

// migratePasswords 将数据源表中明文密码加密（存量迁移）
// 尝试解密每条记录：解密成功 → 已是加密，跳过；解密失败 → 明文，执行加密更新
func migratePasswords() {
	key := config.Cfg.EncryptionKey
	rows, err := DB.Query(`SELECT id, password FROM datasources`)
	if err != nil {
		return
	}
	defer rows.Close()

	type toEncrypt struct {
		id       int
		password string
	}
	var needsEncrypt []toEncrypt

	for rows.Next() {
		var id int
		var pw string
		if err := rows.Scan(&id, &pw); err != nil {
			continue
		}
		if pw == "" {
			continue
		}
		// 尝试解密：成功 = 已加密跳过，失败 = 明文需加密
		if _, err := crypto.Decrypt(pw, key); err != nil {
			needsEncrypt = append(needsEncrypt, toEncrypt{id, pw})
		}
	}

	for _, item := range needsEncrypt {
		encrypted, err := crypto.Encrypt(item.password, key)
		if err != nil {
			continue
		}
		DB.Exec(`UPDATE datasources SET password = ? WHERE id = ?`, encrypted, item.id)
	}
}

// ===================== 数据源操作 =====================

// CreateDatasource 创建数据源，返回新数据源
func CreateDatasource(ds *model.Datasource) error {
	// 加密密码后入库
	encryptedPw, err := crypto.Encrypt(ds.Password, config.Cfg.EncryptionKey)
	if err != nil {
		return fmt.Errorf("密码加密失败: %w", err)
	}

	// 加密 SSH 密码（如有）
	encryptedSSHPw := ""
	if ds.SSHPassword != "" {
		encryptedSSHPw, err = crypto.Encrypt(ds.SSHPassword, config.Cfg.EncryptionKey)
		if err != nil {
			return fmt.Errorf("SSH密码加密失败: %w", err)
		}
	}

	result, err := DB.Exec(
		`INSERT INTO datasources (name, type, host, port, database_name, username, password, created_by, ssh_host, ssh_port, ssh_user, ssh_password, ssh_key_path)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		ds.Name, ds.Type, ds.Host, ds.Port, ds.Database, ds.Username, encryptedPw, ds.CreatedBy,
		ds.SSHHost, ds.SSHPort, ds.SSHUser, encryptedSSHPw, ds.SSHKeyPath,
	)
	if err != nil {
		return err
	}
	id, _ := result.LastInsertId()
	ds.ID = int(id)
	return nil
}

// GetDatasourceByID 按 ID 查找数据源
func GetDatasourceByID(id int) (*model.Datasource, error) {
	ds := &model.Datasource{}
	err := DB.QueryRow(
		`SELECT id, name, type, host, port, database_name, username, password, created_by, created_at,
		        ssh_host, ssh_port, ssh_user, ssh_password, ssh_key_path
		 FROM datasources WHERE id = ?`, id,
	).Scan(&ds.ID, &ds.Name, &ds.Type, &ds.Host, &ds.Port, &ds.Database, &ds.Username, &ds.Password, &ds.CreatedBy, &ds.CreatedAt,
		&ds.SSHHost, &ds.SSHPort, &ds.SSHUser, &ds.SSHPassword, &ds.SSHKeyPath)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	// 解密密码（若不是加密格式则保持原值）
	if decrypted, decErr := crypto.Decrypt(ds.Password, config.Cfg.EncryptionKey); decErr == nil {
		ds.Password = decrypted
	}
	// 解密 SSH 密码
	if ds.SSHPassword != "" {
		if decrypted, decErr := crypto.Decrypt(ds.SSHPassword, config.Cfg.EncryptionKey); decErr == nil {
			ds.SSHPassword = decrypted
		}
	}
	return ds, nil
}

// ListDatasources 列出所有数据源
func ListDatasources() ([]*model.Datasource, error) {
	rows, err := DB.Query(
		`SELECT id, name, type, host, port, database_name, username, password, created_by, created_at,
		        ssh_host, ssh_port, ssh_user, ssh_password, ssh_key_path
		 FROM datasources ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var list []*model.Datasource
	for rows.Next() {
		ds := &model.Datasource{}
		if err := rows.Scan(&ds.ID, &ds.Name, &ds.Type, &ds.Host, &ds.Port, &ds.Database, &ds.Username, &ds.Password, &ds.CreatedBy, &ds.CreatedAt,
			&ds.SSHHost, &ds.SSHPort, &ds.SSHUser, &ds.SSHPassword, &ds.SSHKeyPath); err != nil {
			return nil, err
		}
		// 解密密码
		if decrypted, decErr := crypto.Decrypt(ds.Password, config.Cfg.EncryptionKey); decErr == nil {
			ds.Password = decrypted
		}
		// 解密 SSH 密码
		if ds.SSHPassword != "" {
			if decrypted, decErr := crypto.Decrypt(ds.SSHPassword, config.Cfg.EncryptionKey); decErr == nil {
				ds.SSHPassword = decrypted
			}
		}
		list = append(list, ds)
	}
	return list, rows.Err()
}

// DeleteDatasource 按 ID 删除数据源
func DeleteDatasource(id int) error {
	result, err := DB.Exec(`DELETE FROM datasources WHERE id = ?`, id)
	if err != nil {
		return err
	}
	affected, _ := result.RowsAffected()
	if affected == 0 {
		return fmt.Errorf("数据源不存在")
	}
	return nil
}

// UpdateDatasource 更新数据源信息
// 如果 Password 为空字符串，则不更新密码字段（留给调用方决定是否更新）
func UpdateDatasource(ds *model.Datasource) error {
	result, err := DB.Exec(
		`UPDATE datasources SET name=?, type=?, host=?, port=?, database_name=?, username=?,
		 ssh_host=?, ssh_port=?, ssh_user=?, ssh_key_path=? WHERE id=?`,
		ds.Name, ds.Type, ds.Host, ds.Port, ds.Database, ds.Username,
		ds.SSHHost, ds.SSHPort, ds.SSHUser, ds.SSHKeyPath, ds.ID,
	)
	if err != nil {
		return err
	}
	affected, _ := result.RowsAffected()
	if affected == 0 {
		return fmt.Errorf("数据源不存在")
	}
	// 如果密码非空，单独更新密码字段（调用方已加密）
	if ds.Password != "" {
		_, err = DB.Exec(`UPDATE datasources SET password=? WHERE id=?`, ds.Password, ds.ID)
		if err != nil {
			return err
		}
	}
	// 如果 SSH 密码非空，单独更新（调用方已加密）
	if ds.SSHPassword != "" {
		_, err = DB.Exec(`UPDATE datasources SET ssh_password=? WHERE id=?`, ds.SSHPassword, ds.ID)
		if err != nil {
			return err
		}
	}
	return nil
}

// ===================== 审计日志操作 =====================

// CreateAuditLog 记录一条审计日志
func CreateAuditLog(log *model.AuditLog) error {
	result, err := DB.Exec(
		`INSERT INTO audit_logs (username, operation, datasource_id, datasource_name, detail, success)
		 VALUES (?, ?, ?, ?, ?, ?)`,
		log.Username, log.Operation, log.DatasourceID, log.DatasourceName, log.Detail, log.Success,
	)
	if err != nil {
		return err
	}
	id, _ := result.LastInsertId()
	log.ID = int(id)
	return nil
}

// ListAuditLogs 分页查询审计日志（最新在前）
func ListAuditLogs(page, size int) (*model.PageResult, error) {
	// 查询总数
	var total int
	if err := DB.QueryRow("SELECT COUNT(*) FROM audit_logs").Scan(&total); err != nil {
		return nil, err
	}

	// 分页查询
	offset := (page - 1) * size
	rows, err := DB.Query(
		`SELECT id, username, operation, datasource_id, datasource_name, detail, success, created_at
		 FROM audit_logs ORDER BY id DESC LIMIT ? OFFSET ?`, size, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var list []*model.AuditLog
	for rows.Next() {
		log := &model.AuditLog{}
		if err := rows.Scan(&log.ID, &log.Username, &log.Operation, &log.DatasourceID, &log.DatasourceName, &log.Detail, &log.Success, &log.CreatedAt); err != nil {
			return nil, err
		}
		list = append(list, log)
	}

	return &model.PageResult{
		List:  list,
		Total: total,
		Page:  page,
		Size:  size,
	}, rows.Err()
}

// DeleteAuditLogs 清空所有审计日志
func DeleteAuditLogs() error {
	_, err := DB.Exec("DELETE FROM audit_logs")
	return err
}

// ===================== 备份记录操作 =====================

// CreateBackupRecord 创建备份记录，返回新记录
func CreateBackupRecord(rec *model.BackupRecord) error {
	result, err := DB.Exec(
		`INSERT INTO backup_records (datasource_id, datasource_name, status, backup_method, backup_type, backup_path, retention_days)
		 VALUES (?, ?, ?, ?, ?, ?, ?)`,
		rec.DatasourceID, rec.DatasourceName, rec.Status, rec.BackupMethod, rec.BackupType, rec.BackupPath, rec.RetentionDays,
	)
	if err != nil {
		return err
	}
	id, _ := result.LastInsertId()
	rec.ID = int(id)
	return nil
}

// UpdateBackupRecord 更新备份记录（状态、大小、时间、错误信息）
func UpdateBackupRecord(rec *model.BackupRecord) error {
	_, err := DB.Exec(
		`UPDATE backup_records SET status=?, backup_path=?, file_size=?, error_message=?, started_at=?, finished_at=? WHERE id=?`,
		rec.Status, rec.BackupPath, rec.FileSize, rec.ErrorMessage, rec.StartedAt, rec.FinishedAt, rec.ID,
	)
	return err
}

// GetBackupRecordByID 按 ID 获取备份记录
func GetBackupRecordByID(id int) (*model.BackupRecord, error) {
	rec := &model.BackupRecord{}
	err := DB.QueryRow(
		`SELECT id, datasource_id, datasource_name, status, backup_method, backup_type, backup_path, file_size, retention_days, error_message, started_at, finished_at, created_at
		 FROM backup_records WHERE id = ?`, id,
	).Scan(&rec.ID, &rec.DatasourceID, &rec.DatasourceName, &rec.Status, &rec.BackupMethod, &rec.BackupType,
		&rec.BackupPath, &rec.FileSize, &rec.RetentionDays, &rec.ErrorMessage,
		&rec.StartedAt, &rec.FinishedAt, &rec.CreatedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return rec, nil
}

// ListBackupRecords 分页查询备份记录（按数据源过滤，0=全部）
func ListBackupRecords(datasourceID, page, size int) (*model.PageResult, error) {
	var total int
	var countErr error

	if datasourceID > 0 {
		countErr = DB.QueryRow("SELECT COUNT(*) FROM backup_records WHERE datasource_id = ?", datasourceID).Scan(&total)
	} else {
		countErr = DB.QueryRow("SELECT COUNT(*) FROM backup_records").Scan(&total)
	}
	if countErr != nil {
		return nil, countErr
	}

	offset := (page - 1) * size
	var rows *sql.Rows
	var rowsErr error

	if datasourceID > 0 {
		rows, rowsErr = DB.Query(
			`SELECT id, datasource_id, datasource_name, status, backup_method, backup_type, backup_path, file_size, retention_days, error_message, started_at, finished_at, created_at
			 FROM backup_records WHERE datasource_id = ? ORDER BY id DESC LIMIT ? OFFSET ?`,
			datasourceID, size, offset)
	} else {
		rows, rowsErr = DB.Query(
			`SELECT id, datasource_id, datasource_name, status, backup_method, backup_type, backup_path, file_size, retention_days, error_message, started_at, finished_at, created_at
			 FROM backup_records ORDER BY id DESC LIMIT ? OFFSET ?`,
			size, offset)
	}
	if rowsErr != nil {
		return nil, rowsErr
	}
	defer rows.Close()

	var list []*model.BackupRecord
	for rows.Next() {
		rec := &model.BackupRecord{}
		if err := rows.Scan(&rec.ID, &rec.DatasourceID, &rec.DatasourceName, &rec.Status, &rec.BackupMethod, &rec.BackupType,
			&rec.BackupPath, &rec.FileSize, &rec.RetentionDays, &rec.ErrorMessage,
			&rec.StartedAt, &rec.FinishedAt, &rec.CreatedAt); err != nil {
			return nil, err
		}
		list = append(list, rec)
	}

	return &model.PageResult{
		List:  list,
		Total: total,
		Page:  page,
		Size:  size,
	}, rows.Err()
}

// DeleteBackupRecord 删除备份记录
func DeleteBackupRecord(id int) error {
	result, err := DB.Exec("DELETE FROM backup_records WHERE id = ?", id)
	if err != nil {
		return err
	}
	affected, _ := result.RowsAffected()
	if affected == 0 {
		return fmt.Errorf("备份记录不存在")
	}
	return nil
}

// GetRunningBackups 获取所有正在运行中的备份记录（防止重复触发）
func GetRunningBackups() ([]*model.BackupRecord, error) {
	rows, err := DB.Query(
		`SELECT id, datasource_id, datasource_name, status, backup_method, backup_type, backup_path, file_size, retention_days, error_message, started_at, finished_at, created_at
		 FROM backup_records WHERE status = 'running'`,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var list []*model.BackupRecord
	for rows.Next() {
		rec := &model.BackupRecord{}
		if err := rows.Scan(&rec.ID, &rec.DatasourceID, &rec.DatasourceName, &rec.Status, &rec.BackupMethod, &rec.BackupType,
			&rec.BackupPath, &rec.FileSize, &rec.RetentionDays, &rec.ErrorMessage,
			&rec.StartedAt, &rec.FinishedAt, &rec.CreatedAt); err != nil {
			return nil, err
		}
		list = append(list, rec)
	}
	return list, rows.Err()
}

// GetExpiredBackups 获取过期备份记录（finished_at < 当前时间 - retention_days 天）
func GetExpiredBackups() ([]*model.BackupRecord, error) {
	rows, err := DB.Query(
		`SELECT id, datasource_id, datasource_name, status, backup_method, backup_type, backup_path, file_size, retention_days, error_message, started_at, finished_at, created_at
		 FROM backup_records WHERE status = 'success' AND finished_at IS NOT NULL
		 AND finished_at < DATE_SUB(NOW(), INTERVAL retention_days DAY)`,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var list []*model.BackupRecord
	for rows.Next() {
		rec := &model.BackupRecord{}
		if err := rows.Scan(&rec.ID, &rec.DatasourceID, &rec.DatasourceName, &rec.Status, &rec.BackupMethod, &rec.BackupType,
			&rec.BackupPath, &rec.FileSize, &rec.RetentionDays, &rec.ErrorMessage,
			&rec.StartedAt, &rec.FinishedAt, &rec.CreatedAt); err != nil {
			return nil, err
		}
		list = append(list, rec)
	}
	return list, rows.Err()
}

// GetLatestBackup 获取指定数据源最近一次成功的备份记录
func GetLatestBackup(datasourceID int, method string) (*model.BackupRecord, error) {
	rec := &model.BackupRecord{}
	err := DB.QueryRow(
		`SELECT id, datasource_id, datasource_name, status, backup_method, backup_type, backup_path, file_size, retention_days, error_message, started_at, finished_at, created_at
		 FROM backup_records
		 WHERE datasource_id = ? AND backup_method = ? AND status = 'success' AND finished_at IS NOT NULL
		 ORDER BY finished_at DESC LIMIT 1`,
		datasourceID, method,
	).Scan(&rec.ID, &rec.DatasourceID, &rec.DatasourceName, &rec.Status, &rec.BackupMethod, &rec.BackupType,
		&rec.BackupPath, &rec.FileSize, &rec.RetentionDays, &rec.ErrorMessage,
		&rec.StartedAt, &rec.FinishedAt, &rec.CreatedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return rec, nil
}
