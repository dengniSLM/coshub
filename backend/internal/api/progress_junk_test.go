package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/dengniSLM/coshub/backend/internal/config"
	"github.com/dengniSLM/coshub/backend/internal/media"
	"github.com/dengniSLM/coshub/backend/internal/store"
)

func TestProgressRandomAndJunkCleanupAPI(t *testing.T) {
	dbURL := os.Getenv("TEST_DATABASE_URL")
	if dbURL == "" {
		t.Skip("未设置 TEST_DATABASE_URL，跳过 P2-3 API 集成测试")
	}

	ctx := context.Background()
	st, err := store.Open(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	if _, err := st.Pool().Exec(ctx, `TRUNCATE cosers, collections, albums, album_sections, media_items, tags, album_tags, archive_packages, junk_files RESTART IDENTITY CASCADE`); err != nil {
		t.Fatal(err)
	}

	mediaRoot := t.TempDir()
	cacheRoot := t.TempDir()
	cfg := config.Config{
		Env:       "test",
		MediaRoot: mediaRoot,
		CacheRoot: cacheRoot,
	}
	logger := newTestLogger()
	proc := media.NewProcessor(mediaRoot, cacheRoot, "", logger)
	router := NewRouter(cfg, st, nil, proc, logger)

	now := time.Now().UTC().Truncate(time.Second)
	coserID, _ := st.UpsertCoser(ctx, store.UpsertCoserInput{DirName: "034星之迟迟", CodePrefix: "034", Name: "星之迟迟"})
	albID, _ := st.UpsertAlbum(ctx, store.UpsertAlbumInput{
		CoserID:    coserID,
		RelPath:    "034星之迟迟/NO.001 愛尔雪",
		RawDirName: "NO.001 愛尔雪",
		IssueCode:  "NO.001",
		ThemeTitle: "愛尔雪",
		DirMtime:   now,
	})
	_ = st.SyncAlbumMediaItems(ctx, albID, []store.UpsertMediaInput{
		{
			AlbumID:   albID,
			RelPath:   "034星之迟迟/NO.001 愛尔雪/1.jpg",
			FileName:  "1.jpg",
			Ext:       "jpg",
			MediaType: "image",
			SortKey:   "0001.jpg",
			FileMtime: now,
		},
		{
			AlbumID:   albID,
			RelPath:   "034星之迟迟/NO.001 愛尔雪/clip.mp4",
			FileName:  "clip.mp4",
			Ext:       "mp4",
			MediaType: "video",
			SortKey:   "clip.mp4",
			FileMtime: now,
		},
	})
	_ = st.RefreshAggregatesAndDefaults(ctx)

	det, _ := st.GetAlbumDetail(ctx, albID)
	imgID := det.MediaItems[0].ID
	vidID := det.MediaItems[1].ID

	// 1. 测试随机抽套图（未读）与随机单图流
	randAlbReq := httptest.NewRequest(http.MethodGet, "/api/v1/explore/random-album?unreadOnly=true", nil)
	randAlbRec := httptest.NewRecorder()
	router.ServeHTTP(randAlbRec, randAlbReq)
	if randAlbRec.Code != http.StatusOK {
		t.Fatalf("随机抽取未读作品失败: code=%d body=%s", randAlbRec.Code, randAlbRec.Body.String())
	}

	randMediaReq := httptest.NewRequest(http.MethodGet, "/api/v1/explore/random-media?limit=5&mediaType=image", nil)
	randMediaRec := httptest.NewRecorder()
	router.ServeHTTP(randMediaRec, randMediaReq)
	if randMediaRec.Code != http.StatusOK {
		t.Fatalf("随机抽取单图失败: code=%d", randMediaRec.Code)
	}

	// 2. 测试上报套图阅读进度 & Overview ContinueAlbums
	progPayload, _ := json.Marshal(map[string]any{
		"lastReadMediaId": imgID,
		"lastReadIndex":   1,
		"readStatus":      1,
	})
	progReq := httptest.NewRequest(http.MethodPut, "/api/v1/albums/1/progress", bytes.NewReader(progPayload))
	progRec := httptest.NewRecorder()
	router.ServeHTTP(progRec, progReq)
	if progRec.Code != http.StatusOK {
		t.Fatalf("更新套图进度失败: code=%d body=%s", progRec.Code, progRec.Body.String())
	}

	ovReq := httptest.NewRequest(http.MethodGet, "/api/v1/explore/overview", nil)
	ovRec := httptest.NewRecorder()
	router.ServeHTTP(ovRec, ovReq)
	var ov store.LibraryOverview
	_ = json.Unmarshal(ovRec.Body.Bytes(), &ov)
	if len(ov.ContinueAlbums) != 1 || ov.ContinueAlbums[0].LastReadIndex != 1 {
		t.Fatalf("Overview ContinueAlbums 未返回阅读中作品: %+v", ov.ContinueAlbums)
	}

	// 3. 测试上报视频播放秒数进度
	vidProgPayload, _ := json.Marshal(map[string]any{"lastPositionSec": 42.5})
	vidProgReq := httptest.NewRequest(http.MethodPut, "/api/v1/media/2/progress", bytes.NewReader(vidProgPayload))
	vidProgRec := httptest.NewRecorder()
	router.ServeHTTP(vidProgRec, vidProgReq)
	if vidProgRec.Code != http.StatusOK {
		t.Fatalf("更新视频播放进度失败: code=%d", vidProgRec.Code)
	}
	updatedVid, _ := st.GetMediaByID(ctx, vidID)
	if updatedVid.LastPositionSec != 42.5 {
		t.Fatalf("视频进度未持久化: got=%v", updatedVid.LastPositionSec)
	}

	// 4. 测试推广垃圾文件安全清理（正常删除 .url，拒绝误入表的 .jpg）
	junkAbs := filepath.Join(mediaRoot, "034星之迟迟", "推广链接.url")
	protectedImgAbs := filepath.Join(mediaRoot, "034星之迟迟", "绝不能删.jpg")
	_ = os.MkdirAll(filepath.Dir(junkAbs), 0o755)
	_ = os.WriteFile(junkAbs, []byte("[InternetShortcut]\nURL=https://example.com"), 0o644)
	_ = os.WriteFile(protectedImgAbs, []byte("precious_photo_bytes"), 0o644)

	_ = st.UpsertJunkFile(ctx, store.UpsertJunkInput{
		RelPath:       "034星之迟迟/推广链接.url",
		FileName:      "推广链接.url",
		FileSizeBytes: 42,
		MatchedRule:   "shortcut_url",
	})
	_ = st.UpsertJunkFile(ctx, store.UpsertJunkInput{
		RelPath:       "034星之迟迟/绝不能删.jpg",
		FileName:      "绝不能删.jpg",
		FileSizeBytes: 20,
		MatchedRule:   "accidental",
	})

	delBody, _ := json.Marshal(map[string]any{"all": true})
	delReq := httptest.NewRequest(http.MethodDelete, "/api/v1/library/junk-files", bytes.NewReader(delBody))
	delRec := httptest.NewRecorder()
	router.ServeHTTP(delRec, delReq)
	if delRec.Code != http.StatusOK {
		t.Fatalf("清理垃圾文件接口报错: code=%d body=%s", delRec.Code, delRec.Body.String())
	}

	if _, err := os.Stat(junkAbs); !os.IsNotExist(err) {
		t.Fatalf("推广 .url 文件应被物理删除")
	}
	if _, err := os.Stat(protectedImgAbs); err != nil {
		t.Fatalf("安全白名单护栏失效！非垃圾后缀 .jpg 不允许被删除: %v", err)
	}
}
