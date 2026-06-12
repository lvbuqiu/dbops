package config

import (
	"fmt"
	"strings"

	"github.com/spf13/viper"
)

// Config 全局配置
type Config struct {
	Server ServerConfig  `mapstructure:"server"`
	MetaDB MetaDBConfig  `mapstructure:"meta_db"`
	JWT    JWTConfig     `mapstructure:"jwt"`
}

// ServerConfig HTTP 服务配置
type ServerConfig struct {
	Port int `mapstructure:"port"`
}

// MetaDBConfig 元数据库连接配置
type MetaDBConfig struct {
	Host     string `mapstructure:"host"`
	Port     int    `mapstructure:"port"`
	User     string `mapstructure:"user"`
	Password string `mapstructure:"password"`
	Database string `mapstructure:"database"`
}

// DSN 返回完整的 MySQL DSN 连接串
func (m *MetaDBConfig) DSN() string {
	return fmt.Sprintf("%s:%s@tcp(%s:%d)/%s?parseTime=true&charset=utf8mb4",
		m.User, m.Password, m.Host, m.Port, m.Database)
}

// BaseDSN 返回不带数据库名的 DSN（用于创建数据库）
func (m *MetaDBConfig) BaseDSN() string {
	return fmt.Sprintf("%s:%s@tcp(%s:%d)/", m.User, m.Password, m.Host, m.Port)
}

// JWTConfig JWT 配置
type JWTConfig struct {
	Secret      string `mapstructure:"secret"`
	ExpireHours int    `mapstructure:"expire_hours"`
}

// Cfg 全局配置实例，由 Load 填充
var Cfg *Config

// Load 从指定路径加载 YAML 配置文件
func Load(configPath string) (*Config, error) {
	v := viper.New()

	// 设置配置文件路径
	v.SetConfigFile(configPath)
	v.SetConfigType("yaml")

	// 允许环境变量覆盖（例如 DB_HOST → meta_db.host）
	v.SetEnvKeyReplacer(strings.NewReplacer(".", "_"))
	v.AutomaticEnv()

	if err := v.ReadInConfig(); err != nil {
		return nil, fmt.Errorf("读取配置文件失败: %w", err)
	}

	var cfg Config
	if err := v.Unmarshal(&cfg); err != nil {
		return nil, fmt.Errorf("解析配置失败: %w", err)
	}

	// 应用默认值
	applyDefaults(&cfg)

	Cfg = &cfg
	return Cfg, nil
}

// applyDefaults 填充未设置的默认值
func applyDefaults(cfg *Config) {
	if cfg.Server.Port == 0 {
		cfg.Server.Port = 8080
	}
	if cfg.MetaDB.Host == "" {
		cfg.MetaDB.Host = "127.0.0.1"
	}
	if cfg.MetaDB.Port == 0 {
		cfg.MetaDB.Port = 3306
	}
	if cfg.MetaDB.Database == "" {
		cfg.MetaDB.Database = "dbops_meta"
	}
	if cfg.JWT.Secret == "" {
		cfg.JWT.Secret = "dbops-secret-key-2026"
	}
	if cfg.JWT.ExpireHours == 0 {
		cfg.JWT.ExpireHours = 24
	}
}
