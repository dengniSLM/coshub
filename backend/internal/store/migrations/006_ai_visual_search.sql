-- 006_ai_visual_search.sql
-- Phase 5 离线多模态 AI 视觉向量表与三态标签来源隔离 (manual / ai / rejected)

-- 1. 媒体多模态视觉向量表（512 维对称 int8 量化向量，单条仅 512 Bytes，零 pgvector C 扩展侵入）
CREATE TABLE IF NOT EXISTS media_embeddings (
    media_id    BIGINT PRIMARY KEY REFERENCES media_items(id) ON DELETE CASCADE,
    model_ver   SMALLINT NOT NULL DEFAULT 1,
    vec_int8    BYTEA NOT NULL,
    top_tags    TEXT[] NOT NULL DEFAULT '{}',
    indexed_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_media_embeddings_model_ver ON media_embeddings(model_ver);

-- 2. 套图标签关联表扩展来源与置信度：
--    'manual'   : 用户手工添加/转正标签（编辑保存与心血备份归档对象，最高优先级）
--    'ai'       : 离线 AI 视觉引擎自动打标（前端以专属 AI 徽章区分展示）
--    'rejected' : 用户显式剔除的误标词黑名单（前端隐藏且后续重算 AI 标签时永不回弹）
ALTER TABLE album_tags
    ADD COLUMN IF NOT EXISTS source TEXT NOT NULL DEFAULT 'manual',
    ADD COLUMN IF NOT EXISTS confidence REAL NOT NULL DEFAULT 1.0;

CREATE INDEX IF NOT EXISTS idx_album_tags_source ON album_tags(album_id, source);
