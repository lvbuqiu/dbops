package store

import (
	"database/sql"
	"fmt"
	"time"

	"dbops/internal/config"
	"dbops/internal/model"

	_ "github.com/go-sql-driver/mysql"
	"golang.org/x/crypto/bcrypt"
)

// DB 全局数据库连接池
var DB *sql.DB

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
	}

	for _, ddl := range tables {
		if _, err := DB.Exec(ddl); err != nil {
			return fmt.Errorf("建表失败: %w\nSQL: %s", err, ddl)
		}
	}

	// 预置管理员账号（仅当不存在时）
	seedAdmin()

	return nil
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

// ===================== 数据源操作 =====================

// CreateDatasource 创建数据源，返回新数据源
func CreateDatasource(ds *model.Datasource) error {
	result, err := DB.Exec(
		`INSERT INTO datasources (name, type, host, port, database_name, username, password, created_by)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		ds.Name, ds.Type, ds.Host, ds.Port, ds.Database, ds.Username, ds.Password, ds.CreatedBy,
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
		`SELECT id, name, type, host, port, database_name, username, password, created_by, created_at
		 FROM datasources WHERE id = ?`, id,
	).Scan(&ds.ID, &ds.Name, &ds.Type, &ds.Host, &ds.Port, &ds.Database, &ds.Username, &ds.Password, &ds.CreatedBy, &ds.CreatedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return ds, nil
}

// ListDatasources 列出所有数据源
func ListDatasources() ([]*model.Datasource, error) {
	rows, err := DB.Query(
		`SELECT id, name, type, host, port, database_name, username, password, created_by, created_at
		 FROM datasources ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var list []*model.Datasource
	for rows.Next() {
		ds := &model.Datasource{}
		if err := rows.Scan(&ds.ID, &ds.Name, &ds.Type, &ds.Host, &ds.Port, &ds.Database, &ds.Username, &ds.Password, &ds.CreatedBy, &ds.CreatedAt); err != nil {
			return nil, err
		}
		list = append(list, ds)
	}
	return list, rows.Err()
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
