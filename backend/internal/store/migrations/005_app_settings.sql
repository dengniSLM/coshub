-- 005_app_settings.sql
-- 系统运行期持久化配置表（定时静默增量巡检、心血元数据自动快照备份策略、可选 4 位访客 PIN 门禁哈希）

CREATE TABLE IF NOT EXISTS app_settings (
    key         TEXT PRIMARY KEY,
    value       TEXT NOT NULL,
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
