#!/usr/bin/env bash
set -euo pipefail

# CosHub v0.5.0+ 一键构建 linux/amd64 双镜像 (coshub + coshub-ai)、预置离线模型并流式推送部署至绿联 NAS (192.168.9.6)
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
PROJECT_ROOT="$(cd "${SCRIPT_DIR}/../.." && pwd)"

NAS_HOST="${NAS_HOST:-nas}"
REMOTE_DIR="${REMOTE_DIR:-/volume1/Develop/coshub}"
IMAGE_TAG="${IMAGE_TAG:-local/coshub:latest}"
AI_IMAGE_TAG="${AI_IMAGE_TAG:-local/coshub-ai:latest}"
MODEL_SUBDIR="models/chinese-clip-vit-b16-int8"
LOCAL_MODEL_DIR="${PROJECT_ROOT}/cache/${MODEL_SUBDIR}"

echo "==> [1/6] 在本地构建 linux/amd64 主服务与离线 AI 推理镜像..."
docker build --platform linux/amd64 \
  -f "${PROJECT_ROOT}/deploy/Dockerfile" \
  -t "${IMAGE_TAG}" \
  "${PROJECT_ROOT}"

docker build --platform linux/amd64 \
  -f "${PROJECT_ROOT}/ai-worker/Dockerfile" \
  -t "${AI_IMAGE_TAG}" \
  "${PROJECT_ROOT}"

echo "==> [2/6] 检查 NAS 持久化目录中是否已固化 Chinese-CLIP INT8 离线模型..."
REMOTE_HAS_MODEL="$(ssh "${NAS_HOST}" "test -s '${REMOTE_DIR}/cache/${MODEL_SUBDIR}/onnx/model_quantized.onnx' && test -s '${REMOTE_DIR}/cache/${MODEL_SUBDIR}/tokenizer.json' && echo yes || echo no")"
if [[ "${REMOTE_HAS_MODEL}" != "yes" ]]; then
  echo "  -> NAS 尚未预置离线模型，正在本机准备并校验模型包..."
  python3 "${PROJECT_ROOT}/ai-worker/scripts/download_model.py" --model-dir "${LOCAL_MODEL_DIR}"
  echo "  -> 通过 SSH 流式同步离线模型包至 NAS (${REMOTE_DIR}/cache/${MODEL_SUBDIR})..."
  ssh "${NAS_HOST}" "mkdir -p '${REMOTE_DIR}/cache/${MODEL_SUBDIR}'"
  tar -C "${LOCAL_MODEL_DIR}" -cf - . | ssh "${NAS_HOST}" "tar -C '${REMOTE_DIR}/cache/${MODEL_SUBDIR}' -xf -"
else
  echo "  -> NAS 离线模型已就绪，跳过传输。"
fi

echo "==> [3/6] 确保 NAS 部署目录存在并同步双容器 docker-compose.yml..."
# 注：绿联 UGOS Pro 的 SFTP 子系统采用虚拟共享目录根路径，直接用 SSH 标准输入流写入真实 /volume1 路径
ssh "${NAS_HOST}" "mkdir -p '${REMOTE_DIR}/cache' && cat > '${REMOTE_DIR}/docker-compose.yml'" < "${PROJECT_ROOT}/deploy/docker-compose.yml"

echo "==> [4/6] 通过 SSH 流式压缩传输 coshub-ai 镜像至 NAS (${NAS_HOST})..."
docker save "${AI_IMAGE_TAG}" | gzip -1 | ssh "${NAS_HOST}" "gunzip | docker load"

echo "==> [5/6] 通过 SSH 流式压缩传输 coshub 主镜像至 NAS (${NAS_HOST})..."
docker save "${IMAGE_TAG}" | gzip -1 | ssh "${NAS_HOST}" "gunzip | docker load"

echo "==> [6/6] 启动/滚动更新 NAS 上的 coshub + coshub-ai 容器并校验健康状态..."
ssh "${NAS_HOST}" "cd '${REMOTE_DIR}' && docker compose up -d && sleep 5 && docker ps --filter name=coshub && curl -fsS http://127.0.0.1:38095/api/v1/health && echo '' && curl -fsS http://127.0.0.1:38095/api/v1/ai/status && echo ''"

echo "==> 部署完成！内网与 WireGuard 直连地址: http://192.168.9.6:38095"
