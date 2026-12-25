package scanner

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"testing"

	"github.com/dengniSLM/coshub/backend/internal/store"
)

func TestParseCoserDir(t *testing.T) {
	cases := []struct {
		dir      string
		wantCode string
		wantName string
		wantAls  []string
	}{
		{"0002咬一口兔娘(Yiko湿润兔)", "0002", "咬一口兔娘", []string{"Yiko湿润兔"}},
		{"017布丁大法(来一勺大布丁)", "017", "布丁大法", []string{"来一勺大布丁"}},
		{"033G44不会受伤", "033", "G44不会受伤", []string{}},
		{"037Fantasy Factory小丁", "037", "Fantasy Factory小丁", []string{}},
		{"柚木", "", "柚木", []string{}},
	}

	for _, tc := range cases {
		got := ParseCoserDir(tc.dir)
		if got.CodePrefix != tc.wantCode || got.Name != tc.wantName || !reflect.DeepEqual(got.Aliases, tc.wantAls) {
			t.Errorf("ParseCoserDir(%q) = %+v, 期望 code=%q name=%q aliases=%v",
				tc.dir, got, tc.wantCode, tc.wantName, tc.wantAls)
		}
	}
}

func TestParseAlbumDir(t *testing.T) {
	cases := []struct {
		raw       string
		coser     string
		aliases   []string
		wantIssue string
		wantTheme string
		wantSpec  string
	}{
		{
			raw:       "咬一口兔娘 NO.001 特别授课 [52P 638MB]",
			coser:     "咬一口兔娘",
			aliases:   []string{"Yiko湿润兔"},
			wantIssue: "NO.001",
			wantTheme: "特别授课",
			wantSpec:  "52P 638MB",
		},
		{
			raw:       "爆机少女喵小吉 - NO.001 狐妖 楚佩湘弦 [31P4V-1.63GB]",
			coser:     "爆机少女喵小吉",
			wantIssue: "NO.001",
			wantTheme: "狐妖 楚佩湘弦",
			wantSpec:  "31P4V-1.63GB",
		},
		{
			raw:       "柚木 - 2017.04.30 人形母犬 [41P6V 773M]",
			coser:     "柚木",
			wantIssue: "2017.04.30",
			wantTheme: "人形母犬",
			wantSpec:  "41P6V 773M",
		},
		{
			raw:       "森萝财团 写真 小樱-02E4K 内部 樱流 [109P 1V 6.03GB]",
			coser:     "森萝财团",
			wantIssue: "02E4K",
			wantTheme: "小樱 内部 樱流",
			wantSpec:  "109P 1V 6.03GB",
		},
		{
			raw:       "Machi馬吉 NO.002 黑絲兔女郎 [33P 31.5MB]",
			coser:     "马吉",
			wantIssue: "NO.002",
			wantTheme: "Machi馬吉 黑絲兔女郎",
			wantSpec:  "33P 31.5MB",
		},
		{
			raw:       "002_1811.2",
			coser:     "Fantasy Factory小丁",
			wantIssue: "002",
			wantTheme: "1811.2",
			wantSpec:  "",
		},
	}

	for _, tc := range cases {
		got := ParseAlbumDir(tc.raw, tc.coser, tc.aliases)
		if got.IssueCode != tc.wantIssue || got.ThemeTitle != tc.wantTheme || got.DeclaredSpec != tc.wantSpec {
			t.Errorf("ParseAlbumDir(%q) = %+v, 期望 issue=%q theme=%q spec=%q",
				tc.raw, got, tc.wantIssue, tc.wantTheme, tc.wantSpec)
		}
	}
}

func TestNaturalSortKey(t *testing.T) {
	input := []string{"10.jpg", "1.jpg", "20.jpg", "2.jpg", "100.jpg"}
	sort.Slice(input, func(i, j int) bool {
		return NaturalSortKey(input[i]) < NaturalSortKey(input[j])
	})
	want := []string{"1.jpg", "2.jpg", "10.jpg", "20.jpg", "100.jpg"}
	if !reflect.DeepEqual(input, want) {
		t.Fatalf("普通数字自然排序失败: got=%v want=%v", input, want)
	}

	parens := []string{"(100).jpg", "(1).jpg", "(10).jpg", "(2).jpg"}
	sort.Slice(parens, func(i, j int) bool {
		return NaturalSortKey(parens[i]) < NaturalSortKey(parens[j])
	})
	wantParens := []string{"(1).jpg", "(2).jpg", "(10).jpg", "(100).jpg"}
	if !reflect.DeepEqual(parens, wantParens) {
		t.Fatalf("括号数字自然排序失败: got=%v want=%v", parens, wantParens)
	}
}

func TestClassifyAndSniffMagic(t *testing.T) {
	dir := t.TempDir()

	// 构造无后缀 7-Zip 文件（模拟 001森萝财团/070-075 [GG]/070）
	noExt7z := filepath.Join(dir, "070")
	payload := append([]byte{0x37, 0x7A, 0xBC, 0xAF, 0x27, 0x1C}, make([]byte, 64)...)
	if err := os.WriteFile(noExt7z, payload, 0o644); err != nil {
		t.Fatal(err)
	}
	cls := ClassifyFile(noExt7z, "001森萝财团/070-075 [GG]/070", "070", int64(len(payload)))
	if cls.Kind != FileKindArchive || cls.ArchiveFormat != "7z" {
		t.Fatalf("无后缀 7z 魔数嗅探失败: %+v", cls)
	}

	// 根目录用户脚本应被忽略而不当作垃圾文件
	cleanScript := ClassifyFile(filepath.Join(dir, "清理其他文件"), "清理其他文件", "清理其他文件", 250)
	if cleanScript.Kind != FileKindIgnore {
		t.Fatalf("根目录维护脚本应被忽略: %+v", cleanScript)
	}

	// 推广 url 与 txt 应识别为垃圾文件
	adURL := ClassifyFile(filepath.Join(dir, "二次元天堂.url"), "a/b/二次元天堂.url", "二次元天堂.url", 120)
	if adURL.Kind != FileKindJunk {
		t.Fatalf("推广 .url 应被识别为 Junk: %+v", adURL)
	}
	adTxt := ClassifyFile(filepath.Join(dir, "浏览器打开 ecytt.com.txt"), "a/b/浏览器打开 ecytt.com.txt", "浏览器打开 ecytt.com.txt", 80)
	if adTxt.Kind != FileKindJunk {
		t.Fatalf("推广 .txt 应被识别为 Junk: %+v", adTxt)
	}
}

func TestScannerEngineEndToEnd(t *testing.T) {
	dbURL := os.Getenv("TEST_DATABASE_URL")
	if dbURL == "" {
		t.Skip("未设置 TEST_DATABASE_URL，跳过扫描引擎端到端集成测试")
	}

	ctx := context.Background()
	st, err := store.Open(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	if _, err := st.Pool().Exec(ctx, `TRUNCATE cosers, collections, albums, album_sections, media_items, archive_packages, junk_files RESTART IDENTITY CASCADE`); err != nil {
		t.Fatal(err)
	}

	root := t.TempDir()
	writeDummy := func(rel string, content []byte) {
		t.Helper()
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, content, 0o644); err != nil {
			t.Fatal(err)
		}
	}

	// 构造 4 类典型真实目录结构 + 无后缀 7z + 广告文件
	// 1. 标准两层
	writeDummy("0002咬一口兔娘(Yiko湿润兔)/咬一口兔娘 NO.002 修女 [3P 10MB]/10.jpg", []byte("img10"))
	writeDummy("0002咬一口兔娘(Yiko湿润兔)/咬一口兔娘 NO.002 修女 [3P 10MB]/2.jpg", []byte("img2"))
	writeDummy("0002咬一口兔娘(Yiko湿润兔)/咬一口兔娘 NO.002 修女 [3P 10MB]/1.jpg", []byte("img1"))

	// 2. 带 正片/自拍/SP 子分组的套图
	writeDummy("029rioko凉凉子/rioko凉凉子 NO.000 温泉旅行 [2P+1V 511MB]/正片/DSC01.jpg", []byte("main1"))
	writeDummy("029rioko凉凉子/rioko凉凉子 NO.000 温泉旅行 [2P+1V 511MB]/自拍/SELF01.jpg", []byte("self1"))
	writeDummy("029rioko凉凉子/rioko凉凉子 NO.000 温泉旅行 [2P+1V 511MB]/SP/V01.mp4", []byte("vid1"))

	// 3. 按年份分夹的三层结构
	writeDummy("柚木/2017/柚木 - 2017.04.30 人形母犬 [1P 10M]/001.jpg", []byte("yuzu1"))

	// 4. 厂牌子模特分类 + 无后缀 7z 待解压批次 + 推广广告文件
	writeDummy("001森萝财团/小樱/森萝财团 写真 小樱-02E4K [1P 5G]/001.jpg", []byte("sakura1"))
	writeDummy("001森萝财团/小樱/森萝财团 写真 小樱-02E4K [1P 5G]/浏览器打开 ecytt.com.txt", []byte("ad"))
	writeDummy("001森萝财团/小樱/森萝财团 写真 小樱-02E4K [1P 5G]/二次元天堂.url", []byte("url"))
	archiveData := append([]byte{0x37, 0x7A, 0xBC, 0xAF, 0x27, 0x1C}, make([]byte, 64)...)
	writeDummy("001森萝财团/070-075 [GG]/070", archiveData)
	writeDummy("清理其他文件", []byte("find ..."))

	// 记录扫描前源目录文件总数，确保扫描后零写入污染
	countFiles := func() int {
		cnt := 0
		_ = filepath.WalkDir(root, func(_ string, d os.DirEntry, err error) error {
			if err == nil && !d.IsDir() {
				cnt++
			}
			return nil
		})
		return cnt
	}
	beforeFileCount := countFiles()

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	eng := NewEngine(root, st, logger)

	stFull, err := eng.RunSync(ctx, ScanModeFull)
	if err != nil {
		t.Fatalf("全量扫描失败: %v", err)
	}
	if stFull.CosersFound != 4 || stFull.AlbumsSynced != 4 || stFull.MediaSynced != 8 || stFull.ArchivesFound != 1 || stFull.JunkFound != 2 {
		t.Fatalf("扫描统计结果不符预期: %+v", stFull)
	}

	if afterFileCount := countFiles(); afterFileCount != beforeFileCount {
		t.Fatalf("源媒体目录被污染！扫描前 %d 个文件，扫描后 %d 个文件", beforeFileCount, afterFileCount)
	}

	// 验证二次增量扫描自动跳过未改动叶子套图
	stInc, err := eng.RunSync(ctx, ScanModeIncremental)
	if err != nil {
		t.Fatalf("增量扫描失败: %v", err)
	}
	if stInc.AlbumsSkippedIncremental != 3 {
		t.Fatalf("期望 3 个未变更叶子套图走增量跳过，实际跳过 %d 个: %+v", stInc.AlbumsSkippedIncremental, stInc)
	}

	// 验证 rioko凉凉子 温泉旅行 的子分组聚合（正片 -> 自拍 -> SP）
	albs, err := st.ListAlbums(ctx, store.AlbumFilter{Query: "温泉旅行"})
	if err != nil || albs.Total != 1 {
		t.Fatalf("查询温泉旅行套图失败: total=%d err=%v", albs.Total, err)
	}
	detail, err := st.GetAlbumDetail(ctx, albs.Items[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(detail.Sections) != 3 || detail.Sections[0].Name != "正片" || detail.Sections[1].Name != "自拍" || detail.Sections[2].Name != "SP" {
		t.Fatalf("子分组聚合或顺序不符预期: %+v", detail.Sections)
	}
}
