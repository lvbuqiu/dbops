# dbops — 数据库运维管理平台

Go + Gin 构建的轻量级数据库运维管理平台，支持 MySQL / PostgreSQL 的数据源管理、SQL 在线执行、慢查询分析、自动/手动备份。

## 项目结构

```
dbops/
├── cmd/server/main.go              # 程序入口、路由注册、调度器启动
├── config/config.yaml              # 运行时配置（已加入 .gitignore）
├── frontend/
│   ├── index.html                  # SPA 主页面
│   ├── css/style.css               # 暗色主题样式
│   └── js/app.js                   # 前端逻辑（Vanilla JS）
├── internal/
│   ├── backup/
│   │   ├── backup.go               # 备份核心：mysqldump/xtrabackup、Cron 调度、OSS 上传、过期清理
│   │   └── ssh_remote.go           # SSH 远程备份：工具检测、远程压缩、预签名直传 OSS
│   ├── config/config.go            # Viper 配置加载 + 热更新 + YAML 写回
│   ├── connector/
│   │   ├── connector.go            # DBConnector 接口 + 工厂方法
│   │   ├── mysql.go                # MySQL 连接器
│   │   └── postgres.go             # PostgreSQL 连接器
│   ├── crypto/aes.go               # AES-256-GCM 数据源密码加密
│   ├── handler/
│   │   ├── auth.go                 # 用户注册/登录
│   │   ├── datasource.go           # 数据源 CRUD + 连接测试 + SSH 测试
│   │   ├── sql.go                  # SQL 执行 + 库表浏览 + 慢查询 + 查询摘要
│   │   ├── backup.go               # 备份配置/触发/记录 + 全局 OSS 配置
│   │   └── audit.go                # 审计日志
│   ├── middleware/auth.go          # JWT 认证中间件
│   ├── model/model.go              # 共享数据模型
│   └── store/store.go              # MySQL 持久层（建表迁移 + CRUD）
├── go.mod / go.sum
└── .gitignore
```

## 功能概览

| 模块 | 功能 |
|------|------|
| **数据源管理** | MySQL / PostgreSQL 数据源 CRUD、连接测试、SSH 隧道远程访问 |
| **SQL 执行器** | 在线 SQL 编辑执行、库/表树形浏览、表结构查看、多语句结果 Tab 展示、CSV 导出 |
| **慢查询分析** | MySQL slow_log / Performance Schema 查询、开关控制、阈值设置、查询摘要统计 |
| **备份管理** | mysqldump / xtrabackup 备份、手动触发 + Cron 自动调度、本地/OSS 存储、SSH 远程执行 |
| **审计日志** | 操作记录、分页查询、管理员清空 |

## 快速开始

```bash
# 1. 准备配置文件
cp config/config.example.yaml config/config.yaml
# 编辑 config.yaml，填入元数据库连接信息

# 2. 启动服务
go run cmd/server/main.go

# 3. 或指定配置文件路径
go run cmd/server/main.go /path/to/config.yaml

# 4. 打开浏览器访问
# http://localhost:8080
```

启动时自动：创建元数据库 → 建表 → 预置管理员账号。

**默认管理员**：`admin` / `admin123`

## 配置文件

```yaml
server:
  port: 8080

meta_db:                              # 元数据库（存储用户、数据源、审计日志、备份记录）
  host: 127.0.0.1
  port: 3306
  username: root
  password: "your_password"
  database: dbops_meta

jwt:
  secret: "your-jwt-secret"           # JWT 签名密钥（生产环境务必修改）
  expiration: 24                      # Token 有效期（小时）

encryption_key: "your-enc-key"        # AES 加密主密钥（生产环境务必修改）

max_result_rows: 1000                 # SQL 查询最大返回行数
sql_timeout: 30                       # SQL 执行超时（秒）

backup:
  backup_dir: "./backups"             # 本地备份默认目录
  xtrabackup_path: ""                 # xtrabackup 可执行文件路径（留空自动检测）
  mysqldump_path: ""                  # mysqldump 可执行文件路径（留空自动检测）
  retention_days: 30                  # 默认保留天数

  global_oss:                         # ☁️ 全局 OSS 配置（所有数据源共享）
    endpoint: ""                      # 如 https://cos.ap-guangzhou.myqcloud.com
    bucket: ""
    region: ""                        # 如 ap-guangzhou
    access_key: ""
    secret_key: ""

  auto_backup:                        # 自动备份计划列表
    - enabled: true
      cron_expression: "0 3 * * *"    # 每天凌晨 3 点
      datasource_id: 1
      method: mysqldump               # mysqldump 或 xtrabackup
      retention_days: 30
      storage_type: local             # local 或 oss
      local_dir: ""                   # 本地目录，留空用全局 backup_dir
      oss_path_prefix: "backups/"     # OSS 路径前缀
```

> **注意**：备份相关配置支持热更新，修改后即时生效，无需重启。

## 备份架构

### 本地数据源

```
dbops 所在机器
  ├── mysqldump / xtrabackup → 备份文件 (.zip)
  ├── storage_type = local → 保留在本地 backup_dir
  └── storage_type = oss   → 流式分段上传 OSS → 删除本地文件
```

### 远程数据源（SSH）

```
源机器                           dbops 机器                   OSS
  │                                │                          │
  ├─ SSH: mysqldump/xtrabackup ──→│                          │
  ├─ SSH: zip 压缩             ──→│                          │
  ├─ curl 预签名 PUT ─────────────│─────────────────────────→│
  │                                │                          │
  └─ 备份文件留在源机器              dbops 不接收备份数据        上传完成
     （非 OSS 模式）
```

- **非 OSS 模式**：备份文件保留在源机器的 `local_dir`，dbops 只记录路径
- **OSS 模式**：源机器通过 `curl` + 预签名 URL 直接上传，数据不经过 dbops
- 上传使用流式分段（s3manager），大文件不会 OOM

### 过期清理

| 存储位置 | 清理方式 |
|---------|---------|
| `s3://` 路径 | 跳过（OSS 端独立管理生命周期） |
| SSH 远程文件 | 通过 SSH `rm -rf` 删除 |
| 本地文件 | `os.RemoveAll` 直接删除 |

> 如果数据源配置了 OSS 存储，备份上传到 OSS 后本地文件立即删除，不再保留。

## 数据持久化

所有数据存储在元数据库的 4 张表中：

| 表名 | 用途 |
|------|------|
| `users` | 用户账号（密码 bcrypt 加密） |
| `datasources` | 数据源连接配置（含 SSH 隧道信息，密码 AES-256-GCM 加密） |
| `audit_logs` | 操作审计日志 |
| `backup_records` | 备份记录（状态、方法、路径、大小、耗时） |

## API 接口

### 公开接口

| 方法 | 路径 | 说明 |
|------|------|------|
| GET | `/ping` | 健康检查 |
| POST | `/api/v1/register` | 用户注册 |
| POST | `/api/v1/login` | 登录，返回 JWT Token |

### 认证接口（Header: `Authorization: Bearer <token>`）

**用户**

| 方法 | 路径 | 说明 |
|------|------|------|
| GET | `/api/v1/user/info` | 获取当前用户信息 |

**数据源**

| 方法 | 路径 | 说明 |
|------|------|------|
| GET | `/api/v1/datasource` | 数据源列表 |
| POST | `/api/v1/datasource` | 创建数据源 |
| PUT | `/api/v1/datasource/:id` | 更新数据源 |
| DELETE | `/api/v1/datasource/:id` | 删除数据源 |
| POST | `/api/v1/datasource/test-connection` | 无状态连接测试 |
| POST | `/api/v1/datasource/:id/test` | 测试已有数据源连接 |

**SQL 执行与库表浏览**

| 方法 | 路径 | 说明 |
|------|------|------|
| POST | `/api/v1/datasource/:id/execute` | 执行 SQL（多语句、危险拦截、超时控制） |
| GET | `/api/v1/datasource/:id/databases` | 列出数据库 |
| GET | `/api/v1/datasource/:id/tables` | 列出表 |
| GET | `/api/v1/datasource/:id/table/:table/structure` | 查看表结构 |
| GET | `/api/v1/datasource/:id/table/:table/create-sql` | 生成 CREATE TABLE 语句 |

**慢查询分析**

| 方法 | 路径 | 说明 |
|------|------|------|
| GET | `/api/v1/datasource/:id/slow-log/config` | 慢日志配置状态 |
| GET | `/api/v1/datasource/:id/slow-log` | 获取慢日志条目 |
| POST | `/api/v1/datasource/:id/slow-log/toggle` | 开关慢日志 |
| PUT | `/api/v1/datasource/:id/slow-log/threshold` | 设置 `long_query_time` |
| GET | `/api/v1/datasource/:id/query-digest` | 查询性能摘要统计 |

**SSH**

| 方法 | 路径 | 说明 |
|------|------|------|
| POST | `/api/v1/ssh/test` | 测试 SSH 连接 |

**备份**

| 方法 | 路径 | 说明 |
|------|------|------|
| GET | `/api/v1/backup/config` | 获取备份配置（含工具状态、自动备份、下次执行时间） |
| PUT | `/api/v1/backup/config` | 更新备份基础配置 |
| PUT | `/api/v1/backup/auto-config` | 更新/新增自动备份配置 |
| DELETE | `/api/v1/backup/auto-config/:datasourceId` | 删除自动备份配置 |
| PUT | `/api/v1/backup/global-oss` | 保存全局 OSS 配置 |
| POST | `/api/v1/datasource/:id/backup` | 手动触发备份 |
| GET | `/api/v1/backup/records` | 备份记录列表 |
| GET | `/api/v1/backup/records/:backupId` | 备份记录详情 |
| DELETE | `/api/v1/backup/records/:backupId` | 删除备份记录 |

**审计**

| 方法 | 路径 | 说明 |
|------|------|------|
| GET | `/api/v1/audit` | 审计日志列表（分页） |
| DELETE | `/api/v1/audit` | 清空审计日志（仅 admin） |

## 安全机制

- **JWT 认证**：除公开接口外所有请求需携带 Token
- **密码加密**：用户密码 bcrypt 哈希，数据源密码 AES-256-GCM 加密存储
- **SQL 安全**：执行前拦截 DROP / TRUNCATE / ALTER 等危险操作
- **审计日志**：SQL 执行自动记录操作人、时间、内容、结果
- **配置分离**：`config.yaml` 不提交版本库（已加入 .gitignore）
- **敏感列过滤**：查询结果自动过滤 password / token / secret 等字段
