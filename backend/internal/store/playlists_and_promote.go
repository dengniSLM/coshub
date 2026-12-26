package store

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
)

// BatchSetMediaFavorite 批量将一组媒体项标记为精选或取消精选
func (s *Store) BatchSetMediaFavorite(ctx context.Context, mediaIDs []int64, favorite bool) (int, error) {
	cleanIDs := SanitizeExcludeIDs(mediaIDs, 2000)
	if len(cleanIDs) == 0 {
		return 0, nil
	}

	var q string
	if favorite {
		q = `
UPDATE media_items
SET is_favorite = TRUE,
    favorite_at = COALESCE(favorite_at, NOW())
WHERE id = ANY($1)`
	} else {
		q = `
UPDATE media_items
SET is_favorite = FALSE,
    favorite_at = NULL
WHERE id = ANY($1)`
	}

	tag, err := s.pool.Exec(ctx, q, cleanIDs)
	if err != nil {
		return 0, err
	}
	return int(tag.RowsAffected()), nil
}

// ListPlaylists 查询全部自定义主题画册/播单及实时媒体构成统计与四宫格预览帧
func (s *Store) ListPlaylists(ctx context.Context) ([]Playlist, error) {
	const q = `
SELECT
    p.id,
    p.name,
    p.description,
    COALESCE(
        p.cover_media_id,
        (SELECT pm2.media_id FROM playlist_media pm2 WHERE pm2.playlist_id = p.id ORDER BY pm2.added_at DESC, pm2.media_id DESC LIMIT 1)
    ) AS effective_cover_id,
    COUNT(m.id) AS item_cnt,
    COUNT(m.id) FILTER (WHERE m.media_type = 'image') AS img_cnt,
    COUNT(m.id) FILTER (WHERE m.media_type = 'video') AS vid_cnt,
    COALESCE(SUM(m.file_size_bytes), 0) AS total_bytes,
    p.created_at,
    p.updated_at
FROM playlists p
LEFT JOIN playlist_media pm ON pm.playlist_id = p.id
LEFT JOIN media_items m ON m.id = pm.media_id
GROUP BY p.id
ORDER BY p.updated_at DESC, p.id DESC`

	rows, err := s.pool.Query(ctx, q)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	list := make([]Playlist, 0)
	playlistIDs := make([]int64, 0)
	for rows.Next() {
		var p Playlist
		if err := rows.Scan(
			&p.ID, &p.Name, &p.Description, &p.CoverMediaID,
			&p.ItemCount, &p.ImageCount, &p.VideoCount, &p.TotalSizeBytes,
			&p.CreatedAt, &p.UpdatedAt,
		); err != nil {
			return nil, err
		}
		list = append(list, p)
		playlistIDs = append(playlistIDs, p.ID)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	// 批量填充每个画册前 4 张预览图 ID（用于四宫格拼贴封面与悬停预览）
	if len(playlistIDs) > 0 {
		pRows, pErr := s.pool.Query(ctx, `
SELECT playlist_id, media_id
FROM (
    SELECT playlist_id, media_id,
           ROW_NUMBER() OVER (PARTITION BY playlist_id ORDER BY added_at DESC, media_id DESC) AS rn
    FROM playlist_media
    WHERE playlist_id = ANY($1)
) ranked
WHERE rn <= 4
ORDER BY playlist_id ASC, rn ASC`, playlistIDs)
		if pErr == nil {
			defer pRows.Close()
			previewMap := make(map[int64][]int64, len(playlistIDs))
			for pRows.Next() {
				var pid, mid int64
				if err := pRows.Scan(&pid, &mid); err == nil {
					previewMap[pid] = append(previewMap[pid], mid)
				}
			}
			for i := range list {
				if ids := previewMap[list[i].ID]; len(ids) > 0 {
					list[i].PreviewMediaIDs = ids
				}
			}
		}
	}

	return list, nil
}

// GetPlaylistByID 查询单个画册的聚合概览
func (s *Store) GetPlaylistByID(ctx context.Context, playlistID int64) (Playlist, error) {
	all, err := s.ListPlaylists(ctx)
	if err != nil {
		return Playlist{}, err
	}
	for _, p := range all {
		if p.ID == playlistID {
			return p, nil
		}
	}
	return Playlist{}, ErrNotFound
}

// CreatePlaylist 新建自定义主题画册或视频播单
func (s *Store) CreatePlaylist(ctx context.Context, name, description string) (Playlist, error) {
	trimmedName := strings.TrimSpace(name)
	if trimmedName == "" {
		return Playlist{}, fmt.Errorf("画册名称不能为空")
	}
	trimmedDesc := strings.TrimSpace(description)

	var newID int64
	err := s.pool.QueryRow(ctx, `
INSERT INTO playlists (name, description)
VALUES ($1, $2)
ON CONFLICT (name) DO UPDATE SET
    description = CASE WHEN EXCLUDED.description <> '' THEN EXCLUDED.description ELSE playlists.description END,
    updated_at  = NOW()
RETURNING id`, trimmedName, trimmedDesc).Scan(&newID)
	if err != nil {
		return Playlist{}, fmt.Errorf("创建画册失败: %w", err)
	}
	return s.GetPlaylistByID(ctx, newID)
}

// PatchPlaylist 更新自定义画册的名称、简介或指定封面
func (s *Store) PatchPlaylist(ctx context.Context, playlistID int64, in PatchPlaylistInput) (Playlist, error) {
	cur, err := s.GetPlaylistByID(ctx, playlistID)
	if err != nil {
		return Playlist{}, err
	}

	name := cur.Name
	desc := cur.Description
	coverID := cur.CoverMediaID

	if in.Name != nil {
		t := strings.TrimSpace(*in.Name)
		if t == "" {
			return Playlist{}, fmt.Errorf("画册名称不能为空")
		}
		name = t
	}
	if in.Description != nil {
		desc = strings.TrimSpace(*in.Description)
	}
	if in.CoverMediaID != nil {
		if *in.CoverMediaID <= 0 {
			coverID = nil
		} else {
			if _, err := s.GetMediaByID(ctx, *in.CoverMediaID); err != nil {
				return Playlist{}, fmt.Errorf("指定的封面媒体不存在: %w", err)
			}
			val := *in.CoverMediaID
			coverID = &val
		}
	}

	_, err = s.pool.Exec(ctx, `
UPDATE playlists
SET name           = $2,
    description    = $3,
    cover_media_id = $4,
    updated_at     = NOW()
WHERE id = $1`, playlistID, name, desc, coverID)
	if err != nil {
		return Playlist{}, fmt.Errorf("更新画册失败: %w", err)
	}
	return s.GetPlaylistByID(ctx, playlistID)
}

// DeletePlaylist 删除指定画册（仅移除画册归类关系，绝不影响底层媒体文件与红心收藏）
func (s *Store) DeletePlaylist(ctx context.Context, playlistID int64) error {
	tag, err := s.pool.Exec(ctx, `DELETE FROM playlists WHERE id = $1`, playlistID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// AddMediaToPlaylist 将指定媒体 ID 列表或整套作品媒体批量加入画册
func (s *Store) AddMediaToPlaylist(ctx context.Context, playlistID int64, mediaIDs []int64, albumID *int64) (int, Playlist, error) {
	if _, err := s.GetPlaylistByID(ctx, playlistID); err != nil {
		return 0, Playlist{}, err
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return 0, Playlist{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	added := 0
	if albumID != nil && *albumID > 0 {
		tag, err := tx.Exec(ctx, `
INSERT INTO playlist_media (playlist_id, media_id)
SELECT $1, m.id
FROM media_items m
WHERE m.album_id = $2
ON CONFLICT DO NOTHING`, playlistID, *albumID)
		if err != nil {
			return 0, Playlist{}, err
		}
		added += int(tag.RowsAffected())
	}

	cleanIDs := SanitizeExcludeIDs(mediaIDs, 2000)
	if len(cleanIDs) > 0 {
		tag, err := tx.Exec(ctx, `
INSERT INTO playlist_media (playlist_id, media_id)
SELECT $1, m.id
FROM media_items m
WHERE m.id = ANY($2)
ON CONFLICT DO NOTHING`, playlistID, cleanIDs)
		if err != nil {
			return 0, Playlist{}, err
		}
		added += int(tag.RowsAffected())
	}

	if _, err := tx.Exec(ctx, `
UPDATE playlists
SET item_count = (SELECT COUNT(*) FROM playlist_media WHERE playlist_id = $1),
    updated_at = NOW()
WHERE id = $1`, playlistID); err != nil {
		return 0, Playlist{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return 0, Playlist{}, err
	}

	updated, err := s.GetPlaylistByID(ctx, playlistID)
	return added, updated, err
}

// RemoveMediaFromPlaylist 从画册中批量移除指定媒体项
func (s *Store) RemoveMediaFromPlaylist(ctx context.Context, playlistID int64, mediaIDs []int64) (int, Playlist, error) {
	if _, err := s.GetPlaylistByID(ctx, playlistID); err != nil {
		return 0, Playlist{}, err
	}
	cleanIDs := SanitizeExcludeIDs(mediaIDs, 2000)
	if len(cleanIDs) == 0 {
		cur, err := s.GetPlaylistByID(ctx, playlistID)
		return 0, cur, err
	}

	tag, err := s.pool.Exec(ctx, `
DELETE FROM playlist_media
WHERE playlist_id = $1 AND media_id = ANY($2)`, playlistID, cleanIDs)
	if err != nil {
		return 0, Playlist{}, err
	}

	_, _ = s.pool.Exec(ctx, `
UPDATE playlists
SET item_count = (SELECT COUNT(*) FROM playlist_media WHERE playlist_id = $1),
    updated_at = NOW()
WHERE id = $1`, playlistID)

	updated, err := s.GetPlaylistByID(ctx, playlistID)
	return int(tag.RowsAffected()), updated, err
}

// GetPlaylistDetail 查询画册详情及分页媒体列表（支持按 image/video 筛选与 recent/random 排序）
func (s *Store) GetPlaylistDetail(ctx context.Context, playlistID int64, mediaType, sortBy string, limit, offset int) (PlaylistDetail, error) {
	pl, err := s.GetPlaylistByID(ctx, playlistID)
	if err != nil {
		return PlaylistDetail{}, err
	}
	if limit <= 0 || limit > 300 {
		limit = 72
	}
	if offset < 0 {
		offset = 0
	}

	conds := []string{"pm.playlist_id = $1"}
	args := []any{playlistID}

	if mt := strings.TrimSpace(mediaType); mt == "image" || mt == "video" {
		args = append(args, mt)
		conds = append(conds, fmt.Sprintf("m.media_type = $%d", len(args)))
	}
	whereClause := "WHERE " + strings.Join(conds, " AND ")

	var total int
	countSQL := fmt.Sprintf(`
SELECT COUNT(*)
FROM playlist_media pm
JOIN media_items m ON m.id = pm.media_id
%s`, whereClause)
	if err := s.pool.QueryRow(ctx, countSQL, args...).Scan(&total); err != nil {
		return PlaylistDetail{}, err
	}

	orderClause := "ORDER BY pm.added_at DESC, pm.media_id DESC"
	if sortBy == "random" {
		orderClause = "ORDER BY RANDOM()"
	}

	args = append(args, limit, offset)
	limitIdx := len(args) - 1
	offsetIdx := len(args)

	listSQL := fmt.Sprintf(`
SELECT
    m.id, m.album_id, m.section_id, m.rel_path, m.file_name, m.ext, m.media_type, m.sort_key,
    m.file_size_bytes, m.file_mtime, m.width, m.height, m.dominant_color,
    m.duration_sec, m.video_codec, m.audio_codec, m.needs_transcode, m.last_position_sec,
    m.thumb_status, m.thumb_rel_path, m.is_favorite, m.favorite_at, m.created_at,
    a.theme_title, a.issue_code, c.id, c.name
FROM playlist_media pm
JOIN media_items m ON m.id = pm.media_id
JOIN albums a ON a.id = m.album_id
JOIN cosers c ON c.id = a.coser_id
%s
%s
LIMIT $%d OFFSET $%d`, whereClause, orderClause, limitIdx, offsetIdx)

	rows, err := s.pool.Query(ctx, listSQL, args...)
	if err != nil {
		return PlaylistDetail{}, err
	}
	defer rows.Close()

	items := make([]MediaWithContext, 0)
	for rows.Next() {
		var item MediaWithContext
		if err := rows.Scan(
			&item.ID, &item.AlbumID, &item.SectionID, &item.RelPath, &item.FileName, &item.Ext, &item.MediaType, &item.SortKey,
			&item.FileSizeBytes, &item.FileMtime, &item.Width, &item.Height, &item.DominantColor,
			&item.DurationSec, &item.VideoCodec, &item.AudioCodec, &item.NeedsTranscode, &item.LastPositionSec,
			&item.ThumbStatus, &item.ThumbRelPath, &item.IsFavorite, &item.FavoriteAt, &item.CreatedAt,
			&item.AlbumTitle, &item.IssueCode, &item.CoserID, &item.CoserName,
		); err != nil {
			return PlaylistDetail{}, err
		}
		items = append(items, item)
	}

	return PlaylistDetail{
		Playlist: pl,
		Items:    items,
		Total:    total,
	}, rows.Err()
}

// PromoteCollectionToCoser 将二级分类夹下的全部作品提拔拆分为独立新 Coser 或划转合并至目标 Coser（自动置手工保护位）
func (s *Store) PromoteCollectionToCoser(ctx context.Context, collectionID int64, in PromoteCollectionInput) (PromoteCollectionResult, error) {
	var col Collection
	err := s.pool.QueryRow(ctx, `
SELECT id, coser_id, name, rel_path, sort_order, created_at
FROM collections
WHERE id = $1`, collectionID).Scan(
		&col.ID, &col.CoserID, &col.Name, &col.RelPath, &col.SortOrder, &col.CreatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return PromoteCollectionResult{}, ErrNotFound
	}
	if err != nil {
		return PromoteCollectionResult{}, err
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return PromoteCollectionResult{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var targetCoserID int64
	if in.TargetCoserID != nil && *in.TargetCoserID > 0 {
		if *in.TargetCoserID == col.CoserID {
			return PromoteCollectionResult{}, fmt.Errorf("目标 Coser 与当前所属 Coser 相同")
		}
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM cosers WHERE id = $1)`, *in.TargetCoserID).Scan(&exists); err != nil || !exists {
			return PromoteCollectionResult{}, fmt.Errorf("目标 Coser 不存在")
		}
		targetCoserID = *in.TargetCoserID
	} else {
		newName := strings.TrimSpace(in.NewCoserName)
		if newName == "" {
			newName = strings.TrimSpace(col.Name)
		}
		if newName == "" {
			return PromoteCollectionResult{}, fmt.Errorf("新 Coser 名称不能为空")
		}
		err := tx.QueryRow(ctx, `
INSERT INTO cosers (dir_name, code_prefix, name, aliases, aliases_text, is_manual_override, updated_at)
VALUES ($1, '', $2, '{}', '', TRUE, NOW())
ON CONFLICT (dir_name) DO UPDATE SET
    name               = EXCLUDED.name,
    is_manual_override = TRUE,
    updated_at         = NOW()
RETURNING id`, col.RelPath, newName).Scan(&targetCoserID)
		if err != nil {
			return PromoteCollectionResult{}, fmt.Errorf("创建独立 Coser 失败: %w", err)
		}
	}

	tag, err := tx.Exec(ctx, `
UPDATE albums
SET coser_id           = $2,
    collection_id      = NULL,
    is_manual_override = TRUE,
    updated_at         = NOW()
WHERE collection_id = $1`, col.ID, targetCoserID)
	if err != nil {
		return PromoteCollectionResult{}, fmt.Errorf("迁移合集下属作品失败: %w", err)
	}
	movedCount := int(tag.RowsAffected())

	if _, err := tx.Exec(ctx, `DELETE FROM collections WHERE id = $1`, col.ID); err != nil {
		return PromoteCollectionResult{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return PromoteCollectionResult{}, err
	}

	_ = s.RefreshAggregatesAndDefaults(ctx)

	targetDetail, err := s.GetCoserDetail(ctx, targetCoserID)
	if err != nil {
		return PromoteCollectionResult{}, err
	}
	return PromoteCollectionResult{
		TargetCoser:     targetDetail,
		MovedAlbumCount: movedCount,
		SourceCoserID:   col.CoserID,
	}, nil
}

// QueryMediaForZipExport 按选定媒体 ID、指定套图（可选仅精选红心）或指定自定义画册查询待流式打包的原文件条目
func (s *Store) QueryMediaForZipExport(ctx context.Context, albumID *int64, playlistID *int64, mediaIDs []int64, favoritesOnly bool) (string, []ExportMediaEntry, error) {
	cleanIDs := SanitizeExcludeIDs(mediaIDs, 1000)

	var archiveTitle string
	var rows pgx.Rows
	var err error

	switch {
	case len(cleanIDs) > 0:
		archiveTitle = fmt.Sprintf("CosHub_精选打包_%d项", len(cleanIDs))
		if albumID != nil && *albumID > 0 {
			if alb, aErr := s.GetAlbumDetail(ctx, *albumID); aErr == nil {
				archiveTitle = fmt.Sprintf("%s_%s_选定%d项", alb.CoserName, alb.ThemeTitle, len(cleanIDs))
			}
		}
		rows, err = s.pool.Query(ctx, `
SELECT m.id, m.rel_path, m.file_name, a.theme_title, a.issue_code, c.name, COALESCE(sec.name, '')
FROM media_items m
JOIN albums a ON a.id = m.album_id
JOIN cosers c ON c.id = a.coser_id
LEFT JOIN album_sections sec ON sec.id = m.section_id
WHERE m.id = ANY($1)
ORDER BY a.id ASC, COALESCE(sec.sort_order, 0) ASC, m.sort_key ASC, m.id ASC`, cleanIDs)

	case playlistID != nil && *playlistID > 0:
		pl, pErr := s.GetPlaylistByID(ctx, *playlistID)
		if pErr != nil {
			return "", nil, pErr
		}
		archiveTitle = "画册_" + pl.Name
		rows, err = s.pool.Query(ctx, `
SELECT m.id, m.rel_path, m.file_name, a.theme_title, a.issue_code, c.name, COALESCE(sec.name, '')
FROM playlist_media pm
JOIN media_items m ON m.id = pm.media_id
JOIN albums a ON a.id = m.album_id
JOIN cosers c ON c.id = a.coser_id
LEFT JOIN album_sections sec ON sec.id = m.section_id
WHERE pm.playlist_id = $1
ORDER BY pm.added_at DESC, pm.media_id DESC`, *playlistID)

	case albumID != nil && *albumID > 0:
		alb, aErr := s.GetAlbumDetail(ctx, *albumID)
		if aErr != nil {
			return "", nil, aErr
		}
		suffix := ""
		favCond := ""
		if favoritesOnly {
			suffix = "_精选红心"
			favCond = "AND m.is_favorite = TRUE"
		}
		if alb.IssueCode != "" {
			archiveTitle = fmt.Sprintf("%s_%s_%s%s", alb.CoserName, alb.IssueCode, alb.ThemeTitle, suffix)
		} else {
			archiveTitle = fmt.Sprintf("%s_%s%s", alb.CoserName, alb.ThemeTitle, suffix)
		}
		rows, err = s.pool.Query(ctx, fmt.Sprintf(`
SELECT m.id, m.rel_path, m.file_name, a.theme_title, a.issue_code, c.name, COALESCE(sec.name, '')
FROM media_items m
JOIN albums a ON a.id = m.album_id
JOIN cosers c ON c.id = a.coser_id
LEFT JOIN album_sections sec ON sec.id = m.section_id
WHERE m.album_id = $1 %s
ORDER BY COALESCE(sec.sort_order, 0) ASC, m.sort_key ASC, m.id ASC`, favCond), *albumID)

	default:
		return "", nil, fmt.Errorf("请指定待导出的套图、画册或媒体 ID 列表")
	}

	if err != nil {
		return "", nil, err
	}
	defer rows.Close()

	entries := make([]ExportMediaEntry, 0, 64)
	for rows.Next() {
		var e ExportMediaEntry
		if err := rows.Scan(
			&e.MediaID, &e.RelPath, &e.FileName,
			&e.AlbumTitle, &e.IssueCode, &e.CoserName, &e.Section,
		); err != nil {
			return "", nil, err
		}
		entries = append(entries, e)
	}
	return archiveTitle, entries, rows.Err()
}
