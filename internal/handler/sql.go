package handler

import (
	"net/http"
	"strconv"
	"strings"

	"dbops/internal/config"
	"dbops/internal/connector"
	"dbops/internal/middleware"
	"dbops/internal/model"
	"dbops/internal/store"

	"github.com/gin-gonic/gin"
)

// sensitiveColumns 敏感列名集合，执行 SQL 查询时自动过滤这些列
var sensitiveColumns = map[string]bool{
	"password": true,
	"passwd":   true,
	"pwd":      true,
	"secret":   true,
	"token":    true,
	"api_key":  true,
	"apikey":   true,
	"pass":     true,
}

// 危险操作关键词列表，执行前会检查拦截
var dangerousKeywords = []string{
	"DROP", "TRUNCATE", "ALTER", "CREATE", "GRANT",
	"REVOKE", "RENAME", "FLUSH", "KILL", "SHUTDOWN",
}

// SQLResultItem 单条 SQL 执行结果
type SQLResultItem struct {
	SQL       string            `json:"sql"`       // 执行的 SQL 语句
	Columns   []string          `json:"columns"`   // 列名
	Rows      [][]interface{}   `json:"rows"`      // 行数据
	Total     int               `json:"total"`     // 返回行数
	Truncated bool              `json:"truncated"` // 是否被截断
	Error     string            `json:"error"`     // 错误信息（空=成功）
}

// ExecuteSQLResp SQL 执行响应体
type ExecuteSQLResp struct {
	Results         []SQLResultItem `json:"results"`
	TotalStatements int             `json:"totalStatements"`
}

// ExecuteSQLReq SQL 执行请求体
type ExecuteSQLReq struct {
	SQL      string `json:"sql" binding:"required"` // 要执行的 SQL 语句
	Database string `json:"database"`               // 可选：指定目标数据库（为空则用数据源默认库）
	Timeout  int    `json:"timeout"`                // 可选：超时时间（秒），为0则使用全局默认值
}

// isSafeSQL 检查 SQL 是否为安全的查询语句
// 返回 (是否安全, 拦截原因)
func isSafeSQL(sql string) (bool, string) {
	upperSQL := strings.ToUpper(strings.TrimSpace(sql))

	for _, kw := range dangerousKeywords {
		if strings.Contains(upperSQL, kw) {
			idx := strings.Index(upperSQL, kw)
			end := idx + len(kw)
			beforeOK := idx == 0 || !isAlphaNum(rune(upperSQL[idx-1]))
			afterOK := end >= len(upperSQL) || !isAlphaNum(rune(upperSQL[end]))
			if beforeOK && afterOK {
				return false, "禁止执行危险操作: " + kw
			}
		}
	}

	return true, ""
}

func isAlphaNum(r rune) bool {
	return (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_'
}

// splitSQL 按分号拆分多条 SQL 语句（简单按 `;` 分割，忽略空语句）
func splitSQL(sql string) []string {
	raw := strings.Split(sql, ";")
	var result []string
	for _, s := range raw {
		s = strings.TrimSpace(s)
		if s != "" {
			result = append(result, s)
		}
	}
	return result
}

// ExecuteSQL 执行 SQL 查询
// POST /api/v1/datasource/:id/execute
func ExecuteSQL(c *gin.Context) {
	_, username := middleware.GetCurrentUser(c)

	// 1. 获取数据源 ID
	idStr := c.Param("id")
	id, err := strconv.Atoi(idStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "无效的 id"})
		return
	}

	// 2. 从数据库查找数据源
	ds, err := store.GetDatasourceByID(id)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": "查询失败"})
		return
	}
	if ds == nil {
		c.JSON(http.StatusNotFound, gin.H{"code": 404, "message": "数据源不存在"})
		return
	}

	// 3. 解析请求体
	var req ExecuteSQLReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "参数错误: " + err.Error()})
		return
	}

	// 4. 拆分多条 SQL 语句
	statements := splitSQL(req.SQL)
	if len(statements) == 0 {
		c.JSON(http.StatusOK, gin.H{"code": -1, "message": "SQL 语句为空"})
		return
	}

	// 安全检查：任一语句包含危险操作则全部拦截
	for _, stmt := range statements {
		safe, reason := isSafeSQL(stmt)
		if !safe {
			RecordAudit(username, "SQL_EXECUTE", ds.ID, ds.Name, req.SQL, false)
			c.JSON(http.StatusOK, gin.H{"code": -1, "message": reason})
			return
		}
	}

	// 5. 逐条执行 SQL
	dbInfo := connectorForDS(ds)
	targetDB := req.Database
	if targetDB == "" {
		targetDB = ds.Database
	}

	// 确定超时时间
	timeout := req.Timeout
	if timeout == 0 {
		timeout = config.Cfg.SQLTimeout
	} else if timeout < 0 {
		timeout = 0
	}

	var results []SQLResultItem
	hasError := false
	for _, stmt := range statements {
		result, err := dbInfo.ExecuteSQLWithDB(stmt, targetDB, config.Cfg.MaxResultRows, timeout)
		item := SQLResultItem{
			SQL: stmt,
		}
		if err != nil {
			item.Error = err.Error()
			item.Columns = []string{}
			item.Rows = [][]interface{}{}
			hasError = true
		} else {
			filterSensitiveColumns(result)
			item.Columns = result.Columns
			item.Rows = result.Rows
			item.Total = result.Total
			item.Truncated = result.Truncated
		}
		results = append(results, item)
	}

	// 6. 记录审计日志 + 返回结果
	RecordAudit(username, "SQL_EXECUTE", ds.ID, ds.Name, req.SQL, !hasError)
	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": "ok",
		"data": ExecuteSQLResp{
			Results:         results,
			TotalStatements: len(results),
		},
	})
}

// connectorForDS 从 model.Datasource 构建 connector.DBInfo（工厂模式，自动选择 MySQL/PostgreSQL 实现）
func connectorForDS(ds *model.Datasource) *connector.DBInfo {
	return connector.NewDBInfo(ds.Type, ds.Host, ds.Port, ds.Database, ds.Username, ds.Password)
}

// connectorForFields 从原始字段构建 connector.DBInfo（无状态测试用）
func connectorForFields(dbType, host string, port int, database, username, password string) *connector.DBInfo {
	return connector.NewDBInfo(dbType, host, port, database, username, password)
}

// filterSensitiveColumns 过滤查询结果中的敏感列（如 password、token 等）
// 防止用户通过 SELECT * 意外暴露敏感字段
func filterSensitiveColumns(result *connector.QueryResult) {
	if result == nil || len(result.Columns) == 0 {
		return
	}

	// 找出需要过滤的列索引
	var removeIdx []int
	for i, col := range result.Columns {
		if sensitiveColumns[strings.ToLower(col)] {
			removeIdx = append(removeIdx, i)
		}
	}

	if len(removeIdx) == 0 {
		return
	}

	// 构建移除索引集合（从大到小移除，避免索引偏移）
	removeSet := make(map[int]bool)
	for _, idx := range removeIdx {
		removeSet[idx] = true
	}

	// 重建列名（跳过敏感列）
	newCols := make([]string, 0, len(result.Columns)-len(removeIdx))
	for i, col := range result.Columns {
		if !removeSet[i] {
			newCols = append(newCols, col)
		}
	}

	// 重建行数据（跳过敏感列）
	newRows := make([][]interface{}, len(result.Rows))
	for ri, row := range result.Rows {
		newRow := make([]interface{}, 0, len(row)-len(removeIdx))
		for ci, val := range row {
			if !removeSet[ci] {
				newRow = append(newRow, val)
			}
		}
		newRows[ri] = newRow
	}

	result.Columns = newCols
	result.Rows = newRows
}

// ListDatabases 获取数据源上的数据库列表
// GET /api/v1/datasource/:id/databases
func ListDatabases(c *gin.Context) {
	idStr := c.Param("id")
	id, err := strconv.Atoi(idStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "无效的 id"})
		return
	}

	ds, err := store.GetDatasourceByID(id)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": "查询失败"})
		return
	}
	if ds == nil {
		c.JSON(http.StatusNotFound, gin.H{"code": 404, "message": "数据源不存在"})
		return
	}

	dbInfo := connectorForDS(ds)
	databases, err := dbInfo.ListDatabases()
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"code": -1, "message": "获取数据库列表失败: " + err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": "ok",
		"data":    databases,
	})
}

// ListTables 获取数据库下的所有表
// GET /api/v1/datasource/:id/tables?database=xxx
func ListTables(c *gin.Context) {
	idStr := c.Param("id")
	id, err := strconv.Atoi(idStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "无效的 id"})
		return
	}

	database := c.Query("database")
	if database == "" {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "database 参数不能为空"})
		return
	}

	ds, err := store.GetDatasourceByID(id)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": "查询失败"})
		return
	}
	if ds == nil {
		c.JSON(http.StatusNotFound, gin.H{"code": 404, "message": "数据源不存在"})
		return
	}

	dbInfo := connectorForDS(ds)
	tables, err := dbInfo.ListTables(database)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"code": -1, "message": "获取表列表失败: " + err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": "ok",
		"data":    tables,
	})
}

// GetTableStructure 获取表结构
// GET /api/v1/datasource/:id/table/:table/structure?database=xxx
func GetTableStructure(c *gin.Context) {
	idStr := c.Param("id")
	id, err := strconv.Atoi(idStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "无效的 id"})
		return
	}

	ds, err := store.GetDatasourceByID(id)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": "查询失败"})
		return
	}
	if ds == nil {
		c.JSON(http.StatusNotFound, gin.H{"code": 404, "message": "数据源不存在"})
		return
	}

	database := c.Query("database")
	table := c.Param("table")

	dbInfo := connectorForDS(ds)
	structure, err := dbInfo.GetTableStructure(database, table)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"code": -1, "message": err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": "ok",
		"data":    structure,
	})
}

// ============================================================
// 慢查询日志
// ============================================================

// GetSlowLogConfig 获取慢查询日志配置状态
// GET /api/v1/datasource/:id/slow-log/config
func GetSlowLogConfig(c *gin.Context) {
	idStr := c.Param("id")
	id, err := strconv.Atoi(idStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "无效的 id"})
		return
	}

	ds, err := store.GetDatasourceByID(id)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": "查询失败"})
		return
	}
	if ds == nil {
		c.JSON(http.StatusNotFound, gin.H{"code": 404, "message": "数据源不存在"})
		return
	}

	dbInfo := connectorForDS(ds)
	cfg, err := dbInfo.GetSlowLogConfig()
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"code": -1, "message": err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "ok", "data": cfg})
}

// GetSlowLog 分页查询慢查询日志
// GET /api/v1/datasource/:id/slow-log?page=1&size=20
func GetSlowLog(c *gin.Context) {
	idStr := c.Param("id")
	id, err := strconv.Atoi(idStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "无效的 id"})
		return
	}

	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	size, _ := strconv.Atoi(c.DefaultQuery("size", "20"))
	if page < 1 {
		page = 1
	}
	if size < 1 || size > 100 {
		size = 20
	}

	ds, err := store.GetDatasourceByID(id)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": "查询失败"})
		return
	}
	if ds == nil {
		c.JSON(http.StatusNotFound, gin.H{"code": 404, "message": "数据源不存在"})
		return
	}

	dbInfo := connectorForDS(ds)
	entries, total, err := dbInfo.GetSlowLogEntries(page, size)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"code": -1, "message": err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": "ok",
		"data": gin.H{
			"list":  entries,
			"total": total,
			"page":  page,
			"size":  size,
		},
	})
}

// ToggleSlowLog 开启/关闭慢查询日志
// POST /api/v1/datasource/:id/slow-log/toggle
func ToggleSlowLog(c *gin.Context) {
	idStr := c.Param("id")
	id, err := strconv.Atoi(idStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "无效的 id"})
		return
	}

	var req struct {
		Enable bool `json:"enable"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "参数错误"})
		return
	}

	ds, err := store.GetDatasourceByID(id)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": "查询失败"})
		return
	}
	if ds == nil {
		c.JSON(http.StatusNotFound, gin.H{"code": 404, "message": "数据源不存在"})
		return
	}

	dbInfo := connectorForDS(ds)
	warning, err := dbInfo.ToggleSlowLog(req.Enable)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"code": -1, "message": err.Error()})
		return
	}

	msg := "ok"
	if req.Enable {
		msg = "慢查询日志已开启"
	} else {
		msg = "慢查询日志已关闭"
	}
	if warning != "" {
		msg = warning
	}
	c.JSON(http.StatusOK, gin.H{"code": 0, "message": msg})
}

// SetLongQueryTime 设置慢查询阈值
// PUT /api/v1/datasource/:id/slow-log/threshold
func SetLongQueryTime(c *gin.Context) {
	idStr := c.Param("id")
	id, err := strconv.Atoi(idStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "无效的 id"})
		return
	}

	var req struct {
		Seconds float64 `json:"seconds"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "参数错误"})
		return
	}

	ds, err := store.GetDatasourceByID(id)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": "查询失败"})
		return
	}
	if ds == nil {
		c.JSON(http.StatusNotFound, gin.H{"code": 404, "message": "数据源不存在"})
		return
	}

	dbInfo := connectorForDS(ds)
	err = dbInfo.SetLongQueryTime(req.Seconds)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"code": -1, "message": err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "ok"})
}

// GetQueryDigestStats 获取 Performance Schema 查询分析
// GET /api/v1/datasource/:id/query-digest?threshold=100&page=1&size=20
func GetQueryDigestStats(c *gin.Context) {
	idStr := c.Param("id")
	id, err := strconv.Atoi(idStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "无效的 id"})
		return
	}

	threshold, _ := strconv.Atoi(c.DefaultQuery("threshold", "0"))
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	size, _ := strconv.Atoi(c.DefaultQuery("size", "20"))
	if page < 1 {
		page = 1
	}
	if size < 1 || size > 100 {
		size = 20
	}

	ds, err := store.GetDatasourceByID(id)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": "查询失败"})
		return
	}
	if ds == nil {
		c.JSON(http.StatusNotFound, gin.H{"code": 404, "message": "数据源不存在"})
		return
	}

	dbInfo := connectorForDS(ds)
	entries, total, err := dbInfo.GetQueryDigestStats(threshold, page, size)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"code": -1, "message": err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": "ok",
		"data": gin.H{
			"list":  entries,
			"total": total,
			"page":  page,
			"size":  size,
		},
	})
}

// GetCreateTableSQL 获取建表语句
// GET /api/v1/datasource/:id/table/:table/create-sql?database=xxx
func GetCreateTableSQL(c *gin.Context) {
	idStr := c.Param("id")
	id, err := strconv.Atoi(idStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "message": "无效的 id"})
		return
	}

	ds, err := store.GetDatasourceByID(id)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": "查询失败"})
		return
	}
	if ds == nil {
		c.JSON(http.StatusNotFound, gin.H{"code": 404, "message": "数据源不存在"})
		return
	}

	database := c.Query("database")
	table := c.Param("table")

	dbInfo := connectorForDS(ds)
	createSQL, err := dbInfo.GetCreateTableSQL(database, table)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"code": -1, "message": err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": "ok",
		"data":    createSQL,
	})
}
