package handler

import (
	"net/http"

	"dbops/internal/middleware"
	"dbops/internal/model"
	"dbops/internal/store"

	"github.com/gin-gonic/gin"
)

// RecordAudit 记录一条审计日志（由其他 handler 调用）
func RecordAudit(username string, operation string, dsID int, dsName string, detail string, success bool) {
	log := &model.AuditLog{
		Username:       username,
		Operation:      operation,
		DatasourceID:   dsID,
		DatasourceName: dsName,
		Detail:         detail,
		Success:        success,
	}
	_ = store.CreateAuditLog(log) // 审计记录失败不影响主流程
}

// ListAuditLogs 查询审计日志
// GET /api/v1/audit?page=1&size=20
func ListAuditLogs(c *gin.Context) {
	// 分页参数
	page := 1
	size := 20
	if p, ok := c.GetQuery("page"); ok {
		if v, err := parseIntParam(p); err == nil && v > 0 {
			page = v
		}
	}
	if s, ok := c.GetQuery("size"); ok {
		if v, err := parseIntParam(s); err == nil && v > 0 && v <= 100 {
			size = v
		}
	}

	result, err := store.ListAuditLogs(page, size)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": "查询失败"})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": "ok",
		"data":    result,
	})
}

// DeleteAuditLogs 清空审计日志（仅管理员）
// DELETE /api/v1/audit
func DeleteAuditLogs(c *gin.Context) {
	_, username := middleware.GetCurrentUser(c)

	if username != "admin" {
		c.JSON(http.StatusOK, gin.H{"code": 403, "message": "仅管理员可清空审计日志"})
		return
	}

	if err := store.DeleteAuditLogs(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"code": 500, "message": "清空失败"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"code": 0, "message": "审计日志已清空"})
}

// parseIntParam 简单的字符串转 int 工具函数
func parseIntParam(s string) (int, error) {
	var n int
	for _, c := range s {
		if c < '0' || c > '9' {
			return 0, http.ErrAbortHandler
		}
		n = n*10 + int(c-'0')
	}
	return n, nil
}
