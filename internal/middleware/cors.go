package middleware

import (
	"github.com/gin-gonic/gin"
)

// CORS 跨域中间件，支持前后端分离部署时的跨域访问
// 为所有响应添加 CORS 头，浏览器侧的预检由这些响应头处理
func CORS() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Access-Control-Allow-Origin", "*")
		c.Header("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
		c.Header("Access-Control-Allow-Headers", "Content-Type, Authorization, X-Requested-With")
		c.Header("Access-Control-Max-Age", "86400")
		c.Next()
	}
}
