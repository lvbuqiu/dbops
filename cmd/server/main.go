package main

import (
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
		api.POST("/datasource/:id/test", handler.TestDatasource)
		api.POST("/datasource/:id/execute", handler.ExecuteSQL)

		// 审计日志
		api.GET("/audit", handler.ListAuditLogs)
		api.DELETE("/audit", handler.DeleteAuditLogs)
	}

	addr := fmt.Sprintf(":%d", cfg.Server.Port)
	fmt.Printf("dbops 服务启动中... http://localhost%s\n", addr)
	fmt.Println("默认管理员账号: admin / admin123")
	fmt.Println("配置文件:", configPath)
	if err := r.Run(addr); err != nil {
		log.Fatal("启动失败:", err)
	}
}
