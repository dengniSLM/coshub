package store

import (
	"context"
	"os"
	"testing"
	"time"
)

func TestStoreLifecycleAndSearch(t *testing.T) {
	dbURL := os.Getenv("TEST_DATABASE_URL")
	if dbURL == "" {
		t.Skip("未设置 TEST_DATABASE_URL，跳过 PostgreSQL 存储层集成测试")
	}

	ctx := context.Background()
	st, err := Open(ctx, dbURL)
	if err != nil {
		t.Fatalf("连接并迁移测试数据库失败: %v", err)
	}
	defer st.Close()

	// 验证二次执行 Migrate 严格幂等
	if err := st.Migrate(ctx); err != nil {
		t.Fatalf("二次幂等迁移失败: %v", err)
	}

	// 清空测试库数据以确保可重复运行
	if _, err := st.Pool().Exec(ctx, `TRUNCATE cosers, collections, albums, album_sections, media_items, archive_packages, junk_files RESTART IDENTITY CASCADE`); err != nil {
		t.Fatalf("清空测试表失败: %v", err)
	}

	// 1. Upsert Coser + Collection + Album + Sections + Media
	coserID, err := st.UpsertCoser(ctx, UpsertCoserInput{
		DirName:    "0002咬一口兔娘(Yiko湿润兔)",
		CodePrefix: "0002",
		Name:       "咬一口兔娘",
		Aliases:    []string{"Yiko湿润兔"},
	})
	if err != nil {
		t.Fatalf("UpsertCoser 失败: %v", err)
	}

	colID, err := st.UpsertCollection(ctx, UpsertCollectionInput{
		CoserID:   coserID,
		Name:      "2024精选",
		RelPath:   "0002咬一口兔娘(Yiko湿润兔)/2024精选",
		SortOrder: 1,
	})
	if err != nil {
		t.Fatalf("UpsertCollection 失败: %v", err)
	}

	now := time.Now().UTC().Truncate(time.Second)
	albumID, err := st.UpsertAlbum(ctx, UpsertAlbumInput{
		CoserID:      coserID,
		CollectionID: &colID,
		RelPath:      "0002咬一口兔娘(Yiko湿润兔)/2024精选/咬一口兔娘 NO.001 特别授课 [2P1V 638MB]",
		RawDirName:   "咬一口兔娘 NO.001 特别授课 [2P1V 638MB]",
		IssueCode:    "NO.001",
		ThemeTitle:   "特别授课",
		DeclaredSpec: "2P1V 638MB",
		DirMtime:     now,
	})
	if err != nil {
		t.Fatalf("UpsertAlbum 失败: %v", err)
	}

	secID, err := st.UpsertAlbumSection(ctx, UpsertSectionInput{
		AlbumID:   albumID,
		Name:      "正片",
		RelPath:   "0002咬一口兔娘(Yiko湿润兔)/2024精选/咬一口兔娘 NO.001 特别授课 [2P1V 638MB]/正片",
		SortOrder: 1,
	})
	if err != nil {
		t.Fatalf("UpsertAlbumSection 失败: %v", err)
	}

	mediaInputs := []UpsertMediaInput{
		{
			AlbumID:       albumID,
			SectionID:     &secID,
			RelPath:       "0002咬一口兔娘(Yiko湿润兔)/2024精选/咬一口兔娘 NO.001 特别授课 [2P1V 638MB]/正片/10.jpg",
			FileName:      "10.jpg",
			Ext:           "jpg",
			MediaType:     "image",
			SortKey:       "0000000010.jpg",
			FileSizeBytes: 5_000_000,
			FileMtime:     now,
		},
		{
			AlbumID:       albumID,
			SectionID:     &secID,
			RelPath:       "0002咬一口兔娘(Yiko湿润兔)/2024精选/咬一口兔娘 NO.001 特别授课 [2P1V 638MB]/正片/2.jpg",
			FileName:      "2.jpg",
			Ext:           "jpg",
			MediaType:     "image",
			SortKey:       "0000000002.jpg",
			FileSizeBytes: 4_000_000,
			FileMtime:     now,
		},
		{
			AlbumID:       albumID,
			SectionID:     nil,
			RelPath:       "0002咬一口兔娘(Yiko湿润兔)/2024精选/咬一口兔娘 NO.001 特别授课 [2P1V 638MB]/preview.mp4",
			FileName:      "preview.mp4",
			Ext:           "mp4",
			MediaType:     "video",
			SortKey:       "preview.mp4",
			FileSizeBytes: 20_000_000,
			FileMtime:     now,
		},
	}

	if err := st.SyncAlbumMediaItems(ctx, albumID, mediaInputs); err != nil {
		t.Fatalf("SyncAlbumMediaItems 失败: %v", err)
	}

	// 写入 1 个未解压归档包与 1 个垃圾文件
	if _, err := st.UpsertArchivePackage(ctx, UpsertArchiveInput{
		CoserID:        &coserID,
		BatchLabel:     "070-075 [GG]",
		RelPath:        "0002咬一口兔娘(Yiko湿润兔)/070-075 [GG]/070",
		FileName:       "070",
		DetectedFormat: "7z",
		TotalSizeBytes: 100_000_000,
		FileMtime:      now,
	}); err != nil {
		t.Fatalf("UpsertArchivePackage 失败: %v", err)
	}

	if err := st.UpsertJunkFile(ctx, UpsertJunkInput{
		RelPath:       "0002咬一口兔娘(Yiko湿润兔)/网站声明.txt",
		FileName:      "网站声明.txt",
		FileSizeBytes: 128,
		MatchedRule:   "ad_txt",
	}); err != nil {
		t.Fatalf("UpsertJunkFile 失败: %v", err)
	}

	// 2. 刷新统计与默认封面/头像
	if err := st.RefreshAggregatesAndDefaults(ctx); err != nil {
		t.Fatalf("RefreshAggregatesAndDefaults 失败: %v", err)
	}

	ov, err := st.GetLibraryOverview(ctx, 5)
	if err != nil {
		t.Fatalf("GetLibraryOverview 失败: %v", err)
	}
	if ov.CoserCount != 1 || ov.AlbumCount != 1 || ov.ImageCount != 2 || ov.VideoCount != 1 || ov.ArchiveCount != 1 || ov.JunkCount != 1 {
		t.Fatalf("概览统计数字不匹配: %+v", ov)
	}

	// 校验自然排序：无 section (COALESCE 0) 的 preview.mp4 在前，随后 section 1 中 2.jpg 在 10.jpg 前
	detail, err := st.GetAlbumDetail(ctx, albumID)
	if err != nil {
		t.Fatalf("GetAlbumDetail 失败: %v", err)
	}
	if detail.CoverMediaID == nil {
		t.Fatalf("套图应自动选定默认封面")
	}
	if len(detail.MediaItems) != 3 || detail.MediaItems[1].FileName != "2.jpg" || detail.MediaItems[2].FileName != "10.jpg" {
		t.Fatalf("套图媒体自然排序不符合预期: %+v", detail.MediaItems)
	}

	// 3. 验证 pg_trgm 模糊搜索（搜括号别名 & 搜主题名）
	cosers, err := st.ListCosers(ctx, CoserFilter{Query: "湿润兔"})
	if err != nil || len(cosers) != 1 {
		t.Fatalf("按括号别名搜索 Coser 失败: len=%d err=%v", len(cosers), err)
	}
	if cosers[0].AvatarMediaID == nil {
		t.Fatalf("Coser 应自动继承默认头像")
	}

	hasVid := true
	albRes, err := st.ListAlbums(ctx, AlbumFilter{Query: "特别授课", HasVideo: &hasVid})
	if err != nil || albRes.Total != 1 {
		t.Fatalf("按主题词与含视频搜索 Album 失败: total=%d err=%v", albRes.Total, err)
	}

	// 4. 验证 is_manual_override 手工保护机制：重扫不覆盖手工修改的标题
	if _, err := st.Pool().Exec(ctx, `UPDATE albums SET theme_title = '手工精修标题', is_manual_override = TRUE WHERE id = $1`, albumID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.UpsertAlbum(ctx, UpsertAlbumInput{
		CoserID:      coserID,
		CollectionID: &colID,
		RelPath:      "0002咬一口兔娘(Yiko湿润兔)/2024精选/咬一口兔娘 NO.001 特别授课 [2P1V 638MB]",
		RawDirName:   "咬一口兔娘 NO.001 特别授课 [2P1V 638MB]",
		IssueCode:    "NO.001",
		ThemeTitle:   "扫描自动标题",
		DeclaredSpec: "2P1V 638MB",
		DirMtime:     now,
	}); err != nil {
		t.Fatal(err)
	}
	afterOverride, err := st.GetAlbumDetail(ctx, albumID)
	if err != nil {
		t.Fatal(err)
	}
	if afterOverride.ThemeTitle != "手工精修标题" {
		t.Fatalf("is_manual_override 保护失效，期望 '手工精修标题'，实际获得 '%s'", afterOverride.ThemeTitle)
	}
}
