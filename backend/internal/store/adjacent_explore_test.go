package store

import (
	"context"
	"os"
	"reflect"
	"testing"
	"time"
)

func TestResolveAdjacentAlbums(t *testing.T) {
	siblings := []AdjacentAlbumSummary{
		{ID: 10, IssueCode: "NO.001", ThemeTitle: "第一期"},
		{ID: 20, IssueCode: "NO.002", ThemeTitle: "第二期"},
		{ID: 30, IssueCode: "NO.003", ThemeTitle: "第三期"},
	}

	// 首套：无上一套，下一套为 ID=20
	prev, next := ResolveAdjacentAlbums(siblings, 10)
	if prev != nil {
		t.Fatalf("首套不应存在 prevAlbum, got=%+v", prev)
	}
	if next == nil || next.ID != 20 {
		t.Fatalf("首套 nextAlbum 应为 20, got=%+v", next)
	}

	// 中间套：上一套 10，下一套 30
	prev, next = ResolveAdjacentAlbums(siblings, 20)
	if prev == nil || prev.ID != 10 || next == nil || next.ID != 30 {
		t.Fatalf("中间套相邻导航错误: prev=%+v next=%+v", prev, next)
	}

	// 末套：上一套 20，无下一套
	prev, next = ResolveAdjacentAlbums(siblings, 30)
	if prev == nil || prev.ID != 20 || next != nil {
		t.Fatalf("末套相邻导航错误: prev=%+v next=%+v", prev, next)
	}

	// 单套或不存在的 ID
	pSingle, nSingle := ResolveAdjacentAlbums(siblings[:1], 10)
	if pSingle != nil || nSingle != nil {
		t.Fatalf("单套不应有前后相邻项")
	}
	pMiss, nMiss := ResolveAdjacentAlbums(siblings, 999)
	if pMiss != nil || nMiss != nil {
		t.Fatalf("未匹配 ID 不应返回相邻项")
	}
}

func TestSanitizeExcludeIDs(t *testing.T) {
	got := SanitizeExcludeIDs([]int64{-5, 0, 12, 8, 12, 99, 8, 105}, 3)
	want := []int64{12, 8, 99}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("SanitizeExcludeIDs 结果不符: got=%v want=%v", got, want)
	}
	if SanitizeExcludeIDs(nil, 10) != nil {
		t.Fatalf("空输入应返回 nil")
	}
}

func TestAdjacentAlbumsAndExcludeRandomDB(t *testing.T) {
	dbURL := os.Getenv("TEST_DATABASE_URL")
	if dbURL == "" {
		t.Skip("未设置 TEST_DATABASE_URL，跳过 PostgreSQL 相邻套图与去重随机集成测试")
	}

	ctx := context.Background()
	st, err := Open(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	if _, err := st.Pool().Exec(ctx, `TRUNCATE cosers, collections, albums, album_sections, media_items RESTART IDENTITY CASCADE`); err != nil {
		t.Fatal(err)
	}

	now := time.Now().UTC().Truncate(time.Second)
	cid, _ := st.UpsertCoser(ctx, UpsertCoserInput{DirName: "001测试Coser", CodePrefix: "001", Name: "测试Coser"})
	a1, _ := st.UpsertAlbum(ctx, UpsertAlbumInput{CoserID: cid, RelPath: "001/NO.001", RawDirName: "NO.001 A", IssueCode: "NO.001", ThemeTitle: "作品A", DirMtime: now})
	a2, _ := st.UpsertAlbum(ctx, UpsertAlbumInput{CoserID: cid, RelPath: "001/NO.002", RawDirName: "NO.002 B", IssueCode: "NO.002", ThemeTitle: "作品B", DirMtime: now})
	a3, _ := st.UpsertAlbum(ctx, UpsertAlbumInput{CoserID: cid, RelPath: "001/NO.003", RawDirName: "NO.003 C", IssueCode: "NO.003", ThemeTitle: "作品C", DirMtime: now})

	_ = st.SyncAlbumMediaItems(ctx, a2, []UpsertMediaInput{
		{AlbumID: a2, RelPath: "001/NO.002/1.jpg", FileName: "1.jpg", Ext: "jpg", MediaType: "image", SortKey: "1.jpg", FileMtime: now},
		{AlbumID: a2, RelPath: "001/NO.002/2.jpg", FileName: "2.jpg", Ext: "jpg", MediaType: "image", SortKey: "2.jpg", FileMtime: now},
	})

	det2, err := st.GetAlbumDetail(ctx, a2)
	if err != nil {
		t.Fatal(err)
	}
	if det2.PrevAlbum == nil || det2.PrevAlbum.ID != a1 || det2.NextAlbum == nil || det2.NextAlbum.ID != a3 {
		t.Fatalf("GetAlbumDetail 相邻套图不匹配: prev=%+v next=%+v", det2.PrevAlbum, det2.NextAlbum)
	}

	firstID := det2.MediaItems[0].ID
	secondID := det2.MediaItems[1].ID
	onlySecond, err := st.GetRandomMedia(ctx, 5, "image", firstID)
	if err != nil {
		t.Fatal(err)
	}
	if len(onlySecond) != 1 || onlySecond[0].ID != secondID {
		t.Fatalf("excludeIDs 排除首个媒体失败: got=%+v", onlySecond)
	}

	// 排除全部媒体时应自动回退不返回空切片
	fallbackItems, err := st.GetRandomMedia(ctx, 5, "image", firstID, secondID)
	if err != nil || len(fallbackItems) != 2 {
		t.Fatalf("池耗尽时应自动回退返回全量随机媒体: len=%d err=%v", len(fallbackItems), err)
	}
}
