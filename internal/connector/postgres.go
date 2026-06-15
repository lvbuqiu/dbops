package connector

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"
)

// ============================================================
// PostgreSQL 连接器
// ============================================================

// PostgresConnector 实现 DBConnector 接口的 PostgreSQL 连接器
type PostgresConnector struct {
	info *DBInfo
}

func newPostgresConnector(info *DBInfo) *PostgresConnector {
	return &PostgresConnector{info: info}
}

// DriverName 返回 PostgreSQL 驱动名称
func (p *PostgresConnector) DriverName() string { return "postgres" }

// BuildDSN 构建 PostgreSQL DSN
func (p *PostgresConnector) BuildDSN(database string) string {
	if database == "" {
		database = p.info.Database
	}
	if database == "" {
		database = "postgres"
	}
	return fmt.Sprintf(
		"host=%s port=%d user=%s password=%s dbname=%s sslmode=disable connect_timeout=5",
		p.info.Host, p.info.Port, p.info.Username, p.info.Password, database,
	)
}

// TestConnection 测试 PostgreSQL 连接
func (p *PostgresConnector) TestConnection() error {
	dsn := p.BuildDSN(p.info.Database)
	if dsn == "" {
		dsn = p.BuildDSN("postgres")
	}
	db, err := sql.Open(p.DriverName(), dsn)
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
func (p *PostgresConnector) ExecuteSQLWithDB(query, database string, maxRows int, timeoutSecs int) (*QueryResult, error) {
	if database == "" {
		database = p.info.Database
	}
	dsn := p.BuildDSN(database)
	db, err := sql.Open(p.DriverName(), dsn)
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
// PostgreSQL: 查询 pg_database，排除模板数据库
func (p *PostgresConnector) ListDatabases() ([]string, error) {
	dsn := p.BuildDSN("postgres")
	db, err := sql.Open(p.DriverName(), dsn)
	if err != nil {
		return nil, fmt.Errorf("打开连接失败: %w", err)
	}
	defer db.Close()
	db.SetConnMaxLifetime(10 * time.Second)
	db.SetMaxOpenConns(1)

	rows, err := db.Query(`SELECT datname FROM pg_database WHERE datistemplate = false ORDER BY datname`)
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

// ListTables 获取指定 schema 下的所有表
// PostgreSQL: 默认查 public schema
func (p *PostgresConnector) ListTables(database string) ([]string, error) {
	dsn := p.BuildDSN(database)
	db, err := sql.Open(p.DriverName(), dsn)
	if err != nil {
		return nil, fmt.Errorf("打开连接失败: %w", err)
	}
	defer db.Close()
	db.SetConnMaxLifetime(10 * time.Second)
	db.SetMaxOpenConns(1)

	rows, err := db.Query(
		`SELECT tablename FROM pg_catalog.pg_tables WHERE schemaname = 'public' ORDER BY tablename`,
	)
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
// PostgreSQL: 查询 information_schema.columns + 主键检测
func (p *PostgresConnector) GetTableStructure(database, table string) ([]TableStructure, error) {
	if !isValidIdentifier(database) || !isValidIdentifier(table) {
		return nil, fmt.Errorf("非法的数据库名或表名")
	}

	dsn := p.BuildDSN(database)
	db, err := sql.Open(p.DriverName(), dsn)
	if err != nil {
		return nil, fmt.Errorf("打开连接失败: %w", err)
	}
	defer db.Close()
	db.SetConnMaxLifetime(10 * time.Second)
	db.SetMaxOpenConns(1)

	// 查询表结构，含主键标记
	query := `
		SELECT
			c.column_name,
			CASE
				WHEN c.character_maximum_length IS NOT NULL THEN c.data_type || '(' || c.character_maximum_length || ')'
				WHEN c.numeric_precision IS NOT NULL AND c.numeric_scale IS NOT NULL AND c.numeric_scale > 0
					THEN c.data_type || '(' || c.numeric_precision || ',' || c.numeric_scale || ')'
				WHEN c.numeric_precision IS NOT NULL THEN c.data_type || '(' || c.numeric_precision || ')'
				ELSE c.data_type
			END AS full_type,
			c.is_nullable,
			COALESCE(c.column_default, ''),
			CASE WHEN pk.column_name IS NOT NULL THEN 'PRI' ELSE '' END AS key_type
		FROM information_schema.columns c
		LEFT JOIN (
			SELECT ku.column_name
			FROM information_schema.table_constraints tc
			JOIN information_schema.key_column_usage ku
				ON tc.constraint_name = ku.constraint_name
				AND tc.table_schema = ku.table_schema
			WHERE tc.constraint_type = 'PRIMARY KEY'
				AND tc.table_schema = 'public'
				AND tc.table_name = $1
		) pk ON c.column_name = pk.column_name
		WHERE c.table_schema = 'public' AND c.table_name = $1
		ORDER BY c.ordinal_position`

	rows, err := db.Query(query, table)
	if err != nil {
		return nil, fmt.Errorf("查询表结构失败: %w", err)
	}
	defer rows.Close()

	var result []TableStructure
	for rows.Next() {
		var s TableStructure
		var nullable string
		if err := rows.Scan(&s.Field, &s.Type, &nullable, &s.Default, &s.Key); err != nil {
			continue
		}
		if nullable == "YES" {
			s.Null = "YES"
		} else {
			s.Null = "NO"
		}
		s.Extra = ""
		result = append(result, s)
	}

	if result == nil {
		result = make([]TableStructure, 0)
	}

	return result, rows.Err()
}

// GetCreateTableSQL 获取建表语句
// PostgreSQL: 从 pg_catalog 重建 CREATE TABLE 语句
func (p *PostgresConnector) GetCreateTableSQL(database, table string) (string, error) {
	if !isValidIdentifier(database) || !isValidIdentifier(table) {
		return "", fmt.Errorf("非法的数据库名或表名")
	}

	dsn := p.BuildDSN(database)
	db, err := sql.Open(p.DriverName(), dsn)
	if err != nil {
		return "", fmt.Errorf("打开连接失败: %w", err)
	}
	defer db.Close()
	db.SetConnMaxLifetime(10 * time.Second)
	db.SetMaxOpenConns(1)

	// 1. 查询列定义
	colQuery := `
		SELECT
			a.attname,
			pg_catalog.format_type(a.atttypid, a.atttypmod),
			a.attnotnull,
			COALESCE(pg_get_expr(d.adbin, d.adrelid), ''),
			CASE WHEN a.attnum = ANY(i.indkey) AND i.indisprimary THEN TRUE ELSE FALSE END
		FROM pg_catalog.pg_attribute a
		JOIN pg_catalog.pg_class c ON a.attrelid = c.oid
		JOIN pg_catalog.pg_namespace n ON c.relnamespace = n.oid
		LEFT JOIN pg_catalog.pg_attrdef d ON a.attrelid = d.adrelid AND a.attnum = d.adnum
		LEFT JOIN pg_catalog.pg_index i ON a.attrelid = i.indrelid AND i.indisprimary
		WHERE c.relname = $1 AND n.nspname = 'public'
			AND a.attnum > 0 AND NOT a.attisdropped
		ORDER BY a.attnum`

	rows, err := db.Query(colQuery, table)
	if err != nil {
		return "", fmt.Errorf("查询列定义失败: %w", err)
	}
	defer rows.Close()

	var colDefs []string
	var pkCols []string
	for rows.Next() {
		var name, colType, defaultVal string
		var notNull, isPK bool
		if err := rows.Scan(&name, &colType, &notNull, &defaultVal, &isPK); err != nil {
			continue
		}
		line := fmt.Sprintf(`    "%s" %s`, name, colType)
		if notNull {
			line += " NOT NULL"
		}
		if defaultVal != "" {
			line += " DEFAULT " + defaultVal
		}
		colDefs = append(colDefs, line)
		if isPK {
			pkCols = append(pkCols, fmt.Sprintf(`"%s"`, name))
		}
	}

	if err := rows.Err(); err != nil {
		return "", fmt.Errorf("读取列定义失败: %w", err)
	}

	if len(colDefs) == 0 {
		return "", fmt.Errorf("表 %s 在 public schema 中未找到", table)
	}

	// 构建 CREATE TABLE
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("CREATE TABLE public.\"%s\" (\n", table))
	sb.WriteString(strings.Join(colDefs, ",\n"))
	if len(pkCols) > 0 {
		sb.WriteString(",\n    CONSTRAINT ")
		sb.WriteString(fmt.Sprintf("\"%s_pkey\" PRIMARY KEY (%s)\n", table, strings.Join(pkCols, ", ")))
	} else {
		sb.WriteString("\n")
	}
	sb.WriteString(");\n")

	return sb.String(), nil
}

// ============================================================
// 慢查询日志 — PostgreSQL 不支持
// ============================================================

// GetSlowLogConfig PostgreSQL 不支持 mysql.slow_log
func (p *PostgresConnector) GetSlowLogConfig() (*SlowLogConfig, error) {
	return nil, fmt.Errorf("PostgreSQL 不支持 mysql.slow_log 表，请使用「查询分析」功能（pg_stat_statements）")
}

// GetSlowLogEntries PostgreSQL 不支持
func (p *PostgresConnector) GetSlowLogEntries(page, pageSize int) ([]SlowLogEntry, int, error) {
	return nil, 0, fmt.Errorf("PostgreSQL 不支持慢查询日志表，请使用「查询分析」功能")
}

// ToggleSlowLog PostgreSQL 不支持
func (p *PostgresConnector) ToggleSlowLog(enable bool) (string, error) {
	return "", fmt.Errorf("PostgreSQL 请在 postgresql.conf 中设置 log_min_duration_statement 参数")
}

// SetLongQueryTime PostgreSQL 不支持
func (p *PostgresConnector) SetLongQueryTime(seconds float64) error {
	return fmt.Errorf("PostgreSQL 请在 postgresql.conf 中设置 log_min_duration_statement 参数")
}

// ============================================================
// 查询分析 — pg_stat_statements
// ============================================================

// GetQueryDigestStats 查询 pg_stat_statements 的 SQL 聚合分析
// 需要 PostgreSQL 安装 pg_stat_statements 扩展: CREATE EXTENSION pg_stat_statements;
func (p *PostgresConnector) GetQueryDigestStats(thresholdMs int, page, pageSize int) ([]QueryDigestEntry, int, error) {
	dsn := p.BuildDSN(p.info.Database)
	db, err := sql.Open(p.DriverName(), dsn)
	if err != nil {
		return nil, 0, fmt.Errorf("打开连接失败: %w", err)
	}
	defer db.Close()
	db.SetConnMaxLifetime(15 * time.Second)
	db.SetMaxOpenConns(1)

	// 查询总数
	var total int
	err = db.QueryRow(
		`SELECT COUNT(*) FROM pg_stat_statements WHERE query NOT LIKE '%pg_stat_statements%'`,
	).Scan(&total)
	if err != nil {
		return nil, 0, fmt.Errorf(
			"查询 pg_stat_statements 失败（请确认已执行: CREATE EXTENSION pg_stat_statements;）: %w", err,
		)
	}

	if total == 0 {
		return []QueryDigestEntry{}, 0, nil
	}

	// 分页查询
	offset := (page - 1) * pageSize
	query := fmt.Sprintf(
		`SELECT
			query,
			COALESCE(dbid::regnamespace::text, ''),
			calls,
			mean_exec_time,
			max_exec_time,
			total_exec_time,
			rows,
			shared_blks_hit + shared_blks_read AS rows_examined,
			shared_blks_hit,
			shared_blks_read
		FROM pg_stat_statements
		WHERE query NOT LIKE '%%pg_stat_statements%%'
		ORDER BY mean_exec_time DESC
		LIMIT %d OFFSET %d`,
		pageSize, offset,
	)

	rows, err := db.Query(query)
	if err != nil {
		return nil, 0, fmt.Errorf("查询 pg_stat_statements 失败: %w", err)
	}
	defer rows.Close()

	var entries []QueryDigestEntry
	rowsExaminedTotal := int64(0)
	for rows.Next() {
		var e QueryDigestEntry
		var digestText, dbName sql.NullString
		var calls, sharedBlksHit, sharedBlksRead sql.NullInt64
		var meanExec, maxExec, totalExec, totalRows sql.NullFloat64

		if err := rows.Scan(
			&digestText, &dbName,
			&calls,
			&meanExec, &maxExec, &totalExec,
			&totalRows,
			&rowsExaminedTotal, &sharedBlksHit, &sharedBlksRead,
		); err != nil {
			continue
		}

		e.DigestText = nullStr(digestText)
		e.SchemaName = nullStr(dbName)
		if calls.Valid {
			e.CountStar = calls.Int64
		}
		if meanExec.Valid {
			e.AvgTimerMs = meanExec.Float64
		}
		if maxExec.Valid {
			e.MaxTimerMs = maxExec.Float64
		}
		if totalExec.Valid {
			e.SumTimerMs = totalExec.Float64
		}
		if totalRows.Valid {
			e.SumRowsSent = int64(totalRows.Float64)
		}
		e.SumRowsExamined = rowsExaminedTotal
		e.SumLockTimeMs = 0      // pg_stat_statements 不单独记录锁时间
		e.SumCreatedTmpDisk = 0  // 不适用
		e.SumCreatedTmpTable = 0 // 不适用
		e.FirstSeen = "-"
		e.LastSeen = "-"

		// 阈值过滤（在应用层做，因为 pg_stat_statements 不支持 WHERE 平均耗时过滤）
		if thresholdMs > 0 && e.AvgTimerMs < float64(thresholdMs) {
			continue
		}

		entries = append(entries, e)
	}

	if entries == nil {
		entries = make([]QueryDigestEntry, 0)
	}

	// 重新计算实际返回的总数（应用层过滤后）
	actualTotal := len(entries)

	// 如果应用了阈值过滤，total 是预估值
	if thresholdMs > 0 {
		total = actualTotal
	}

	return entries, total, rows.Err()
}
