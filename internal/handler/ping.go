package handler

import (
	"net/http"

	"dbops/internal/store"

	"github.com/gin-gonic/gin"
)

// Ping 健康检查接口，包含元数据库连通性检测
func Ping(c *gin.Context) {
	if err := store.Ping(); err != nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{
			"code":    503,
			"message": "元数据库连接失败: " + err.Error(),
			"data":    nil,
		})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": "pong",
		"data":    nil,
	})
}
