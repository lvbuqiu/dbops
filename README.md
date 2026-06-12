# dbops — 数据库运维管理平台

用 Go + Gin 构建的数据库运维管理平台，目前处于早期开发阶段。

## 项目结构

```
dbops/
├── cmd/
│   └── server/
│       └── main.go              # 程序入口，加载配置 + 初始化 DB + 注册路由
├── config/
│   ├── config.yaml              # 实际配置文件（已加入 .gitignore）
│   └── config.example.yaml      # 配置模板（可提交版本库）
├── frontend/
│   ├── index.html               # SPA 主页面（登录/仪表盘/SQL执行/审计）
│   ├── css/
│   │   └── style.css            # 完整暗色主题样式表
│   └── js/
│       └── app.js               # 前端应用逻辑（Vanilla JS SPA）
├── internal/
│   ├── config/
│   │   └── config.go            # 配置加载（Viper + YAML + 默认值）
│   ├── model/
│   │   └── model.go             # 共享数据模型（User/Datasource/AuditLog）
│   ├── store/
│   │   └── store.go             # MySQL 持久化层（建表迁移 + 全部 CRUD）
│   ├── connector/
│   │   └── connector.go         # 数据库连接管理与 SQL 执行
│   ├── handler/
│   │   ├── ping.go              # 健康检查
│   │   ├── auth.go              # 用户注册 / 登录
│   │   ├── datasource.go        # 数据源 CRUD + 连通测试
│   │   ├── sql.go               # SQL 执行 + 安全拦截 + 审计记录
│   │   └── audit.go             # 审计日志查询
│   └── middleware/
│       └── auth.go              # JWT 认证中间件
├── go.mod / go.sum
└── .gitignore
```

## 当前进度

- [x] 项目脚手架搭建
- [x] /ping 健康检查接口
- [x] 数据源 CRUD
- [x] 真实 MySQL 连接测试
- [x] SQL 查询执行 + 结果返回
- [x] 危险语句拦截
- [x] JWT 用户注册 / 登录
- [x] API 认证中间件
- [x] 操作审计日志
- [x] MySQL 数据持久化（dbops_meta 库，3 张表，重启数据不丢）
- [x] 配置化（YAML 配置文件，Viper 加载）
- [x] 前端界面（SPA 单页应用：登录/数据源管理/SQL 执行/审计日志）

## 快速开始

```bash
# 1. 复制配置模板并修改
cp config/config.example.yaml config/config.yaml
# 编辑 config/config.yaml，填入你的 MySQL 连接信息

# 2. 启动服务
go run cmd/server/main.go

# 3. 或指定配置文件路径
go run cmd/server/main.go /path/to/my-config.yaml
```

启动时自动：创建元数据库 → 建表 → 预置管理员账号。

默认管理员：`admin` / `admin123`

## 配置文件说明

```yaml
# config/config.yaml
server:
  port: 8080                    # HTTP 服务端口

meta_db:
  host: 127.0.0.1               # 元数据库地址
  port: 3306
  user: root
  password: "your_password"     # 含特殊字符请加引号
  database: dbops_meta          # 自动创建的元数据库名

jwt:
  secret: "your-secret-key"     # JWT 签名密钥
  expire_hours: 24              # Token 有效期
```

所有配置项都有合理的默认值，未填写的字段会自动填充。

## 数据持久化

所有数据存储在元数据库的 3 张表中：

| 表名 | 用途 |
|------|------|
| users | 用户账号（密码 bcrypt 加密）|
| datasources | 数据源连接配置 |
| audit_logs | 操作审计日志 |

## 接口列表

### 公开接口（无需 Token）

| 方法 | 路径 | 说明 |
|------|------|------|
| GET | /ping | 健康检查 |
| POST | /api/v1/register | 用户注册 |
| POST | /api/v1/login | 登录，返回 JWT Token |

### 需认证接口（Header: `Authorization: Bearer <token>`）

| 方法 | 路径 | 说明 |
|------|------|------|
| GET | /api/v1/user/info | 当前用户信息 |
| GET | /api/v1/datasource | 获取所有数据源 |
| POST | /api/v1/datasource | 新建数据源 |
| POST | /api/v1/datasource/:id/test | 测试连通性 |
| POST | /api/v1/datasource/:id/execute | 执行 SQL 查询 |
| GET | /api/v1/audit | 查看审计日志（分页）|
| DELETE | /api/v1/audit | 清空审计日志（仅 admin）|

## 完整调用示例

```bash
# 1. 登录获取 Token
TOKEN=$(curl -s -X POST http://localhost:8080/api/v1/login \
  -H "Content-Type: application/json" \
  -d '{"username":"admin","password":"admin123"}' \
  | grep -o '"token":"[^"]*"' | cut -d '"' -f 4)

# 2. 创建数据源
curl -X POST http://localhost:8080/api/v1/datasource \
  -H "Content-Type: application/json" \
  -H "Authorization: Bearer $TOKEN" \
  -d '{"name":"local-mysql","type":"mysql","host":"127.0.0.1","port":3306,"database":"mysql","username":"root","password":"yourpassword"}'

# 3. 测试连通
curl -X POST http://localhost:8080/api/v1/datasource/1/test \
  -H "Authorization: Bearer $TOKEN"

# 4. 执行 SQL
curl -X POST http://localhost:8080/api/v1/datasource/1/execute \
  -H "Content-Type: application/json" \
  -H "Authorization: Bearer $TOKEN" \
  -d '{"sql": "SELECT user, host FROM mysql.user LIMIT 5"}'

# 5. 查看审计日志
curl -H "Authorization: Bearer $TOKEN" \
  http://localhost:8080/api/v1/audit?page=1&size=10
```

## 安全机制

- **JWT 认证**：除 /ping、/register、/login 外所有接口需携带 Token
- **密码加密**：用户密码使用 bcrypt 哈希存储
- **SQL 拦截**：执行前检查 DROP / TRUNCATE / ALTER 等危险操作
- **审计日志**：每次 SQL 执行自动记录操作人、时间、SQL 内容、成功/失败
- **配置分离**：密码等敏感信息在 config.yaml 中管理，不提交到代码库
