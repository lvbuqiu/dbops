#!/bin/sh
set -e

CONFIG_TEMPLATE="/app/config/config.docker.yaml"
CONFIG_FILE="/app/config/config.yaml"

echo "=== dbops Docker Entrypoint ==="

# 1. 生成运行时配置文件
if [ -f "$CONFIG_TEMPLATE" ]; then
    echo "[entry] 使用 Docker 配置模板生成 config.yaml"
    cp "$CONFIG_TEMPLATE" "$CONFIG_FILE"
else
    echo "[entry] 警告: $CONFIG_TEMPLATE 不存在，请确保配置文件已挂载"
fi

# 2. 等待 MySQL 就绪（带超时重试）
echo "[entry] 等待 MySQL 就绪..."
MAX_RETRIES=30
RETRY=0
while [ $RETRY -lt $MAX_RETRIES ]; do
    if mysqladmin ping -h mysql -u root -p"${DBOPS_META_PASSWORD:-RootPass123!}" --silent 2>/dev/null; then
        echo "[entry] MySQL 已就绪 (尝试 ${RETRY} 次)"
        break
    fi
    RETRY=$((RETRY + 1))
    echo "[entry] 等待 MySQL... (${RETRY}/${MAX_RETRIES})"
    sleep 2
done

if [ $RETRY -eq $MAX_RETRIES ]; then
    echo "[entry] 错误: MySQL 连接超时，退出"
    exit 1
fi

# 3. 启动 dbops
echo "[entry] 启动 dbops..."
exec /app/dbops "$CONFIG_FILE"
