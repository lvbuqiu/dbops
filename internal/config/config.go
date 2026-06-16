package config

import (
	"dbops/internal/logger"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/viper"
	"gopkg.in/yaml.v3"
)

// Config 全局配置
type Config struct {
	Server        ServerConfig  `mapstructure:"server"`
	Log           LogConfig     `mapstructure:"log"`
	MetaDB        MetaDBConfig  `mapstructure:"meta_db"`
	JWT           JWTConfig     `mapstructure:"jwt"`
	Backup        BackupConfig  `mapstructure:"backup"`
	EncryptionKey  string `mapstructure:"encryption_key"`  // 数据源密码加密密钥
	MaxResultRows  int    `mapstructure:"max_result_rows"` // SQL 查询最大返回行数，0=不限制
	SQLTimeout     int    `mapstructure:"sql_timeout"`     // SQL 查询超时时间（秒），0=不限制
}

// ServerConfig HTTP 服务配置
type ServerConfig struct {
	Port int `mapstructure:"port"`
}

// LogConfig 日志配置（与 internal/logger.LogConfig 结构一致，避免循环依赖）
type LogConfig struct {
	Level      string `mapstructure:"level"`
	FilePath   string `mapstructure:"file_path"`
	MaxSize    int    `mapstructure:"max_size"`
	MaxBackups int    `mapstructure:"max_backups"`
	MaxAge     int    `mapstructure:"max_age"`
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
	return fmt.Sprintf("%s:%s@tcp(%s:%d)/%s?parseTime=true&loc=Local&charset=utf8mb4",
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

// OSSConfig 全局 OSS 配置（所有数据源共享）
type OSSConfig struct {
	Endpoint  string `mapstructure:"endpoint" yaml:"endpoint" json:"endpoint"`
	Bucket    string `mapstructure:"bucket" yaml:"bucket" json:"bucket"`
	Region    string `mapstructure:"region" yaml:"region" json:"region"`
	AccessKey string `mapstructure:"access_key" yaml:"access_key" json:"access_key"`
	SecretKey string `mapstructure:"secret_key" yaml:"secret_key" json:"secret_key"`
}

// BackupConfig 备份配置
type BackupConfig struct {
	BackupDir      string           `mapstructure:"backup_dir" yaml:"backup_dir"`
	XtrabackupPath string           `mapstructure:"xtrabackup_path" yaml:"xtrabackup_path"`
	MysqldumpPath  string           `mapstructure:"mysqldump_path" yaml:"mysqldump_path"`
	RetentionDays  int              `mapstructure:"retention_days" yaml:"retention_days"`
	GlobalOSS      OSSConfig        `mapstructure:"global_oss" yaml:"global_oss"`
	AutoBackup     []AutoBackupItem `mapstructure:"auto_backup" yaml:"auto_backup"`
}

// AutoBackupItem 单个数据源的自动备份调度配置（基于 Cron 表达式）
// OSS 连接凭证统一使用全局 GlobalOSS 配置
type AutoBackupItem struct {
	Enabled        bool   `mapstructure:"enabled" yaml:"enabled" json:"enabled"`
	CronExpression string `mapstructure:"cron_expression" yaml:"cron_expression" json:"cron_expression"`
	DatasourceID   int    `mapstructure:"datasource_id" yaml:"datasource_id" json:"datasource_id"`
	DatasourceName string `mapstructure:"datasource_name" yaml:"datasource_name" json:"datasource_name"`
	Method         string `mapstructure:"method" yaml:"method" json:"method"`
	RetentionDays  int    `mapstructure:"retention_days" yaml:"retention_days" json:"retention_days"`
	// 存储配置（OSS 凭证使用全局 global_oss）
	StorageType   string `mapstructure:"storage_type" yaml:"storage_type" json:"storage_type"`     // local | oss
	LocalDir      string `mapstructure:"local_dir" yaml:"local_dir" json:"local_dir"`              // 本地备份目录，留空则用全局 backup_dir
	OSSPathPrefix string `mapstructure:"oss_path_prefix" yaml:"oss_path_prefix" json:"oss_path_prefix"`
}

// Cfg 全局配置实例，由 Load 填充
var Cfg *Config

// Load 从指定路径加载 YAML 配置文件
func Load(configPath string) (*Config, error) {
	configFilePath = configPath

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

	// 向后兼容：如果 auto_backup 是旧的单对象格式，转换为列表
	migrateAutoBackupToSlice(configPath, &cfg)

	// 应用默认值
	applyDefaults(&cfg)

	// 环境变量覆写（敏感信息优先读环境变量）
	applyEnvOverrides(&cfg)

	Cfg = &cfg
	return Cfg, nil
}

// applyDefaults 填充未设置的默认值
func applyDefaults(cfg *Config) {
	if cfg.Server.Port == 0 {
		cfg.Server.Port = 8080
	}
	// 日志默认值
	if cfg.Log.Level == "" {
		cfg.Log.Level = "info"
	}
	if cfg.Log.FilePath == "" {
		cfg.Log.FilePath = "logs/dbops.log"
	}
	if cfg.Log.MaxSize == 0 {
		cfg.Log.MaxSize = 50
	}
	if cfg.Log.MaxBackups == 0 {
		cfg.Log.MaxBackups = 10
	}
	if cfg.Log.MaxAge == 0 {
		cfg.Log.MaxAge = 30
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
	if cfg.EncryptionKey == "" {
		cfg.EncryptionKey = "dbops-default-encryption-key-2026"
	}
	if cfg.MaxResultRows == 0 {
		cfg.MaxResultRows = 5000 // 默认最多返回 5000 行
	}
	if cfg.SQLTimeout == 0 {
		cfg.SQLTimeout = 30 // 默认超时 30 秒
	}
	if cfg.Backup.BackupDir == "" {
		cfg.Backup.BackupDir = "./backups" // 默认备份目录
	}
	if cfg.Backup.XtrabackupPath == "" {
		cfg.Backup.XtrabackupPath = "xtrabackup"
	}
	if cfg.Backup.MysqldumpPath == "" {
		cfg.Backup.MysqldumpPath = "mysqldump"
	}
	if cfg.Backup.RetentionDays == 0 {
		cfg.Backup.RetentionDays = 30 // 默认保留 30 天
	}
	// 对每个自动备份项应用默认值
	for i := range cfg.Backup.AutoBackup {
		if cfg.Backup.AutoBackup[i].CronExpression == "" {
			cfg.Backup.AutoBackup[i].CronExpression = "0 3 * * *"
		}
		if cfg.Backup.AutoBackup[i].Method == "" {
			cfg.Backup.AutoBackup[i].Method = "mysqldump"
		}
		if cfg.Backup.AutoBackup[i].RetentionDays == 0 {
			cfg.Backup.AutoBackup[i].RetentionDays = 30
		}
		if cfg.Backup.AutoBackup[i].StorageType == "" {
			cfg.Backup.AutoBackup[i].StorageType = "local"
		}
		if cfg.Backup.AutoBackup[i].OSSPathPrefix == "" {
			cfg.Backup.AutoBackup[i].OSSPathPrefix = "backups/"
		}
	}
}

// applyEnvOverrides 环境变量覆写敏感配置，优先级高于配置文件
// 支持: DBOPS_META_PASSWORD, DBOPS_OSS_ACCESS_KEY, DBOPS_OSS_SECRET_KEY, DBOPS_ENCRYPTION_KEY
func applyEnvOverrides(cfg *Config) {
	if v := os.Getenv("DBOPS_META_PASSWORD"); v != "" {
		cfg.MetaDB.Password = v
	}
	if v := os.Getenv("DBOPS_OSS_ACCESS_KEY"); v != "" {
		cfg.Backup.GlobalOSS.AccessKey = v
	}
	if v := os.Getenv("DBOPS_OSS_SECRET_KEY"); v != "" {
		cfg.Backup.GlobalOSS.SecretKey = v
	}
	if v := os.Getenv("DBOPS_ENCRYPTION_KEY"); v != "" {
		cfg.EncryptionKey = v
	}
}

// configFilePath 保存配置文件路径，供更新时使用
var configFilePath string

// migrateAutoBackupToSlice 向后兼容：将旧的单对象 auto_backup 转换为列表格式
func migrateAutoBackupToSlice(configPath string, cfg *Config) {
	data, err := os.ReadFile(configPath)
	if err != nil {
		return
	}

	var root yaml.Node
	if err := yaml.Unmarshal(data, &root); err != nil {
		return
	}
	if root.Kind != yaml.DocumentNode || len(root.Content) == 0 {
		return
	}
	top := root.Content[0]
	if top.Kind != yaml.MappingNode {
		return
	}

	for i := 0; i < len(top.Content)-1; i += 2 {
		if top.Content[i].Value != "backup" || top.Content[i+1].Kind != yaml.MappingNode {
			continue
		}
		bk := top.Content[i+1]
		for j := 0; j < len(bk.Content)-1; j += 2 {
			if bk.Content[j].Value != "auto_backup" {
				continue
			}
			abNode := bk.Content[j+1]
			// 如果已经是序列节点（列表），无需迁移
			if abNode.Kind == yaml.SequenceNode {
				return
			}
			// 如果是映射节点（旧单对象格式），提取并转换
			if abNode.Kind == yaml.MappingNode && len(cfg.Backup.AutoBackup) == 0 {
				item := AutoBackupItem{Enabled: false}
				for k := 0; k < len(abNode.Content)-1; k += 2 {
					key := abNode.Content[k].Value
					val := abNode.Content[k+1].Value
					switch key {
					case "enabled":
						item.Enabled = val == "true" || val == "True" || val == "TRUE"
					case "datasource_id":
						fmt.Sscanf(val, "%d", &item.DatasourceID)
					case "cron_expression":
						item.CronExpression = val
					case "method":
						item.Method = val
					case "retention_days":
						fmt.Sscanf(val, "%d", &item.RetentionDays)
					case "interval_hours":
						// 忽略旧字段
					}
				}
				if item.DatasourceID > 0 {
					cfg.Backup.AutoBackup = []AutoBackupItem{item}
					logger.Module("config").Info().Msgf("检测到旧的单对象 auto_backup 格式，已迁移数据源 %d 的配置", item.DatasourceID)
				}
				return
			}
		}
	}
}

// UpdateBackupConfig 更新备份配置并写回 YAML 文件
func UpdateBackupConfig(backupDir string) error {
	if Cfg == nil {
		return fmt.Errorf("配置未加载")
	}
	if backupDir != "" {
		Cfg.Backup.BackupDir = backupDir
	}

	// 读取当前 YAML 文件
	data, err := os.ReadFile(configFilePath)
	if err != nil {
		return fmt.Errorf("读取配置文件失败: %w", err)
	}

	var root yaml.Node
	if err := yaml.Unmarshal(data, &root); err != nil {
		return fmt.Errorf("解析配置文件失败: %w", err)
	}

	// 修改 backup.backup_dir 节点
	updateYamlNode(&root, "backup", "backup_dir", backupDir)

	out, err := yaml.Marshal(&root)
	if err != nil {
		return fmt.Errorf("序列化配置失败: %w", err)
	}

	if err := os.WriteFile(configFilePath, out, 0644); err != nil {
		return fmt.Errorf("写入配置文件失败: %w", err)
	}

	return nil
}

// updateYamlNode 在 YAML 节点树中递归查找并更新指定映射键的值
func updateYamlNode(node *yaml.Node, pathKey, key, value string) {
	if node.Kind != yaml.DocumentNode || len(node.Content) == 0 {
		return
	}
	root := node.Content[0]
	if root.Kind != yaml.MappingNode {
		return
	}
	for i := 0; i < len(root.Content)-1; i += 2 {
		kNode := root.Content[i]
		vNode := root.Content[i+1]
		if kNode.Value == pathKey && vNode.Kind == yaml.MappingNode {
			for j := 0; j < len(vNode.Content)-1; j += 2 {
				if vNode.Content[j].Value == key {
					vNode.Content[j+1].Value = value
					return
				}
			}
			// key 不存在则追加
			vNode.Content = append(vNode.Content,
				&yaml.Node{Kind: yaml.ScalarNode, Value: key, Tag: "!!str"},
				&yaml.Node{Kind: yaml.ScalarNode, Value: value, Tag: "!!str"},
			)
			return
		}
	}
	// backup 节点不存在则创建
	root.Content = append(root.Content,
		&yaml.Node{Kind: yaml.ScalarNode, Value: pathKey, Tag: "!!str"},
		&yaml.Node{Kind: yaml.MappingNode, Content: []*yaml.Node{
			{Kind: yaml.ScalarNode, Value: key, Tag: "!!str"},
			{Kind: yaml.ScalarNode, Value: value, Tag: "!!str"},
		}},
	)
}

// UpdateAutoBackupConfig 更新/新增单个数据源的自动备份配置并写回 YAML
func UpdateAutoBackupConfig(item AutoBackupItem) error {
	if Cfg == nil {
		return fmt.Errorf("配置未加载")
	}
	if item.DatasourceID <= 0 {
		return fmt.Errorf("数据源 ID 无效")
	}

	// 补默认值
	if item.CronExpression == "" {
		item.CronExpression = "0 3 * * *"
	}
	if item.Method == "" {
		item.Method = "mysqldump"
	}
	if item.RetentionDays <= 0 {
		item.RetentionDays = 30
	}

	// 更新内存中的配置：upsert
	found := false
	for i := range Cfg.Backup.AutoBackup {
		if Cfg.Backup.AutoBackup[i].DatasourceID == item.DatasourceID {
			item.DatasourceName = Cfg.Backup.AutoBackup[i].DatasourceName
			Cfg.Backup.AutoBackup[i] = item
			found = true
			break
		}
	}
	if !found {
		Cfg.Backup.AutoBackup = append(Cfg.Backup.AutoBackup, item)
	}

	// 写回 YAML 文件
	return writeAutoBackupList()
}

// DeleteAutoBackupConfig 删除指定数据源的自动备份配置
func DeleteAutoBackupConfig(datasourceID int) error {
	if Cfg == nil {
		return fmt.Errorf("配置未加载")
	}
	newList := make([]AutoBackupItem, 0, len(Cfg.Backup.AutoBackup))
	for _, item := range Cfg.Backup.AutoBackup {
		if item.DatasourceID != datasourceID {
			newList = append(newList, item)
		}
	}
	Cfg.Backup.AutoBackup = newList
	return writeAutoBackupList()
}

// SaveGlobalOSSConfig 保存全局 OSS 配置到内存并写回 YAML 文件
func SaveGlobalOSSConfig(cfg OSSConfig) error {
	if Cfg == nil {
		return fmt.Errorf("配置未加载")
	}
	Cfg.Backup.GlobalOSS = cfg
	return writeGlobalOSSConfig()
}

// writeGlobalOSSConfig 将全局 OSS 配置写回 YAML 文件的 backup.global_oss 节
func writeGlobalOSSConfig() error {
	data, err := os.ReadFile(configFilePath)
	if err != nil {
		return fmt.Errorf("读取配置文件失败: %w", err)
	}

	var root yaml.Node
	if err := yaml.Unmarshal(data, &root); err != nil {
		return fmt.Errorf("解析配置文件失败: %w", err)
	}
	if root.Kind != yaml.DocumentNode || len(root.Content) == 0 {
		return fmt.Errorf("配置文件格式异常")
	}
	top := root.Content[0]
	if top.Kind != yaml.MappingNode {
		return fmt.Errorf("配置文件格式异常")
	}

	// 找到 backup 节点
	var bk *yaml.Node
	for i := 0; i < len(top.Content)-1; i += 2 {
		if top.Content[i].Value == "backup" && top.Content[i+1].Kind == yaml.MappingNode {
			bk = top.Content[i+1]
			break
		}
	}
	if bk == nil {
		bk = &yaml.Node{Kind: yaml.MappingNode}
		top.Content = append(top.Content,
			&yaml.Node{Kind: yaml.ScalarNode, Value: "backup", Tag: "!!str"},
			bk,
		)
	}

	// 找到或创建 global_oss 节点
	globalOSS := Cfg.Backup.GlobalOSS
	ossMap := &yaml.Node{Kind: yaml.MappingNode}
	ossMap.Content = append(ossMap.Content,
		&yaml.Node{Kind: yaml.ScalarNode, Value: "endpoint", Tag: "!!str"},
		&yaml.Node{Kind: yaml.ScalarNode, Value: globalOSS.Endpoint, Tag: "!!str"},
		&yaml.Node{Kind: yaml.ScalarNode, Value: "bucket", Tag: "!!str"},
		&yaml.Node{Kind: yaml.ScalarNode, Value: globalOSS.Bucket, Tag: "!!str"},
		&yaml.Node{Kind: yaml.ScalarNode, Value: "region", Tag: "!!str"},
		&yaml.Node{Kind: yaml.ScalarNode, Value: globalOSS.Region, Tag: "!!str"},
		&yaml.Node{Kind: yaml.ScalarNode, Value: "access_key", Tag: "!!str"},
		&yaml.Node{Kind: yaml.ScalarNode, Value: globalOSS.AccessKey, Tag: "!!str"},
		&yaml.Node{Kind: yaml.ScalarNode, Value: "secret_key", Tag: "!!str"},
		&yaml.Node{Kind: yaml.ScalarNode, Value: globalOSS.SecretKey, Tag: "!!str"},
	)

	ossIdx := -1
	for j := 0; j < len(bk.Content)-1; j += 2 {
		if bk.Content[j].Value == "global_oss" {
			ossIdx = j
			break
		}
	}
	if ossIdx >= 0 {
		bk.Content[ossIdx+1] = ossMap
	} else {
		bk.Content = append(bk.Content,
			&yaml.Node{Kind: yaml.ScalarNode, Value: "global_oss", Tag: "!!str"},
			ossMap,
		)
	}

	out, err := yaml.Marshal(&root)
	if err != nil {
		return fmt.Errorf("序列化配置失败: %w", err)
	}

	return os.WriteFile(configFilePath, out, 0644)
}

// writeAutoBackupList 将内存中的 auto_backup 列表写回 YAML 文件
func writeAutoBackupList() error {
	data, err := os.ReadFile(configFilePath)
	if err != nil {
		return fmt.Errorf("读取配置文件失败: %w", err)
	}

	var root yaml.Node
	if err := yaml.Unmarshal(data, &root); err != nil {
		return fmt.Errorf("解析配置文件失败: %w", err)
	}
	if root.Kind != yaml.DocumentNode || len(root.Content) == 0 {
		return fmt.Errorf("配置文件格式异常")
	}
	top := root.Content[0]
	if top.Kind != yaml.MappingNode {
		return fmt.Errorf("配置文件格式异常")
	}

	// 找到 backup 节点
	var bk *yaml.Node
	for i := 0; i < len(top.Content)-1; i += 2 {
		if top.Content[i].Value == "backup" && top.Content[i+1].Kind == yaml.MappingNode {
			bk = top.Content[i+1]
			break
		}
	}
	if bk == nil {
		// 创建 backup 节点
		bk = &yaml.Node{Kind: yaml.MappingNode}
		top.Content = append(top.Content,
			&yaml.Node{Kind: yaml.ScalarNode, Value: "backup", Tag: "!!str"},
			bk,
		)
	}

	// 找到或创建 auto_backup 列表节点
	var abIdx int
	for j := 0; j < len(bk.Content)-1; j += 2 {
		if bk.Content[j].Value == "auto_backup" {
			abIdx = j
			break
		}
	}
	if abIdx == 0 {
		// 不存在，创建
		abIdx = len(bk.Content)
		bk.Content = append(bk.Content,
			&yaml.Node{Kind: yaml.ScalarNode, Value: "auto_backup", Tag: "!!str"},
			&yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"},
		)
	}

	// 重建整个 auto_backup 序列节点
	seqNode := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
	for _, item := range Cfg.Backup.AutoBackup {
		mapNode := &yaml.Node{Kind: yaml.MappingNode}
		// 注意: datasource_name 不写入 YAML（运行时从数据库获取）
		mapNode.Content = append(mapNode.Content,
			&yaml.Node{Kind: yaml.ScalarNode, Value: "datasource_id", Tag: "!!str"},
			&yaml.Node{Kind: yaml.ScalarNode, Value: fmt.Sprintf("%d", item.DatasourceID), Tag: "!!str"},
			&yaml.Node{Kind: yaml.ScalarNode, Value: "enabled", Tag: "!!str"},
			&yaml.Node{Kind: yaml.ScalarNode, Value: formatBool(item.Enabled), Tag: "!!str"},
			&yaml.Node{Kind: yaml.ScalarNode, Value: "cron_expression", Tag: "!!str"},
			&yaml.Node{Kind: yaml.ScalarNode, Value: item.CronExpression, Tag: "!!str"},
			&yaml.Node{Kind: yaml.ScalarNode, Value: "method", Tag: "!!str"},
			&yaml.Node{Kind: yaml.ScalarNode, Value: item.Method, Tag: "!!str"},
			&yaml.Node{Kind: yaml.ScalarNode, Value: "retention_days", Tag: "!!str"},
			&yaml.Node{Kind: yaml.ScalarNode, Value: fmt.Sprintf("%d", item.RetentionDays), Tag: "!!str"},
			&yaml.Node{Kind: yaml.ScalarNode, Value: "storage_type", Tag: "!!str"},
			&yaml.Node{Kind: yaml.ScalarNode, Value: item.StorageType, Tag: "!!str"},
		)
		// 仅当配置了本地目录才写入
		if item.LocalDir != "" {
			mapNode.Content = append(mapNode.Content,
				&yaml.Node{Kind: yaml.ScalarNode, Value: "local_dir", Tag: "!!str"},
				&yaml.Node{Kind: yaml.ScalarNode, Value: item.LocalDir, Tag: "!!str"},
			)
		}
		// 仅当是 OSS 类型才写入路径前缀（OSS 凭证使用全局 global_oss）
		if item.StorageType == "oss" && item.OSSPathPrefix != "" {
			mapNode.Content = append(mapNode.Content,
				&yaml.Node{Kind: yaml.ScalarNode, Value: "oss_path_prefix", Tag: "!!str"},
				&yaml.Node{Kind: yaml.ScalarNode, Value: item.OSSPathPrefix, Tag: "!!str"},
			)
		}
		seqNode.Content = append(seqNode.Content, mapNode)
	}
	bk.Content[abIdx+1] = seqNode

	out, err := yaml.Marshal(&root)
	if err != nil {
		return fmt.Errorf("序列化配置失败: %w", err)
	}

	if err := os.WriteFile(configFilePath, out, 0644); err != nil {
		return fmt.Errorf("写入配置文件失败: %w", err)
	}

	return nil
}

// setYamlMapField 在 mapping 节点中设置或追加一个标量字段
func setYamlMapField(m *yaml.Node, key, value string) {
	for j := 0; j < len(m.Content)-1; j += 2 {
		if m.Content[j].Value == key {
			m.Content[j+1].Value = value
			m.Content[j+1].Tag = "!!str"
			return
		}
	}
	m.Content = append(m.Content,
		&yaml.Node{Kind: yaml.ScalarNode, Value: key, Tag: "!!str"},
		&yaml.Node{Kind: yaml.ScalarNode, Value: value, Tag: "!!str"},
	)
}

func formatBool(b bool) string {
	if b {
		return "true"
	}
	return "false"
}

// GetAutoBackupItem 获取指定数据源的自动备份配置项
func GetAutoBackupItem(dsID int) *AutoBackupItem {
	for i := range Cfg.Backup.AutoBackup {
		if Cfg.Backup.AutoBackup[i].DatasourceID == dsID {
			return &Cfg.Backup.AutoBackup[i]
		}
	}
	return nil
}

// EffectiveBackupDir 返回指定数据源的实际备份目录（优先用数据源的 local_dir）
func EffectiveBackupDir(dsID int) string {
	item := GetAutoBackupItem(dsID)
	if item != nil && item.LocalDir != "" {
		return item.LocalDir
	}
	return Cfg.Backup.BackupDir
}
