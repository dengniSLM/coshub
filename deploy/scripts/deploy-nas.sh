#!/usr/bin/env bash
set -euo pipefail

# CosHub 一键构建 linux/amd64 镜像并流式推送部署至绿联 NAS (192.168.9.6)
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
PROJECT_ROOT="$(cd "${SCRIPT_DIR}/../.." && pwd)"

NAS_HOST="${NAS_HOST:-nas}"
REMOTE_DIR="${REMOTE_DIR:-/volume1/Develop/coshub}"
IMAGE_TAG="${IMAGE_TAG:-local/coshub:latest}"

echo "==> [1/4] 在本地构建 linux/amd64 生产镜像 (${IMAGE_TAG})..."
docker build --platform linux/amd64 \
  -f "${PROJECT_ROOT}/deploy/Dockerfile" \
  -t "${IMAGE_TAG}" \
  "${PROJECT_ROOT}"

echo "==> [2/4] 确保 NAS 部署与缓存目录存在并同步 docker-compose.yml..."
# 注：绿联 UGOS Pro 的 SFTP 子系统采用虚拟共享目录根路径，直接用 SSH 标准输入流写入真实 /volume1 路径
ssh "${NAS_HOST}" "mkdir -p '${REMOTE_DIR}/cache' && cat > '${REMOTE_DIR}/docker-compose.yml'" < "${PROJECT_ROOT}/deploy/docker-compose.yml"

echo "==> [3/4] 通过 SSH 流式压缩传输镜像至 NAS (${NAS_HOST})..."
docker save "${IMAGE_TAG}" | gzip -1 | ssh "${NAS_HOST}" "gunzip | docker load"

echo "==> [4/4] 启动/滚动更新 NAS 上的 coshub 容器并校验健康状态..."
ssh "${NAS_HOST}" "cd '${REMOTE_DIR}' && docker compose up -d && sleep 3 && docker ps --filter name=coshub && curl -fsS http://127.0.0.1:38095/api/v1/health && echo ''"

echo "==> 部署完成！内网与 WireGuard 直连地址: http://192.168.9.6:38095"
