package store

import (
	"context"
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

// DefaultPreviewFrameLimit 定义每套作品在卡片悬停挑片时最多附带的代表预览帧数
const DefaultPreviewFrameLimit = 5

type curatedThemeEntry struct {
	Keyword  string
	Category string
}

// 常见高检索价值服饰、风格与拍摄形态词表（每个词均按精确子串统计套图数，确保点击后搜索命中数 100% 一致）
var curatedThemeKeywords = []curatedThemeEntry{
	{Keyword: "修女", Category: "style"},
	{Keyword: "兔女郎", Category: "style"},
	{Keyword: "兔娘", Category: "style"},
	{Keyword: "女仆", Category: "style"},
	{Keyword: "花嫁", Category: "style"},
	{Keyword: "婚纱", Category: "style"},
	{Keyword: "泳装", Category: "style"},
	{Keyword: "比基尼", Category: "style"},
	{Keyword: "死库水", Category: "style"},
	{Keyword: "竞泳", Category: "style"},
	{Keyword: "旗袍", Category: "style"},
	{Keyword: "JK", Category: "style"},
	{Keyword: "制服", Category: "style"},
	{Keyword: "水手服", Category: "style"},
	{Keyword: "护士", Category: "style"},
	{Keyword: "巫女", Category: "style"},
	{Keyword: "魅魔", Category: "style"},
	{Keyword: "体操服", Category: "style"},
	{Keyword: "OL", Category: "style"},
	{Keyword: "秘书", Category: "style"},
	{Keyword: "和服", Category: "style"},
	{Keyword: "浴衣", Category: "style"},
	{Keyword: "汉服", Category: "style"},
	{Keyword: "洛丽塔", Category: "style"},
	{Keyword: "黑丝", Category: "style"},
	{Keyword: "白丝", Category: "style"},
	{Keyword: "网袜", Category: "style"},
	{Keyword: "过膝袜", Category: "style"},
	{Keyword: "猫娘", Category: "style"},
	{Keyword: "猫耳", Category: "style"},
	{Keyword: "狐娘", Category: "style"},
	{Keyword: "精灵", Category: "style"},
	{Keyword: "神女", Category: "style"},
	{Keyword: "圣诞", Category: "scene"},
	{Keyword: "新年", Category: "scene"},
	{Keyword: "温泉", Category: "scene"},
	{Keyword: "海边", Category: "scene"},
	{Keyword: "沙滩", Category: "scene"},
	{Keyword: "浴室", Category: "scene"},
	{Keyword: "教室", Category: "scene"},
	{Keyword: "睡衣", Category: "scene"},
	{Keyword: "私房", Category: "scene"},
	{Keyword: "自拍", Category: "spec"},
	{Keyword: "原片", Category: "spec"},
	{Keyword: "未修", Category: "spec"},
	{Keyword: "花絮", Category: "spec"},
	{Keyword: "舞蹈", Category: "spec"},
	{Keyword: "4K", Category: "spec"},
}

var themeTokenSplitRe = regexp.MustCompile(`[\s\-_—–·•/\\|+,，。！!？?()（）\[\]【】「」『』《》<>:：;；~～&+#]+`)
var pureNumberOrSpecRe = regexp.MustCompile(`^(?i)(?:no\.?\d*|\d+(?:p|v|p\d+v|mb|gb|kb|tb|m|g)?|\d{2,4}[.-]\d{1,2}|\d+e4k|vol\.?\d*|part\d*|sp\d*)$`)

var themeStopwords = map[string]struct{}{
	"写真": {}, "合集": {}, "作品": {}, "套图": {}, "图包": {}, "全套": {}, "全集": {},
	"福利": {}, "定制": {}, "订阅": {}, "舰长": {}, "提督": {}, "总督": {}, "会员": {},
	"附送": {}, "附赠": {}, "打包": {}, "散图": {}, "杂图": {}, "精选": {}, "更新": {},
	"补档": {}, "特辑": {}, "正片": {}, "视频": {}, "图片": {}, "电子版": {}, "流出": {},
	"cos": {}, "cosplay": {}, "photo": {}, "video": {}, "vip": {}, "set": {}, "pack": {},
}

// SamplePreviewMediaIDs 从套图有序媒体 ID 列表中均匀抽样最多 maxFrames 张代表预览帧（首帧固定为封面 ID）
func SamplePreviewMediaIDs(coverID *int64, orderedMediaIDs []int64, maxFrames int) []int64 {
	if maxFrames <= 0 {
		maxFrames = DefaultPreviewFrameLimit
	}
	if len(orderedMediaIDs) == 0 {
		if coverID != nil && *coverID > 0 {
			return []int64{*coverID}
		}
		return nil
	}

	out := make([]int64, 0, min(maxFrames, len(orderedMediaIDs)+1))
	seen := make(map[int64]struct{}, maxFrames)

	if coverID != nil && *coverID > 0 {
		out = append(out, *coverID)
		seen[*coverID] = struct{}{}
	}

	// 过滤掉已作为首帧的 coverID，在剩余有序序列中等距取样以最大化画面多样性
	remaining := make([]int64, 0, len(orderedMediaIDs))
	for _, id := range orderedMediaIDs {
		if id <= 0 {
			continue
		}
		if _, exists := seen[id]; !exists {
			remaining = append(remaining, id)
		}
	}

	slotsLeft := maxFrames - len(out)
	if slotsLeft <= 0 || len(remaining) == 0 {
		return out
	}

	if len(remaining) <= slotsLeft {
		for _, id := range remaining {
			if _, exists := seen[id]; !exists {
				seen[id] = struct{}{}
				out = append(out, id)
			}
		}
		return out
	}

	// 等距均匀采样：例如从 80 张图取 4 个代表位点 -> 约 16%, 39%, 62%, 85% 位置
	n := len(remaining)
	for i := 0; i < slotsLeft; i++ {
		pos := ((i + 1) * n) / (slotsLeft + 1)
		if pos < 0 {
			pos = 0
		}
		if pos >= n {
			pos = n - 1
		}
		candidate := remaining[pos]
		if _, exists := seen[candidate]; !exists {
			seen[candidate] = struct{}{}
			out = append(out, candidate)
		}
	}

	return out
}

func (s *Store) attachAlbumPreviewMediaIDs(ctx context.Context, albums []Album) {
	if len(albums) == 0 {
		return
	}
	albumIDs := make([]int64, 0, len(albums))
	for i := range albums {
		if albums[i].ID > 0 {
			albumIDs = append(albumIDs, albums[i].ID)
		}
	}
	if len(albumIDs) == 0 {
		return
	}

	rows, err := s.pool.Query(ctx, `
SELECT album_id, id
FROM media_items
WHERE album_id = ANY($1)
ORDER BY album_id ASC,
         (CASE WHEN media_type = 'image' THEN 0 ELSE 1 END) ASC,
         COALESCE(section_id, 0) ASC,
         sort_key ASC,
         id ASC`, albumIDs)
	if err != nil {
		return
	}
	defer rows.Close()

	grouped := make(map[int64][]int64, len(albumIDs))
	for rows.Next() {
		var aid, mid int64
		if err := rows.Scan(&aid, &mid); err != nil {
			return
		}
		grouped[aid] = append(grouped[aid], mid)
	}

	for i := range albums {
		sampled := SamplePreviewMediaIDs(albums[i].CoverMediaID, grouped[albums[i].ID], DefaultPreviewFrameLimit)
		if len(sampled) > 0 {
			albums[i].PreviewMediaIDs = sampled
		}
	}
}

// ExtractHotThemesFromTitles 从全库作品标题切片中确定性聚类高频服饰/场景词与高频角色词元
func ExtractHotThemesFromTitles(titles []string, excludeLower map[string]struct{}, maxLimit int) []ThemeChip {
	if len(titles) == 0 {
		return []ThemeChip{}
	}
	if maxLimit <= 0 {
		maxLimit = 36
	}

	lowerTitles := make([]string, 0, len(titles))
	for _, t := range titles {
		trimmed := strings.TrimSpace(t)
		if trimmed != "" {
			lowerTitles = append(lowerTitles, strings.ToLower(trimmed))
		}
	}
	if len(lowerTitles) == 0 {
		return []ThemeChip{}
	}

	usedLower := make(map[string]struct{}, len(excludeLower)+len(curatedThemeKeywords))
	for k := range excludeLower {
		usedLower[strings.ToLower(strings.TrimSpace(k))] = struct{}{}
	}

	candidates := make([]ThemeChip, 0, 48)

	// 1. 统计精选高价值穿搭/风格/场景词典在标题中的真实子串命中套图数
	for _, entry := range curatedThemeKeywords {
		kwLow := strings.ToLower(entry.Keyword)
		if _, skip := usedLower[kwLow]; skip {
			continue
		}
		hit := countSubstringMatches(lowerTitles, kwLow)
		if hit >= 1 {
			usedLower[kwLow] = struct{}{}
			candidates = append(candidates, ThemeChip{
				Name:       entry.Keyword,
				Kind:       "theme",
				Category:   entry.Category,
				AlbumCount: hit,
			})
		}
	}

	// 2. 自动分词挖掘库内高频独立角色名/专题词（如 "蕾姆", "2B", "流萤", "芙宁娜" 等，至少在 2 套作品中出现）
	tokenDisplay := make(map[string]string)
	tokenDocFreq := make(map[string]int)

	for _, origTitle := range titles {
		parts := themeTokenSplitRe.Split(strings.TrimSpace(origTitle), -1)
		seenInThisTitle := make(map[string]struct{}, len(parts))
		for _, rawTok := range parts {
			tok := strings.TrimSpace(rawTok)
			if !isValidAutoThemeToken(tok) {
				continue
			}
			low := strings.ToLower(tok)
			if _, skip := usedLower[low]; skip {
				continue
			}
			if _, stop := themeStopwords[low]; stop {
				continue
			}
			if _, dup := seenInThisTitle[low]; dup {
				continue
			}
			seenInThisTitle[low] = struct{}{}
			if _, ok := tokenDisplay[low]; !ok {
				tokenDisplay[low] = tok
			}
			tokenDocFreq[low]++
		}
	}

	// 对初筛词频 >= 2 的候选独立词元，统一回算真实 ILIKE 子串命中套图数，确保与点击后列表检索数量严格一致
	type tokenFreqPair struct {
		low  string
		freq int
	}
	topTokens := make([]tokenFreqPair, 0, len(tokenDocFreq))
	for low, freq := range tokenDocFreq {
		if freq >= 2 {
			topTokens = append(topTokens, tokenFreqPair{low: low, freq: freq})
		}
	}
	sort.Slice(topTokens, func(i, j int) bool {
		if topTokens[i].freq != topTokens[j].freq {
			return topTokens[i].freq > topTokens[j].freq
		}
		return topTokens[i].low < topTokens[j].low
	})
	if len(topTokens) > 60 {
		topTokens = topTokens[:60]
	}

	for _, pair := range topTokens {
		hit := countSubstringMatches(lowerTitles, pair.low)
		if hit >= 2 {
			usedLower[pair.low] = struct{}{}
			candidates = append(candidates, ThemeChip{
				Name:       tokenDisplay[pair.low],
				Kind:       "theme",
				Category:   "character",
				AlbumCount: hit,
			})
		}
	}

	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].AlbumCount != candidates[j].AlbumCount {
			return candidates[i].AlbumCount > candidates[j].AlbumCount
		}
		return candidates[i].Name < candidates[j].Name
	})

	if len(candidates) > maxLimit {
		candidates = candidates[:maxLimit]
	}
	return candidates
}

func countSubstringMatches(lowerTitles []string, needleLower string) int {
	if needleLower == "" {
		return 0
	}
	count := 0
	for _, t := range lowerTitles {
		if strings.Contains(t, needleLower) {
			count++
		}
	}
	return count
}

func isValidAutoThemeToken(tok string) bool {
	if tok == "" {
		return false
	}
	runeCount := utf8.RuneCountInString(tok)
	if runeCount < 2 || runeCount > 10 {
		return false
	}
	if pureNumberOrSpecRe.MatchString(tok) {
		return false
	}
	hasLetterOrCJK := false
	allDigits := true
	for _, r := range tok {
		if !unicode.IsDigit(r) {
			allDigits = false
		}
		if unicode.Is(unicode.Han, r) || unicode.IsLetter(r) {
			hasLetterOrCJK = true
		}
	}
	if allDigits || !hasLetterOrCJK {
		return false
	}
	// 纯 ASCII 短词要求至少 2 个字符（如 "2B"），避免单字母无意义匹配
	if len(tok) == runeCount && len(tok) < 2 {
		return false
	}
	return true
}

// GetExploreThemes 聚合全库手工自定义标签与标题高频主题词
func (s *Store) GetExploreThemes(ctx context.Context, autoLimit int) (ExploreThemesResponse, error) {
	if autoLimit <= 0 || autoLimit > 80 {
		autoLimit = 36
	}

	resp := ExploreThemesResponse{
		CustomTags: make([]ThemeChip, 0),
		AITags:     make([]ThemeChip, 0),
		AutoThemes: make([]ThemeChip, 0),
	}

	tagRows, err := s.pool.Query(ctx, `
SELECT t.name, t.category, at.source, COUNT(at.album_id) AS album_cnt
FROM tags t
JOIN album_tags at ON at.tag_id = t.id
WHERE at.source IN ('manual', 'ai')
GROUP BY t.id, t.name, t.category, at.source
HAVING COUNT(at.album_id) > 0
ORDER BY album_cnt DESC, t.name ASC
LIMIT 80`)
	if err != nil {
		return resp, err
	}
	defer tagRows.Close()

	excludeLower := make(map[string]struct{})
	for tagRows.Next() {
		var chip ThemeChip
		var src string
		if err := tagRows.Scan(&chip.Name, &chip.Category, &src, &chip.AlbumCount); err != nil {
			return resp, err
		}
		if src == "ai" {
			chip.Kind = "ai_tag"
			resp.AITags = append(resp.AITags, chip)
		} else {
			chip.Kind = "tag"
			resp.CustomTags = append(resp.CustomTags, chip)
		}
		excludeLower[strings.ToLower(chip.Name)] = struct{}{}
	}
	if err := tagRows.Err(); err != nil {
		return resp, err
	}

	titleRows, err := s.pool.Query(ctx, `SELECT theme_title FROM albums WHERE theme_title <> ''`)
	if err != nil {
		return resp, err
	}
	defer titleRows.Close()

	titles := make([]string, 0, 512)
	for titleRows.Next() {
		var t string
		if err := titleRows.Scan(&t); err != nil {
			return resp, err
		}
		titles = append(titles, t)
	}
	if err := titleRows.Err(); err != nil {
		return resp, err
	}

	resp.AutoThemes = ExtractHotThemesFromTitles(titles, excludeLower, autoLimit)
	return resp, nil
}

// MatchThemesByQuery 在全局快搜时匹配包含关键词的手工标签与热门主题词
func (s *Store) MatchThemesByQuery(ctx context.Context, query string, limit int) ([]ThemeChip, error) {
	qLow := strings.ToLower(strings.TrimSpace(query))
	if qLow == "" {
		return []ThemeChip{}, nil
	}
	if limit <= 0 {
		limit = 10
	}

	all, err := s.GetExploreThemes(ctx, 60)
	if err != nil {
		return nil, err
	}

	matched := make([]ThemeChip, 0, limit)
	for _, chip := range all.CustomTags {
		if strings.Contains(strings.ToLower(chip.Name), qLow) {
			matched = append(matched, chip)
			if len(matched) >= limit {
				return matched, nil
			}
		}
	}
	for _, chip := range all.AutoThemes {
		if strings.Contains(strings.ToLower(chip.Name), qLow) {
			matched = append(matched, chip)
			if len(matched) >= limit {
				return matched, nil
			}
		}
	}
	return matched, nil
}
