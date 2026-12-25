package store

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
)

// SeedArchivePasswords 在服务启动时将环境变量配置的默认密码幂等写入密码本
func (s *Store) SeedArchivePasswords(ctx context.Context, passwords []string, defaultNote string) (int, error) {
	inserted := 0
	const q = `
INSERT INTO archive_passwords (password, note, enabled)
VALUES ($1, $2, TRUE)
ON CONFLICT (password) DO NOTHING;`

	for _, raw := range passwords {
		pwd := strings.TrimSpace(raw)
		if pwd == "" {
			continue
		}
		tag, err := s.pool.Exec(ctx, q, pwd, defaultNote)
		if err != nil {
			return inserted, fmt.Errorf("预置解压密码失败: %w", err)
		}
		if tag.RowsAffected() > 0 {
			inserted++
		}
	}
	return inserted, nil
}

// ListArchivePasswords 获取密码本条目（按启用优先、命中热度降序排列）
func (s *Store) ListArchivePasswords(ctx context.Context, enabledOnly bool) ([]ArchivePassword, error) {
	whereClause := ""
	if enabledOnly {
		whereClause = "WHERE enabled = TRUE"
	}
	query := fmt.Sprintf(`
SELECT id, password, note, enabled, hit_count, last_hit_at, created_at, updated_at
FROM archive_passwords
%s
ORDER BY enabled DESC, hit_count DESC, id ASC`, whereClause)

	rows, err := s.pool.Query(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := make([]ArchivePassword, 0)
	for rows.Next() {
		var item ArchivePassword
		if err := rows.Scan(
			&item.ID, &item.Password, &item.Note, &item.Enabled,
			&item.HitCount, &item.LastHitAt, &item.CreatedAt, &item.UpdatedAt,
		); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

// UpsertArchivePassword 新增或更新一条解压密码（若已存在则自动启用并更新备注）
func (s *Store) UpsertArchivePassword(ctx context.Context, password string, note string) (ArchivePassword, error) {
	pwd := strings.TrimSpace(password)
	if pwd == "" {
		return ArchivePassword{}, fmt.Errorf("解压密码不能为空")
	}
	trimmedNote := strings.TrimSpace(note)

	const q = `
INSERT INTO archive_passwords (password, note, enabled, updated_at)
VALUES ($1, $2, TRUE, NOW())
ON CONFLICT (password) DO UPDATE SET
    note       = CASE WHEN EXCLUDED.note <> '' THEN EXCLUDED.note ELSE archive_passwords.note END,
    enabled    = TRUE,
    updated_at = NOW()
RETURNING id, password, note, enabled, hit_count, last_hit_at, created_at, updated_at;`

	var out ArchivePassword
	err := s.pool.QueryRow(ctx, q, pwd, trimmedNote).Scan(
		&out.ID, &out.Password, &out.Note, &out.Enabled,
		&out.HitCount, &out.LastHitAt, &out.CreatedAt, &out.UpdatedAt,
	)
	return out, err
}

// PatchArchivePassword 修改密码备注或启停状态
func (s *Store) PatchArchivePassword(ctx context.Context, id int64, in PatchArchivePasswordInput) (ArchivePassword, error) {
	var cur ArchivePassword
	err := s.pool.QueryRow(ctx, `
SELECT id, password, note, enabled, hit_count, last_hit_at, created_at, updated_at
FROM archive_passwords
WHERE id = $1`, id).Scan(
		&cur.ID, &cur.Password, &cur.Note, &cur.Enabled,
		&cur.HitCount, &cur.LastHitAt, &cur.CreatedAt, &cur.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return ArchivePassword{}, ErrNotFound
	}
	if err != nil {
		return ArchivePassword{}, err
	}

	nextNote := cur.Note
	if in.Note != nil {
		nextNote = strings.TrimSpace(*in.Note)
	}
	nextEnabled := cur.Enabled
	if in.Enabled != nil {
		nextEnabled = *in.Enabled
	}

	var out ArchivePassword
	err = s.pool.QueryRow(ctx, `
UPDATE archive_passwords
SET note       = $2,
    enabled    = $3,
    updated_at = NOW()
WHERE id = $1
RETURNING id, password, note, enabled, hit_count, last_hit_at, created_at, updated_at`,
		id, nextNote, nextEnabled,
	).Scan(
		&out.ID, &out.Password, &out.Note, &out.Enabled,
		&out.HitCount, &out.LastHitAt, &out.CreatedAt, &out.UpdatedAt,
	)
	return out, err
}

// DeleteArchivePassword 从密码本移除指定条目
func (s *Store) DeleteArchivePassword(ctx context.Context, id int64) error {
	tag, err := s.pool.Exec(ctx, `DELETE FROM archive_passwords WHERE id = $1`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// RecordArchivePasswordHit 在密码试密命中后累加命中计数并记录时间
func (s *Store) RecordArchivePasswordHit(ctx context.Context, password string) error {
	pwd := strings.TrimSpace(password)
	if pwd == "" {
		return nil
	}
	_, err := s.pool.Exec(ctx, `
UPDATE archive_passwords
SET hit_count   = hit_count + 1,
    last_hit_at = NOW(),
    updated_at  = NOW()
WHERE password = $1`, pwd)
	return err
}

// GetArchiveByID 查询单个归档包详情
func (s *Store) GetArchiveByID(ctx context.Context, id int64) (ArchivePackage, error) {
	var ap ArchivePackage
	err := s.pool.QueryRow(ctx, `
SELECT
    ap.id, ap.coser_id, COALESCE(c.name, ''), ap.batch_label, ap.rel_path, ap.file_name,
    ap.volume_paths, ap.detected_format, ap.total_size_bytes, ap.status, ap.error_message,
    ap.extracted_album_id, ap.file_mtime, ap.created_at, ap.updated_at
FROM archive_packages ap
LEFT JOIN cosers c ON c.id = ap.coser_id
WHERE ap.id = $1`, id).Scan(
		&ap.ID, &ap.CoserID, &ap.CoserName, &ap.BatchLabel, &ap.RelPath, &ap.FileName,
		&ap.VolumePaths, &ap.DetectedFormat, &ap.TotalSizeBytes, &ap.Status, &ap.ErrorMessage,
		&ap.ExtractedAlbumID, &ap.FileMtime, &ap.CreatedAt, &ap.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return ArchivePackage{}, ErrNotFound
	}
	if ap.VolumePaths == nil {
		ap.VolumePaths = []string{}
	}
	return ap, err
}

// ListArchivesByIDs 按指定 ID 集合查询归档包列表（按批次与名称有序返回）
func (s *Store) ListArchivesByIDs(ctx context.Context, ids []int64) ([]ArchivePackage, error) {
	if len(ids) == 0 {
		return []ArchivePackage{}, nil
	}
	rows, err := s.pool.Query(ctx, `
SELECT
    ap.id, ap.coser_id, COALESCE(c.name, ''), ap.batch_label, ap.rel_path, ap.file_name,
    ap.volume_paths, ap.detected_format, ap.total_size_bytes, ap.status, ap.error_message,
    ap.extracted_album_id, ap.file_mtime, ap.created_at, ap.updated_at
FROM archive_packages ap
LEFT JOIN cosers c ON c.id = ap.coser_id
WHERE ap.id = ANY($1)
ORDER BY ap.batch_label ASC, ap.file_name ASC`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := make([]ArchivePackage, 0, len(ids))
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

// UpdateArchiveStatus 更新归档包解压状态与错误信息
func (s *Store) UpdateArchiveStatus(ctx context.Context, id int64, status string, errMsg string, extractedAlbumID *int64) error {
	_, err := s.pool.Exec(ctx, `
UPDATE archive_packages
SET status             = $2,
    error_message      = $3,
    extracted_album_id = COALESCE($4, extracted_album_id),
    updated_at         = NOW()
WHERE id = $1`, id, status, errMsg, extractedAlbumID)
	return err
}

// DeleteArchiveRecord 在归档包成功解压且物理清理源包后删除待解压记录
func (s *Store) DeleteArchiveRecord(ctx context.Context, id int64) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM archive_packages WHERE id = $1`, id)
	return err
}

// FindAlbumIDsByRelPaths 查询落盘目录对应的已入库套图 ID（含落盘目录自身或其子目录套图）
func (s *Store) FindAlbumIDsByRelPaths(ctx context.Context, relPaths []string) ([]int64, error) {
	if len(relPaths) == 0 {
		return []int64{}, nil
	}
	prefixes := make([]string, 0, len(relPaths))
	for _, p := range relPaths {
		clean := strings.TrimSuffix(p, "/")
		if clean != "" {
			prefixes = append(prefixes, clean+"/%")
		}
	}

	rows, err := s.pool.Query(ctx, `
SELECT id
FROM albums
WHERE rel_path = ANY($1) OR rel_path LIKE ANY($2)
ORDER BY id ASC`, relPaths, prefixes)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	ids := make([]int64, 0)
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// InsertExtractionLog 写入一条归档解压历史战报
func (s *Store) InsertExtractionLog(ctx context.Context, in CreateExtractionLogInput) (ArchiveExtractionLog, error) {
	paths := in.ExtractedPaths
	if paths == nil {
		paths = []string{}
	}
	albumIDs := in.ExtractedAlbumIDs
	if albumIDs == nil {
		albumIDs = []int64{}
	}

	const q = `
INSERT INTO archive_extraction_logs (
    archive_id, coser_id, coser_name, batch_label, rel_path, file_name,
    status, layers_extracted, media_extracted, junk_removed, junk_freed_bytes,
    source_deleted, source_freed_bytes, extracted_paths, extracted_album_ids,
    error_message, duration_ms
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17)
RETURNING
    id, archive_id, coser_id, coser_name, batch_label, rel_path, file_name,
    status, layers_extracted, media_extracted, junk_removed, junk_freed_bytes,
    source_deleted, source_freed_bytes, extracted_paths, extracted_album_ids,
    error_message, duration_ms, created_at;`

	var out ArchiveExtractionLog
	err := s.pool.QueryRow(ctx, q,
		in.ArchiveID, in.CoserID, in.CoserName, in.BatchLabel, in.RelPath, in.FileName,
		in.Status, in.LayersExtracted, in.MediaExtracted, in.JunkRemoved, in.JunkFreedBytes,
		in.SourceDeleted, in.SourceFreedBytes, paths, albumIDs,
		in.ErrorMessage, in.DurationMs,
	).Scan(
		&out.ID, &out.ArchiveID, &out.CoserID, &out.CoserName, &out.BatchLabel, &out.RelPath, &out.FileName,
		&out.Status, &out.LayersExtracted, &out.MediaExtracted, &out.JunkRemoved, &out.JunkFreedBytes,
		&out.SourceDeleted, &out.SourceFreedBytes, &out.ExtractedPaths, &out.ExtractedAlbumIDs,
		&out.ErrorMessage, &out.DurationMs, &out.CreatedAt,
	)
	if out.ExtractedPaths == nil {
		out.ExtractedPaths = []string{}
	}
	if out.ExtractedAlbumIDs == nil {
		out.ExtractedAlbumIDs = []int64{}
	}
	return out, err
}

// ListExtractionLogs 获取最近的解压历史战报列表
func (s *Store) ListExtractionLogs(ctx context.Context, limit int) ([]ArchiveExtractionLog, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := s.pool.Query(ctx, `
SELECT
    id, archive_id, coser_id, coser_name, batch_label, rel_path, file_name,
    status, layers_extracted, media_extracted, junk_removed, junk_freed_bytes,
    source_deleted, source_freed_bytes, extracted_paths, extracted_album_ids,
    error_message, duration_ms, created_at
FROM archive_extraction_logs
ORDER BY created_at DESC, id DESC
LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := make([]ArchiveExtractionLog, 0)
	for rows.Next() {
		var item ArchiveExtractionLog
		if err := rows.Scan(
			&item.ID, &item.ArchiveID, &item.CoserID, &item.CoserName, &item.BatchLabel, &item.RelPath, &item.FileName,
			&item.Status, &item.LayersExtracted, &item.MediaExtracted, &item.JunkRemoved, &item.JunkFreedBytes,
			&item.SourceDeleted, &item.SourceFreedBytes, &item.ExtractedPaths, &item.ExtractedAlbumIDs,
			&item.ErrorMessage, &item.DurationMs, &item.CreatedAt,
		); err != nil {
			return nil, err
		}
		if item.ExtractedPaths == nil {
			item.ExtractedPaths = []string{}
		}
		if item.ExtractedAlbumIDs == nil {
			item.ExtractedAlbumIDs = []int64{}
		}
		items = append(items, item)
	}
	return items, rows.Err()
}
