package middleware

import (
	"net/http"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

// RateLimiter 简单的基于 IP 的令牌桶速率限制器
type RateLimiter struct {
	mu       sync.Mutex
	visitors map[string]*visitorData
	rate     int           // 每个窗口允许的请求数
	window   time.Duration // 时间窗口
}

type visitorData struct {
	count    int
	windowStart time.Time
}

// NewRateLimiter 创建速率限制器
// rate: 时间窗口内允许的请求数
// window: 时间窗口
func NewRateLimiter(rate int, window time.Duration) *RateLimiter {
	rl := &RateLimiter{
		visitors: make(map[string]*visitorData),
		rate:     rate,
		window:   window,
	}
	// 定期清理过期记录
	go rl.cleanup()
	return rl
}

// Allow 检查是否允许请求，返回 true 表示放行
func (rl *RateLimiter) Allow(ip string) bool {
	rl.mu.Lock()
	defer rl.mu.Unlock()

	now := time.Now()
	v, exists := rl.visitors[ip]
	if !exists || now.Sub(v.windowStart) > rl.window {
		// 新窗口
		rl.visitors[ip] = &visitorData{count: 1, windowStart: now}
		return true
	}

	v.count++
	return v.count <= rl.rate
}

func (rl *RateLimiter) cleanup() {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for range ticker.C {
		rl.mu.Lock()
		now := time.Now()
		for ip, v := range rl.visitors {
			if now.Sub(v.windowStart) > rl.window*2 {
				delete(rl.visitors, ip)
			}
		}
		rl.mu.Unlock()
	}
}

// LoginRateLimiter 登录接口速率限制（5次/分钟，按 IP）
var LoginRateLimiter = NewRateLimiter(5, time.Minute)

// RateLimitLogin Gin 中间件：限制登录接口调用频率
func RateLimitLogin() gin.HandlerFunc {
	return func(c *gin.Context) {
		ip := c.ClientIP()
		if !LoginRateLimiter.Allow(ip) {
			c.JSON(http.StatusTooManyRequests, gin.H{
				"code":    429,
				"message": "请求过于频繁，请稍后再试",
				"data":    nil,
			})
			c.Abort()
			return
		}
		c.Next()
	}
}
