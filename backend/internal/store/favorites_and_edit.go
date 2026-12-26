package store

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
)

// SetCoserFavorite 切换或显式设置 Coser 收藏状态
func (s *Store) SetCoserFavorite(ctx context.Context, coserID int64, fav *bool) (bool, error) {
	return s.toggleEntityFavorite(ctx, "cosers", coserID, fav)
}

// SetAlbumFavorite 切换或显式设置作品套图收藏状态
func (s *Store) SetAlbumFavorite(ctx context.Context, albumID int64, fav *bool) (bool, error) {
	return s.toggleEntityFavorite(ctx, "albums", albumID, fav)
}

// SetMediaFavorite 切换或显式设置单张图片或单个视频收藏状态
func (s *Store) SetMediaFavorite(ctx context.Context, mediaID int64, fav *bool) (bool, error) {
	return s.toggleEntityFavorite(ctx, "media_items", mediaID, fav)
}

func (s *Store) toggleEntityFavorite(ctx context.Context, table string, id int64, fav *bool) (bool, error) {
	switch table {
	case "cosers", "albums", "media_items":
	default:
		return false, fmt.Errorf("不支持的收藏目标表: %s", table)
	}

	var q string
	var args []any
	if fav == nil {
		q = fmt.Sprintf(`
UPDATE %s
SET is_favorite = NOT is_favorite,
    favorite_at = CASE WHEN NOT is_favorite THEN NOW() ELSE NULL END
WHERE id = $1
RETURNING is_favorite;`, table)
		args = []any{id}
	} else {
		q = fmt.Sprintf(`
UPDATE %s
SET is_favorite = $2,
    favorite_at = CASE WHEN $2 THEN COALESCE(favorite_at, NOW()) ELSE NULL END
WHERE id = $1
RETURNING is_favorite;`, table)
		args = []any{id, *fav}
	}

	var newState bool
	err := s.pool.QueryRow(ctx, q, args...).Scan(&newState)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, ErrNotFound
	}
	return newState, err
}

// ListFavoriteMedia 分页查询「单张精选墙」全部已收藏的单图与视频，并附带原套图与 Coser 溯源上下文
func (s *Store) ListFavoriteMedia(ctx context.Context, f FavoriteMediaFilter) (FavoriteMediaListResult, error) {
	if f.Limit <= 0 || f.Limit > 200 {
		f.Limit = 60
	}
	if f.Offset < 0 {
		f.Offset = 0
	}

	conds := []string{"m.is_favorite = TRUE"}
	var args []any

	if f.CoserID != nil {
		args = append(args, *f.CoserID)
		conds = append(conds, fmt.Sprintf("a.coser_id = $%d", len(args)))
	}
	if mt := strings.TrimSpace(f.MediaType); mt == "image" || mt == "video" {
		args = append(args, mt)
		conds = append(conds, fmt.Sprintf("m.media_type = $%d", len(args)))
	}

	whereClause := "WHERE " + strings.Join(conds, " AND ")

	var total int
	countSQL := fmt.Sprintf(`
SELECT COUNT(*)
FROM media_items m
JOIN albums a ON a.id = m.album_id
%s`, whereClause)
	if err := s.pool.QueryRow(ctx, countSQL, args...).Scan(&total); err != nil {
		return FavoriteMediaListResult{}, err
	}

	orderClause := "ORDER BY m.favorite_at DESC NULLS LAST, m.id DESC"
	if f.SortBy == "random" {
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
		return FavoriteMediaListResult{}, err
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
			return FavoriteMediaListResult{}, err
		}
		items = append(items, item)
	}

	return FavoriteMediaListResult{Items: items, Total: total}, rows.Err()
}

// PatchCoser 手工微调 Coser 信息（姓名、别名、描述、指定头像），自动开启 is_manual_override 保护
func (s *Store) PatchCoser(ctx context.Context, coserID int64, in PatchCoserInput) (CoserDetail, error) {
	current, err := s.GetCoserDetail(ctx, coserID)
	if err != nil {
		return CoserDetail{}, err
	}

	name := current.Name
	aliases := current.Aliases
	desc := current.Description
	avatarID := current.AvatarMediaID
	manual := current.IsManualOverride

	if in.Name != nil {
		trimmed := strings.TrimSpace(*in.Name)
		if trimmed == "" {
			return CoserDetail{}, fmt.Errorf("Coser 名称不能为空")
		}
		name = trimmed
		manual = true
	}
	if in.Aliases != nil {
		cleaned := make([]string, 0, len(*in.Aliases))
		seen := make(map[string]struct{})
		for _, a := range *in.Aliases {
			t := strings.TrimSpace(a)
			if t == "" {
				continue
			}
			low := strings.ToLower(t)
			if _, dup := seen[low]; !dup {
				seen[low] = struct{}{}
				cleaned = append(cleaned, t)
			}
		}
		aliases = cleaned
		manual = true
	}
	if in.Description != nil {
		desc = strings.TrimSpace(*in.Description)
		manual = true
	}
	if in.AvatarMediaID != nil {
		if *in.AvatarMediaID <= 0 {
			avatarID = nil
		} else {
			if _, err := s.GetMediaByID(ctx, *in.AvatarMediaID); err != nil {
				return CoserDetail{}, fmt.Errorf("指定的头像媒体不存在: %w", err)
			}
			val := *in.AvatarMediaID
			avatarID = &val
		}
	}

	aliasesText := strings.Join(aliases, " ")
	const q = `
UPDATE cosers
SET name               = $2,
    aliases            = $3,
    aliases_text       = $4,
    description        = $5,
    avatar_media_id    = $6,
    is_manual_override = $7,
    updated_at         = NOW()
WHERE id = $1;`

	if _, err := s.pool.Exec(ctx, q, coserID, name, aliases, aliasesText, desc, avatarID, manual); err != nil {
		return CoserDetail{}, err
	}
	return s.GetCoserDetail(ctx, coserID)
}

// PatchAlbum 手工微调作品套图信息（主题、期号、所属 Coser、封面及自定义标签），开启 is_manual_override 保护
func (s *Store) PatchAlbum(ctx context.Context, albumID int64, in PatchAlbumInput) (AlbumDetail, error) {
	current, err := s.GetAlbumDetail(ctx, albumID)
	if err != nil {
		return AlbumDetail{}, err
	}

	theme := current.ThemeTitle
	issue := current.IssueCode
	coserID := current.CoserID
	coverID := current.CoverMediaID
	manual := current.IsManualOverride
	coserChanged := false

	if in.ThemeTitle != nil {
		trimmed := strings.TrimSpace(*in.ThemeTitle)
		if trimmed == "" {
			return AlbumDetail{}, fmt.Errorf("作品主题名不能为空")
		}
		theme = trimmed
		manual = true
	}
	if in.IssueCode != nil {
		issue = strings.TrimSpace(*in.IssueCode)
		manual = true
	}
	if in.CoserID != nil && *in.CoserID > 0 && *in.CoserID != current.CoserID {
		if _, err := s.GetCoserDetail(ctx, *in.CoserID); err != nil {
			return AlbumDetail{}, fmt.Errorf("目标 Coser 不存在: %w", err)
		}
		coserID = *in.CoserID
		manual = true
		coserChanged = true
	}
	if in.CoverMediaID != nil {
		if *in.CoverMediaID <= 0 {
			coverID = nil
		} else {
			if _, err := s.GetMediaByID(ctx, *in.CoverMediaID); err != nil {
				return AlbumDetail{}, fmt.Errorf("指定的封面媒体不存在: %w", err)
			}
			val := *in.CoverMediaID
			coverID = &val
		}
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return AlbumDetail{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	const updSQL = `
UPDATE albums
SET theme_title        = $2,
    issue_code         = $3,
    coser_id           = $4,
    collection_id      = CASE WHEN $7 THEN NULL ELSE collection_id END,
    cover_media_id     = $5,
    is_manual_override = $6,
    updated_at         = NOW()
WHERE id = $1;`
	if _, err := tx.Exec(ctx, updSQL, albumID, theme, issue, coserID, coverID, manual, coserChanged); err != nil {
		return AlbumDetail{}, err
	}

	if in.Tags != nil {
		// 仅重置用户手工标签 (source = 'manual')，完整保留离线 AI 自动标签与已拉黑误标词记录
		if _, err := tx.Exec(ctx, `DELETE FROM album_tags WHERE album_id = $1 AND source = 'manual'`, albumID); err != nil {
			return AlbumDetail{}, err
		}
		seen := make(map[string]struct{})
		for _, rawTag := range *in.Tags {
			tag := strings.TrimSpace(rawTag)
			if tag == "" {
				continue
			}
			low := strings.ToLower(tag)
			if _, dup := seen[low]; dup {
				continue
			}
			seen[low] = struct{}{}

			var tagID int64
			if err := tx.QueryRow(ctx, `
INSERT INTO tags (name)
VALUES ($1)
ON CONFLICT (name) DO UPDATE SET name = EXCLUDED.name
RETURNING id`, tag).Scan(&tagID); err != nil {
				return AlbumDetail{}, err
			}
			// 若该标签此前是 AI 标签或曾被剔除，用户手工填入时直接晋升为永久 manual 标签
			if _, err := tx.Exec(ctx, `
INSERT INTO album_tags (album_id, tag_id, source, confidence)
VALUES ($1, $2, 'manual', 1.0)
ON CONFLICT (album_id, tag_id) DO UPDATE
SET source = 'manual', confidence = 1.0`, albumID, tagID); err != nil {
				return AlbumDetail{}, err
			}
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return AlbumDetail{}, err
	}

	if coserChanged {
		_ = s.RefreshAggregatesAndDefaults(ctx)
	}
	return s.GetAlbumDetail(ctx, albumID)
}
