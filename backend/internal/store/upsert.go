package store

import (
	"context"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
)

// UpsertCoser 幂等插入或更新 Coser，当 is_manual_override 为 true 时保留用户手工编辑的名称、别名与编号
func (s *Store) UpsertCoser(ctx context.Context, in UpsertCoserInput) (int64, error) {
	aliases := in.Aliases
	if aliases == nil {
		aliases = []string{}
	}
	aliasesText := strings.Join(aliases, " ")

	const q = `
INSERT INTO cosers (dir_name, code_prefix, name, aliases, aliases_text, updated_at)
VALUES ($1, $2, $3, $4, $5, NOW())
ON CONFLICT (dir_name) DO UPDATE SET
    code_prefix  = CASE WHEN cosers.is_manual_override THEN cosers.code_prefix ELSE EXCLUDED.code_prefix END,
    name         = CASE WHEN cosers.is_manual_override THEN cosers.name ELSE EXCLUDED.name END,
    aliases      = CASE WHEN cosers.is_manual_override THEN cosers.aliases ELSE EXCLUDED.aliases END,
    aliases_text = CASE WHEN cosers.is_manual_override THEN cosers.aliases_text ELSE EXCLUDED.aliases_text END,
    updated_at   = NOW()
RETURNING id;`

	var id int64
	if err := s.pool.QueryRow(ctx, q, in.DirName, in.CodePrefix, in.Name, aliases, aliasesText).Scan(&id); err != nil {
		return 0, fmt.Errorf("upsert coser (%s) 失败: %w", in.DirName, err)
	}
	return id, nil
}

// UpsertCollection 幂等插入或更新二级分类夹
func (s *Store) UpsertCollection(ctx context.Context, in UpsertCollectionInput) (int64, error) {
	const q = `
INSERT INTO collections (coser_id, name, rel_path, sort_order)
VALUES ($1, $2, $3, $4)
ON CONFLICT (rel_path) DO UPDATE SET
    coser_id   = EXCLUDED.coser_id,
    name       = EXCLUDED.name,
    sort_order = EXCLUDED.sort_order
RETURNING id;`

	var id int64
	if err := s.pool.QueryRow(ctx, q, in.CoserID, in.Name, in.RelPath, in.SortOrder).Scan(&id); err != nil {
		return 0, fmt.Errorf("upsert collection (%s) 失败: %w", in.RelPath, err)
	}
	return id, nil
}

// UpsertAlbum 幂等插入或更新作品套图，当 is_manual_override 为 true 时保留手工编辑的归属、期号与主题名
func (s *Store) UpsertAlbum(ctx context.Context, in UpsertAlbumInput) (int64, error) {
	const q = `
INSERT INTO albums (coser_id, collection_id, rel_path, raw_dir_name, issue_code, theme_title, declared_spec, dir_mtime, updated_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, NOW())
ON CONFLICT (rel_path) DO UPDATE SET
    coser_id      = CASE WHEN albums.is_manual_override THEN albums.coser_id ELSE EXCLUDED.coser_id END,
    collection_id = CASE WHEN albums.is_manual_override THEN albums.collection_id ELSE EXCLUDED.collection_id END,
    raw_dir_name  = EXCLUDED.raw_dir_name,
    issue_code    = CASE WHEN albums.is_manual_override THEN albums.issue_code ELSE EXCLUDED.issue_code END,
    theme_title   = CASE WHEN albums.is_manual_override THEN albums.theme_title ELSE EXCLUDED.theme_title END,
    declared_spec = EXCLUDED.declared_spec,
    dir_mtime     = EXCLUDED.dir_mtime,
    updated_at    = NOW()
RETURNING id;`

	var id int64
	if err := s.pool.QueryRow(ctx, q,
		in.CoserID, in.CollectionID, in.RelPath, in.RawDirName,
		in.IssueCode, in.ThemeTitle, in.DeclaredSpec, in.DirMtime,
	).Scan(&id); err != nil {
		return 0, fmt.Errorf("upsert album (%s) 失败: %w", in.RelPath, err)
	}
	return id, nil
}

// UpsertAlbumSection 幂等插入或更新套图内部子分组
func (s *Store) UpsertAlbumSection(ctx context.Context, in UpsertSectionInput) (int64, error) {
	const q = `
INSERT INTO album_sections (album_id, name, rel_path, sort_order)
VALUES ($1, $2, $3, $4)
ON CONFLICT (rel_path) DO UPDATE SET
    album_id   = EXCLUDED.album_id,
    name       = EXCLUDED.name,
    sort_order = EXCLUDED.sort_order
RETURNING id;`

	var id int64
	if err := s.pool.QueryRow(ctx, q, in.AlbumID, in.Name, in.RelPath, in.SortOrder).Scan(&id); err != nil {
		return 0, fmt.Errorf("upsert album section (%s) 失败: %w", in.RelPath, err)
	}
	return id, nil
}

// SyncAlbumMediaItems 在单个事务中批量 Upsert 该套图下全部媒体项，并清理磁盘上已移除的记录
func (s *Store) SyncAlbumMediaItems(ctx context.Context, albumID int64, items []UpsertMediaInput) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("开启同步媒体事务失败: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	const upsertSQL = `
INSERT INTO media_items (
    album_id, section_id, rel_path, file_name, ext, media_type, sort_key, file_size_bytes, file_mtime
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
ON CONFLICT (rel_path) DO UPDATE SET
    album_id        = EXCLUDED.album_id,
    section_id      = EXCLUDED.section_id,
    file_name       = EXCLUDED.file_name,
    ext             = EXCLUDED.ext,
    media_type      = EXCLUDED.media_type,
    sort_key        = EXCLUDED.sort_key,
    thumb_status    = CASE
        WHEN media_items.file_size_bytes = EXCLUDED.file_size_bytes
         AND media_items.file_mtime IS NOT DISTINCT FROM EXCLUDED.file_mtime
        THEN media_items.thumb_status
        ELSE 0
    END,
    file_size_bytes = EXCLUDED.file_size_bytes,
    file_mtime      = EXCLUDED.file_mtime;`

	batch := &pgx.Batch{}
	keepPaths := make([]string, 0, len(items))
	for _, item := range items {
		keepPaths = append(keepPaths, item.RelPath)
		batch.Queue(upsertSQL,
			albumID, item.SectionID, item.RelPath, item.FileName,
			item.Ext, item.MediaType, item.SortKey, item.FileSizeBytes, item.FileMtime,
		)
	}

	if len(items) > 0 {
		br := tx.SendBatch(ctx, batch)
		for range items {
			if _, err := br.Exec(); err != nil {
				_ = br.Close()
				return fmt.Errorf("批量 upsert 媒体项失败: %w", err)
			}
		}
		if err := br.Close(); err != nil {
			return fmt.Errorf("关闭媒体项 batch 失败: %w", err)
		}
		if _, err := tx.Exec(ctx, `DELETE FROM media_items WHERE album_id = $1 AND NOT (rel_path = ANY($2))`, albumID, keepPaths); err != nil {
			return fmt.Errorf("清理已移除媒体项失败: %w", err)
		}
	} else {
		if _, err := tx.Exec(ctx, `DELETE FROM media_items WHERE album_id = $1`, albumID); err != nil {
			return fmt.Errorf("清空套图媒体项失败: %w", err)
		}
	}

	// 同步清理该套图下已无媒体关联的孤儿子分组
	if _, err := tx.Exec(ctx, `
DELETE FROM album_sections s
WHERE s.album_id = $1
  AND NOT EXISTS (SELECT 1 FROM media_items m WHERE m.section_id = s.id)`, albumID); err != nil {
		return fmt.Errorf("清理孤儿子分组失败: %w", err)
	}

	return tx.Commit(ctx)
}

// UpsertArchivePackage 幂等记录未解压归档包
func (s *Store) UpsertArchivePackage(ctx context.Context, in UpsertArchiveInput) (int64, error) {
	volPaths := in.VolumePaths
	if volPaths == nil {
		volPaths = []string{in.RelPath}
	}
	const q = `
INSERT INTO archive_packages (
    coser_id, batch_label, rel_path, file_name, volume_paths, detected_format, total_size_bytes, file_mtime, updated_at
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, NOW())
ON CONFLICT (rel_path) DO UPDATE SET
    coser_id         = EXCLUDED.coser_id,
    batch_label      = EXCLUDED.batch_label,
    file_name        = EXCLUDED.file_name,
    volume_paths     = EXCLUDED.volume_paths,
    detected_format  = EXCLUDED.detected_format,
    total_size_bytes = EXCLUDED.total_size_bytes,
    file_mtime       = EXCLUDED.file_mtime,
    updated_at       = NOW()
RETURNING id;`

	var id int64
	if err := s.pool.QueryRow(ctx, q,
		in.CoserID, in.BatchLabel, in.RelPath, in.FileName,
		volPaths, in.DetectedFormat, in.TotalSizeBytes, in.FileMtime,
	).Scan(&id); err != nil {
		return 0, fmt.Errorf("upsert archive (%s) 失败: %w", in.RelPath, err)
	}
	return id, nil
}

// UpsertJunkFile 幂等记录推广垃圾文件
func (s *Store) UpsertJunkFile(ctx context.Context, in UpsertJunkInput) error {
	const q = `
INSERT INTO junk_files (rel_path, file_name, file_size_bytes, matched_rule)
VALUES ($1, $2, $3, $4)
ON CONFLICT (rel_path) DO UPDATE SET
    file_name       = EXCLUDED.file_name,
    file_size_bytes = EXCLUDED.file_size_bytes,
    matched_rule    = EXCLUDED.matched_rule;`
	_, err := s.pool.Exec(ctx, q, in.RelPath, in.FileName, in.FileSizeBytes, in.MatchedRule)
	return err
}

// PruneMissingRecords 在全量扫描结束时移除磁盘上已不存在的套图、归档、垃圾文件与空 Coser
func (s *Store) PruneMissingRecords(ctx context.Context, albumPaths, archivePaths, junkPaths, coserDirs []string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx, `DELETE FROM albums WHERE NOT (rel_path = ANY($1))`, nonNullSlice(albumPaths)); err != nil {
		return fmt.Errorf("清理失效 albums 失败: %w", err)
	}
	if _, err := tx.Exec(ctx, `DELETE FROM archive_packages WHERE NOT (rel_path = ANY($1))`, nonNullSlice(archivePaths)); err != nil {
		return fmt.Errorf("清理失效 archives 失败: %w", err)
	}
	if _, err := tx.Exec(ctx, `DELETE FROM junk_files WHERE NOT (rel_path = ANY($1))`, nonNullSlice(junkPaths)); err != nil {
		return fmt.Errorf("清理失效 junk_files 失败: %w", err)
	}
	if _, err := tx.Exec(ctx, `DELETE FROM collections c WHERE NOT EXISTS (SELECT 1 FROM albums a WHERE a.collection_id = c.id)`); err != nil {
		return fmt.Errorf("清理空 collections 失败: %w", err)
	}
	if _, err := tx.Exec(ctx, `
DELETE FROM cosers c
WHERE NOT (c.dir_name = ANY($1))
  AND NOT EXISTS (SELECT 1 FROM albums a WHERE a.coser_id = c.id)
  AND NOT EXISTS (SELECT 1 FROM archive_packages ap WHERE ap.coser_id = c.id)`, nonNullSlice(coserDirs)); err != nil {
		return fmt.Errorf("清理失效 cosers 失败: %w", err)
	}

	return tx.Commit(ctx)
}

// RefreshAggregatesAndDefaults 批量重算所有子分组、套图、Coser 的统计数字，并自动补全缺失封面与头像
func (s *Store) RefreshAggregatesAndDefaults(ctx context.Context) error {
	queries := []string{
		// 1. 更新子分组媒体计数
		`UPDATE album_sections s
		 SET media_count = COALESCE((SELECT COUNT(*) FROM media_items m WHERE m.section_id = s.id), 0);`,

		// 2. 更新套图统计与自动默认封面（若当前无封面或原封面已失效，优先选排在最前的图片，否则选视频）
		`WITH stats AS (
			SELECT
				album_id,
				COUNT(*) FILTER (WHERE media_type = 'image') AS img_cnt,
				COUNT(*) FILTER (WHERE media_type = 'video') AS vid_cnt,
				COALESCE(SUM(file_size_bytes), 0) AS total_bytes
			FROM media_items
			GROUP BY album_id
		)
		UPDATE albums a
		SET
			image_count      = COALESCE(st.img_cnt, 0),
			video_count      = COALESCE(st.vid_cnt, 0),
			total_size_bytes = COALESCE(st.total_bytes, 0),
			has_video        = COALESCE(st.vid_cnt, 0) > 0,
			cover_media_id   = CASE
				WHEN a.cover_media_id IS NOT NULL
				 AND EXISTS (SELECT 1 FROM media_items m WHERE m.id = a.cover_media_id)
				THEN a.cover_media_id
				ELSE (
					SELECT m.id
					FROM media_items m
					LEFT JOIN album_sections sec ON sec.id = m.section_id
					WHERE m.album_id = a.id
					ORDER BY (CASE WHEN m.media_type = 'image' THEN 0 ELSE 1 END), COALESCE(sec.sort_order, 0), m.sort_key
					LIMIT 1
				)
			END
		FROM (SELECT id FROM albums) all_a
		LEFT JOIN stats st ON st.album_id = all_a.id
		WHERE a.id = all_a.id;`,

		// 3. 更新 Coser 统计与自动默认头像
		`WITH album_stats AS (
			SELECT
				coser_id,
				COUNT(*) AS alb_cnt,
				COALESCE(SUM(image_count), 0) AS img_cnt,
				COALESCE(SUM(video_count), 0) AS vid_cnt,
				COALESCE(SUM(total_size_bytes), 0) AS alb_bytes
			FROM albums
			GROUP BY coser_id
		),
		arch_stats AS (
			SELECT
				coser_id,
				COUNT(*) AS arch_cnt,
				COALESCE(SUM(total_size_bytes), 0) AS arch_bytes
			FROM archive_packages
			WHERE coser_id IS NOT NULL
			GROUP BY coser_id
		)
		UPDATE cosers c
		SET
			album_count      = COALESCE(ast.alb_cnt, 0),
			image_count      = COALESCE(ast.img_cnt, 0),
			video_count      = COALESCE(ast.vid_cnt, 0),
			archive_count    = COALESCE(arst.arch_cnt, 0),
			total_size_bytes = COALESCE(ast.alb_bytes, 0) + COALESCE(arst.arch_bytes, 0),
			avatar_media_id  = CASE
				WHEN c.avatar_media_id IS NOT NULL
				 AND EXISTS (SELECT 1 FROM media_items m WHERE m.id = c.avatar_media_id)
				THEN c.avatar_media_id
				ELSE (
					SELECT a.cover_media_id
					FROM albums a
					WHERE a.coser_id = c.id AND a.cover_media_id IS NOT NULL
					ORDER BY a.issue_code ASC, a.id ASC
					LIMIT 1
				)
			END
		FROM (SELECT id FROM cosers) all_c
		LEFT JOIN album_stats ast ON ast.coser_id = all_c.id
		LEFT JOIN arch_stats arst ON arst.coser_id = all_c.id
		WHERE c.id = all_c.id;`,
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	for _, q := range queries {
		if _, err := tx.Exec(ctx, q); err != nil {
			return fmt.Errorf("刷新聚合统计失败: %w", err)
		}
	}
	return tx.Commit(ctx)
}

// UpdateMediaThumbResult 回写缩略图生成结果与探测到的音视频/宽高/dHash 视觉感知哈希元数据
func (s *Store) UpdateMediaThumbResult(ctx context.Context, upd MediaThumbUpdate) error {
	const q = `
UPDATE media_items
SET
    width           = CASE WHEN $2 > 0 THEN $2 ELSE width END,
    height          = CASE WHEN $3 > 0 THEN $3 ELSE height END,
    dominant_color  = CASE WHEN $4 <> '' THEN $4 ELSE dominant_color END,
    duration_sec    = CASE WHEN $5 > 0 THEN $5 ELSE duration_sec END,
    video_codec     = CASE WHEN $6 <> '' THEN $6 ELSE video_codec END,
    audio_codec     = CASE WHEN $7 <> '' THEN $7 ELSE audio_codec END,
    needs_transcode = $8,
    thumb_rel_path  = $9,
    thumb_status    = $10,
    dhash           = CASE WHEN $11::bigint <> 0 THEN $11::bigint ELSE dhash END
WHERE id = $1;`
	_, err := s.pool.Exec(ctx, q,
		upd.MediaID, upd.Width, upd.Height, upd.DominantColor,
		upd.DurationSec, upd.VideoCodec, upd.AudioCodec,
		upd.NeedsTranscode, upd.ThumbRelPath, upd.ThumbStatus, upd.DHash,
	)
	return err
}

// MarkMediaNeedsTranscode 在播放端触发原生解码回退后将该视频持久化标记为需兼容重封装/转码
func (s *Store) MarkMediaNeedsTranscode(ctx context.Context, mediaID int64) error {
	_, err := s.pool.Exec(ctx, `UPDATE media_items SET needs_transcode = TRUE WHERE id = $1 AND NOT needs_transcode`, mediaID)
	return err
}

func nonNullSlice(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}
