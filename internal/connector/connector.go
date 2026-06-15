package connector

import (
	"database/sql"
	"fmt"
	"regexp"

	_ "github.com/go-sql-driver/mysql"
	_ "github.com/lib/pq"
)

// DBDriver 注册的数据库驱动
const (
	DriverMySQL    = "mysql"
	DriverPostgres = "postgres"
)

// validIdentifier 验证数据库名/表名是否合法（防止 SQL 注入）
var validIdentifier = regexp.MustCompile(`^[a-zA-Z0-9_\$\-]+$`)

// isValidIdentifier 检查名称是否为合法的 SQL 标识符
func isValidIdentifier(name string) bool {
	return name != "" && validIdentifier.MatchString(name)
}

// ============================================================
// 接口定义
// ============================================================

// DBConnector 数据库连接器接口，每种数据库类型实现此接口
type DBConnector interface {
	// 驱动名称（用于 sql.Open）
	DriverName() string

	// 构建 DSN 连接字符串
	BuildDSN(database string) string

	// 核心操作
	TestConnection() error
	ExecuteSQLWithDB(query, database string, maxRows int, timeoutSecs int) (*QueryResult, error)
	ListDatabases() ([]string, error)
	ListTables(database string) ([]string, error)
	GetTableStructure(database, table string) ([]TableStructure, error)
	GetCreateTableSQL(database, table string) (string, error)

	// 慢查询日志（MySQL 特有，其他数据库返回"不支持"）
	GetSlowLogConfig() (*SlowLogConfig, error)
	GetSlowLogEntries(page, pageSize int) ([]SlowLogEntry, int, error)
	ToggleSlowLog(enable bool) (string, error)
	SetLongQueryTime(seconds float64) error

	// 查询分析（MySQL: performance_schema, PG: pg_stat_statements）
	GetQueryDigestStats(thresholdMs int, page, pageSize int) ([]QueryDigestEntry, int, error)
}

// ============================================================
// DBInfo — 对外暴露的统一入口
// ============================================================

// DBInfo 数据库连接信息
type DBInfo struct {
	Type     string
	Host     string
	Port     int
	Database string
	Username string
	Password string
	impl     DBConnector
}

// NewDBInfo 根据数据库类型创建 DBInfo，自动选择对应的连接器实现
func NewDBInfo(dbType, host string, port int, database, username, password string) *DBInfo {
	d := &DBInfo{
		Type:     dbType,
		Host:     host,
		Port:     port,
		Database: database,
		Username: username,
		Password: password,
	}
	switch dbType {
	case DriverPostgres:
		d.impl = newPostgresConnector(d)
	default:
		d.impl = newMySQLConnector(d)
	}
	return d
}

// ============================================================
// 委托方法（全部转发给 impl）
// ============================================================

// TestConnection 测试数据库连接是否可达
func (d *DBInfo) TestConnection() error {
	if d.impl == nil {
		return fmt.Errorf("不支持的数据库类型: %s", d.Type)
	}
	return d.impl.TestConnection()
}

// ExecuteSQL 执行 SQL 查询（不限制行数和超时）
func (d *DBInfo) ExecuteSQL(query string) (*QueryResult, error) {
	return d.ExecuteSQLWithDB(query, d.Database, 0, 0)
}

// ExecuteSQLWithDB 在指定数据库上执行 SQL 查询
func (d *DBInfo) ExecuteSQLWithDB(query, database string, maxRows int, timeoutSecs int) (*QueryResult, error) {
	if d.impl == nil {
		return nil, fmt.Errorf("不支持的数据库类型: %s", d.Type)
	}
	return d.impl.ExecuteSQLWithDB(query, database, maxRows, timeoutSecs)
}

// ListDatabases 获取数据源上所有可访问的数据库列表
func (d *DBInfo) ListDatabases() ([]string, error) {
	if d.impl == nil {
		return nil, fmt.Errorf("不支持的数据库类型: %s", d.Type)
	}
	return d.impl.ListDatabases()
}

// ListTables 获取指定数据库下的所有表
func (d *DBInfo) ListTables(database string) ([]string, error) {
	if d.impl == nil {
		return nil, fmt.Errorf("不支持的数据库类型: %s", d.Type)
	}
	return d.impl.ListTables(database)
}

// GetTableStructure 获取表结构
func (d *DBInfo) GetTableStructure(database, table string) ([]TableStructure, error) {
	if d.impl == nil {
		return nil, fmt.Errorf("不支持的数据库类型: %s", d.Type)
	}
	return d.impl.GetTableStructure(database, table)
}

// GetCreateTableSQL 获取建表语句
func (d *DBInfo) GetCreateTableSQL(database, table string) (string, error) {
	if d.impl == nil {
		return "", fmt.Errorf("不支持的数据库类型: %s", d.Type)
	}
	return d.impl.GetCreateTableSQL(database, table)
}

// GetSlowLogConfig 获取慢查询日志配置
func (d *DBInfo) GetSlowLogConfig() (*SlowLogConfig, error) {
	if d.impl == nil {
		return nil, fmt.Errorf("不支持的数据库类型: %s", d.Type)
	}
	return d.impl.GetSlowLogConfig()
}

// GetSlowLogEntries 分页查询慢查询日志
func (d *DBInfo) GetSlowLogEntries(page, pageSize int) ([]SlowLogEntry, int, error) {
	if d.impl == nil {
		return nil, 0, fmt.Errorf("不支持的数据库类型: %s", d.Type)
	}
	return d.impl.GetSlowLogEntries(page, pageSize)
}

// ToggleSlowLog 开启/关闭慢查询日志
func (d *DBInfo) ToggleSlowLog(enable bool) (string, error) {
	if d.impl == nil {
		return "", fmt.Errorf("不支持的数据库类型: %s", d.Type)
	}
	return d.impl.ToggleSlowLog(enable)
}

// SetLongQueryTime 设置慢查询阈值
func (d *DBInfo) SetLongQueryTime(seconds float64) error {
	if d.impl == nil {
		return fmt.Errorf("不支持的数据库类型: %s", d.Type)
	}
	return d.impl.SetLongQueryTime(seconds)
}

// GetQueryDigestStats 获取查询分析聚合数据
func (d *DBInfo) GetQueryDigestStats(thresholdMs int, page, pageSize int) ([]QueryDigestEntry, int, error) {
	if d.impl == nil {
		return nil, 0, fmt.Errorf("不支持的数据库类型: %s", d.Type)
	}
	return d.impl.GetQueryDigestStats(thresholdMs, page, pageSize)
}

// ============================================================
// 共享数据类型
// ============================================================

// QueryResult SQL 查询结果
type QueryResult struct {
	Columns   []string        `json:"columns"`
	Rows      [][]interface{} `json:"rows"`
	Total     int             `json:"total"`
	Truncated bool            `json:"truncated"`
}

// TableStructure 表结构字段信息
type TableStructure struct {
	Field   string `json:"Field"`
	Type    string `json:"Type"`
	Null    string `json:"Null"`
	Key     string `json:"Key"`
	Default string `json:"Default"`
	Extra   string `json:"Extra"`
}

// SlowLogConfig 慢查询日志配置状态
type SlowLogConfig struct {
	Enabled        string  `json:"enabled"`
	LogOutput      string  `json:"log_output"`
	LongQueryTime  float64 `json:"long_query_time"`
	LogFile        string  `json:"log_file"`
	LogOutputTable bool    `json:"log_output_table"`
}

// SlowLogEntry 单条慢查询记录
type SlowLogEntry struct {
	StartTime    string `json:"start_time"`
	UserHost     string `json:"user_host"`
	QueryTime    string `json:"query_time"`
	LockTime     string `json:"lock_time"`
	RowsSent     int64  `json:"rows_sent"`
	RowsExamined int64  `json:"rows_examined"`
	DB           string `json:"db"`
	SQLText      string `json:"sql_text"`
	ThreadID     int64  `json:"thread_id"`
}

// QueryDigestEntry 查询分析聚合条目
type QueryDigestEntry struct {
	DigestText         string  `json:"digest_text"`
	SchemaName         string  `json:"schema_name"`
	CountStar          int64   `json:"count_star"`
	AvgTimerMs         float64 `json:"avg_timer_ms"`
	MaxTimerMs         float64 `json:"max_timer_ms"`
	SumTimerMs         float64 `json:"sum_timer_ms"`
	SumRowsExamined    int64   `json:"sum_rows_examined"`
	SumRowsSent        int64   `json:"sum_rows_sent"`
	SumLockTimeMs      float64 `json:"sum_lock_time_ms"`
	SumCreatedTmpDisk  int64   `json:"sum_created_tmp_disk"`
	SumCreatedTmpTable int64   `json:"sum_created_tmp_table"`
	FirstSeen          string  `json:"first_seen"`
	LastSeen           string  `json:"last_seen"`
}

// ============================================================
// 通用工具函数
// ============================================================

// nullStr 将 sql.NullString 转为普通字符串
func nullStr(ns sql.NullString) string {
	if ns.Valid {
		return ns.String
	}
	return ""
}

// intPtr 将 sql.NullInt64 的指针包装 — 用于 Scan
func intPtr(ns *sql.NullInt64) *sql.NullInt64 { return ns }

// strPtr 将 sql.NullString 的指针包装 — 用于 Scan
func strPtr(ns *sql.NullString) *sql.NullString { return ns }
