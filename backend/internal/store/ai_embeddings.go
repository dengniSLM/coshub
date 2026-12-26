package store

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5"
)

// MediaEmbeddingRecord 描述待批量写入 media_embeddings 表的单图量化向量与高置信度标签名
type MediaEmbeddingRecord struct {
	MediaID int64
	AlbumID int64
	VecInt8 []byte
	TopTags []string
}

// PendingThumbForAI 描述一张已生成 L1 WebP 缩略图、等待离线 AI 提取多模态向量的候选媒体
type PendingThumbForAI struct {
	MediaID      int64
	AlbumID      int64
	ThumbRelPath string
}

// AIIndexProgress 描述全库与套图级代表帧的两阶段 AI 向量化进度统计
type AIIndexProgress struct {
	TotalReadyMedia   int `json:"totalReadyMedia"`
	IndexedMedia      int `json:"indexedMedia"`
	TotalAlbums       int `json:"totalAlbums"`
	CoveredAlbums     int `json:"coveredAlbums"`
	AITaggedAlbums    int `json:"aiTaggedAlbums"`
}

// UpsertMediaEmbeddings 使用 pgx.Batch 高吞吐持久化一批媒体的 512 维量化向量与单图视觉标签
func (s *Store) UpsertMediaEmbeddings(ctx context.Context, modelVer int16, items []MediaEmbeddingRecord) error {
	if len(items) == 0 {
		return nil
	}
	batch := &pgx.Batch{}
	const q = `
INSERT INTO media_embeddings (media_id, model_ver, vec_int8, top_tags, indexed_at)
VALUES ($1, $2, $3, $4, NOW())
ON CONFLICT (media_id) DO UPDATE
SET model_ver  = EXCLUDED.model_ver,
    vec_int8   = EXCLUDED.vec_int8,
    top_tags   = EXCLUDED.top_tags,
    indexed_at = NOW();`

	for _, it := range items {
		tags := it.TopTags
		if tags == nil {
			tags = []string{}
		}
		batch.Queue(q, it.MediaID, modelVer, it.VecInt8, tags)
	}

	br := s.pool.SendBatch(ctx, batch)
	defer br.Close()
	for range items {
		if _, err := br.Exec(); err != nil {
			return fmt.Errorf("批量保存媒体 AI 向量失败: %w", err)
		}
	}
	return nil
}

// LoadAllMediaEmbeddings 流式读取当前模型版本的全部媒体量化向量，供服务启动时秒级预热内存 VectorIndex
func (s *Store) LoadAllMediaEmbeddings(
	ctx context.Context,
	modelVer int16,
	visit func(mediaID, albumID int64, vecInt8 []byte) error,
) (int, error) {
	rows, err := s.pool.Query(ctx, `
SELECT me.media_id, m.album_id, me.vec_int8
FROM media_embeddings me
JOIN media_items m ON m.id = me.media_id
WHERE me.model_ver = $1
ORDER BY me.media_id ASC`, modelVer)
	if err != nil {
		return 0, fmt.Errorf("流式读取媒体 AI 向量失败: %w", err)
	}
	defer rows.Close()

	count := 0
	for rows.Next() {
		var mid, aid int64
		var raw []byte
		if err := rows.Scan(&mid, &aid, &raw); err != nil {
			return count, err
		}
		// 复制一份独立切片，避免 pgx 行缓冲区在 Next() 时复用覆盖底层字节
		copied := make([]byte, len(raw))
		copy(copied, raw)
		if err := visit(mid, aid, copied); err != nil {
			return count, err
		}
		count++
	}
	return count, rows.Err()
}

// GetAIIndexProgressCounts 统计当前缩略图已就绪媒体的 AI 向量化进度与套图覆盖率
func (s *Store) GetAIIndexProgressCounts(ctx context.Context, modelVer int16) (AIIndexProgress, error) {
	var out AIIndexProgress
	const q = `
SELECT
    (SELECT COUNT(*) FROM media_items WHERE thumb_status = 1 AND thumb_rel_path <> ''),
    (SELECT COUNT(*) FROM media_embeddings WHERE model_ver = $1),
    (SELECT COUNT(*) FROM albums WHERE image_count > 0 OR video_count > 0),
    (SELECT COUNT(DISTINCT m.album_id)
       FROM media_embeddings me
       JOIN media_items m ON m.id = me.media_id
      WHERE me.model_ver = $1),
    (SELECT COUNT(DISTINCT album_id) FROM album_tags WHERE source = 'ai')`
	err := s.pool.QueryRow(ctx, q, modelVer).Scan(
		&out.TotalReadyMedia,
		&out.IndexedMedia,
		&out.TotalAlbums,
		&out.CoveredAlbums,
		&out.AITaggedAlbums,
	)
	return out, err
}

// FetchRepresentativePendingThumbs [Stage 1 代表帧优先通道]
// 优先提取每套作品的封面图及均匀抽样的前 5 帧代表图片（仅限已生成 L1 缩略图且尚未向量化的媒体），
// 让全库 3,399 套作品在数分钟内率先获得完整 AI 视觉标签与套图级以文搜图能力。
func (s *Store) FetchRepresentativePendingThumbs(ctx context.Context, modelVer int16, limit int, excludeIDs []int64) ([]PendingThumbForAI, error) {
	if limit <= 0 || limit > 256 {
		limit = 32
	}
	const q = `
WITH ranked AS (
    SELECT
        m.id AS media_id,
        m.album_id,
        m.thumb_rel_path,
        (a.cover_media_id = m.id) AS is_cover,
        ROW_NUMBER() OVER (PARTITION BY m.album_id ORDER BY m.sort_key ASC, m.id ASC) AS rn,
        COUNT(*) OVER (PARTITION BY m.album_id) AS total_cnt
    FROM media_items m
    JOIN albums a ON a.id = m.album_id
    WHERE m.media_type = 'image'
      AND m.thumb_status = 1
      AND m.thumb_rel_path <> ''
),
sampled AS (
    SELECT media_id, album_id, thumb_rel_path, is_cover
    FROM ranked
    WHERE is_cover
       OR total_cnt <= 5
       OR rn = 1
       OR rn = total_cnt
       OR rn = GREATEST(1, (total_cnt * 1) / 4)
       OR rn = GREATEST(1, (total_cnt * 2) / 4)
       OR rn = GREATEST(1, (total_cnt * 3) / 4)
)
SELECT s.media_id, s.album_id, s.thumb_rel_path
FROM sampled s
LEFT JOIN media_embeddings me ON me.media_id = s.media_id AND me.model_ver = $1
WHERE me.media_id IS NULL
  AND NOT (s.media_id = ANY($3))
ORDER BY s.is_cover DESC, s.album_id DESC, s.media_id ASC
LIMIT $2;`

	if excludeIDs == nil {
		excludeIDs = []int64{}
	}
	rows, err := s.pool.Query(ctx, q, modelVer, limit, excludeIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]PendingThumbForAI, 0, limit)
	for rows.Next() {
		var item PendingThumbForAI
		if err := rows.Scan(&item.MediaID, &item.AlbumID, &item.ThumbRelPath); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// FetchRemainingPendingThumbs [Stage 2 全量单图巡航通道]
// 提取其余全部已生成本地 L1 WebP 缩略图但尚未向量化的图片与视频封面帧。
func (s *Store) FetchRemainingPendingThumbs(ctx context.Context, modelVer int16, limit int, excludeIDs []int64) ([]PendingThumbForAI, error) {
	if limit <= 0 || limit > 256 {
		limit = 32
	}
	const q = `
SELECT m.id, m.album_id, m.thumb_rel_path
FROM media_items m
LEFT JOIN media_embeddings me ON me.media_id = m.id AND me.model_ver = $1
WHERE m.thumb_status = 1
  AND m.thumb_rel_path <> ''
  AND me.media_id IS NULL
  AND NOT (m.id = ANY($3))
ORDER BY CASE WHEN m.media_type = 'image' THEN 0 ELSE 1 END, m.album_id DESC, m.id ASC
LIMIT $2;`

	if excludeIDs == nil {
		excludeIDs = []int64{}
	}
	rows, err := s.pool.Query(ctx, q, modelVer, limit, excludeIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]PendingThumbForAI, 0, limit)
	for rows.Next() {
		var item PendingThumbForAI
		if err := rows.Scan(&item.MediaID, &item.AlbumID, &item.ThumbRelPath); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// SyncAlbumAITagsFromEmbeddings 聚合指定套图（传空切片时聚合全库所有含向量的套图）下各帧的 top_tags，
// 自动生成套图级 source = 'ai' 视觉标签，严格保留用户手工标签 ('manual') 与剔除黑名单 ('rejected')。
func (s *Store) SyncAlbumAITagsFromEmbeddings(
	ctx context.Context,
	albumIDs []int64,
	tagCategories map[string]string,
	maxTagsPerAlbum int,
) (int, error) {
	if maxTagsPerAlbum <= 0 || maxTagsPerAlbum > 12 {
		maxTagsPerAlbum = 6
	}

	var rows pgx.Rows
	var err error
	if len(albumIDs) > 0 {
		rows, err = s.pool.Query(ctx, `
SELECT m.album_id, me.top_tags
FROM media_embeddings me
JOIN media_items m ON m.id = me.media_id
WHERE m.album_id = ANY($1) AND cardinality(me.top_tags) > 0`, albumIDs)
	} else {
		rows, err = s.pool.Query(ctx, `
SELECT m.album_id, me.top_tags
FROM media_embeddings me
JOIN media_items m ON m.id = me.media_id
WHERE cardinality(me.top_tags) > 0`)
	}
	if err != nil {
		return 0, err
	}

	type albumVote struct {
		framesWithTags int
		counts         map[string]int
		rankScore      map[string]float32
	}
	votesByAlbum := make(map[int64]*albumVote)
	for rows.Next() {
		var aid int64
		var tags []string
		if err := rows.Scan(&aid, &tags); err != nil {
			rows.Close()
			return 0, err
		}
		v, exists := votesByAlbum[aid]
		if !exists {
			v = &albumVote{
				counts:    make(map[string]int),
				rankScore: make(map[string]float32),
			}
			votesByAlbum[aid] = v
		}
		v.framesWithTags++
		for rankIdx, tname := range tags {
			tname = strings.TrimSpace(tname)
			if tname == "" {
				continue
			}
			v.counts[tname]++
			// 排名越靠前的标签权重越高 (1.0, 0.85, 0.70...)
			w := float32(1.0) - float32(rankIdx)*0.12
			if w < 0.35 {
				w = 0.35
			}
			v.rankScore[tname] += w
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	if len(votesByAlbum) == 0 {
		return 0, nil
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	tagIDCache := make(map[string]int64)
	updatedAlbums := 0

	for aid, vote := range votesByAlbum {
		type candidate struct {
			name string
			conf float32
		}
		cands := make([]candidate, 0, len(vote.counts))
		minVotes := 1
		if vote.framesWithTags >= 4 {
			minVotes = 2
		}
		for name, cnt := range vote.counts {
			if cnt < minVotes {
				continue
			}
			conf := vote.rankScore[name] / float32(vote.framesWithTags)
			if conf > 0.99 {
				conf = 0.99
			}
			cands = append(cands, candidate{name: name, conf: conf})
		}
		sort.Slice(cands, func(i, j int) bool {
			if cands[i].conf == cands[j].conf {
				return cands[i].name < cands[j].name
			}
			return cands[i].conf > cands[j].conf
		})
		if len(cands) > maxTagsPerAlbum {
			cands = cands[:maxTagsPerAlbum]
		}

		// 先清理该套图旧的纯 AI 标签（绝不动 manual 与 rejected）
		if _, err := tx.Exec(ctx, `DELETE FROM album_tags WHERE album_id = $1 AND source = 'ai'`, aid); err != nil {
			return 0, err
		}

		for _, c := range cands {
			tid, ok := tagIDCache[c.name]
			if !ok {
				cat := tagCategories[c.name]
				if cat == "" {
					cat = "visual"
				}
				if err := tx.QueryRow(ctx, `
INSERT INTO tags (name, category)
VALUES ($1, $2)
ON CONFLICT (name) DO UPDATE
SET category = CASE WHEN tags.category = 'general' THEN EXCLUDED.category ELSE tags.category END
RETURNING id`, c.name, cat).Scan(&tid); err != nil {
					return 0, err
				}
				tagIDCache[c.name] = tid
			}

			// 若已存在 'manual' 或 'rejected'，ON CONFLICT DO NOTHING 确保完全尊重用户决策！
			if _, err := tx.Exec(ctx, `
INSERT INTO album_tags (album_id, tag_id, source, confidence)
VALUES ($1, $2, 'ai', $3)
ON CONFLICT (album_id, tag_id) DO NOTHING`, aid, tid, c.conf); err != nil {
				return 0, err
			}
		}
		updatedAlbums++
	}

	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	return updatedAlbums, nil
}

// SetAlbumAITagFeedback 处理用户对套图 AI 标签的审阅反馈：
// action = "promote" : 采纳转正为永久手工标签 ('manual')
// action = "reject"  : 剔除并记入黑名单 ('rejected')，后续重算永不回弹
func (s *Store) SetAlbumAITagFeedback(ctx context.Context, albumID int64, tagName string, action string) error {
	trimmed := strings.TrimSpace(tagName)
	if trimmed == "" {
		return fmt.Errorf("标签名不能为空")
	}
	var targetSource string
	switch action {
	case "promote":
		targetSource = "manual"
	case "reject":
		targetSource = "rejected"
	default:
		return fmt.Errorf("不支持的标签操作: %s", action)
	}

	var tagID int64
	err := s.pool.QueryRow(ctx, `
INSERT INTO tags (name) VALUES ($1)
ON CONFLICT (name) DO UPDATE SET name = EXCLUDED.name
RETURNING id`, trimmed).Scan(&tagID)
	if err != nil {
		return err
	}

	_, err = s.pool.Exec(ctx, `
INSERT INTO album_tags (album_id, tag_id, source, confidence)
VALUES ($1, $2, $3, 1.0)
ON CONFLICT (album_id, tag_id) DO UPDATE
SET source = EXCLUDED.source, confidence = 1.0`, albumID, tagID, targetSource)
	return err
}

// FetchMediaWithContextByIDs 批量获取指定 mediaIDs 的完整媒体与所属套图/Coser 信息，严格保持传入 ID 顺序
func (s *Store) FetchMediaWithContextByIDs(ctx context.Context, mediaIDs []int64) ([]MediaWithContext, error) {
	if len(mediaIDs) == 0 {
		return []MediaWithContext{}, nil
	}
	const q = `
SELECT
    m.id, m.album_id, m.section_id, m.rel_path, m.file_name, m.ext, m.media_type, m.sort_key,
    m.file_size_bytes, m.file_mtime, m.width, m.height, m.dominant_color,
    m.duration_sec, m.video_codec, m.audio_codec, m.needs_transcode, m.last_position_sec,
    m.thumb_status, m.thumb_rel_path, m.is_favorite, m.favorite_at, m.created_at,
    a.theme_title, a.issue_code, c.id, c.name
FROM media_items m
JOIN albums a ON a.id = m.album_id
JOIN cosers c ON c.id = a.coser_id
WHERE m.id = ANY($1)`

	rows, err := s.pool.Query(ctx, q, mediaIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	byID := make(map[int64]MediaWithContext, len(mediaIDs))
	for rows.Next() {
		var item MediaWithContext
		if err := rows.Scan(
			&item.ID, &item.AlbumID, &item.SectionID, &item.RelPath, &item.FileName, &item.Ext,
			&item.MediaType, &item.SortKey, &item.FileSizeBytes, &item.FileMtime, &item.Width, &item.Height,
			&item.DominantColor, &item.DurationSec, &item.VideoCodec, &item.AudioCodec, &item.NeedsTranscode,
			&item.LastPositionSec, &item.ThumbStatus, &item.ThumbRelPath, &item.IsFavorite, &item.FavoriteAt,
			&item.CreatedAt, &item.AlbumTitle, &item.IssueCode, &item.CoserID, &item.CoserName,
		); err != nil {
			return nil, err
		}
		byID[item.ID] = item
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	out := make([]MediaWithContext, 0, len(mediaIDs))
	for _, id := range mediaIDs {
		if it, ok := byID[id]; ok {
			out = append(out, it)
		}
	}
	return out, nil
}

// FetchAlbumsByIDsOrdered 批量获取指定 albumIDs 的套图卡片信息（附带 5 帧 previewMediaIds），严格保持传入 ID 顺序
func (s *Store) FetchAlbumsByIDsOrdered(ctx context.Context, albumIDs []int64) ([]Album, error) {
	if len(albumIDs) == 0 {
		return []Album{}, nil
	}
	const q = `
SELECT
    a.id, a.coser_id, c.name AS coser_name, a.collection_id, COALESCE(col.name, '') AS collection_name,
    a.rel_path, a.raw_dir_name, a.issue_code, a.theme_title, a.declared_spec,
    a.cover_media_id, a.image_count, a.video_count, a.total_size_bytes, a.has_video,
    a.is_favorite, a.favorite_at, a.read_status, a.last_read_media_id, a.last_read_index,
    a.last_read_at, a.dir_mtime, a.is_manual_override, a.created_at, a.updated_at
FROM albums a
JOIN cosers c ON c.id = a.coser_id
LEFT JOIN collections col ON col.id = a.collection_id
WHERE a.id = ANY($1)`

	rows, err := s.pool.Query(ctx, q, albumIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	byID := make(map[int64]Album, len(albumIDs))
	for rows.Next() {
		var alb Album
		if err := rows.Scan(
			&alb.ID, &alb.CoserID, &alb.CoserName, &alb.CollectionID, &alb.CollectionName,
			&alb.RelPath, &alb.RawDirName, &alb.IssueCode, &alb.ThemeTitle, &alb.DeclaredSpec,
			&alb.CoverMediaID, &alb.ImageCount, &alb.VideoCount, &alb.TotalSizeBytes, &alb.HasVideo,
			&alb.IsFavorite, &alb.FavoriteAt, &alb.ReadStatus, &alb.LastReadMediaID, &alb.LastReadIndex,
			&alb.LastReadAt, &alb.DirMtime, &alb.IsManualOverride, &alb.CreatedAt, &alb.UpdatedAt,
		); err != nil {
			return nil, err
		}
		byID[alb.ID] = alb
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	out := make([]Album, 0, len(albumIDs))
	for _, id := range albumIDs {
		if alb, ok := byID[id]; ok {
			out = append(out, alb)
		}
	}
	s.attachAlbumPreviewMediaIDs(ctx, out)
	return out, nil
}

// ListAlbumIDsByCoser 查询指定 Coser 下的所有套图 ID 集合（用于限定 AI 语义检索范围到特定 Coser）
func (s *Store) ListAlbumIDsByCoser(ctx context.Context, coserID int64) (map[int64]struct{}, error) {
	rows, err := s.pool.Query(ctx, `SELECT id FROM albums WHERE coser_id = $1`, coserID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make(map[int64]struct{})
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = struct{}{}
	}
	return out, rows.Err()
}

// GetMediaThumbForAI 查询单个媒体的缩略图相对路径与所属套图（供灯箱按需即时补编码相似神图推荐）
func (s *Store) GetMediaThumbForAI(ctx context.Context, mediaID int64) (PendingThumbForAI, error) {
	var out PendingThumbForAI
	var thumbStatus int16
	err := s.pool.QueryRow(ctx, `
SELECT id, album_id, thumb_status, thumb_rel_path
FROM media_items
WHERE id = $1`, mediaID).Scan(&out.MediaID, &out.AlbumID, &thumbStatus, &out.ThumbRelPath)
	if err != nil {
		if err == pgx.ErrNoRows {
			return out, ErrNotFound
		}
		return out, err
	}
	if thumbStatus != 1 || strings.TrimSpace(out.ThumbRelPath) == "" {
		return out, fmt.Errorf("该媒体的本地缩略图尚未生成就绪")
	}
	return out, nil
}

// FetchEmbeddingsPage 按 media_id 游标分页读取存量量化向量（供免视觉推理全库毫秒级重算标签使用）
func (s *Store) FetchEmbeddingsPage(
	ctx context.Context,
	modelVer int16,
	afterMediaID int64,
	limit int,
) ([]MediaEmbeddingRecord, error) {
	if limit <= 0 || limit > 512 {
		limit = 256
	}
	rows, err := s.pool.Query(ctx, `
SELECT me.media_id, m.album_id, me.vec_int8
FROM media_embeddings me
JOIN media_items m ON m.id = me.media_id
WHERE me.model_ver = $1 AND me.media_id > $2
ORDER BY me.media_id ASC
LIMIT $3`, modelVer, afterMediaID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]MediaEmbeddingRecord, 0, limit)
	for rows.Next() {
		var rec MediaEmbeddingRecord
		var raw []byte
		if err := rows.Scan(&rec.MediaID, &rec.AlbumID, &raw); err != nil {
			return nil, err
		}
		rec.VecInt8 = make([]byte, len(raw))
		copy(rec.VecInt8, raw)
		out = append(out, rec)
	}
	return out, rows.Err()
}

// UpdateMediaEmbeddingTopTags 批量回写单图重新分类后的视觉标签（不改动 vec_int8）
func (s *Store) UpdateMediaEmbeddingTopTags(ctx context.Context, items []MediaEmbeddingRecord) error {
	if len(items) == 0 {
		return nil
	}
	batch := &pgx.Batch{}
	for _, it := range items {
		tags := it.TopTags
		if tags == nil {
			tags = []string{}
		}
		batch.Queue(`UPDATE media_embeddings SET top_tags = $2 WHERE media_id = $1`, it.MediaID, tags)
	}
	br := s.pool.SendBatch(ctx, batch)
	defer br.Close()
	for range items {
		if _, err := br.Exec(); err != nil {
			return err
		}
	}
	return nil
}
