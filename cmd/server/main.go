package main

import (
	"dbops/internal/backup"
	"dbops/internal/config"
	"dbops/internal/handler"
	"dbops/internal/middleware"
	"dbops/internal/store"
	"fmt"
	"log"
	"os"
	"path/filepath"

	"github.com/gin-gonic/gin"
)

func main() {
	// 确定配置文件路径（优先使用命令行参数，默认 config/config.yaml）
	configPath := "config/config.yaml"
	if len(os.Args) > 1 {
		configPath = os.Args[1]
	}

	// 加载配置
	cfg, err := config.Load(configPath)
	if err != nil {
		log.Fatal("加载配置失败: ", err)
	}
	fmt.Printf("配置加载成功: %s (端口=%d, 元数据库=%s)\n",
		configPath, cfg.Server.Port, cfg.MetaDB.Database)

	// 初始化元数据库
	if err := store.Init(&cfg.MetaDB); err != nil {
		log.Fatal("数据库初始化失败: ", err)
	}
	defer store.Close()
	fmt.Println("元数据库已就绪:", cfg.MetaDB.Database)

	// 设置 Gin 模式
	gin.SetMode(gin.ReleaseMode)
	r := gin.Default()

	// ========== 前端静态资源 ==========
	// 基于配置文件路径定位 frontend 目录
	configDir := filepath.Dir(configPath)
	frontendDir := filepath.Join(configDir, "..", "frontend")
	if abs, err := filepath.Abs(frontendDir); err == nil {
		frontendDir = abs
	}
	fmt.Println("前端目录:", frontendDir)

	// 前端静态资源：显式列出所有文件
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

	// ========== 公开接口（无需认证） ==========
	r.GET("/ping", handler.Ping)
	r.POST("/api/v1/register", handler.Register)
	r.POST("/api/v1/login", handler.Login)

	// ========== 需要认证的接口 ==========
	api := r.Group("/api/v1")
	api.Use(middleware.AuthRequired())
	{
		// 用户信息
		api.GET("/user/info", handler.UserInfo)

		// 数据源管理
		api.GET("/datasource", handler.ListDatasource)
		api.POST("/datasource", handler.CreateDatasource)
		api.PUT("/datasource/:id", handler.UpdateDatasource)
		api.POST("/datasource/test-connection", handler.TestConnectionByParams) // 无状态测试（不创建记录）
		api.POST("/datasource/:id/test", handler.TestDatasource)
		api.POST("/datasource/:id/execute", handler.ExecuteSQL)
		api.GET("/datasource/:id/databases", handler.ListDatabases)
		api.GET("/datasource/:id/tables", handler.ListTables)
		api.GET("/datasource/:id/table/:table/structure", handler.GetTableStructure)
		api.GET("/datasource/:id/table/:table/create-sql", handler.GetCreateTableSQL)
		api.DELETE("/datasource/:id", handler.DeleteDatasource)

		// 慢查询日志
		api.GET("/datasource/:id/slow-log/config", handler.GetSlowLogConfig)
		api.GET("/datasource/:id/slow-log", handler.GetSlowLog)
		api.POST("/datasource/:id/slow-log/toggle", handler.ToggleSlowLog)
		api.PUT("/datasource/:id/slow-log/threshold", handler.SetLongQueryTime)

	// 查询分析（Performance Schema）
	api.GET("/datasource/:id/query-digest", handler.GetQueryDigestStats)

	// 备份管理
	api.GET("/backup/config", handler.GetBackupConfig)
	api.PUT("/backup/config", handler.UpdateBackupConfigHandler)
	api.PUT("/backup/auto-config", handler.UpdateAutoBackupConfigHandler)
	api.DELETE("/backup/auto-config/:datasourceId", handler.DeleteAutoBackupConfigHandler)
	api.GET("/backup/records", handler.ListBackups)
	api.GET("/backup/records/:backupId", handler.GetBackupDetail)
	api.POST("/datasource/:id/backup", handler.TriggerBackup)
	api.DELETE("/backup/records/:backupId", handler.DeleteBackup)

	// 审计日志
	api.GET("/audit", handler.ListAuditLogs)
	api.DELETE("/audit", handler.DeleteAuditLogs)
	}

	addr := fmt.Sprintf(":%d", cfg.Server.Port)
	fmt.Printf("dbops 服务启动中... http://localhost%s\n", addr)
	fmt.Println("默认管理员账号: admin / admin123")
	fmt.Println("配置文件:", configPath)

	// 启动自动备份调度器
	backup.StartAutoBackupScheduler()
	defer backup.StopAutoBackupScheduler()

	if err := r.Run(addr); err != nil {
		log.Fatal("启动失败:", err)
	}
}
