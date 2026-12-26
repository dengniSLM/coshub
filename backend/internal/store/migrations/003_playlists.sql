-- 003_playlists.sql
-- 自定义主题画册 / 视频播单（Playlists）表结构与索引

CREATE TABLE IF NOT EXISTS playlists (
    id              BIGSERIAL PRIMARY KEY,
    name            TEXT NOT NULL UNIQUE,
    description     TEXT NOT NULL DEFAULT '',
    cover_media_id  BIGINT REFERENCES media_items(id) ON DELETE SET NULL,
    item_count      INT NOT NULL DEFAULT 0,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS playlist_media (
    playlist_id     BIGINT NOT NULL REFERENCES playlists(id) ON DELETE CASCADE,
    media_id        BIGINT NOT NULL REFERENCES media_items(id) ON DELETE CASCADE,
    added_at        TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (playlist_id, media_id)
);

CREATE INDEX IF NOT EXISTS idx_playlist_media_added ON playlist_media(playlist_id, added_at DESC, media_id DESC);
