package store

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// GetAppSettingsMap 读取 app_settings 表中的全部键值配置
func (s *Store) GetAppSettingsMap(ctx context.Context) (map[string]string, error) {
	rows, err := s.pool.Query(ctx, `SELECT key, value FROM app_settings`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make(map[string]string)
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return nil, err
		}
		out[k] = v
	}
	return out, rows.Err()
}

// UpsertAppSettingsMap 批量幂等保存系统设置键值
func (s *Store) UpsertAppSettingsMap(ctx context.Context, entries map[string]string) error {
	if len(entries) == 0 {
		return nil
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	const q = `
INSERT INTO app_settings (key, value, updated_at)
VALUES ($1, $2, NOW())
ON CONFLICT (key) DO UPDATE
SET value = EXCLUDED.value, updated_at = NOW();`

	for k, v := range entries {
		if _, err := tx.Exec(ctx, q, k, v); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

// ==================== 心血元数据备份与幂等恢复 ====================

type BackupSummaryCounts struct {
	Cosers           int `json:"cosers"`
	Albums           int `json:"albums"`
	MediaItems       int `json:"mediaItems"`
	Playlists        int `json:"playlists"`
	ArchivePasswords int `json:"archivePasswords"`
}

type CoserBackupEntry struct {
	DirName            string     `json:"dirName"`
	CodePrefix         string     `json:"codePrefix,omitempty"`
	Name               string     `json:"name"`
	Aliases            []string   `json:"aliases,omitempty"`
	Description        string     `json:"description,omitempty"`
	AvatarMediaRelPath string     `json:"avatarMediaRelPath,omitempty"`
	IsFavorite         bool       `json:"isFavorite"`
	FavoriteAt         *time.Time `json:"favoriteAt,omitempty"`
	IsManualOverride   bool       `json:"isManualOverride"`
}

type AlbumBackupEntry struct {
	RelPath              string     `json:"relPath"`
	CoserDirName         string     `json:"coserDirName,omitempty"`
	IssueCode            string     `json:"issueCode,omitempty"`
	ThemeTitle           string     `json:"themeTitle,omitempty"`
	CoverMediaRelPath    string     `json:"coverMediaRelPath,omitempty"`
	IsFavorite           bool       `json:"isFavorite"`
	FavoriteAt           *time.Time `json:"favoriteAt,omitempty"`
	ReadStatus           int16      `json:"readStatus"`
	LastReadIndex        int        `json:"lastReadIndex"`
	LastReadMediaRelPath string     `json:"lastReadMediaRelPath,omitempty"`
	LastReadAt           *time.Time `json:"lastReadAt,omitempty"`
	IsManualOverride     bool       `json:"isManualOverride"`
	Tags                 []string   `json:"tags,omitempty"`
}

type MediaBackupEntry struct {
	RelPath         string     `json:"relPath"`
	IsFavorite      bool       `json:"isFavorite"`
	FavoriteAt      *time.Time `json:"favoriteAt,omitempty"`
	LastPositionSec float64    `json:"lastPositionSec,omitempty"`
}

type PlaylistBackupEntry struct {
	Name              string   `json:"name"`
	Description       string   `json:"description,omitempty"`
	CoverMediaRelPath string   `json:"coverMediaRelPath,omitempty"`
	MediaRelPaths     []string `json:"mediaRelPaths"`
}

type PasswordBackupEntry struct {
	Password string `json:"password"`
	Note     string `json:"note,omitempty"`
	HitCount int    `json:"hitCount"`
	Enabled  bool   `json:"enabled"`
}

// MetadataBackupPayload 定义跨实例可移植的完整个性化心血元数据 JSON 结构（全部基于稳定相对路径锚定）
type MetadataBackupPayload struct {
	SchemaVersion    int                   `json:"schemaVersion"`
	AppVersion       string                `json:"appVersion"`
	ExportedAt       time.Time             `json:"exportedAt"`
	Summary          BackupSummaryCounts   `json:"summary"`
	Cosers           []CoserBackupEntry    `json:"cosers"`
	Albums           []AlbumBackupEntry    `json:"albums"`
	MediaItems       []MediaBackupEntry    `json:"mediaItems"`
	Playlists        []PlaylistBackupEntry `json:"playlists"`
	ArchivePasswords []PasswordBackupEntry `json:"archivePasswords"`
}

type BackupRestoreResult struct {
	CosersRestored    int `json:"cosersRestored"`
	AlbumsRestored    int `json:"albumsRestored"`
	AlbumsSkipped     int `json:"albumsSkipped"`
	MediaRestored     int `json:"mediaRestored"`
	MediaSkipped      int `json:"mediaSkipped"`
	PlaylistsRestored int `json:"playlistsRestored"`
	PasswordsRestored int `json:"passwordsRestored"`
}

// ExportMetadataBackup 导出全库所有人工策展与进度心血数据（三级收藏、手工改名/标签/封面/分拆 Coser、自定义画册、密码本与阅读播放进度）
func (s *Store) ExportMetadataBackup(ctx context.Context, appVersion string) (*MetadataBackupPayload, error) {
	payload := &MetadataBackupPayload{
		SchemaVersion:    1,
		AppVersion:       appVersion,
		ExportedAt:       time.Now().UTC(),
		Cosers:           []CoserBackupEntry{},
		Albums:           []AlbumBackupEntry{},
		MediaItems:       []MediaBackupEntry{},
		Playlists:        []PlaylistBackupEntry{},
		ArchivePasswords: []PasswordBackupEntry{},
	}

	// 1. 导出含收藏、手工编辑或子合集拆分的 Coser
	coserRows, err := s.pool.Query(ctx, `
SELECT
    c.dir_name,
    c.code_prefix,
    c.name,
    c.aliases,
    c.description,
    COALESCE(m.rel_path, '') AS avatar_rel_path,
    c.is_favorite,
    c.favorite_at,
    c.is_manual_override
FROM cosers c
LEFT JOIN media_items m ON m.id = c.avatar_media_id
WHERE c.is_favorite = TRUE OR c.is_manual_override = TRUE OR c.description <> ''
ORDER BY c.dir_name ASC`)
	if err != nil {
		return nil, fmt.Errorf("导出 Coser 元数据失败: %w", err)
	}
	for coserRows.Next() {
		var item CoserBackupEntry
		if err := coserRows.Scan(
			&item.DirName, &item.CodePrefix, &item.Name, &item.Aliases,
			&item.Description, &item.AvatarMediaRelPath,
			&item.IsFavorite, &item.FavoriteAt, &item.IsManualOverride,
		); err != nil {
			coserRows.Close()
			return nil, err
		}
		payload.Cosers = append(payload.Cosers, item)
	}
	coserRows.Close()
	if err := coserRows.Err(); err != nil {
		return nil, err
	}

	// 2. 预取所有套图手工标签映射（仅备份人工策展的 source = 'manual' 标签，不掺杂自动重算的 AI 标签）
	albumTagsMap := make(map[int64][]string)
	tagRows, err := s.pool.Query(ctx, `
SELECT at.album_id, t.name
FROM album_tags at
JOIN tags t ON t.id = at.tag_id
WHERE at.source = 'manual'
ORDER BY at.album_id ASC, t.name ASC`)
	if err != nil {
		return nil, fmt.Errorf("导出套图标签失败: %w", err)
	}
	for tagRows.Next() {
		var aid int64
		var tname string
		if err := tagRows.Scan(&aid, &tname); err != nil {
			tagRows.Close()
			return nil, err
		}
		albumTagsMap[aid] = append(albumTagsMap[aid], tname)
	}
	tagRows.Close()

	// 3. 导出含收藏、手工覆盖、标签或阅读进度的套图
	albumRows, err := s.pool.Query(ctx, `
SELECT
    a.id,
    a.rel_path,
    COALESCE(c.dir_name, '') AS coser_dir_name,
    a.issue_code,
    a.theme_title,
    COALESCE(cm.rel_path, '') AS cover_rel_path,
    a.is_favorite,
    a.favorite_at,
    a.read_status,
    a.last_read_index,
    COALESCE(lm.rel_path, '') AS last_read_rel_path,
    a.last_read_at,
    a.is_manual_override
FROM albums a
LEFT JOIN cosers c ON c.id = a.coser_id
LEFT JOIN media_items cm ON cm.id = a.cover_media_id
LEFT JOIN media_items lm ON lm.id = a.last_read_media_id
WHERE a.is_favorite = TRUE
   OR a.is_manual_override = TRUE
   OR a.read_status > 0
   OR a.last_read_index > 0
   OR EXISTS (SELECT 1 FROM album_tags at WHERE at.album_id = a.id AND at.source = 'manual')
ORDER BY a.rel_path ASC`)
	if err != nil {
		return nil, fmt.Errorf("导出套图元数据失败: %w", err)
	}
	for albumRows.Next() {
		var albumID int64
		var item AlbumBackupEntry
		if err := albumRows.Scan(
			&albumID, &item.RelPath, &item.CoserDirName,
			&item.IssueCode, &item.ThemeTitle, &item.CoverMediaRelPath,
			&item.IsFavorite, &item.FavoriteAt,
			&item.ReadStatus, &item.LastReadIndex, &item.LastReadMediaRelPath, &item.LastReadAt,
			&item.IsManualOverride,
		); err != nil {
			albumRows.Close()
			return nil, err
		}
		if tags := albumTagsMap[albumID]; len(tags) > 0 {
			item.Tags = tags
		}
		payload.Albums = append(payload.Albums, item)
	}
	albumRows.Close()
	if err := albumRows.Err(); err != nil {
		return nil, err
	}

	// 4. 导出含收藏或视频播放进度记忆的单媒体项
	mediaRows, err := s.pool.Query(ctx, `
SELECT rel_path, is_favorite, favorite_at, last_position_sec
FROM media_items
WHERE is_favorite = TRUE OR last_position_sec > 0
ORDER BY rel_path ASC`)
	if err != nil {
		return nil, fmt.Errorf("导出媒体进度与收藏失败: %w", err)
	}
	for mediaRows.Next() {
		var item MediaBackupEntry
		if err := mediaRows.Scan(&item.RelPath, &item.IsFavorite, &item.FavoriteAt, &item.LastPositionSec); err != nil {
			mediaRows.Close()
			return nil, err
		}
		payload.MediaItems = append(payload.MediaItems, item)
	}
	mediaRows.Close()
	if err := mediaRows.Err(); err != nil {
		return nil, err
	}

	// 5. 导出自定义精选画册 / 播单
	plRows, err := s.pool.Query(ctx, `
SELECT
    p.id,
    p.name,
    p.description,
    COALESCE(cm.rel_path, '') AS cover_rel_path
FROM playlists p
LEFT JOIN media_items cm ON cm.id = p.cover_media_id
ORDER BY p.id ASC`)
	if err != nil {
		return nil, fmt.Errorf("导出精选画册失败: %w", err)
	}
	type plHeader struct {
		id    int64
		entry PlaylistBackupEntry
	}
	var plHeaders []plHeader
	for plRows.Next() {
		var h plHeader
		h.entry.MediaRelPaths = []string{}
		if err := plRows.Scan(&h.id, &h.entry.Name, &h.entry.Description, &h.entry.CoverMediaRelPath); err != nil {
			plRows.Close()
			return nil, err
		}
		plHeaders = append(plHeaders, h)
	}
	plRows.Close()

	if len(plHeaders) > 0 {
		plItemsMap := make(map[int64][]string, len(plHeaders))
		pmRows, err := s.pool.Query(ctx, `
SELECT pm.playlist_id, m.rel_path
FROM playlist_media pm
JOIN media_items m ON m.id = pm.media_id
ORDER BY pm.playlist_id ASC, pm.added_at ASC, pm.media_id ASC`)
		if err != nil {
			return nil, fmt.Errorf("导出精选画册内容失败: %w", err)
		}
		for pmRows.Next() {
			var pid int64
			var rpath string
			if err := pmRows.Scan(&pid, &rpath); err != nil {
				pmRows.Close()
				return nil, err
			}
			plItemsMap[pid] = append(plItemsMap[pid], rpath)
		}
		pmRows.Close()

		for _, h := range plHeaders {
			if paths := plItemsMap[h.id]; len(paths) > 0 {
				h.entry.MediaRelPaths = paths
			}
			payload.Playlists = append(payload.Playlists, h.entry)
		}
	}

	// 6. 导出解压密码本
	pwdRows, err := s.pool.Query(ctx, `
SELECT password, note, hit_count, enabled
FROM archive_passwords
ORDER BY hit_count DESC, id ASC`)
	if err != nil {
		return nil, fmt.Errorf("导出解压密码本失败: %w", err)
	}
	for pwdRows.Next() {
		var item PasswordBackupEntry
		if err := pwdRows.Scan(&item.Password, &item.Note, &item.HitCount, &item.Enabled); err != nil {
			pwdRows.Close()
			return nil, err
		}
		payload.ArchivePasswords = append(payload.ArchivePasswords, item)
	}
	pwdRows.Close()

	payload.Summary = BackupSummaryCounts{
		Cosers:           len(payload.Cosers),
		Albums:           len(payload.Albums),
		MediaItems:       len(payload.MediaItems),
		Playlists:        len(payload.Playlists),
		ArchivePasswords: len(payload.ArchivePasswords),
	}
	return payload, nil
}

// ImportMetadataBackup 幂等合并恢复个性化心血元数据（以相对路径为键，绝不覆盖清空备份未提及的新增收藏）
func (s *Store) ImportMetadataBackup(ctx context.Context, payload *MetadataBackupPayload) (*BackupRestoreResult, error) {
	if payload == nil {
		return nil, fmt.Errorf("备份内容为空")
	}

	// 预加载当前全库 media_items (rel_path -> id) 与 cosers (dir_name -> id) 映射，避免数万次单行查询
	mediaPathToID := make(map[string]int64)
	mRows, err := s.pool.Query(ctx, `SELECT id, rel_path FROM media_items`)
	if err != nil {
		return nil, fmt.Errorf("加载媒体路径索引失败: %w", err)
	}
	for mRows.Next() {
		var id int64
		var rp string
		if err := mRows.Scan(&id, &rp); err != nil {
			mRows.Close()
			return nil, err
		}
		mediaPathToID[rp] = id
	}
	mRows.Close()

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	coserDirToID := make(map[string]int64)
	cRows, err := tx.Query(ctx, `SELECT id, dir_name FROM cosers`)
	if err != nil {
		return nil, err
	}
	for cRows.Next() {
		var id int64
		var dn string
		if err := cRows.Scan(&id, &dn); err != nil {
			cRows.Close()
			return nil, err
		}
		coserDirToID[dn] = id
	}
	cRows.Close()

	res := &BackupRestoreResult{}

	// 1. 恢复 Coser（含曾通过二级分类独立拆出的手工 Coser）
	for _, c := range payload.Cosers {
		dirName := strings.TrimSpace(c.DirName)
		if dirName == "" {
			continue
		}
		var avatarID *int64
		if c.AvatarMediaRelPath != "" {
			if mid, ok := mediaPathToID[c.AvatarMediaRelPath]; ok {
				avatarID = &mid
			}
		}
		aliases := nonNullSlice(c.Aliases)
		aliasesText := strings.Join(aliases, " ")

		existingID, exists := coserDirToID[dirName]
		if !exists {
			if !c.IsManualOverride {
				continue
			}
			name := strings.TrimSpace(c.Name)
			if name == "" {
				name = dirName
			}
			var newID int64
			err := tx.QueryRow(ctx, `
INSERT INTO cosers (
    dir_name, code_prefix, name, aliases, aliases_text, description,
    avatar_media_id, is_favorite, favorite_at, is_manual_override, updated_at
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, TRUE, NOW())
RETURNING id`,
				dirName, c.CodePrefix, name, aliases, aliasesText, c.Description,
				avatarID, c.IsFavorite, c.FavoriteAt,
			).Scan(&newID)
			if err != nil {
				return nil, fmt.Errorf("恢复手工拆分 Coser (%s) 失败: %w", dirName, err)
			}
			coserDirToID[dirName] = newID
			res.CosersRestored++
			continue
		}

		_, err := tx.Exec(ctx, `
UPDATE cosers
SET
    name               = CASE WHEN $2::boolean AND $3 <> '' THEN $3 ELSE name END,
    code_prefix        = CASE WHEN $2::boolean AND $4 <> '' THEN $4 ELSE code_prefix END,
    aliases            = CASE WHEN $2::boolean THEN $5 ELSE aliases END,
    aliases_text       = CASE WHEN $2::boolean THEN $6 ELSE aliases_text END,
    description        = CASE WHEN $7 <> '' THEN $7 ELSE description END,
    avatar_media_id    = COALESCE($8, avatar_media_id),
    is_favorite        = is_favorite OR $9,
    favorite_at        = CASE
                             WHEN $9 AND favorite_at IS NULL THEN COALESCE($10, NOW())
                             ELSE favorite_at
                         END,
    is_manual_override = is_manual_override OR $2,
    updated_at         = NOW()
WHERE id = $1`,
			existingID, c.IsManualOverride, strings.TrimSpace(c.Name), c.CodePrefix,
			aliases, aliasesText, c.Description, avatarID, c.IsFavorite, c.FavoriteAt,
		)
		if err != nil {
			return nil, fmt.Errorf("恢复 Coser (%s) 失败: %w", dirName, err)
		}
		res.CosersRestored++
	}

	// 预加载当前 albums (rel_path -> id)
	albumPathToID := make(map[string]int64)
	aRows, err := tx.Query(ctx, `SELECT id, rel_path FROM albums`)
	if err != nil {
		return nil, err
	}
	for aRows.Next() {
		var id int64
		var rp string
		if err := aRows.Scan(&id, &rp); err != nil {
			aRows.Close()
			return nil, err
		}
		albumPathToID[rp] = id
	}
	aRows.Close()

	// 2. 恢复套图收藏、手工改名/归属/封面、阅读进度与标签
	tagNameCache := make(map[string]int64)
	for _, alb := range payload.Albums {
		albumID, ok := albumPathToID[alb.RelPath]
		if !ok {
			res.AlbumsSkipped++
			continue
		}

		var targetCoserID *int64
		if alb.IsManualOverride && alb.CoserDirName != "" {
			if cid, exists := coserDirToID[alb.CoserDirName]; exists {
				targetCoserID = &cid
			}
		}
		var coverID *int64
		if alb.IsManualOverride && alb.CoverMediaRelPath != "" {
			if mid, exists := mediaPathToID[alb.CoverMediaRelPath]; exists {
				coverID = &mid
			}
		}
		var lastReadMediaID *int64
		if alb.LastReadMediaRelPath != "" {
			if mid, exists := mediaPathToID[alb.LastReadMediaRelPath]; exists {
				lastReadMediaID = &mid
			}
		}

		_, err := tx.Exec(ctx, `
UPDATE albums
SET
    coser_id           = COALESCE($2, coser_id),
    issue_code         = CASE WHEN $3::boolean AND $4 <> '' THEN $4 ELSE issue_code END,
    theme_title        = CASE WHEN $3::boolean AND $5 <> '' THEN $5 ELSE theme_title END,
    cover_media_id     = COALESCE($6, cover_media_id),
    is_favorite        = is_favorite OR $7,
    favorite_at        = CASE
                             WHEN $7 AND favorite_at IS NULL THEN COALESCE($8, NOW())
                             ELSE favorite_at
                         END,
    read_status        = GREATEST(read_status, $9),
    last_read_index    = CASE WHEN $10 > last_read_index THEN $10 ELSE last_read_index END,
    last_read_media_id = COALESCE(last_read_media_id, $11),
    last_read_at       = COALESCE(GREATEST(last_read_at, $12), last_read_at, $12),
    is_manual_override = is_manual_override OR $3,
    updated_at         = NOW()
WHERE id = $1`,
			albumID, targetCoserID, alb.IsManualOverride, alb.IssueCode, strings.TrimSpace(alb.ThemeTitle),
			coverID, alb.IsFavorite, alb.FavoriteAt,
			alb.ReadStatus, alb.LastReadIndex, lastReadMediaID, alb.LastReadAt,
		)
		if err != nil {
			return nil, fmt.Errorf("恢复套图 (%s) 失败: %w", alb.RelPath, err)
		}

		for _, rawTag := range alb.Tags {
			tname := strings.TrimSpace(rawTag)
			if tname == "" {
				continue
			}
			tid, cached := tagNameCache[tname]
			if !cached {
				if err := tx.QueryRow(ctx, `
INSERT INTO tags (name) VALUES ($1)
ON CONFLICT (name) DO UPDATE SET name = EXCLUDED.name
RETURNING id`, tname).Scan(&tid); err != nil {
					return nil, err
				}
				tagNameCache[tname] = tid
			}
			if _, err := tx.Exec(ctx, `
INSERT INTO album_tags (album_id, tag_id, source, confidence) VALUES ($1, $2, 'manual', 1.0)
ON CONFLICT (album_id, tag_id) DO UPDATE SET source = 'manual', confidence = 1.0`, albumID, tid); err != nil {
				return nil, err
			}
		}
		res.AlbumsRestored++
	}

	// 3. 批量恢复单媒体收藏与视频播放秒数（pgx.Batch 高吞吐提交）
	if len(payload.MediaItems) > 0 {
		batch := &pgx.Batch{}
		queued := 0
		for _, m := range payload.MediaItems {
			mid, ok := mediaPathToID[m.RelPath]
			if !ok {
				res.MediaSkipped++
				continue
			}
			batch.Queue(`
UPDATE media_items
SET
    is_favorite       = is_favorite OR $2,
    favorite_at       = CASE
                            WHEN $2 AND favorite_at IS NULL THEN COALESCE($3, NOW())
                            ELSE favorite_at
                        END,
    last_position_sec = GREATEST(last_position_sec, $4)
WHERE id = $1`, mid, m.IsFavorite, m.FavoriteAt, m.LastPositionSec)
			queued++
			res.MediaRestored++
			if queued >= 500 {
				br := tx.SendBatch(ctx, batch)
				if err := br.Close(); err != nil {
					return nil, fmt.Errorf("批量恢复单媒体元数据失败: %w", err)
				}
				batch = &pgx.Batch{}
				queued = 0
			}
		}
		if queued > 0 {
			br := tx.SendBatch(ctx, batch)
			if err := br.Close(); err != nil {
				return nil, fmt.Errorf("批量恢复单媒体元数据失败: %w", err)
			}
		}
	}

	// 4. 恢复自定义精选画册 / 播单
	for _, pl := range payload.Playlists {
		name := strings.TrimSpace(pl.Name)
		if name == "" {
			continue
		}
		var coverID *int64
		if pl.CoverMediaRelPath != "" {
			if mid, ok := mediaPathToID[pl.CoverMediaRelPath]; ok {
				coverID = &mid
			}
		}
		var playlistID int64
		err := tx.QueryRow(ctx, `
INSERT INTO playlists (name, description, cover_media_id, updated_at)
VALUES ($1, $2, $3, NOW())
ON CONFLICT (name) DO UPDATE
SET
    description    = CASE WHEN playlists.description = '' THEN EXCLUDED.description ELSE playlists.description END,
    cover_media_id = COALESCE(playlists.cover_media_id, EXCLUDED.cover_media_id),
    updated_at     = NOW()
RETURNING id`, name, pl.Description, coverID).Scan(&playlistID)
		if err != nil {
			return nil, fmt.Errorf("恢复精选画册 (%s) 失败: %w", name, err)
		}

		baseTime := time.Now().Add(-time.Duration(len(pl.MediaRelPaths)) * time.Millisecond)
		for idx, rp := range pl.MediaRelPaths {
			mid, ok := mediaPathToID[rp]
			if !ok {
				continue
			}
			addedAt := baseTime.Add(time.Duration(idx) * time.Millisecond)
			if _, err := tx.Exec(ctx, `
INSERT INTO playlist_media (playlist_id, media_id, added_at)
VALUES ($1, $2, $3)
ON CONFLICT (playlist_id, media_id) DO NOTHING`, playlistID, mid, addedAt); err != nil {
				return nil, err
			}
		}

		if _, err := tx.Exec(ctx, `
UPDATE playlists p
SET
    item_count     = (SELECT COUNT(*) FROM playlist_media pm WHERE pm.playlist_id = p.id),
    cover_media_id = COALESCE(
        p.cover_media_id,
        (SELECT pm.media_id FROM playlist_media pm WHERE pm.playlist_id = p.id ORDER BY pm.added_at DESC LIMIT 1)
    ),
    updated_at     = NOW()
WHERE p.id = $1`, playlistID); err != nil {
			return nil, err
		}
		res.PlaylistsRestored++
	}

	// 5. 恢复解压密码本
	for _, pw := range payload.ArchivePasswords {
		pwd := strings.TrimSpace(pw.Password)
		if pwd == "" {
			continue
		}
		if _, err := tx.Exec(ctx, `
INSERT INTO archive_passwords (password, note, hit_count, enabled, updated_at)
VALUES ($1, $2, $3, $4, NOW())
ON CONFLICT (password) DO UPDATE
SET
    note       = CASE WHEN archive_passwords.note = '' THEN EXCLUDED.note ELSE archive_passwords.note END,
    hit_count  = GREATEST(archive_passwords.hit_count, EXCLUDED.hit_count),
    updated_at = NOW()`, pwd, pw.Note, pw.HitCount, pw.Enabled); err != nil {
			return nil, fmt.Errorf("恢复解压密码失败: %w", err)
		}
		res.PasswordsRestored++
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}

	// 刷新 Coser / Album 统计计数（确保跨 Coser 划拨恢复后的作品数与容量立即准确）
	_ = s.RefreshAggregatesAndDefaults(ctx)

	return res, nil
}
