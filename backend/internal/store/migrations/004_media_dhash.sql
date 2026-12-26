-- 004_media_dhash.sql
-- 为图片媒体增加 64-bit 差值视觉感知哈希 (dHash)，支持跨套图/合集重复图片快速查重

ALTER TABLE media_items ADD COLUMN IF NOT EXISTS dhash BIGINT;

CREATE INDEX IF NOT EXISTS idx_media_dhash
    ON media_items(dhash)
    WHERE dhash IS NOT NULL AND dhash <> 0;
