package store

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
)

// UpdateAlbumProgress 更新套图阅读进度与已读状态（当重置为 0 未读时自动清空进度字段）
func (s *Store) UpdateAlbumProgress(ctx context.Context, albumID int64, in AlbumProgressInput) error {
	status := in.ReadStatus
	if status < 0 || status > 2 {
		status = 1
	}
	idx := in.LastReadIndex
	if idx < 0 {
		idx = 0
	}

	if status == 0 {
		tag, err := s.pool.Exec(ctx, `
UPDATE albums
SET read_status        = 0,
    last_read_media_id = NULL,
    last_read_index    = 0,
    last_read_at       = NULL
WHERE id = $1`, albumID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		return nil
	}

	tag, err := s.pool.Exec(ctx, `
UPDATE albums
SET read_status        = $2,
    last_read_media_id = COALESCE($3, last_read_media_id),
    last_read_index    = $4,
    last_read_at       = NOW()
WHERE id = $1`, albumID, status, in.LastReadMediaID, idx)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// UpdateMediaProgress 记录视频播放秒数进度，并激活所属套图的最近浏览时间
func (s *Store) UpdateMediaProgress(ctx context.Context, mediaID int64, positionSec float64) error {
	if positionSec < 0 {
		positionSec = 0
	}

	var albumID int64
	err := s.pool.QueryRow(ctx, `
UPDATE media_items
SET last_position_sec = $2
WHERE id = $1
RETURNING album_id`, mediaID, positionSec).Scan(&albumID)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}

	_, _ = s.pool.Exec(ctx, `
UPDATE albums
SET last_read_at       = NOW(),
    last_read_media_id = $2,
    read_status        = CASE WHEN read_status = 0 THEN 1 ELSE read_status END
WHERE id = $1`, albumID, mediaID)
	return nil
}

// GetRandomAlbum 按过滤条件随机抽取一套作品
func (s *Store) GetRandomAlbum(ctx context.Context, f RandomAlbumFilter) (Album, error) {
	var conds []string
	var args []any

	if f.UnreadOnly {
		conds = append(conds, "a.read_status = 0")
	}
	if f.HasVideo != nil {
		args = append(args, *f.HasVideo)
		conds = append(conds, fmt.Sprintf("a.has_video = $%d", len(args)))
	}
	if f.CoserID != nil && *f.CoserID > 0 {
		args = append(args, *f.CoserID)
		conds = append(conds, fmt.Sprintf("a.coser_id = $%d", len(args)))
	}

	whereClause := ""
	if len(conds) > 0 {
		whereClause = "WHERE " + strings.Join(conds, " AND ")
	}

	q := fmt.Sprintf(`
SELECT
    a.id, a.coser_id, c.name, a.collection_id, COALESCE(col.name, ''),
    a.rel_path, a.raw_dir_name, a.issue_code, a.theme_title, a.declared_spec,
    a.cover_media_id, a.image_count, a.video_count, a.total_size_bytes, a.has_video,
    a.is_favorite, a.favorite_at, a.read_status, a.last_read_media_id, a.last_read_index,
    a.last_read_at, a.dir_mtime, a.is_manual_override, a.created_at, a.updated_at
FROM albums a
JOIN cosers c ON c.id = a.coser_id
LEFT JOIN collections col ON col.id = a.collection_id
%s
ORDER BY RANDOM()
LIMIT 1`, whereClause)

	var a Album
	err := s.pool.QueryRow(ctx, q, args...).Scan(
		&a.ID, &a.CoserID, &a.CoserName, &a.CollectionID, &a.CollectionName,
		&a.RelPath, &a.RawDirName, &a.IssueCode, &a.ThemeTitle, &a.DeclaredSpec,
		&a.CoverMediaID, &a.ImageCount, &a.VideoCount, &a.TotalSizeBytes, &a.HasVideo,
		&a.IsFavorite, &a.FavoriteAt, &a.ReadStatus, &a.LastReadMediaID, &a.LastReadIndex,
		&a.LastReadAt, &a.DirMtime, &a.IsManualOverride, &a.CreatedAt, &a.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return Album{}, ErrNotFound
	}
	return a, err
}

// SanitizeExcludeIDs 过滤去重并截断待排除的媒体 ID 列表（仅保留正整数，上限 maxCount）
func SanitizeExcludeIDs(raw []int64, maxCount int) []int64 {
	if len(raw) == 0 || maxCount <= 0 {
		return nil
	}
	seen := make(map[int64]struct{}, min(len(raw), maxCount))
	out := make([]int64, 0, min(len(raw), maxCount))
	for _, id := range raw {
		if id <= 0 {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
		if len(out) >= maxCount {
			break
		}
	}
	return out
}

// GetRandomMedia 随机抽取单张图片/视频列表（优先返回缩略图已就绪条目；支持 excludeIDs 排除当前会话已看条目，池耗尽时自动回退）
func (s *Store) GetRandomMedia(ctx context.Context, limit int, mediaType string, excludeIDs ...int64) ([]MediaWithContext, error) {
	if limit <= 0 || limit > 60 {
		limit = 18
	}

	cleanExcludes := SanitizeExcludeIDs(excludeIDs, 500)
	items, err := s.queryRandomMediaOnce(ctx, limit, mediaType, cleanExcludes)
	if err != nil {
		return nil, err
	}
	// 若因库内总量小于排除列表导致本轮为空，自动清空排除约束回退抽取一轮，保障无限流不断流
	if len(items) == 0 && len(cleanExcludes) > 0 {
		return s.queryRandomMediaOnce(ctx, limit, mediaType, nil)
	}
	return items, nil
}

func (s *Store) queryRandomMediaOnce(ctx context.Context, limit int, mediaType string, excludeIDs []int64) ([]MediaWithContext, error) {
	var conds []string
	var args []any
	if mt := strings.TrimSpace(mediaType); mt == "image" || mt == "video" {
		args = append(args, mt)
		conds = append(conds, fmt.Sprintf("m.media_type = $%d", len(args)))
	}
	if len(excludeIDs) > 0 {
		args = append(args, excludeIDs)
		conds = append(conds, fmt.Sprintf("NOT (m.id = ANY($%d))", len(args)))
	}

	whereClause := ""
	if len(conds) > 0 {
		whereClause = "WHERE " + strings.Join(conds, " AND ")
	}

	args = append(args, limit)
	limitIdx := len(args)

	q := fmt.Sprintf(`
SELECT
    m.id, m.album_id, m.section_id, m.rel_path, m.file_name, m.ext, m.media_type, m.sort_key,
    m.file_size_bytes, m.file_mtime, m.width, m.height, m.dominant_color,
    m.duration_sec, m.video_codec, m.audio_codec, m.needs_transcode, m.last_position_sec,
    m.thumb_status, m.thumb_rel_path, m.is_favorite, m.favorite_at, m.created_at,
    a.theme_title, a.issue_code, c.id, c.name
FROM media_items m
JOIN albums a ON a.id = m.album_id
JOIN cosers c ON c.id = a.coser_id
%s
ORDER BY (CASE WHEN m.thumb_status = 1 THEN 0 ELSE 1 END), RANDOM()
LIMIT $%d`, whereClause, limitIdx)

	rows, err := s.pool.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := make([]MediaWithContext, 0, limit)
	for rows.Next() {
		var item MediaWithContext
		if err := rows.Scan(
			&item.ID, &item.AlbumID, &item.SectionID, &item.RelPath, &item.FileName, &item.Ext, &item.MediaType, &item.SortKey,
			&item.FileSizeBytes, &item.FileMtime, &item.Width, &item.Height, &item.DominantColor,
			&item.DurationSec, &item.VideoCodec, &item.AudioCodec, &item.NeedsTranscode, &item.LastPositionSec,
			&item.ThumbStatus, &item.ThumbRelPath, &item.IsFavorite, &item.FavoriteAt, &item.CreatedAt,
			&item.AlbumTitle, &item.IssueCode, &item.CoserID, &item.CoserName,
		); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

// GetJunkFilesForCleanup 按指定 ID 集合或全量读取待清理的推广垃圾文件记录
func (s *Store) GetJunkFilesForCleanup(ctx context.Context, ids []int64, all bool) ([]JunkFile, error) {
	var rows pgx.Rows
	var err error
	if all {
		rows, err = s.pool.Query(ctx, `
SELECT id, rel_path, file_name, file_size_bytes, matched_rule, discovered_at
FROM junk_files
ORDER BY id ASC`)
	} else {
		if len(ids) == 0 {
			return []JunkFile{}, nil
		}
		rows, err = s.pool.Query(ctx, `
SELECT id, rel_path, file_name, file_size_bytes, matched_rule, discovered_at
FROM junk_files
WHERE id = ANY($1)
ORDER BY id ASC`, ids)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := make([]JunkFile, 0)
	for rows.Next() {
		var jf JunkFile
		if err := rows.Scan(&jf.ID, &jf.RelPath, &jf.FileName, &jf.FileSizeBytes, &jf.MatchedRule, &jf.DiscoveredAt); err != nil {
			return nil, err
		}
		items = append(items, jf)
	}
	return items, rows.Err()
}

// DeleteJunkRecordsByIDs 从数据库删除已物理清理完毕的垃圾文件记录
func (s *Store) DeleteJunkRecordsByIDs(ctx context.Context, ids []int64) error {
	if len(ids) == 0 {
		return nil
	}
	_, err := s.pool.Exec(ctx, `DELETE FROM junk_files WHERE id = ANY($1)`, ids)
	return err
}
