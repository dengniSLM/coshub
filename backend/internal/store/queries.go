package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// ErrNotFound 表示查询的目标记录不存在
var ErrNotFound = errors.New("记录不存在")

// GetAlbumDirMtimes 返回全部已有套图的 rel_path -> dir_mtime 映射，用于增量扫描快速比对
func (s *Store) GetAlbumDirMtimes(ctx context.Context) (map[string]time.Time, error) {
	rows, err := s.pool.Query(ctx, `SELECT rel_path, dir_mtime FROM albums WHERE dir_mtime IS NOT NULL`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	res := make(map[string]time.Time)
	for rows.Next() {
		var p string
		var t time.Time
		if err := rows.Scan(&p, &t); err != nil {
			return nil, err
		}
		res[p] = t
	}
	return res, rows.Err()
}

// GetLibraryOverview 获取全库统计概览与最近新增作品
func (s *Store) GetLibraryOverview(ctx context.Context, recentLimit int) (LibraryOverview, error) {
	if recentLimit <= 0 {
		recentLimit = 12
	}
	var ov LibraryOverview
	const statSQL = `
SELECT
    (SELECT COUNT(*) FROM cosers),
    (SELECT COUNT(*) FROM albums),
    (SELECT COUNT(*) FROM media_items WHERE media_type = 'image'),
    (SELECT COUNT(*) FROM media_items WHERE media_type = 'video'),
    (SELECT COUNT(*) FROM archive_packages WHERE status = 'PENDING'),
    (SELECT COUNT(*) FROM junk_files),
    COALESCE((SELECT SUM(total_size_bytes) FROM cosers), 0),
    (SELECT COUNT(*) FROM media_items WHERE thumb_status = 1),
    (SELECT COUNT(*) FROM media_items WHERE thumb_status = 0),
    (SELECT COUNT(*) FROM cosers WHERE is_favorite = TRUE),
    (SELECT COUNT(*) FROM albums WHERE is_favorite = TRUE),
    (SELECT COUNT(*) FROM media_items WHERE is_favorite = TRUE);`

	if err := s.pool.QueryRow(ctx, statSQL).Scan(
		&ov.CoserCount, &ov.AlbumCount, &ov.ImageCount, &ov.VideoCount,
		&ov.ArchiveCount, &ov.JunkCount, &ov.TotalSizeBytes,
		&ov.ThumbReadyCount, &ov.ThumbPendingCount,
		&ov.FavoriteCoserCount, &ov.FavoriteAlbumCount, &ov.FavoriteMediaCount,
	); err != nil {
		return ov, fmt.Errorf("查询媒体库统计失败: %w", err)
	}

	readingStatus := int16(1)
	contRes, err := s.ListAlbums(ctx, AlbumFilter{
		ReadStatus: &readingStatus,
		SortBy:     "last_read",
		Limit:      12,
		Offset:     0,
	})
	if err != nil {
		return ov, err
	}
	ov.ContinueAlbums = contRes.Items

	recentRes, err := s.ListAlbums(ctx, AlbumFilter{
		SortBy: "recent",
		Limit:  recentLimit,
		Offset: 0,
	})
	if err != nil {
		return ov, err
	}
	ov.RecentAlbums = recentRes.Items
	return ov, nil
}

// ListCosers 按条件查询 Coser 列表
func (s *Store) ListCosers(ctx context.Context, f CoserFilter) ([]Coser, error) {
	var conds []string
	var args []any

	if q := strings.TrimSpace(f.Query); q != "" {
		args = append(args, "%"+q+"%")
		conds = append(conds, fmt.Sprintf("(name || ' ' || aliases_text || ' ' || code_prefix || ' ' || dir_name) ILIKE $%d", len(args)))
	}
	if f.FavoriteOnly {
		conds = append(conds, "is_favorite = TRUE")
	}

	whereClause := ""
	if len(conds) > 0 {
		whereClause = "WHERE " + strings.Join(conds, " AND ")
	}

	orderClause := "ORDER BY (CASE WHEN code_prefix = '' THEN 1 ELSE 0 END), LPAD(code_prefix, 8, '0') ASC, name ASC"
	switch f.SortBy {
	case "name":
		orderClause = "ORDER BY name ASC, id ASC"
	case "albums":
		orderClause = "ORDER BY album_count DESC, image_count DESC, name ASC"
	case "images":
		orderClause = "ORDER BY image_count DESC, album_count DESC, name ASC"
	case "size":
		orderClause = "ORDER BY total_size_bytes DESC, name ASC"
	}

	query := fmt.Sprintf(`
SELECT
    id, dir_name, code_prefix, name, aliases, description, avatar_media_id,
    is_favorite, favorite_at, album_count, image_count, video_count, archive_count,
    total_size_bytes, is_manual_override, created_at, updated_at
FROM cosers
%s
%s`, whereClause, orderClause)

	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("查询 cosers 失败: %w", err)
	}
	defer rows.Close()

	items := make([]Coser, 0)
	for rows.Next() {
		var c Coser
		if err := rows.Scan(
			&c.ID, &c.DirName, &c.CodePrefix, &c.Name, &c.Aliases, &c.Description, &c.AvatarMediaID,
			&c.IsFavorite, &c.FavoriteAt, &c.AlbumCount, &c.ImageCount, &c.VideoCount, &c.ArchiveCount,
			&c.TotalSizeBytes, &c.IsManualOverride, &c.CreatedAt, &c.UpdatedAt,
		); err != nil {
			return nil, err
		}
		if c.Aliases == nil {
			c.Aliases = []string{}
		}
		items = append(items, c)
	}
	return items, rows.Err()
}

// GetCoserDetail 查询单个 Coser 详情与下属二级分类列表
func (s *Store) GetCoserDetail(ctx context.Context, id int64) (CoserDetail, error) {
	var d CoserDetail
	const q = `
SELECT
    id, dir_name, code_prefix, name, aliases, description, avatar_media_id,
    is_favorite, favorite_at, album_count, image_count, video_count, archive_count,
    total_size_bytes, is_manual_override, created_at, updated_at
FROM cosers
WHERE id = $1;`

	err := s.pool.QueryRow(ctx, q, id).Scan(
		&d.ID, &d.DirName, &d.CodePrefix, &d.Name, &d.Aliases, &d.Description, &d.AvatarMediaID,
		&d.IsFavorite, &d.FavoriteAt, &d.AlbumCount, &d.ImageCount, &d.VideoCount, &d.ArchiveCount,
		&d.TotalSizeBytes, &d.IsManualOverride, &d.CreatedAt, &d.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return d, ErrNotFound
	}
	if err != nil {
		return d, err
	}
	if d.Aliases == nil {
		d.Aliases = []string{}
	}

	colRows, err := s.pool.Query(ctx, `
SELECT id, coser_id, name, rel_path, sort_order, created_at
FROM collections
WHERE coser_id = $1
ORDER BY sort_order ASC, name ASC`, id)
	if err != nil {
		return d, err
	}
	defer colRows.Close()

	d.Collections = make([]Collection, 0)
	for colRows.Next() {
		var col Collection
		if err := colRows.Scan(&col.ID, &col.CoserID, &col.Name, &col.RelPath, &col.SortOrder, &col.CreatedAt); err != nil {
			return d, err
		}
		d.Collections = append(d.Collections, col)
	}
	return d, colRows.Err()
}

// ListAlbums 按主题关键词、所属 Coser、二级分类、含视频等多维过滤分页查询套图
func (s *Store) ListAlbums(ctx context.Context, f AlbumFilter) (AlbumListResult, error) {
	if f.Limit <= 0 || f.Limit > 200 {
		f.Limit = 48
	}
	if f.Offset < 0 {
		f.Offset = 0
	}

	var conds []string
	var args []any

	if q := strings.TrimSpace(f.Query); q != "" {
		args = append(args, "%"+q+"%")
		idx := len(args)
		conds = append(conds, fmt.Sprintf(
			"((a.theme_title || ' ' || a.issue_code || ' ' || a.raw_dir_name) ILIKE $%d OR (c.name || ' ' || c.aliases_text) ILIKE $%d OR EXISTS (SELECT 1 FROM album_tags at JOIN tags t ON t.id = at.tag_id WHERE at.album_id = a.id AND at.source <> 'rejected' AND t.name ILIKE $%d))",
			idx, idx, idx,
		))
	}
	if f.CoserID != nil {
		args = append(args, *f.CoserID)
		conds = append(conds, fmt.Sprintf("a.coser_id = $%d", len(args)))
	}
	if f.CollectionID != nil {
		args = append(args, *f.CollectionID)
		conds = append(conds, fmt.Sprintf("a.collection_id = $%d", len(args)))
	}
	if f.HasVideo != nil {
		args = append(args, *f.HasVideo)
		conds = append(conds, fmt.Sprintf("a.has_video = $%d", len(args)))
	}
	if f.ReadStatus != nil {
		args = append(args, *f.ReadStatus)
		conds = append(conds, fmt.Sprintf("a.read_status = $%d", len(args)))
	}
	if f.FavoriteOnly {
		conds = append(conds, "a.is_favorite = TRUE")
	}

	whereClause := ""
	if len(conds) > 0 {
		whereClause = "WHERE " + strings.Join(conds, " AND ")
	}

	var total int
	countSQL := fmt.Sprintf(`SELECT COUNT(*) FROM albums a JOIN cosers c ON c.id = a.coser_id %s`, whereClause)
	if err := s.pool.QueryRow(ctx, countSQL, args...).Scan(&total); err != nil {
		return AlbumListResult{}, fmt.Errorf("统计 albums 总数失败: %w", err)
	}

	orderClause := "ORDER BY a.issue_code ASC, a.raw_dir_name ASC, a.id ASC"
	switch f.SortBy {
	case "recent":
		orderClause = "ORDER BY a.created_at DESC, a.id DESC"
	case "last_read":
		orderClause = "ORDER BY a.last_read_at DESC NULLS LAST, a.id DESC"
	case "images":
		orderClause = "ORDER BY a.image_count DESC, a.id DESC"
	case "size":
		orderClause = "ORDER BY a.total_size_bytes DESC, a.id DESC"
	case "issue_desc":
		orderClause = "ORDER BY a.issue_code DESC, a.raw_dir_name DESC, a.id DESC"
	case "random":
		orderClause = "ORDER BY RANDOM()"
	}

	args = append(args, f.Limit, f.Offset)
	limitIdx := len(args) - 1
	offsetIdx := len(args)

	listSQL := fmt.Sprintf(`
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
%s
LIMIT $%d OFFSET $%d`, whereClause, orderClause, limitIdx, offsetIdx)

	rows, err := s.pool.Query(ctx, listSQL, args...)
	if err != nil {
		return AlbumListResult{}, fmt.Errorf("查询 albums 列表失败: %w", err)
	}
	defer rows.Close()

	items := make([]Album, 0)
	for rows.Next() {
		var a Album
		if err := rows.Scan(
			&a.ID, &a.CoserID, &a.CoserName, &a.CollectionID, &a.CollectionName,
			&a.RelPath, &a.RawDirName, &a.IssueCode, &a.ThemeTitle, &a.DeclaredSpec,
			&a.CoverMediaID, &a.ImageCount, &a.VideoCount, &a.TotalSizeBytes, &a.HasVideo,
			&a.IsFavorite, &a.FavoriteAt, &a.ReadStatus, &a.LastReadMediaID, &a.LastReadIndex,
			&a.LastReadAt, &a.DirMtime, &a.IsManualOverride, &a.CreatedAt, &a.UpdatedAt,
		); err != nil {
			return AlbumListResult{}, err
		}
		items = append(items, a)
	}
	if err := rows.Err(); err != nil {
		return AlbumListResult{}, err
	}

	s.attachAlbumPreviewMediaIDs(ctx, items)
	return AlbumListResult{Items: items, Total: total}, nil
}

// GetAlbumDetail 查询套图详情、子分组及按自然排序返回的全量媒体项
func (s *Store) GetAlbumDetail(ctx context.Context, albumID int64) (AlbumDetail, error) {
	var d AlbumDetail
	const albSQL = `
SELECT
    a.id, a.coser_id, c.name, a.collection_id, COALESCE(col.name, ''),
    a.rel_path, a.raw_dir_name, a.issue_code, a.theme_title, a.declared_spec,
    a.cover_media_id, a.image_count, a.video_count, a.total_size_bytes, a.has_video,
    a.is_favorite, a.favorite_at, a.read_status, a.last_read_media_id, a.last_read_index,
    a.last_read_at, a.dir_mtime, a.is_manual_override, a.created_at, a.updated_at
FROM albums a
JOIN cosers c ON c.id = a.coser_id
LEFT JOIN collections col ON col.id = a.collection_id
WHERE a.id = $1;`

	err := s.pool.QueryRow(ctx, albSQL, albumID).Scan(
		&d.ID, &d.CoserID, &d.CoserName, &d.CollectionID, &d.CollectionName,
		&d.RelPath, &d.RawDirName, &d.IssueCode, &d.ThemeTitle, &d.DeclaredSpec,
		&d.CoverMediaID, &d.ImageCount, &d.VideoCount, &d.TotalSizeBytes, &d.HasVideo,
		&d.IsFavorite, &d.FavoriteAt, &d.ReadStatus, &d.LastReadMediaID, &d.LastReadIndex,
		&d.LastReadAt, &d.DirMtime, &d.IsManualOverride, &d.CreatedAt, &d.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return d, ErrNotFound
	}
	if err != nil {
		return d, err
	}

	tagRows, err := s.pool.Query(ctx, `
SELECT t.name, t.category, at.source, at.confidence
FROM album_tags at
JOIN tags t ON t.id = at.tag_id
WHERE at.album_id = $1 AND at.source <> 'rejected'
ORDER BY CASE WHEN at.source = 'manual' THEN 0 ELSE 1 END, at.confidence DESC, t.name ASC`, albumID)
	if err != nil {
		return d, err
	}
	defer tagRows.Close()

	d.Tags = make([]string, 0)
	d.AITags = make([]AlbumTagBadge, 0)
	for tagRows.Next() {
		var badge AlbumTagBadge
		if err := tagRows.Scan(&badge.Name, &badge.Category, &badge.Source, &badge.Confidence); err != nil {
			return d, err
		}
		if badge.Source == "ai" {
			d.AITags = append(d.AITags, badge)
		} else {
			d.Tags = append(d.Tags, badge.Name)
		}
	}
	if err := tagRows.Err(); err != nil {
		return d, err
	}

	secRows, err := s.pool.Query(ctx, `
SELECT id, album_id, name, rel_path, sort_order, media_count
FROM album_sections
WHERE album_id = $1
ORDER BY sort_order ASC, name ASC`, albumID)
	if err != nil {
		return d, err
	}
	defer secRows.Close()

	d.Sections = make([]AlbumSection, 0)
	for secRows.Next() {
		var sec AlbumSection
		if err := secRows.Scan(&sec.ID, &sec.AlbumID, &sec.Name, &sec.RelPath, &sec.SortOrder, &sec.MediaCount); err != nil {
			return d, err
		}
		d.Sections = append(d.Sections, sec)
	}
	if err := secRows.Err(); err != nil {
		return d, err
	}

	mediaRows, err := s.pool.Query(ctx, `
SELECT
    m.id, m.album_id, m.section_id, m.rel_path, m.file_name, m.ext, m.media_type, m.sort_key,
    m.file_size_bytes, m.file_mtime, m.width, m.height, m.dominant_color,
    m.duration_sec, m.video_codec, m.audio_codec, m.needs_transcode, m.last_position_sec,
    m.thumb_status, m.thumb_rel_path, m.is_favorite, m.favorite_at, m.created_at
FROM media_items m
LEFT JOIN album_sections sec ON sec.id = m.section_id
WHERE m.album_id = $1
ORDER BY COALESCE(sec.sort_order, 0) ASC, m.sort_key ASC, m.id ASC`, albumID)
	if err != nil {
		return d, err
	}
	defer mediaRows.Close()

	d.MediaItems = make([]MediaItem, 0)
	for mediaRows.Next() {
		var m MediaItem
		if err := mediaRows.Scan(
			&m.ID, &m.AlbumID, &m.SectionID, &m.RelPath, &m.FileName, &m.Ext, &m.MediaType, &m.SortKey,
			&m.FileSizeBytes, &m.FileMtime, &m.Width, &m.Height, &m.DominantColor,
			&m.DurationSec, &m.VideoCodec, &m.AudioCodec, &m.NeedsTranscode, &m.LastPositionSec,
			&m.ThumbStatus, &m.ThumbRelPath, &m.IsFavorite, &m.FavoriteAt, &m.CreatedAt,
		); err != nil {
			return d, err
		}
		d.MediaItems = append(d.MediaItems, m)
	}
	if err := mediaRows.Err(); err != nil {
		return d, err
	}

	if prev, next, adjErr := s.lookupAdjacentAlbums(ctx, d.CoserID, d.ID); adjErr == nil {
		d.PrevAlbum = prev
		d.NextAlbum = next
	}
	return d, nil
}

// ResolveAdjacentAlbums 在已按期号自然序排好序的同 Coser 套图切片中定位当前套图的前后相邻作品
func ResolveAdjacentAlbums(siblings []AdjacentAlbumSummary, currentAlbumID int64) (prev *AdjacentAlbumSummary, next *AdjacentAlbumSummary) {
	for i := range siblings {
		if siblings[i].ID == currentAlbumID {
			if i > 0 {
				p := siblings[i-1]
				prev = &p
			}
			if i+1 < len(siblings) {
				n := siblings[i+1]
				next = &n
			}
			return prev, next
		}
	}
	return nil, nil
}

func (s *Store) lookupAdjacentAlbums(ctx context.Context, coserID int64, currentAlbumID int64) (*AdjacentAlbumSummary, *AdjacentAlbumSummary, error) {
	if coserID <= 0 || currentAlbumID <= 0 {
		return nil, nil, nil
	}
	rows, err := s.pool.Query(ctx, `
SELECT id, issue_code, theme_title, cover_media_id, image_count, video_count, read_status
FROM albums
WHERE coser_id = $1
ORDER BY issue_code ASC, raw_dir_name ASC, id ASC`, coserID)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()

	siblings := make([]AdjacentAlbumSummary, 0, 16)
	for rows.Next() {
		var item AdjacentAlbumSummary
		if err := rows.Scan(
			&item.ID,
			&item.IssueCode,
			&item.ThemeTitle,
			&item.CoverMediaID,
			&item.ImageCount,
			&item.VideoCount,
			&item.ReadStatus,
		); err != nil {
			return nil, nil, err
		}
		siblings = append(siblings, item)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}

	prev, next := ResolveAdjacentAlbums(siblings, currentAlbumID)
	return prev, next, nil
}

// GetMediaByID 按主键查询单个媒体文件信息
func (s *Store) GetMediaByID(ctx context.Context, mediaID int64) (MediaItem, error) {
	var m MediaItem
	const q = `
SELECT
    id, album_id, section_id, rel_path, file_name, ext, media_type, sort_key,
    file_size_bytes, file_mtime, width, height, dominant_color,
    duration_sec, video_codec, audio_codec, needs_transcode, last_position_sec,
    thumb_status, thumb_rel_path, is_favorite, favorite_at, created_at
FROM media_items
WHERE id = $1;`
	err := s.pool.QueryRow(ctx, q, mediaID).Scan(
		&m.ID, &m.AlbumID, &m.SectionID, &m.RelPath, &m.FileName, &m.Ext, &m.MediaType, &m.SortKey,
		&m.FileSizeBytes, &m.FileMtime, &m.Width, &m.Height, &m.DominantColor,
		&m.DurationSec, &m.VideoCodec, &m.AudioCodec, &m.NeedsTranscode, &m.LastPositionSec,
		&m.ThumbStatus, &m.ThumbRelPath, &m.IsFavorite, &m.FavoriteAt, &m.CreatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return m, ErrNotFound
	}
	return m, err
}

// ListPendingThumbMedia 拉取一批待生成缩略图的媒体项（封面关联项优先处理！）
func (s *Store) ListPendingThumbMedia(ctx context.Context, limit int) ([]MediaItem, error) {
	if limit <= 0 {
		limit = 64
	}
	const q = `
SELECT
    m.id, m.album_id, m.section_id, m.rel_path, m.file_name, m.ext, m.media_type, m.sort_key,
    m.file_size_bytes, m.file_mtime, m.width, m.height, m.dominant_color,
    m.duration_sec, m.video_codec, m.audio_codec, m.needs_transcode, m.last_position_sec,
    m.thumb_status, m.thumb_rel_path, m.is_favorite, m.favorite_at, m.created_at
FROM media_items m
LEFT JOIN albums a ON a.cover_media_id = m.id
WHERE m.thumb_status = 0
ORDER BY (CASE WHEN a.id IS NOT NULL THEN 0 ELSE 1 END), m.id ASC
LIMIT $1;`

	rows, err := s.pool.Query(ctx, q, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := make([]MediaItem, 0, limit)
	for rows.Next() {
		var m MediaItem
		if err := rows.Scan(
			&m.ID, &m.AlbumID, &m.SectionID, &m.RelPath, &m.FileName, &m.Ext, &m.MediaType, &m.SortKey,
			&m.FileSizeBytes, &m.FileMtime, &m.Width, &m.Height, &m.DominantColor,
			&m.DurationSec, &m.VideoCodec, &m.AudioCodec, &m.NeedsTranscode, &m.LastPositionSec,
			&m.ThumbStatus, &m.ThumbRelPath, &m.IsFavorite, &m.FavoriteAt, &m.CreatedAt,
		); err != nil {
			return nil, err
		}
		items = append(items, m)
	}
	return items, rows.Err()
}

// ListArchives 查询未解压归档包列表（可选按 Coser 过滤）
func (s *Store) ListArchives(ctx context.Context, coserID *int64) ([]ArchivePackage, error) {
	var args []any
	whereClause := ""
	if coserID != nil {
		args = append(args, *coserID)
		whereClause = "WHERE ap.coser_id = $1"
	}

	query := fmt.Sprintf(`
SELECT
    ap.id, ap.coser_id, COALESCE(c.name, ''), ap.batch_label, ap.rel_path, ap.file_name,
    ap.volume_paths, ap.detected_format, ap.total_size_bytes, ap.status, ap.error_message,
    ap.extracted_album_id, ap.file_mtime, ap.created_at, ap.updated_at
FROM archive_packages ap
LEFT JOIN cosers c ON c.id = ap.coser_id
%s
ORDER BY ap.batch_label ASC, ap.file_name ASC`, whereClause)

	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := make([]ArchivePackage, 0)
	for rows.Next() {
		var ap ArchivePackage
		if err := rows.Scan(
			&ap.ID, &ap.CoserID, &ap.CoserName, &ap.BatchLabel, &ap.RelPath, &ap.FileName,
			&ap.VolumePaths, &ap.DetectedFormat, &ap.TotalSizeBytes, &ap.Status, &ap.ErrorMessage,
			&ap.ExtractedAlbumID, &ap.FileMtime, &ap.CreatedAt, &ap.UpdatedAt,
		); err != nil {
			return nil, err
		}
		if ap.VolumePaths == nil {
			ap.VolumePaths = []string{}
		}
		items = append(items, ap)
	}
	return items, rows.Err()
}

// ListJunkFiles 查询扫描发现的推广垃圾文件列表
func (s *Store) ListJunkFiles(ctx context.Context) ([]JunkFile, error) {
	rows, err := s.pool.Query(ctx, `
SELECT id, rel_path, file_name, file_size_bytes, matched_rule, discovered_at
FROM junk_files
ORDER BY rel_path ASC`)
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
