package main

import (
	"context"
	"dbops/internal/backup"
	"dbops/internal/config"
	"dbops/internal/handler"
	"dbops/internal/logger"
	"dbops/internal/middleware"
	"dbops/internal/store"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"
)

func main() {
	configPath := "config/config.yaml"
	if len(os.Args) > 1 {
		configPath = os.Args[1]
	}

	cfg, err := config.Load(configPath)
	if err != nil {
		log.Fatal("加载配置失败: ", err)
	}

	// 初始化结构化日志（双写：控制台可读 + 文件 JSON）
	logger.Init(logger.LogConfig{
		Level:      cfg.Log.Level,
		FilePath:   cfg.Log.FilePath,
		MaxSize:    cfg.Log.MaxSize,
		MaxBackups: cfg.Log.MaxBackups,
		MaxAge:     cfg.Log.MaxAge,
	})
	l := logger.Raw()
	l.Info().Str("config", configPath).Int("port", cfg.Server.Port).
		Str("meta_db", cfg.MetaDB.Database).Msg("配置加载成功")

	// 初始化元数据库
	if err := store.Init(&cfg.MetaDB); err != nil {
		l.Fatal().Err(err).Msg("数据库初始化失败")
	}
	l.Info().Str("database", cfg.MetaDB.Database).Msg("元数据库已就绪")

	// Gin 引擎：CORS + 自定义 logger 中间件 + recovery
	gin.SetMode(gin.ReleaseMode)
	r := gin.New()
	r.Use(middleware.CORS(), logger.GinLogger(), gin.Recovery())

	// 前端静态资源
	configDir := filepath.Dir(configPath)
	frontendDir := filepath.Join(configDir, "..", "frontend")
	if abs, err := filepath.Abs(frontendDir); err == nil {
		frontendDir = abs
	}
	l.Info().Str("dir", frontendDir).Msg("前端目录")

	r.GET("/frontend/index.html", func(c *gin.Context) {
		data, _ := os.ReadFile(filepath.Join(frontendDir, "index.html"))
		c.Data(200, "text/html; charset=utf-8", data)
	})
	r.GET("/frontend/css/style.css", func(c *gin.Context) {
		data, _ := os.ReadFile(filepath.Join(frontendDir, "css", "style.css"))
		c.Data(200, "text/css; charset=utf-8", data)
	})
	r.GET("/frontend/js/app.js", func(c *gin.Context) {
		data, _ := os.ReadFile(filepath.Join(frontendDir, "js", "app.js"))
		c.Data(200, "application/javascript; charset=utf-8", data)
	})
	r.GET("/", func(c *gin.Context) {
		c.Redirect(302, "/frontend/index.html")
	})

	// 公开接口
	r.GET("/ping", handler.Ping)
	r.POST("/api/v1/register", handler.Register)
	r.POST("/api/v1/login", middleware.RateLimitLogin(), handler.Login)

	// 认证接口
	api := r.Group("/api/v1")
	api.Use(middleware.AuthRequired())
	{
		api.GET("/user/info", handler.UserInfo)

		api.GET("/datasource", handler.ListDatasource)
		api.POST("/datasource", handler.CreateDatasource)
		api.PUT("/datasource/:id", handler.UpdateDatasource)
		api.POST("/datasource/test-connection", handler.TestConnectionByParams)
		api.POST("/datasource/:id/test", handler.TestDatasource)
		api.POST("/datasource/:id/execute", handler.ExecuteSQL)
		api.GET("/datasource/:id/databases", handler.ListDatabases)
		api.GET("/datasource/:id/tables", handler.ListTables)
		api.GET("/datasource/:id/table/:table/structure", handler.GetTableStructure)
		api.GET("/datasource/:id/table/:table/create-sql", handler.GetCreateTableSQL)
		api.DELETE("/datasource/:id", handler.DeleteDatasource)

		api.GET("/datasource/:id/slow-log/config", handler.GetSlowLogConfig)
		api.GET("/datasource/:id/slow-log", handler.GetSlowLog)
		api.POST("/datasource/:id/slow-log/toggle", handler.ToggleSlowLog)
		api.PUT("/datasource/:id/slow-log/threshold", handler.SetLongQueryTime)

		api.GET("/datasource/:id/query-digest", handler.GetQueryDigestStats)

		api.GET("/backup/config", handler.GetBackupConfig)
		api.PUT("/backup/config", handler.UpdateBackupConfigHandler)
		api.PUT("/backup/auto-config", handler.UpdateAutoBackupConfigHandler)
		api.DELETE("/backup/auto-config/:datasourceId", handler.DeleteAutoBackupConfigHandler)
		api.PUT("/backup/global-oss", handler.SaveGlobalOSSConfigHandler)
		api.GET("/backup/records", handler.ListBackups)
		api.GET("/backup/records/:backupId", handler.GetBackupDetail)
		api.POST("/datasource/:id/backup", handler.TriggerBackup)
		api.DELETE("/backup/records/:backupId", handler.DeleteBackup)

		api.POST("/ssh/test", handler.TestSSHHandler)

		api.GET("/audit", handler.ListAuditLogs)
		api.DELETE("/audit", handler.DeleteAuditLogs)
	}

	addr := fmt.Sprintf(":%d", cfg.Server.Port)

	// 启动自动备份调度器
	backup.StartAutoBackupScheduler()

	// 使用 http.Server 以支持优雅关闭
	srv := &http.Server{
		Addr:    addr,
		Handler: r,
	}

	// 在 goroutine 中启动服务
	go func() {
		l.Info().Str("listen", addr).Msg("dbops 服务启动中")
		l.Info().Str("account", "admin / admin123").Str("config", configPath).Msg("默认管理员")
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			l.Fatal().Err(err).Msg("启动失败")
		}
	}()

	// 等待中断信号（SIGINT / SIGTERM）
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	sig := <-quit
	l.Info().Str("signal", sig.String()).Msg("收到退出信号，开始优雅关闭...")

	// 第一步：关闭 HTTP 服务（停止接收新请求，等待在途请求完成）
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	if err := srv.Shutdown(shutdownCtx); err != nil {
		l.Error().Err(err).Msg("HTTP 服务关闭异常（可能超时）")
	} else {
		l.Info().Msg("HTTP 服务已停止，所有在途请求处理完毕")
	}

	// 第二步：停止备份调度器（不再触发新备份）
	backup.StopAutoBackupScheduler()
	l.Info().Msg("备份调度器已停止")

	// 第三步：关闭数据库连接
	store.Close()
	l.Info().Msg("数据库连接已关闭")

	l.Info().Msg("dbops 已安全退出")
}
