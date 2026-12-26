package store

import (
	"context"
	"fmt"
	"strings"
)

// ListVideos 跨套图按关键词、Coser、时长区间、精选状态与排序维度分页查询全库单视频列表
func (s *Store) ListVideos(ctx context.Context, f VideoFilter) (VideoListResult, error) {
	if f.Limit <= 0 || f.Limit > 200 {
		f.Limit = 48
	}
	if f.Offset < 0 {
		f.Offset = 0
	}

	conds := []string{"m.media_type = 'video'"}
	var args []any

	if q := strings.TrimSpace(f.Query); q != "" {
		args = append(args, "%"+q+"%")
		idx := len(args)
		conds = append(conds, fmt.Sprintf(
			"((m.file_name || ' ' || a.theme_title || ' ' || a.issue_code || ' ' || a.raw_dir_name) ILIKE $%d OR (c.name || ' ' || c.aliases_text) ILIKE $%d OR EXISTS (SELECT 1 FROM album_tags at JOIN tags t ON t.id = at.tag_id WHERE at.album_id = a.id AND at.source <> 'rejected' AND t.name ILIKE $%d))",
			idx, idx, idx,
		))
	}
	if f.CoserID != nil && *f.CoserID > 0 {
		args = append(args, *f.CoserID)
		conds = append(conds, fmt.Sprintf("a.coser_id = $%d", len(args)))
	}
	if f.FavoriteOnly {
		conds = append(conds, "m.is_favorite = TRUE")
	}

	switch strings.ToLower(strings.TrimSpace(f.DurationBucket)) {
	case "short":
		conds = append(conds, "m.duration_sec > 0 AND m.duration_sec < 60")
	case "medium":
		conds = append(conds, "m.duration_sec >= 60 AND m.duration_sec <= 300")
	case "long":
		conds = append(conds, "m.duration_sec > 300")
	}

	whereClause := "WHERE " + strings.Join(conds, " AND ")

	var total int
	countSQL := fmt.Sprintf(`
SELECT COUNT(*)
FROM media_items m
JOIN albums a ON a.id = m.album_id
JOIN cosers c ON c.id = a.coser_id
%s`, whereClause)
	if err := s.pool.QueryRow(ctx, countSQL, args...).Scan(&total); err != nil {
		return VideoListResult{}, fmt.Errorf("统计视频总数失败: %w", err)
	}

	orderClause := "ORDER BY m.created_at DESC, m.id DESC"
	switch f.SortBy {
	case "duration":
		orderClause = "ORDER BY m.duration_sec DESC NULLS LAST, m.id DESC"
	case "size":
		orderClause = "ORDER BY m.file_size_bytes DESC, m.id DESC"
	case "last_played":
		orderClause = "ORDER BY (CASE WHEN m.last_position_sec > 0 THEN 0 ELSE 1 END) ASC, a.last_read_at DESC NULLS LAST, m.id DESC"
	case "random":
		orderClause = "ORDER BY RANDOM()"
	}

	args = append(args, f.Limit, f.Offset)
	limitIdx := len(args) - 1
	offsetIdx := len(args)

	listSQL := fmt.Sprintf(`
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
%s
LIMIT $%d OFFSET $%d`, whereClause, orderClause, limitIdx, offsetIdx)

	rows, err := s.pool.Query(ctx, listSQL, args...)
	if err != nil {
		return VideoListResult{}, fmt.Errorf("查询视频列表失败: %w", err)
	}
	defer rows.Close()

	items := make([]MediaWithContext, 0, f.Limit)
	for rows.Next() {
		var item MediaWithContext
		if err := rows.Scan(
			&item.ID, &item.AlbumID, &item.SectionID, &item.RelPath, &item.FileName, &item.Ext, &item.MediaType, &item.SortKey,
			&item.FileSizeBytes, &item.FileMtime, &item.Width, &item.Height, &item.DominantColor,
			&item.DurationSec, &item.VideoCodec, &item.AudioCodec, &item.NeedsTranscode, &item.LastPositionSec,
			&item.ThumbStatus, &item.ThumbRelPath, &item.IsFavorite, &item.FavoriteAt, &item.CreatedAt,
			&item.AlbumTitle, &item.IssueCode, &item.CoserID, &item.CoserName,
		); err != nil {
			return VideoListResult{}, err
		}
		items = append(items, item)
	}

	return VideoListResult{Items: items, Total: total}, rows.Err()
}
