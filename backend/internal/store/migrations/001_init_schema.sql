CREATE EXTENSION IF NOT EXISTS pg_trgm;

-- 1. Coser 主表
CREATE TABLE IF NOT EXISTS cosers (
    id                  BIGSERIAL PRIMARY KEY,
    dir_name            TEXT NOT NULL UNIQUE,
    code_prefix         TEXT NOT NULL DEFAULT '',
    name                TEXT NOT NULL,
    aliases             TEXT[] NOT NULL DEFAULT '{}',
    aliases_text        TEXT NOT NULL DEFAULT '',
    description         TEXT NOT NULL DEFAULT '',
    avatar_media_id     BIGINT,
    is_favorite         BOOLEAN NOT NULL DEFAULT FALSE,
    favorite_at         TIMESTAMPTZ,
    album_count         INT NOT NULL DEFAULT 0,
    image_count         INT NOT NULL DEFAULT 0,
    video_count         INT NOT NULL DEFAULT 0,
    archive_count       INT NOT NULL DEFAULT 0,
    total_size_bytes    BIGINT NOT NULL DEFAULT 0,
    is_manual_override  BOOLEAN NOT NULL DEFAULT FALSE,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_cosers_search_trgm ON cosers
    USING GIN ((name || ' ' || aliases_text || ' ' || code_prefix || ' ' || dir_name) gin_trgm_ops);

-- 2. 二级分类合集表（年份夹、子模特夹、合集包夹）
CREATE TABLE IF NOT EXISTS collections (
    id          BIGSERIAL PRIMARY KEY,
    coser_id    BIGINT NOT NULL REFERENCES cosers(id) ON DELETE CASCADE,
    name        TEXT NOT NULL,
    rel_path    TEXT NOT NULL UNIQUE,
    sort_order  INT NOT NULL DEFAULT 0,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_collections_coser_id ON collections(coser_id);

-- 3. 作品套图表（Album）
CREATE TABLE IF NOT EXISTS albums (
    id                  BIGSERIAL PRIMARY KEY,
    coser_id            BIGINT NOT NULL REFERENCES cosers(id) ON DELETE CASCADE,
    collection_id       BIGINT REFERENCES collections(id) ON DELETE SET NULL,
    rel_path            TEXT NOT NULL UNIQUE,
    raw_dir_name        TEXT NOT NULL,
    issue_code          TEXT NOT NULL DEFAULT '',
    theme_title         TEXT NOT NULL,
    declared_spec       TEXT NOT NULL DEFAULT '',
    cover_media_id      BIGINT,
    image_count         INT NOT NULL DEFAULT 0,
    video_count         INT NOT NULL DEFAULT 0,
    total_size_bytes    BIGINT NOT NULL DEFAULT 0,
    has_video           BOOLEAN NOT NULL DEFAULT FALSE,
    is_favorite         BOOLEAN NOT NULL DEFAULT FALSE,
    favorite_at         TIMESTAMPTZ,
    read_status         SMALLINT NOT NULL DEFAULT 0,
    last_read_media_id  BIGINT,
    last_read_index     INT NOT NULL DEFAULT 0,
    last_read_at        TIMESTAMPTZ,
    dir_mtime           TIMESTAMPTZ,
    is_manual_override  BOOLEAN NOT NULL DEFAULT FALSE,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_albums_coser_id ON albums(coser_id);
CREATE INDEX IF NOT EXISTS idx_albums_collection_id ON albums(collection_id);
CREATE INDEX IF NOT EXISTS idx_albums_has_video ON albums(has_video);
CREATE INDEX IF NOT EXISTS idx_albums_is_favorite ON albums(is_favorite) WHERE is_favorite = TRUE;
CREATE INDEX IF NOT EXISTS idx_albums_last_read_at ON albums(last_read_at DESC NULLS LAST);
CREATE INDEX IF NOT EXISTS idx_albums_theme_trgm ON albums
    USING GIN ((theme_title || ' ' || issue_code || ' ' || raw_dir_name) gin_trgm_ops);

-- 4. 套图内部子分组表（如 '正片', '自拍', 'SP', 'yuanz'）
CREATE TABLE IF NOT EXISTS album_sections (
    id          BIGSERIAL PRIMARY KEY,
    album_id    BIGINT NOT NULL REFERENCES albums(id) ON DELETE CASCADE,
    name        TEXT NOT NULL,
    rel_path    TEXT NOT NULL UNIQUE,
    sort_order  INT NOT NULL DEFAULT 0,
    media_count INT NOT NULL DEFAULT 0
);

CREATE INDEX IF NOT EXISTS idx_album_sections_album_id ON album_sections(album_id, sort_order);

-- 5. 媒体文件表（图片与视频）
CREATE TABLE IF NOT EXISTS media_items (
    id                  BIGSERIAL PRIMARY KEY,
    album_id            BIGINT NOT NULL REFERENCES albums(id) ON DELETE CASCADE,
    section_id          BIGINT REFERENCES album_sections(id) ON DELETE SET NULL,
    rel_path            TEXT NOT NULL UNIQUE,
    file_name           TEXT NOT NULL,
    ext                 TEXT NOT NULL,
    media_type          TEXT NOT NULL,
    sort_key            TEXT NOT NULL,
    file_size_bytes     BIGINT NOT NULL DEFAULT 0,
    file_mtime          TIMESTAMPTZ,
    width               INT NOT NULL DEFAULT 0,
    height              INT NOT NULL DEFAULT 0,
    dominant_color      TEXT NOT NULL DEFAULT '#18181d',
    duration_sec        DOUBLE PRECISION NOT NULL DEFAULT 0,
    video_codec         TEXT NOT NULL DEFAULT '',
    audio_codec         TEXT NOT NULL DEFAULT '',
    needs_transcode     BOOLEAN NOT NULL DEFAULT FALSE,
    last_position_sec   DOUBLE PRECISION NOT NULL DEFAULT 0,
    thumb_status        SMALLINT NOT NULL DEFAULT 0,
    thumb_rel_path      TEXT NOT NULL DEFAULT '',
    is_favorite         BOOLEAN NOT NULL DEFAULT FALSE,
    favorite_at         TIMESTAMPTZ,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_media_album_sort ON media_items(album_id, sort_key);
CREATE INDEX IF NOT EXISTS idx_media_favorites ON media_items(favorite_at DESC) WHERE is_favorite = TRUE;
CREATE INDEX IF NOT EXISTS idx_media_thumb_pending ON media_items(id) WHERE thumb_status = 0;

-- 6. 自定义标签与关联表
CREATE TABLE IF NOT EXISTS tags (
    id          BIGSERIAL PRIMARY KEY,
    name        TEXT NOT NULL UNIQUE,
    category    TEXT NOT NULL DEFAULT 'general',
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS album_tags (
    album_id    BIGINT NOT NULL REFERENCES albums(id) ON DELETE CASCADE,
    tag_id      BIGINT NOT NULL REFERENCES tags(id) ON DELETE CASCADE,
    PRIMARY KEY (album_id, tag_id)
);

-- 7. 未解压归档包表
CREATE TABLE IF NOT EXISTS archive_packages (
    id                  BIGSERIAL PRIMARY KEY,
    coser_id            BIGINT REFERENCES cosers(id) ON DELETE SET NULL,
    batch_label         TEXT NOT NULL DEFAULT '',
    rel_path            TEXT NOT NULL UNIQUE,
    file_name           TEXT NOT NULL,
    volume_paths        TEXT[] NOT NULL DEFAULT '{}',
    detected_format     TEXT NOT NULL,
    total_size_bytes    BIGINT NOT NULL DEFAULT 0,
    status              TEXT NOT NULL DEFAULT 'PENDING',
    error_message       TEXT NOT NULL DEFAULT '',
    extracted_album_id  BIGINT REFERENCES albums(id) ON DELETE SET NULL,
    file_mtime          TIMESTAMPTZ,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_archive_packages_coser_id ON archive_packages(coser_id);

-- 8. [二期预留] 解压密码本表
CREATE TABLE IF NOT EXISTS archive_passwords (
    id          BIGSERIAL PRIMARY KEY,
    password    TEXT NOT NULL UNIQUE,
    note        TEXT NOT NULL DEFAULT '',
    hit_count   INT NOT NULL DEFAULT 0,
    last_hit_at TIMESTAMPTZ,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- 9. 隔离的推广垃圾文件记录表
CREATE TABLE IF NOT EXISTS junk_files (
    id              BIGSERIAL PRIMARY KEY,
    rel_path        TEXT NOT NULL UNIQUE,
    file_name       TEXT NOT NULL,
    file_size_bytes BIGINT NOT NULL DEFAULT 0,
    matched_rule    TEXT NOT NULL DEFAULT '',
    discovered_at   TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
