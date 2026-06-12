package handler

import (
	"net/http"
	"strconv"
	"strings"

	"dbops/internal/connector"
	"dbops/internal/middleware"
	"dbops/internal/model"
	"dbops/internal/store"

	"github.com/gin-gonic/gin"
)

// 危险操作关键词列表，执行前会检查拦截
var dangerousKeywords = []string{
	"DROP", "TRUNCATE", "ALTER", "CREATE", "GRANT",
	"REVOKE", "RENAME", "FLUSH", "KILL", "SHUTDOWN",
}

// ExecuteSQLReq SQL 执行请求体
type ExecuteSQLReq struct {
	SQL string `json:"sql" binding:"required"` // 要执行的 SQL 语句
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

	// 4. 安全检查
	safe, reason := isSafeSQL(req.SQL)
	if !safe {
		RecordAudit(username, "SQL_EXECUTE", ds.ID, ds.Name, req.SQL, false)
		c.JSON(http.StatusOK, gin.H{"code": -1, "message": reason})
		return
	}

	// 5. 执行 SQL
	dbInfo := connectorForDS(ds)
	result, err := dbInfo.ExecuteSQL(req.SQL)
	if err != nil {
		RecordAudit(username, "SQL_EXECUTE", ds.ID, ds.Name, req.SQL, false)
		c.JSON(http.StatusOK, gin.H{"code": -1, "message": "执行失败: " + err.Error()})
		return
	}

	// 6. 记录审计日志 + 返回结果
	RecordAudit(username, "SQL_EXECUTE", ds.ID, ds.Name, req.SQL, true)
	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": "ok",
		"data":    result,
	})
}

// connectorForDS 从 model.Datasource 构建 connector.DBInfo
func connectorForDS(ds *model.Datasource) *connector.DBInfo {
	return &connector.DBInfo{
		Type:     ds.Type,
		Host:     ds.Host,
		Port:     ds.Port,
		Database: ds.Database,
		Username: ds.Username,
		Password: ds.Password,
	}
}
