package handler

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

// respondOK 成功响应 (code=0, message="ok")
func respondOK(c *gin.Context, data interface{}) {
	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": "ok",
		"data":    data,
	})
}

// respondMsg 成功但无数据的响应（如"已删除"、"已清空"）
func respondMsg(c *gin.Context, message string) {
	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": message,
		"data":    nil,
	})
}

// respondBizErr 业务错误 (HTTP 200, 但 code 非0)
func respondBizErr(c *gin.Context, bizCode int, message string) {
	c.JSON(http.StatusOK, gin.H{
		"code":    bizCode,
		"message": message,
		"data":    nil,
	})
}

// respondHTTPErr HTTP 层错误 (4xx/5xx)
func respondHTTPErr(c *gin.Context, httpStatus int, message string) {
	c.JSON(httpStatus, gin.H{
		"code":    httpStatus,
		"message": message,
		"data":    nil,
	})
}
