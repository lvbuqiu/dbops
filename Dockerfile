# ============ 编译阶段 ============
FROM golang:1.20-alpine AS builder

RUN apk add --no-cache git ca-certificates

WORKDIR /build
COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -ldflags="-s -w" -o dbops ./cmd/server/

# ============ 运行阶段 ============
FROM alpine:3.18

# 安装运行时依赖：mysqldump / mysqladmin（mariadb-client 提供）
RUN apk add --no-cache ca-certificates tzdata mariadb-client curl \
    && cp /usr/share/zoneinfo/Asia/Shanghai /etc/localtime \
    && echo "Asia/Shanghai" > /etc/timezone

WORKDIR /app

# 从编译阶段复制二进制
COPY --from=builder /build/dbops .
COPY --from=builder /build/frontend/ ./frontend/
COPY --from=builder /build/config/config.docker.yaml ./config/config.docker.yaml

# 备份目录
RUN mkdir -p /app/backups /app/logs

COPY docker-entrypoint.sh /usr/local/bin/
RUN chmod +x /usr/local/bin/docker-entrypoint.sh

EXPOSE 8080
VOLUME ["/app/backups", "/app/logs"]

ENTRYPOINT ["docker-entrypoint.sh"]
