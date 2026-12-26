FROM python:3.11-slim-bookworm

ENV PYTHONDONTWRITEBYTECODE=1 \
    PYTHONUNBUFFERED=1 \
    PIP_NO_CACHE_DIR=1 \
    TZ=Asia/Shanghai \
    PORT=38096 \
    CACHE_ROOT=/app/cache \
    AI_MODEL_DIR=/app/cache/models/chinese-clip-vit-b16-int8 \
    AI_OMP_THREADS=3

RUN sed -i 's|deb.debian.org|mirrors.aliyun.com|g' /etc/apt/sources.list.d/debian.sources \
    && apt-get update && DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends \
    ca-certificates \
    tzdata \
    libgomp1 \
    curl \
    && rm -rf /var/lib/apt/lists/* \
    && mkdir -p /app/cache /app/app /app/scripts \
    && chown -R 1000:10 /app

WORKDIR /app
COPY ai-worker/requirements.txt ./requirements.txt
RUN pip install -i https://pypi.tuna.tsinghua.edu.cn/simple --trusted-host pypi.tuna.tsinghua.edu.cn -r requirements.txt

COPY ai-worker/app ./app
COPY ai-worker/scripts ./scripts

EXPOSE 38096
# 遵循绿联 NAS ugacl 权限铁律：以 dengniSLM(1000):admin(10) 运行
USER 1000:10

HEALTHCHECK --interval=30s --timeout=5s --start-period=15s --retries=3 \
    CMD ["curl", "-fsS", "http://127.0.0.1:38096/health"]

CMD ["uvicorn", "app.main:app", "--host", "0.0.0.0", "--port", "38096", "--workers", "1", "--no-access-log"]
