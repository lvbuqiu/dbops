package logger

import (
	"io"
	"os"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog"
	"gopkg.in/natefinch/lumberjack.v2"
)

// LogConfig 日志配置
type LogConfig struct {
	Level      string `mapstructure:"level"`       // debug, info, warn, error
	FilePath   string `mapstructure:"file_path"`   // 日志文件路径，空=仅控制台
	MaxSize    int    `mapstructure:"max_size"`    // 单个文件最大 MB，默认 50
	MaxBackups int    `mapstructure:"max_backups"` // 最多保留旧文件数，默认 10
	MaxAge     int    `mapstructure:"max_age"`     // 最多保留天数，默认 30
}

var root zerolog.Logger

// Init 初始化全局日志器，双写控制台（可读格式）和文件（JSON）
func Init(cfg LogConfig) {
	level, err := zerolog.ParseLevel(cfg.Level)
	if err != nil {
		level = zerolog.InfoLevel
	}
	zerolog.SetGlobalLevel(level)

	// 控制台输出：带颜色的人类可读格式
	consoleWriter := zerolog.ConsoleWriter{
		Out:        os.Stdout,
		TimeFormat: "15:04:05",
		NoColor:    false,
	}

	var writers []io.Writer
	writers = append(writers, consoleWriter)

	// 文件输出：JSON 格式 + 自动滚动
	if cfg.FilePath != "" {
		maxSize := cfg.MaxSize
		if maxSize <= 0 {
			maxSize = 50
		}
		maxBackups := cfg.MaxBackups
		if maxBackups <= 0 {
			maxBackups = 10
		}
		maxAge := cfg.MaxAge
		if maxAge <= 0 {
			maxAge = 30
		}

		fileWriter := &lumberjack.Logger{
			Filename:   cfg.FilePath,
			MaxSize:    maxSize,
			MaxBackups: maxBackups,
			MaxAge:     maxAge,
			Compress:   true,
		}
		writers = append(writers, fileWriter)
	}

	multi := io.MultiWriter(writers...)
	root = zerolog.New(multi).With().Timestamp().Logger()
	zerolog.TimeFieldFormat = time.RFC3339
}

// Module 返回带 module 字段的子日志器，替换原来的 [备份]/[SSH] 等标签前缀
func Module(name string) *zerolog.Logger {
	l := root.With().Str("module", name).Logger()
	return &l
}

// Raw 返回不带 module 的根日志器，用于 main 启动消息等
func Raw() *zerolog.Logger {
	return &root
}

// ---------- Gin 中间件：用 zerolog 输出 HTTP 请求日志 ----------

// GinLogger 替换 gin.Logger()，输出结构化请求日志
func GinLogger() gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		path := c.Request.URL.Path
		query := c.Request.URL.RawQuery

		c.Next()

		latency := time.Since(start)
		status := c.Writer.Status()

		var ev *zerolog.Event
		if status >= 500 {
			ev = root.Error()
		} else if status >= 400 {
			ev = root.Warn()
		} else {
			ev = root.Info()
		}

		ev.Str("method", c.Request.Method).
			Str("path", path).
			Str("query", query).
			Int("status", status).
			Dur("latency", latency).
			Str("ip", c.ClientIP()).
			Str("user_agent", c.Request.UserAgent()).
			Int("body_size", c.Writer.Size()).
			Msg("")
	}
}
