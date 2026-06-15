package connector

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

// ============================================================
// MySQL 连接器
// ============================================================

// MySQLConnector 实现 DBConnector 接口的 MySQL 连接器
type MySQLConnector struct {
	info *DBInfo
}

func newMySQLConnector(info *DBInfo) *MySQLConnector {
	return &MySQLConnector{info: info}
}

// DriverName 返回 MySQL 驱动名称
func (m *MySQLConnector) DriverName() string { return "mysql" }

// BuildDSN 构建 MySQL DSN
func (m *MySQLConnector) BuildDSN(database string) string {
	return fmt.Sprintf("%s:%s@tcp(%s:%d)/%s?timeout=5s&readTimeout=10s&charset=utf8mb4&parseTime=true",
		m.info.Username, m.info.Password, m.info.Host, m.info.Port, database)
}

// TestConnection 测试 MySQL 连接
func (m *MySQLConnector) TestConnection() error {
	dsn := m.BuildDSN(m.info.Database)
	db, err := sql.Open(m.DriverName(), dsn)
	if err != nil {
		return fmt.Errorf("打开连接失败: %w", err)
	}
	defer db.Close()
	db.SetConnMaxLifetime(5 * time.Second)
	if err := db.Ping(); err != nil {
		return fmt.Errorf("连接失败: %w", err)
	}
	return nil
}

// ExecuteSQLWithDB 执行 SQL 查询
func (m *MySQLConnector) ExecuteSQLWithDB(query, database string, maxRows int, timeoutSecs int) (*QueryResult, error) {
	dsn := m.BuildDSN(database)
	db, err := sql.Open(m.DriverName(), dsn)
	if err != nil {
		return nil, fmt.Errorf("打开连接失败: %w", err)
	}
	defer db.Close()
	db.SetConnMaxLifetime(30 * time.Second)
	db.SetMaxOpenConns(2)

	ctx := context.Background()
	var cancel context.CancelFunc
	if timeoutSecs > 0 {
		ctx, cancel = context.WithTimeout(ctx, time.Duration(timeoutSecs)*time.Second)
		defer cancel()
	}

	rows, err := db.QueryContext(ctx, query)
	if err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return nil, fmt.Errorf("查询超时（超过 %d 秒），请优化 SQL 或调大超时时间", timeoutSecs)
		}
		return nil, fmt.Errorf("查询执行失败: %w", err)
	}
	defer rows.Close()

	columns, err := rows.Columns()
	if err != nil {
		return nil, fmt.Errorf("获取列名失败: %w", err)
	}

	var result [][]interface{}
	truncated := false
	for rows.Next() {
		if maxRows > 0 && len(result) >= maxRows {
			truncated = true
			break
		}

		values := make([]interface{}, len(columns))
		valuePtrs := make([]interface{}, len(columns))
		for i := range values {
			valuePtrs[i] = &values[i]
		}

		if err := rows.Scan(valuePtrs...); err != nil {
			return nil, fmt.Errorf("读取行数据失败: %w", err)
		}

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

	if err := rows.Err(); err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return nil, fmt.Errorf("查询超时（超过 %d 秒），请优化 SQL 或调大超时时间", timeoutSecs)
		}
		return nil, fmt.Errorf("读取数据失败: %w", err)
	}

	if !truncated && rows.Next() {
		truncated = true
	}

	if result == nil {
		result = make([][]interface{}, 0)
	}

	return &QueryResult{
		Columns:   columns,
		Rows:      result,
		Total:     len(result),
		Truncated: truncated,
	}, nil
}

// ListDatabases 获取所有数据库
func (m *MySQLConnector) ListDatabases() ([]string, error) {
	dsn := m.BuildDSN("")
	db, err := sql.Open(m.DriverName(), dsn)
	if err != nil {
		return nil, fmt.Errorf("打开连接失败: %w", err)
	}
	defer db.Close()
	db.SetConnMaxLifetime(10 * time.Second)
	db.SetMaxOpenConns(1)

	rows, err := db.Query("SHOW DATABASES")
	if err != nil {
		return nil, fmt.Errorf("查询数据库列表失败: %w", err)
	}
	defer rows.Close()

	var databases []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			continue
		}
		databases = append(databases, name)
	}

	if databases == nil {
		databases = make([]string, 0)
	}

	return databases, rows.Err()
}

// ListTables 获取指定数据库下的所有表
func (m *MySQLConnector) ListTables(database string) ([]string, error) {
	dsn := m.BuildDSN(database)
	db, err := sql.Open(m.DriverName(), dsn)
	if err != nil {
		return nil, fmt.Errorf("打开连接失败: %w", err)
	}
	defer db.Close()
	db.SetConnMaxLifetime(10 * time.Second)
	db.SetMaxOpenConns(1)

	rows, err := db.Query("SHOW TABLES")
	if err != nil {
		return nil, fmt.Errorf("查询表列表失败: %w", err)
	}
	defer rows.Close()

	var tables []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			continue
		}
		tables = append(tables, name)
	}

	if tables == nil {
		tables = make([]string, 0)
	}

	return tables, rows.Err()
}

// GetTableStructure 获取表结构
func (m *MySQLConnector) GetTableStructure(database, table string) ([]TableStructure, error) {
	if !isValidIdentifier(database) || !isValidIdentifier(table) {
		return nil, fmt.Errorf("非法的数据库名或表名")
	}

	dsn := m.BuildDSN(database)
	db, err := sql.Open(m.DriverName(), dsn)
	if err != nil {
		return nil, fmt.Errorf("打开连接失败: %w", err)
	}
	defer db.Close()
	db.SetConnMaxLifetime(10 * time.Second)
	db.SetMaxOpenConns(1)

	rows, err := db.Query("DESCRIBE `" + table + "`")
	if err != nil {
		return nil, fmt.Errorf("查询表结构失败: %w", err)
	}
	defer rows.Close()

	var result []TableStructure
	for rows.Next() {
		var s TableStructure
		if err := rows.Scan(&s.Field, &s.Type, &s.Null, &s.Key, &s.Default, &s.Extra); err != nil {
			continue
		}
		result = append(result, s)
	}

	if result == nil {
		result = make([]TableStructure, 0)
	}

	return result, rows.Err()
}

// GetCreateTableSQL 获取建表语句
func (m *MySQLConnector) GetCreateTableSQL(database, table string) (string, error) {
	if !isValidIdentifier(database) || !isValidIdentifier(table) {
		return "", fmt.Errorf("非法的数据库名或表名")
	}

	dsn := m.BuildDSN(database)
	db, err := sql.Open(m.DriverName(), dsn)
	if err != nil {
		return "", fmt.Errorf("打开连接失败: %w", err)
	}
	defer db.Close()
	db.SetConnMaxLifetime(10 * time.Second)
	db.SetMaxOpenConns(1)

	var createSQL string
	var tblName string
	err = db.QueryRow("SHOW CREATE TABLE `" + table + "`").Scan(&tblName, &createSQL)
	if err != nil {
		return "", fmt.Errorf("查询建表语句失败: %w", err)
	}

	return createSQL, nil
}

// ============================================================
// 慢查询日志
// ============================================================

// GetSlowLogConfig 获取慢查询日志配置
func (m *MySQLConnector) GetSlowLogConfig() (*SlowLogConfig, error) {
	dsn := m.BuildDSN(m.info.Database)
	db, err := sql.Open(m.DriverName(), dsn)
	if err != nil {
		return nil, fmt.Errorf("打开连接失败: %w", err)
	}
	defer db.Close()
	db.SetConnMaxLifetime(10 * time.Second)
	db.SetMaxOpenConns(1)

	cfg := &SlowLogConfig{}

	rows, err := db.Query("SHOW VARIABLES LIKE 'slow_query_log%'")
	if err != nil {
		return nil, fmt.Errorf("查询慢查询配置失败: %w", err)
	}
	for rows.Next() {
		var name, value string
		if err := rows.Scan(&name, &value); err != nil {
			continue
		}
		switch name {
		case "slow_query_log":
			cfg.Enabled = value
		case "slow_query_log_file":
			cfg.LogFile = value
		}
	}
	rows.Close()

	err = db.QueryRow("SELECT @@log_output").Scan(&cfg.LogOutput)
	if err != nil {
		return nil, fmt.Errorf("查询 log_output 失败: %w", err)
	}
	cfg.LogOutputTable = (cfg.LogOutput == "TABLE" || cfg.LogOutput == "FILE,TABLE")

	err = db.QueryRow("SELECT @@long_query_time").Scan(&cfg.LongQueryTime)
	if err != nil {
		return nil, fmt.Errorf("查询 long_query_time 失败: %w", err)
	}

	return cfg, nil
}

// GetSlowLogEntries 分页查询慢查询日志
func (m *MySQLConnector) GetSlowLogEntries(page, pageSize int) ([]SlowLogEntry, int, error) {
	dsn := m.BuildDSN(m.info.Database)
	db, err := sql.Open(m.DriverName(), dsn)
	if err != nil {
		return nil, 0, fmt.Errorf("打开连接失败: %w", err)
	}
	defer db.Close()
	db.SetConnMaxLifetime(15 * time.Second)
	db.SetMaxOpenConns(1)

	var total int
	err = db.QueryRow("SELECT COUNT(*) FROM mysql.slow_log").Scan(&total)
	if err != nil {
		return nil, 0, fmt.Errorf("查询慢日志总数失败（请确认 log_output 包含 TABLE 且当前用户有 mysql 库 SELECT 权限）: %w", err)
	}

	if total == 0 {
		return []SlowLogEntry{}, 0, nil
	}

	offset := (page - 1) * pageSize
	query := fmt.Sprintf(
		"SELECT start_time, user_host, query_time, lock_time, rows_sent, rows_examined, db, sql_text, thread_id "+
			"FROM mysql.slow_log ORDER BY start_time DESC LIMIT %d OFFSET %d",
		pageSize, offset,
	)

	rows, err := db.Query(query)
	if err != nil {
		return nil, 0, fmt.Errorf("查询慢日志失败: %w", err)
	}
	defer rows.Close()

	var entries []SlowLogEntry
	for rows.Next() {
		var e SlowLogEntry
		var startTime, queryTime, lockTime, userHost, dbName, sqlText sql.NullString
		var rowsSent, rowsExamined, threadID sql.NullInt64

		if err := rows.Scan(&startTime, &userHost, &queryTime, &lockTime, &rowsSent, &rowsExamined, &dbName, &sqlText, &threadID); err != nil {
			continue
		}

		e.StartTime = nullStr(startTime)
		e.UserHost = nullStr(userHost)
		e.QueryTime = nullStr(queryTime)
		e.LockTime = nullStr(lockTime)
		e.DB = nullStr(dbName)
		e.SQLText = nullStr(sqlText)
		if rowsSent.Valid {
			e.RowsSent = rowsSent.Int64
		}
		if rowsExamined.Valid {
			e.RowsExamined = rowsExamined.Int64
		}
		if threadID.Valid {
			e.ThreadID = threadID.Int64
		}

		entries = append(entries, e)
	}

	if entries == nil {
		entries = make([]SlowLogEntry, 0)
	}

	return entries, total, rows.Err()
}

// ToggleSlowLog 开启/关闭慢查询日志
func (m *MySQLConnector) ToggleSlowLog(enable bool) (string, error) {
	dsn := m.BuildDSN(m.info.Database)
	db, err := sql.Open(m.DriverName(), dsn)
	if err != nil {
		return "", fmt.Errorf("打开连接失败: %w", err)
	}
	defer db.Close()
	db.SetConnMaxLifetime(10 * time.Second)
	db.SetMaxOpenConns(1)

	val := "OFF"
	if enable {
		val = "ON"
	}
	_, err = db.Exec("SET GLOBAL slow_query_log = " + val)
	if err != nil {
		return "", fmt.Errorf("设置 slow_query_log 失败（需要 SUPER 或 SYSTEM_VARIABLES_ADMIN 权限）: %w", err)
	}

	if enable {
		var logOutput string
		db.QueryRow("SELECT @@log_output").Scan(&logOutput)
		if logOutput != "TABLE" && logOutput != "FILE,TABLE" {
			return fmt.Sprintf("慢查询日志已开启，但 log_output=%s，需 SET GLOBAL log_output='TABLE' 才能在本平台查看", logOutput), nil
		}
	}

	return "", nil
}

// SetLongQueryTime 设置慢查询阈值
func (m *MySQLConnector) SetLongQueryTime(seconds float64) error {
	if seconds <= 0 {
		return fmt.Errorf("阈值必须大于 0 秒")
	}

	dsn := m.BuildDSN(m.info.Database)
	db, err := sql.Open(m.DriverName(), dsn)
	if err != nil {
		return fmt.Errorf("打开连接失败: %w", err)
	}
	defer db.Close()
	db.SetConnMaxLifetime(10 * time.Second)
	db.SetMaxOpenConns(1)

	_, err = db.Exec(fmt.Sprintf("SET GLOBAL long_query_time = %f", seconds))
	if err != nil {
		return fmt.Errorf("设置 long_query_time 失败（需要 SUPER 或 SYSTEM_VARIABLES_ADMIN 权限）: %w", err)
	}

	return nil
}

// ============================================================
// Performance Schema — 查询分析
// ============================================================

// GetQueryDigestStats 查询 Performance Schema 的 SQL 聚合分析
func (m *MySQLConnector) GetQueryDigestStats(thresholdMs int, page, pageSize int) ([]QueryDigestEntry, int, error) {
	dsn := m.BuildDSN(m.info.Database)
	db, err := sql.Open(m.DriverName(), dsn)
	if err != nil {
		return nil, 0, fmt.Errorf("打开连接失败: %w", err)
	}
	defer db.Close()
	db.SetConnMaxLifetime(15 * time.Second)
	db.SetMaxOpenConns(1)

	thresholdPs := int64(thresholdMs) * 1000000000 // 毫秒 -> 皮秒

	whereClause := "WHERE DIGEST_TEXT IS NOT NULL"
	if thresholdMs > 0 {
		whereClause += fmt.Sprintf(" AND AVG_TIMER_WAIT >= %d", thresholdPs)
	}

	var total int
	countSQL := "SELECT COUNT(*) FROM performance_schema.events_statements_summary_by_digest " + whereClause
	err = db.QueryRow(countSQL).Scan(&total)
	if err != nil {
		return nil, 0, fmt.Errorf("查询 performance_schema 失败（请确认 MySQL >= 5.6 且 performance_schema=ON）: %w", err)
	}

	if total == 0 {
		return []QueryDigestEntry{}, 0, nil
	}

	offset := (page - 1) * pageSize
	query := fmt.Sprintf(
		`SELECT 
			IFNULL(DIGEST_TEXT, ''),
			IFNULL(SCHEMA_NAME, ''),
			COUNT_STAR,
			AVG_TIMER_WAIT,
			MAX_TIMER_WAIT,
			SUM_TIMER_WAIT,
			SUM_ROWS_EXAMINED,
			SUM_ROWS_SENT,
			SUM_LOCK_TIME,
			SUM_CREATED_TMP_DISK_TABLES,
			SUM_CREATED_TMP_TABLES,
			FIRST_SEEN,
			LAST_SEEN
		FROM performance_schema.events_statements_summary_by_digest
		`+whereClause+`
		ORDER BY AVG_TIMER_WAIT DESC
		LIMIT %d OFFSET %d`,
		pageSize, offset,
	)

	rows, err := db.Query(query)
	if err != nil {
		return nil, 0, fmt.Errorf("查询 performance_schema 失败: %w", err)
	}
	defer rows.Close()

	var entries []QueryDigestEntry
	for rows.Next() {
		var e QueryDigestEntry
		var digestText, schemaName, firstSeen, lastSeen sql.NullString
		var countStar, sumRowsExamined, sumRowsSent sql.NullInt64
		var sumCreatedTmpDisk, sumCreatedTmpTable sql.NullInt64
		var avgTimer, maxTimer, sumTimer, sumLockTime sql.NullInt64

		if err := rows.Scan(
			&digestText, &schemaName,
			&countStar,
			&avgTimer, &maxTimer, &sumTimer,
			&sumRowsExamined, &sumRowsSent,
			&sumLockTime,
			&sumCreatedTmpDisk, &sumCreatedTmpTable,
			&firstSeen, &lastSeen,
		); err != nil {
			continue
		}

		e.DigestText = nullStr(digestText)
		e.SchemaName = nullStr(schemaName)
		if countStar.Valid {
			e.CountStar = countStar.Int64
		}
		if avgTimer.Valid {
			e.AvgTimerMs = float64(avgTimer.Int64) / 1000000000
		}
		if maxTimer.Valid {
			e.MaxTimerMs = float64(maxTimer.Int64) / 1000000000
		}
		if sumTimer.Valid {
			e.SumTimerMs = float64(sumTimer.Int64) / 1000000000
		}
		if sumRowsExamined.Valid {
			e.SumRowsExamined = sumRowsExamined.Int64
		}
		if sumRowsSent.Valid {
			e.SumRowsSent = sumRowsSent.Int64
		}
		if sumLockTime.Valid {
			e.SumLockTimeMs = float64(sumLockTime.Int64) / 1000000000
		}
		if sumCreatedTmpDisk.Valid {
			e.SumCreatedTmpDisk = sumCreatedTmpDisk.Int64
		}
		if sumCreatedTmpTable.Valid {
			e.SumCreatedTmpTable = sumCreatedTmpTable.Int64
		}
		e.FirstSeen = nullStr(firstSeen)
		e.LastSeen = nullStr(lastSeen)

		entries = append(entries, e)
	}

	if entries == nil {
		entries = make([]QueryDigestEntry, 0)
	}

	return entries, total, rows.Err()
}
