package connector

import (
	"database/sql"
	"fmt"
	"time"

	_ "github.com/go-sql-driver/mysql"
)

// DBInfo 数据库连接信息
type DBInfo struct {
	Type     string
	Host     string
	Port     int
	Database string
	Username string
	Password string
}

// buildDSN 根据数据库类型构建连接字符串
// 目前只支持 MySQL，后续扩展 PostgreSQL 等
func (d *DBInfo) buildDSN() string {
	switch d.Type {
	case "mysql":
		// 设置连接超时 5 秒、读取超时 10 秒、字符集 utf8mb4
		return fmt.Sprintf("%s:%s@tcp(%s:%d)/%s?timeout=5s&readTimeout=10s&charset=utf8mb4&parseTime=true",
			d.Username, d.Password, d.Host, d.Port, d.Database)
	default:
		return ""
	}
}

// TestConnection 测试数据库连接是否可达
func (d *DBInfo) TestConnection() error {
	dsn := d.buildDSN()
	if dsn == "" {
		return fmt.Errorf("不支持的数据库类型: %s", d.Type)
	}

	db, err := sql.Open(d.Type, dsn)
	if err != nil {
		return fmt.Errorf("打开连接失败: %w", err)
	}
	defer db.Close()

	// 设置连接超时
	db.SetConnMaxLifetime(5 * time.Second)

	// Ping 测试连通性
	if err := db.Ping(); err != nil {
		return fmt.Errorf("连接失败: %w", err)
	}

	return nil
}

// ExecuteSQL 执行 SQL 查询并返回结果
// 返回列名和行数据，方便前端展示
func (d *DBInfo) ExecuteSQL(query string) (*QueryResult, error) {
	dsn := d.buildDSN()
	if dsn == "" {
		return nil, fmt.Errorf("不支持的数据库类型: %s", d.Type)
	}

	db, err := sql.Open(d.Type, dsn)
	if err != nil {
		return nil, fmt.Errorf("打开连接失败: %w", err)
	}
	defer db.Close()

	db.SetConnMaxLifetime(30 * time.Second)
	db.SetMaxOpenConns(2)

	rows, err := db.Query(query)
	if err != nil {
		return nil, fmt.Errorf("查询执行失败: %w", err)
	}
	defer rows.Close()

	// 获取列名
	columns, err := rows.Columns()
	if err != nil {
		return nil, fmt.Errorf("获取列名失败: %w", err)
	}

	// 读取所有行数据
	var result [][]interface{}
	for rows.Next() {
		// 创建与列数等长的扫描目标
		values := make([]interface{}, len(columns))
		valuePtrs := make([]interface{}, len(columns))
		for i := range values {
			valuePtrs[i] = &values[i]
		}

		if err := rows.Scan(valuePtrs...); err != nil {
			return nil, fmt.Errorf("读取行数据失败: %w", err)
		}

		// 将 []byte 转为 string，方便 JSON 序列化
		row := make([]interface{}, len(columns))
		for i, v := range values {
			switch val := v.(type) {
			case []byte:
				row[i] = string(val)
			case nil:
				row[i] = nil
			default:
				row[i] = val
			}
		}
		result = append(result, row)
	}

	// 确保空的 result 返回 [] 而不是 null
	if result == nil {
		result = make([][]interface{}, 0)
	}

	return &QueryResult{
		Columns: columns,
		Rows:    result,
		Total:   len(result),
	}, nil
}

// QueryResult SQL 查询结果
type QueryResult struct {
	Columns []string        `json:"columns"` // 列名
	Rows    [][]interface{} `json:"rows"`    // 行数据
	Total   int             `json:"total"`   // 返回行数
}
