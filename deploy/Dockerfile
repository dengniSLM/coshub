# Stage 1: 构建 Vue 3 前端静态资源
FROM node:22-bookworm-slim AS web-builder
ENV CI=true \
    COREPACK_ENABLE_DOWNLOAD_PROMPT=0
WORKDIR /build/web
RUN corepack enable
COPY web/package.json web/pnpm-lock.yaml* web/pnpm-workspace.yaml* ./
RUN pnpm install --frozen-lockfile
COPY web/ ./
RUN pnpm run build

# Stage 2: 编译 Go 后端纯静态可执行文件
FROM golang:1.23-bookworm AS go-builder
WORKDIR /build/backend
COPY backend/go.mod backend/go.sum* ./
RUN go mod download
COPY backend/ ./
ARG APP_VERSION=0.3.2
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build \
    -trimpath -ldflags="-s -w -X github.com/dengniSLM/coshub/backend/internal/config.DefaultVersion=${APP_VERSION}" \
    -o /out/coshub ./cmd/coshub

# Stage 3: Debian 12 Bookworm 运行时镜像（含 libvips、FFmpeg、7zz 与 Intel VAAPI 驱动）
FROM debian:bookworm-slim AS runtime

RUN sed -i 's|deb.debian.org|mirrors.aliyun.com|g' /etc/apt/sources.list.d/debian.sources \
    && apt-get update && DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends \
    ca-certificates \
    tzdata \
    libvips-tools \
    ffmpeg \
    7zip \
    intel-media-va-driver \
    i965-va-driver \
    && rm -rf /var/lib/apt/lists/* \
    && mkdir -p /data/cosplay /app/cache /app/web/dist \
    && chown -R 1000:10 /app /data/cosplay

ENV TZ=Asia/Shanghai \
    PORT=38095 \
    ENV=production \
    MEDIA_ROOT=/data/cosplay \
    CACHE_ROOT=/app/cache \
    WEB_DIST_DIR=/app/web/dist

WORKDIR /app
COPY --from=go-builder /out/coshub /app/coshub
COPY --from=web-builder /build/web/dist /app/web/dist

EXPOSE 38095
USER 1000:10
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
    CMD ["/app/coshub", "-healthcheck"]
ENTRYPOINT ["/app/coshub"]
