package store

import (
	"context"
	"os"
	"reflect"
	"testing"
	"time"
)

func TestFavoritesAndMetadataEditing(t *testing.T) {
	dbURL := os.Getenv("TEST_DATABASE_URL")
	if dbURL == "" {
		t.Skip("未设置 TEST_DATABASE_URL，跳过三级收藏与元数据微调集成测试")
	}

	ctx := context.Background()
	st, err := Open(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	if _, err := st.Pool().Exec(ctx, `TRUNCATE cosers, collections, albums, album_sections, media_items, tags, album_tags, archive_packages, junk_files RESTART IDENTITY CASCADE`); err != nil {
		t.Fatal(err)
	}

	now := time.Now().UTC().Truncate(time.Second)
	coserID, err := st.UpsertCoser(ctx, UpsertCoserInput{
		DirName:    "030桜桃喵",
		CodePrefix: "030",
		Name:       "桜桃喵",
	})
	if err != nil {
		t.Fatal(err)
	}

	albumID, err := st.UpsertAlbum(ctx, UpsertAlbumInput{
		CoserID:    coserID,
		RelPath:    "030桜桃喵/NO.010 蕾姆",
		RawDirName: "NO.010 蕾姆",
		IssueCode:  "NO.010",
		ThemeTitle: "蕾姆",
		DirMtime:   now,
	})
	if err != nil {
		t.Fatal(err)
	}

	if err := st.SyncAlbumMediaItems(ctx, albumID, []UpsertMediaInput{
		{
			AlbumID:       albumID,
			RelPath:       "030桜桃喵/NO.010 蕾姆/1.jpg",
			FileName:      "1.jpg",
			Ext:           "jpg",
			MediaType:     "image",
			SortKey:       "0001.jpg",
			FileSizeBytes: 1024,
			FileMtime:     now,
		},
		{
			AlbumID:       albumID,
			RelPath:       "030桜桃喵/NO.010 蕾姆/2.jpg",
			FileName:      "2.jpg",
			Ext:           "jpg",
			MediaType:     "image",
			SortKey:       "0002.jpg",
			FileSizeBytes: 2048,
			FileMtime:     now,
		},
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.RefreshAggregatesAndDefaults(ctx); err != nil {
		t.Fatal(err)
	}

	detail, err := st.GetAlbumDetail(ctx, albumID)
	if err != nil || len(detail.MediaItems) != 2 {
		t.Fatalf("获取套图详情失败: %v", err)
	}
	m1 := detail.MediaItems[0].ID
	m2 := detail.MediaItems[1].ID

	// 1. 测试三级收藏翻转与精选墙溯源查询
	favState, err := st.SetCoserFavorite(ctx, coserID, nil)
	if err != nil || !favState {
		t.Fatalf("翻转 Coser 收藏失败: state=%v err=%v", favState, err)
	}
	albFav, err := st.SetAlbumFavorite(ctx, albumID, nil)
	if err != nil || !albFav {
		t.Fatalf("翻转 Album 收藏失败: state=%v err=%v", albFav, err)
	}
	mediaFav, err := st.SetMediaFavorite(ctx, m2, nil)
	if err != nil || !mediaFav {
		t.Fatalf("翻转 Media 收藏失败: state=%v err=%v", mediaFav, err)
	}

	highlights, err := st.ListFavoriteMedia(ctx, FavoriteMediaFilter{MediaType: "image"})
	if err != nil || highlights.Total != 1 {
		t.Fatalf("精选墙查询失败: total=%d err=%v", highlights.Total, err)
	}
	if highlights.Items[0].ID != m2 || highlights.Items[0].AlbumTitle != "蕾姆" || highlights.Items[0].CoserName != "桜桃喵" {
		t.Fatalf("精选墙溯源字段不匹配: %+v", highlights.Items[0])
	}

	// 2. 测试自定义封面/头像与手工改名、自定义标签检索
	newCoserName := "樱桃喵"
	newAliases := []string{"桜桃喵", "CherryMiao"}
	patchedCoser, err := st.PatchCoser(ctx, coserID, PatchCoserInput{
		Name:          &newCoserName,
		Aliases:       &newAliases,
		AvatarMediaID: &m2,
	})
	if err != nil {
		t.Fatalf("PatchCoser 失败: %v", err)
	}
	if !patchedCoser.IsManualOverride || patchedCoser.Name != "樱桃喵" || *patchedCoser.AvatarMediaID != m2 {
		t.Fatalf("PatchCoser 结果异常: %+v", patchedCoser)
	}

	newTheme := "蕾姆花嫁限定"
	tags := []string{"Re:Zero", "花嫁", "白丝"}
	patchedAlb, err := st.PatchAlbum(ctx, albumID, PatchAlbumInput{
		ThemeTitle:   &newTheme,
		CoverMediaID: &m2,
		Tags:         &tags,
	})
	if err != nil {
		t.Fatalf("PatchAlbum 失败: %v", err)
	}
	if !patchedAlb.IsManualOverride || patchedAlb.ThemeTitle != "蕾姆花嫁限定" || *patchedAlb.CoverMediaID != m2 {
		t.Fatalf("PatchAlbum 结果异常: %+v", patchedAlb)
	}
	wantTags := []string{"Re:Zero", "白丝", "花嫁"}
	if !reflect.DeepEqual(patchedAlb.Tags, wantTags) {
		t.Fatalf("标签保存不符预期: got=%v want=%v", patchedAlb.Tags, wantTags)
	}

	// 验证按新增自定义标签搜索套图
	byTag, err := st.ListAlbums(ctx, AlbumFilter{Query: "白丝"})
	if err != nil || byTag.Total != 1 {
		t.Fatalf("按自定义标签检索套图失败: total=%d err=%v", byTag.Total, err)
	}

	// 验证重扫 Upsert 绝不覆盖手工修改的 Coser 名、头像、套图主题与自定义封面
	if _, err := st.UpsertCoser(ctx, UpsertCoserInput{DirName: "030桜桃喵", CodePrefix: "030", Name: "桜桃喵"}); err != nil {
		t.Fatal(err)
	}
	if err := st.RefreshAggregatesAndDefaults(ctx); err != nil {
		t.Fatal(err)
	}
	afterScanCoser, _ := st.GetCoserDetail(ctx, coserID)
	if afterScanCoser.Name != "樱桃喵" || *afterScanCoser.AvatarMediaID != m2 || m1 == m2 {
		t.Fatalf("重扫后手工 Coser 保护失效: %+v", afterScanCoser)
	}
}
