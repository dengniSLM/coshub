-- 扩展解压密码本表：增加启停开关与更新时间
ALTER TABLE archive_passwords
    ADD COLUMN IF NOT EXISTS enabled BOOLEAN NOT NULL DEFAULT TRUE,
    ADD COLUMN IF NOT EXISTS updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW();

-- 解压历史战报表（当两层源压缩包在解压校验成功后被自动物理删除时，持久保留解压成果与新套图直达链接）
CREATE TABLE IF NOT EXISTS archive_extraction_logs (
    id                  BIGSERIAL PRIMARY KEY,
    archive_id          BIGINT,
    coser_id            BIGINT REFERENCES cosers(id) ON DELETE SET NULL,
    coser_name          TEXT NOT NULL DEFAULT '',
    batch_label         TEXT NOT NULL DEFAULT '',
    rel_path            TEXT NOT NULL,
    file_name           TEXT NOT NULL,
    status              TEXT NOT NULL,
    layers_extracted    INT NOT NULL DEFAULT 0,
    media_extracted     INT NOT NULL DEFAULT 0,
    junk_removed        INT NOT NULL DEFAULT 0,
    junk_freed_bytes    BIGINT NOT NULL DEFAULT 0,
    source_deleted      BOOLEAN NOT NULL DEFAULT FALSE,
    source_freed_bytes  BIGINT NOT NULL DEFAULT 0,
    extracted_paths     TEXT[] NOT NULL DEFAULT '{}',
    extracted_album_ids BIGINT[] NOT NULL DEFAULT '{}',
    error_message       TEXT NOT NULL DEFAULT '',
    duration_ms         BIGINT NOT NULL DEFAULT 0,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_archive_extraction_logs_created
    ON archive_extraction_logs(created_at DESC);
