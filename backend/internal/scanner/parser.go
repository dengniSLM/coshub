package scanner

import (
	"regexp"
	"strings"
	"unicode"
)

// ParsedCoser 保存从一级目录名提取出的 Coser 结构化信息
type ParsedCoser struct {
	CodePrefix string
	Name       string
	Aliases    []string
}

// ParsedAlbum 保存从作品目录名提取出的期号、主题与规格声明
type ParsedAlbum struct {
	IssueCode    string
	ThemeTitle   string
	DeclaredSpec string
}

var (
	coserDirRe  = regexp.MustCompile(`^(?:(\d{2,5})[-_\s.]*)?([^(（]+?)(?:\s*[(（]([^)）]+)[)）])?$`)
	tailSpecRe  = regexp.MustCompile(`\s*[\[［]([^\]］]*?(?:\d+\s*[PpVv]|\d+(?:\.\d+)?\s*[GMK]B?)[^\]］]*)[\]］]\s*$`)
	noIssueRe   = regexp.MustCompile(`(?i)\b(NO\.?\s*\d+[A-Za-z0-9._-]*)`)
	dateIssueRe = regexp.MustCompile(`^(\d{4}[./-]\d{1,2}[./-]\d{1,2})\b`)
	e4kIssueRe  = regexp.MustCompile(`(?i)(?:^|[-\s_])(\d{2,4}E4K)\b`)
	numPrefixRe = regexp.MustCompile(`^(\d{2,4})(?:[-_.\s]+)(.+)$`)
	aliasSplitRe = regexp.MustCompile(`[/,、|;；]+`)
	secPrefixRe  = regexp.MustCompile(`^(?:[\[［(（]?\d{1,2}[\]］)）._\-\s]+)+`)
)

// ParseCoserDir 解析一级目录名，提取编号前缀、主名称与括号别名
func ParseCoserDir(dirName string) ParsedCoser {
	trimmed := strings.TrimSpace(dirName)
	if trimmed == "" {
		return ParsedCoser{}
	}

	m := coserDirRe.FindStringSubmatch(trimmed)
	if m == nil {
		return ParsedCoser{Name: trimmed, Aliases: []string{}}
	}

	code := strings.TrimSpace(m[1])
	name := strings.TrimSpace(m[2])
	rawAlias := strings.TrimSpace(m[3])

	// 若目录本身就是纯数字（导致前缀吃掉全部），退回把整个名字作为主名称
	if name == "" {
		return ParsedCoser{Name: trimmed, Aliases: []string{}}
	}

	aliases := make([]string, 0)
	if rawAlias != "" {
		for _, part := range aliasSplitRe.Split(rawAlias, -1) {
			if p := strings.TrimSpace(part); p != "" && !strings.EqualFold(p, name) {
				aliases = append(aliases, p)
			}
		}
	}

	return ParsedCoser{
		CodePrefix: code,
		Name:       name,
		Aliases:    aliases,
	}
}

// ParseAlbumDir 从套图文件夹名中剥离规格声明、已知 Coser 前缀，提取期号与纯净主题名
func ParseAlbumDir(rawDirName string, coserName string, aliases []string) ParsedAlbum {
	work := strings.TrimSpace(rawDirName)
	if work == "" {
		return ParsedAlbum{}
	}

	var spec string
	if loc := tailSpecRe.FindStringSubmatchIndex(work); loc != nil {
		spec = strings.TrimSpace(work[loc[2]:loc[3]])
		work = strings.TrimSpace(work[:loc[0]])
	}

	// 剥离已知 Coser 主名或别名开头前缀
	candidates := make([]string, 0, 1+len(aliases))
	if coserName != "" {
		candidates = append(candidates, coserName)
	}
	candidates = append(candidates, aliases...)
	for _, cand := range candidates {
		cand = strings.TrimSpace(cand)
		if cand == "" {
			continue
		}
		if len(work) > len(cand) && strings.EqualFold(work[:len(cand)], cand) {
			rest := strings.TrimSpace(work[len(cand):])
			rest = trimLeadingSeparators(rest)
			// 剥离常见的“写真”连接词（如“森萝财团 写真 小樱-02E4K”）
			if strings.HasPrefix(rest, "写真 ") || strings.HasPrefix(rest, "写真-") {
				rest = trimLeadingSeparators(strings.TrimPrefix(rest, "写真"))
			}
			if rest != "" {
				work = rest
				break
			}
		}
	}

	var issue string
	theme := work

	// 1. 优先识别 NO.xxx 期号（如 "NO.001 特别授课" 或 "Machi馬吉 NO.002 黑絲兔女郎"）
	if loc := noIssueRe.FindStringSubmatchIndex(work); loc != nil {
		rawNo := work[loc[2]:loc[3]]
		issue = normalizeIssueNo(rawNo)
		before := trimTrailingSeparators(strings.TrimSpace(work[:loc[0]]))
		after := trimLeadingSeparators(strings.TrimSpace(work[loc[1]:]))
		switch {
		case before != "" && after != "":
			theme = before + " " + after
		case after != "":
			theme = after
		case before != "":
			theme = before
		}
	} else if m := dateIssueRe.FindStringSubmatch(work); m != nil {
		// 2. 日期前缀（如 "2017.04.30 人形母犬"）
		issue = m[1]
		rest := trimLeadingSeparators(strings.TrimSpace(work[len(m[0]):]))
		if rest != "" {
			theme = rest
		}
	} else if loc := e4kIssueRe.FindStringSubmatchIndex(work); loc != nil {
		// 3. 厂牌编号（如 "小樱-02E4K 内部 樱流"）
		issue = strings.ToUpper(work[loc[2]:loc[3]])
		before := trimTrailingSeparators(strings.TrimSpace(work[:loc[2]]))
		after := trimLeadingSeparators(strings.TrimSpace(work[loc[3]:]))
		switch {
		case before != "" && after != "":
			theme = before + " " + after
		case before != "":
			theme = before
		case after != "":
			theme = after
		}
	} else if m := numPrefixRe.FindStringSubmatch(work); m != nil {
		// 4. 数字编号前缀（如 "002_1811.2"）
		issue = m[1]
		theme = strings.TrimSpace(m[2])
	}

	theme = strings.Join(strings.Fields(theme), " ")
	if theme == "" {
		theme = work
	}
	if theme == "" {
		theme = strings.TrimSpace(rawDirName)
	}

	return ParsedAlbum{
		IssueCode:    issue,
		ThemeTitle:   theme,
		DeclaredSpec: spec,
	}
}

type sectionDef struct {
	displayName string
	sortOrder   int
}

var sectionKeywords = map[string]sectionDef{
	"正片":     {displayName: "正片", sortOrder: 10},
	"精修":     {displayName: "精修", sortOrder: 12},
	"原片":     {displayName: "原片", sortOrder: 20},
	"yuanz":  {displayName: "原片", sortOrder: 20},
	"无修":     {displayName: "无修", sortOrder: 22},
	"未修":     {displayName: "未修", sortOrder: 24},
	"自拍":     {displayName: "自拍", sortOrder: 30},
	"手机自拍":   {displayName: "手机自拍", sortOrder: 32},
	"竖图":     {displayName: "竖图", sortOrder: 40},
	"横图":     {displayName: "横图", sortOrder: 41},
	"壁纸":     {displayName: "壁纸", sortOrder: 42},
	"sp":     {displayName: "SP", sortOrder: 50},
	"花絮":     {displayName: "花絮", sortOrder: 52},
	"视频":     {displayName: "视频", sortOrder: 54},
	"video":  {displayName: "视频", sortOrder: 54},
	"videos": {displayName: "视频", sortOrder: 54},
	"特典":     {displayName: "特典", sortOrder: 60},
	"附赠":     {displayName: "附赠", sortOrder: 62},
}

// ClassifySectionDir 判断子目录是否属于套图内部子分组（如 正片/自拍/SP/yuanz）
func ClassifySectionDir(dirName string) (displayName string, sortOrder int, ok bool) {
	cleaned := strings.TrimSpace(dirName)
	cleaned = secPrefixRe.ReplaceAllString(cleaned, "")
	cleaned = strings.Trim(cleaned, "[]【】()（）-_ ")
	key := strings.ToLower(cleaned)

	if def, found := sectionKeywords[key]; found {
		return def.displayName, def.sortOrder, true
	}
	return "", 0, false
}

// LooksLikeStandaloneAlbumDir 判断子目录名称是否明显带有独立套图期号或页数规格标记
func LooksLikeStandaloneAlbumDir(dirName string) bool {
	return tailSpecRe.MatchString(dirName) || noIssueRe.MatchString(dirName) || dateIssueRe.MatchString(dirName)
}

// NaturalSortKey 生成自然排序键，将连续数字左补零至 12 位宽，确保 1.jpg < 2.jpg < 10.jpg 及 (1).jpg < (10).jpg
func NaturalSortKey(name string) string {
	var b strings.Builder
	b.Grow(len(name) + 16)

	i := 0
	for i < len(name) {
		if name[i] >= '0' && name[i] <= '9' {
			j := i
			for j < len(name) && name[j] >= '0' && name[j] <= '9' {
				j++
			}
			digits := name[i:j]
			// 去除前导零后再统一左补零到 12 位，保证 01 与 1 稳定可比
			trimmedDigits := strings.TrimLeft(digits, "0")
			if trimmedDigits == "" {
				trimmedDigits = "0"
			}
			if len(trimmedDigits) < 12 {
				b.WriteString(strings.Repeat("0", 12-len(trimmedDigits)))
			}
			b.WriteString(trimmedDigits)
			i = j
			continue
		}
		// 统一转小写以实现大小写不敏感自然序
		r := rune(name[i])
		if r < unicode.MaxASCII {
			b.WriteByte(byte(unicode.ToLower(r)))
			i++
		} else {
			b.WriteByte(name[i])
			i++
		}
	}
	return b.String()
}

func normalizeIssueNo(raw string) string {
	up := strings.ToUpper(strings.TrimSpace(raw))
	up = strings.TrimPrefix(up, "NO")
	up = strings.TrimLeft(up, ". ")
	return "NO." + up
}

func trimLeadingSeparators(s string) string {
	return strings.TrimLeft(s, " \t-_·—:：")
}

func trimTrailingSeparators(s string) string {
	return strings.TrimRight(s, " \t-_·—:：")
}
