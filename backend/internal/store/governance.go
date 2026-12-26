package store

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
)

// IntegrityIssueItem 表示一套存在缺图、漏视频或 0 媒体异常的作品体检记录
type IntegrityIssueItem struct {
	AlbumID        int64  `json:"albumId"`
	CoserID        int64  `json:"coserId"`
	CoserName      string `json:"coserName"`
	IssueCode      string `json:"issueCode"`
	ThemeTitle     string `json:"themeTitle"`
	RelPath        string `json:"relPath"`
	DeclaredSpec   string `json:"declaredSpec"`
	DeclaredImages int    `json:"declaredImages"`
	DeclaredVideos int    `json:"declaredVideos"`
	ActualImages   int    `json:"actualImages"`
	ActualVideos   int    `json:"actualVideos"`
	CoverMediaID   *int64 `json:"coverMediaId"`
	IssueType      string `json:"issueType"` // "empty" | "missing_images" | "missing_videos" | "missing_both"
	Summary        string `json:"summary"`
}

// IntegrityReportResponse 汇总全库套图完整性体检报告
type IntegrityReportResponse struct {
	CheckedAlbums      int                  `json:"checkedAlbums"`
	EmptyCount         int                  `json:"emptyCount"`
	MissingImagesCount int                  `json:"missingImagesCount"`
	MissingVideosCount int                  `json:"missingVideosCount"`
	Items              []IntegrityIssueItem `json:"items"`
}

// DuplicateAlbumCandidate 描述疑似重复套图组中的单个套图条目
type DuplicateAlbumCandidate struct {
	ID             int64  `json:"id"`
	CoserID        int64  `json:"coserId"`
	CoserName      string `json:"coserName"`
	IssueCode      string `json:"issueCode"`
	ThemeTitle     string `json:"themeTitle"`
	RelPath        string `json:"relPath"`
	CoverMediaID   *int64 `json:"coverMediaId"`
	ImageCount     int    `json:"imageCount"`
	VideoCount     int    `json:"videoCount"`
	TotalSizeBytes int64  `json:"totalSizeBytes"`
}

// AlbumDuplicateGroup 表示一组疑似重复收录的作品套图
type AlbumDuplicateGroup struct {
	Reason string                    `json:"reason"`
	MatchKey string                  `json:"matchKey"`
	Albums []DuplicateAlbumCandidate `json:"albums"`
}

// MediaDuplicateGroup 表示一组跨不同套图拥有相同 64-bit dHash 视觉指纹的重复图片
type MediaDuplicateGroup struct {
	DHashHex string             `json:"dhashHex"`
	Items    []MediaWithContext `json:"items"`
}

// DuplicatesReportResponse 汇总套图级重复与单图级视觉感知哈希重复报告
type DuplicatesReportResponse struct {
	TotalImages       int                   `json:"totalImages"`
	HashedImages      int                   `json:"hashedImages"`
	AlbumGroups       []AlbumDuplicateGroup `json:"albumGroups"`
	VisualMediaGroups []MediaDuplicateGroup `json:"visualMediaGroups"`
}

var (
	declImagesRe = regexp.MustCompile(`(?i)(\d+)\s*(?:p|图|张)`)
	declVideosRe = regexp.MustCompile(`(?i)(\d+)\s*(?:v|视频|部)`)
	genericIssueZeroRe = regexp.MustCompile(`^(?i)(?:no\.?\s*0+|0+)$`)
	themeNormalizeRe   = regexp.MustCompile(`[\s\-_—–·•/\\|+,，。！!？?()（）\[\]【】「」『』《》<>:：;；~～&+#]+`)
)

var genericDuplicateTitles = map[string]struct{}{
	"自拍": {}, "杂图": {}, "散图": {}, "合集": {}, "福利": {}, "原片": {},
	"附送": {}, "花絮": {}, "特辑": {}, "手机自拍": {}, "订阅": {}, "精选": {},
}

// ParseDeclaredSpecCounts 从目录尾部声明规格字符串（如 "31P+6V 511MB", "101P1V-5.54G", "52P"）解析声明的图片数与视频数
func ParseDeclaredSpecCounts(spec string) (declImages int, declVideos int, hasImageDecl bool, hasVideoDecl bool) {
	trimmed := strings.TrimSpace(spec)
	if trimmed == "" {
		return 0, 0, false, false
	}

	if m := declImagesRe.FindStringSubmatch(trimmed); len(m) == 2 {
		if n, err := strconv.Atoi(m[1]); err == nil && n >= 0 && n < 50000 {
			declImages = n
			hasImageDecl = true
		}
	}
	if m := declVideosRe.FindStringSubmatch(trimmed); len(m) == 2 {
		if n, err := strconv.Atoi(m[1]); err == nil && n >= 0 && n < 10000 {
			declVideos = n
			hasVideoDecl = true
		}
	}
	return declImages, declVideos, hasImageDecl, hasVideoDecl
}

// CheckLibraryIntegrity 扫描比对全库套图声明规格与实际入库媒体数，输出缺图、漏视频与空目录体检清单
func (s *Store) CheckLibraryIntegrity(ctx context.Context) (IntegrityReportResponse, error) {
	rows, err := s.pool.Query(ctx, `
SELECT a.id, a.coser_id, c.name, a.issue_code, a.theme_title, a.rel_path,
       a.declared_spec, a.image_count, a.video_count, a.cover_media_id
FROM albums a
JOIN cosers c ON c.id = a.coser_id
ORDER BY c.name ASC, a.issue_code ASC, a.id ASC`)
	if err != nil {
		return IntegrityReportResponse{}, err
	}
	defer rows.Close()

	resp := IntegrityReportResponse{
		Items: make([]IntegrityIssueItem, 0),
	}

	for rows.Next() {
		var id, coserID int64
		var coserName, issueCode, themeTitle, relPath, declSpec string
		var actualImg, actualVid int
		var coverID *int64
		if err := rows.Scan(
			&id, &coserID, &coserName, &issueCode, &themeTitle, &relPath,
			&declSpec, &actualImg, &actualVid, &coverID,
		); err != nil {
			return resp, err
		}
		resp.CheckedAlbums++

		if actualImg == 0 && actualVid == 0 {
			resp.EmptyCount++
			resp.Items = append(resp.Items, IntegrityIssueItem{
				AlbumID:      id,
				CoserID:      coserID,
				CoserName:    coserName,
				IssueCode:    issueCode,
				ThemeTitle:   themeTitle,
				RelPath:      relPath,
				DeclaredSpec: declSpec,
				ActualImages: 0,
				ActualVideos: 0,
				CoverMediaID: coverID,
				IssueType:    "empty",
				Summary:      "目录内无任何有效图片或视频文件",
			})
			continue
		}

		dImg, dVid, hasImgDecl, hasVidDecl := ParseDeclaredSpecCounts(declSpec)
		missImg := hasImgDecl && dImg > 0 && actualImg < dImg
		missVid := hasVidDecl && dVid > 0 && actualVid < dVid

		if !missImg && !missVid {
			continue
		}

		issueType := "missing_images"
		var parts []string
		if missImg && missVid {
			issueType = "missing_both"
			resp.MissingImagesCount++
			resp.MissingVideosCount++
			parts = append(parts, fmt.Sprintf("缺 %d 张图、漏 %d 个视频", dImg-actualImg, dVid-actualVid))
		} else if missImg {
			resp.MissingImagesCount++
			parts = append(parts, fmt.Sprintf("声明 %dP 实际 %dP（少 %dP）", dImg, actualImg, dImg-actualImg))
		} else {
			issueType = "missing_videos"
			resp.MissingVideosCount++
			parts = append(parts, fmt.Sprintf("声明 %dV 实际 %dV（少 %dV）", dVid, actualVid, dVid-actualVid))
		}

		resp.Items = append(resp.Items, IntegrityIssueItem{
			AlbumID:        id,
			CoserID:        coserID,
			CoserName:      coserName,
			IssueCode:      issueCode,
			ThemeTitle:     themeTitle,
			RelPath:        relPath,
			DeclaredSpec:   declSpec,
			DeclaredImages: dImg,
			DeclaredVideos: dVid,
			ActualImages:   actualImg,
			ActualVideos:   actualVid,
			CoverMediaID:   coverID,
			IssueType:      issueType,
			Summary:        strings.Join(parts, "；"),
		})
	}

	return resp, rows.Err()
}

// FindLibraryDuplicates 执行套图级多特征查重与单图级 64-bit dHash 跨套图视觉查重
func (s *Store) FindLibraryDuplicates(ctx context.Context) (DuplicatesReportResponse, error) {
	resp := DuplicatesReportResponse{
		AlbumGroups:       make([]AlbumDuplicateGroup, 0),
		VisualMediaGroups: make([]MediaDuplicateGroup, 0),
	}

	_ = s.pool.QueryRow(ctx, `
SELECT
    COUNT(*) FILTER (WHERE media_type = 'image'),
    COUNT(*) FILTER (WHERE media_type = 'image' AND dhash IS NOT NULL AND dhash <> 0)
FROM media_items`).Scan(&resp.TotalImages, &resp.HashedImages)

	// 1. 套图级查重：读取全部非空套图轻量摘要在内存中按多种高置信度指纹聚类
	albRows, err := s.pool.Query(ctx, `
SELECT a.id, a.coser_id, c.name, a.issue_code, a.theme_title, a.rel_path,
       a.cover_media_id, a.image_count, a.video_count, a.total_size_bytes
FROM albums a
JOIN cosers c ON c.id = a.coser_id
WHERE (a.image_count + a.video_count) > 0
ORDER BY a.coser_id ASC, a.total_size_bytes DESC, a.id ASC`)
	if err != nil {
		return resp, err
	}
	defer albRows.Close()

	allAlbums := make([]DuplicateAlbumCandidate, 0, 512)
	for albRows.Next() {
		var item DuplicateAlbumCandidate
		if err := albRows.Scan(
			&item.ID, &item.CoserID, &item.CoserName, &item.IssueCode, &item.ThemeTitle,
			&item.RelPath, &item.CoverMediaID, &item.ImageCount, &item.VideoCount, &item.TotalSizeBytes,
		); err != nil {
			return resp, err
		}
		allAlbums = append(allAlbums, item)
	}
	if err := albRows.Err(); err != nil {
		return resp, err
	}

	resp.AlbumGroups = clusterDuplicateAlbums(allAlbums, 80)

	// 2. 单图级 64-bit dHash 跨套图完全相同视觉感知哈希查重（仅聚合出现在 >=2 套不同作品中的图片）
	hashRows, err := s.pool.Query(ctx, `
WITH dup_hashes AS (
    SELECT dhash
    FROM media_items
    WHERE media_type = 'image'
      AND dhash IS NOT NULL
      AND dhash <> 0
      AND dhash <> -1
    GROUP BY dhash
    HAVING COUNT(DISTINCT album_id) >= 2
    ORDER BY COUNT(*) DESC, dhash ASC
    LIMIT 40
)
SELECT
    m.dhash,
    m.id, m.album_id, m.section_id, m.rel_path, m.file_name, m.ext, m.media_type, m.sort_key,
    m.file_size_bytes, m.file_mtime, m.width, m.height, m.dominant_color,
    m.duration_sec, m.video_codec, m.audio_codec, m.needs_transcode, m.last_position_sec,
    m.thumb_status, m.thumb_rel_path, m.is_favorite, m.favorite_at, m.created_at,
    a.theme_title, a.issue_code, c.id, c.name
FROM dup_hashes dh
JOIN media_items m ON m.dhash = dh.dhash AND m.media_type = 'image'
JOIN albums a ON a.id = m.album_id
JOIN cosers c ON c.id = a.coser_id
ORDER BY m.dhash ASC, m.file_size_bytes DESC, m.id ASC`)
	if err != nil {
		return resp, err
	}
	defer hashRows.Close()

	groupMap := make(map[int64]*MediaDuplicateGroup)
	var hashOrder []int64
	for hashRows.Next() {
		var dh int64
		var item MediaWithContext
		if err := hashRows.Scan(
			&dh,
			&item.ID, &item.AlbumID, &item.SectionID, &item.RelPath, &item.FileName, &item.Ext, &item.MediaType, &item.SortKey,
			&item.FileSizeBytes, &item.FileMtime, &item.Width, &item.Height, &item.DominantColor,
			&item.DurationSec, &item.VideoCodec, &item.AudioCodec, &item.NeedsTranscode, &item.LastPositionSec,
			&item.ThumbStatus, &item.ThumbRelPath, &item.IsFavorite, &item.FavoriteAt, &item.CreatedAt,
			&item.AlbumTitle, &item.IssueCode, &item.CoserID, &item.CoserName,
		); err != nil {
			return resp, err
		}
		grp, exists := groupMap[dh]
		if !exists {
			grp = &MediaDuplicateGroup{
				DHashHex: fmt.Sprintf("%016x", uint64(dh)),
				Items:    make([]MediaWithContext, 0, 2),
			}
			groupMap[dh] = grp
			hashOrder = append(hashOrder, dh)
		}
		if len(grp.Items) < 8 {
			grp.Items = append(grp.Items, item)
		}
	}

	for _, dh := range hashOrder {
		if grp := groupMap[dh]; grp != nil && len(grp.Items) >= 2 {
			resp.VisualMediaGroups = append(resp.VisualMediaGroups, *grp)
		}
	}

	return resp, hashRows.Err()
}

func clusterDuplicateAlbums(albums []DuplicateAlbumCandidate, maxGroups int) []AlbumDuplicateGroup {
	byExactSize := make(map[string][]DuplicateAlbumCandidate)
	byCoserIssue := make(map[string][]DuplicateAlbumCandidate)
	byCoserTheme := make(map[string][]DuplicateAlbumCandidate)

	for _, a := range albums {
		// 指纹 1：完全一致的张数 + 视频数 + 字节总大小（跨目录/合集最可靠的精确克隆识别）
		if (a.ImageCount >= 3 || a.VideoCount >= 1) && a.TotalSizeBytes > 1024*1024 {
			szKey := fmt.Sprintf("sz:%d:%d:%d", a.ImageCount, a.VideoCount, a.TotalSizeBytes)
			byExactSize[szKey] = append(byExactSize[szKey], a)
		}

		// 指纹 2：同 Coser 下非 NO.000 的相同规范化期号
		iss := strings.ToUpper(strings.TrimSpace(a.IssueCode))
		if iss != "" && !genericIssueZeroRe.MatchString(iss) {
			issKey := fmt.Sprintf("iss:%d:%s", a.CoserID, iss)
			byCoserIssue[issKey] = append(byCoserIssue[issKey], a)
		}

		// 指纹 3：同 Coser 下完全相同的核心主题名（排除纯泛词）
		normTheme := strings.ToLower(themeNormalizeRe.ReplaceAllString(strings.TrimSpace(a.ThemeTitle), ""))
		if len([]rune(normTheme)) >= 2 {
			if _, generic := genericDuplicateTitles[normTheme]; !generic {
				thKey := fmt.Sprintf("thm:%d:%s", a.CoserID, normTheme)
				byCoserTheme[thKey] = append(byCoserTheme[thKey], a)
			}
		}
	}

	var out []AlbumDuplicateGroup
	pairCovered := make(map[string]struct{})

	emitGroups := func(buckets map[string][]DuplicateAlbumCandidate, reasonFn func(first DuplicateAlbumCandidate) string) {
		keys := make([]string, 0, len(buckets))
		for k, list := range buckets {
			if len(list) >= 2 {
				keys = append(keys, k)
			}
		}
		sort.Strings(keys)

		for _, k := range keys {
			list := buckets[k]
			sigIDs := make([]string, len(list))
			for i := range list {
				sigIDs[i] = strconv.FormatInt(list[i].ID, 10)
			}
			sort.Strings(sigIDs)
			sig := strings.Join(sigIDs, ",")
			if _, dup := pairCovered[sig]; dup {
				continue
			}
			pairCovered[sig] = struct{}{}
			out = append(out, AlbumDuplicateGroup{
				Reason:   reasonFn(list[0]),
				MatchKey: k,
				Albums:   list,
			})
		}
	}

	emitGroups(byExactSize, func(first DuplicateAlbumCandidate) string {
		return fmt.Sprintf("文件数与字节体积 100%% 相同 (%dP/%dV)", first.ImageCount, first.VideoCount)
	})
	emitGroups(byCoserIssue, func(first DuplicateAlbumCandidate) string {
		return fmt.Sprintf("同 Coser 相同期号 (%s · %s)", first.CoserName, first.IssueCode)
	})
	emitGroups(byCoserTheme, func(first DuplicateAlbumCandidate) string {
		return fmt.Sprintf("同 Coser 同名作品 (%s · %s)", first.CoserName, first.ThemeTitle)
	})

	if maxGroups > 0 && len(out) > maxGroups {
		out = out[:maxGroups]
	}
	return out
}

// ListAllMediaRelPaths 返回全库现存媒体文件的相对路径集合（用于比对清理孤儿衍生缓存文件）
func (s *Store) ListAllMediaRelPaths(ctx context.Context) ([]string, error) {
	rows, err := s.pool.Query(ctx, `SELECT rel_path FROM media_items`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	paths := make([]string, 0, 2048)
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			return nil, err
		}
		paths = append(paths, p)
	}
	return paths, rows.Err()
}

// PendingDHashThumbItem 描述一条缩略图已就绪但尚未回填 dHash 的图片记录
type PendingDHashThumbItem struct {
	ID           int64
	ThumbRelPath string
}

// ListReadyThumbsMissingDHash 拉取一批缩略图已生成但尚未计算 dHash 的图片记录用于快速增量回填
func (s *Store) ListReadyThumbsMissingDHash(ctx context.Context, limit int) ([]PendingDHashThumbItem, error) {
	if limit <= 0 || limit > 2000 {
		limit = 500
	}
	rows, err := s.pool.Query(ctx, `
SELECT id, thumb_rel_path
FROM media_items
WHERE media_type = 'image'
  AND thumb_status = 1
  AND thumb_rel_path <> ''
  AND dhash IS NULL
ORDER BY id ASC
LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := make([]PendingDHashThumbItem, 0, limit)
	for rows.Next() {
		var it PendingDHashThumbItem
		if err := rows.Scan(&it.ID, &it.ThumbRelPath); err != nil {
			return nil, err
		}
		items = append(items, it)
	}
	return items, rows.Err()
}

// BatchUpdateMediaDHashes 批量写回计算完成的 64-bit dHash 值
func (s *Store) BatchUpdateMediaDHashes(ctx context.Context, updates map[int64]int64) error {
	if len(updates) == 0 {
		return nil
	}
	batch := &pgx.Batch{}
	for id, dh := range updates {
		batch.Queue(`UPDATE media_items SET dhash = $2 WHERE id = $1`, id, dh)
	}
	br := s.pool.SendBatch(ctx, batch)
	defer br.Close()
	for range updates {
		if _, err := br.Exec(); err != nil {
			return err
		}
	}
	return nil
}
