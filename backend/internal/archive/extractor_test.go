package archive

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/dengniSLM/coshub/backend/internal/scanner"
	"github.com/dengniSLM/coshub/backend/internal/store"
)

func find7zzOrSkip(t *testing.T) string {
	t.Helper()
	if p, err := exec.LookPath("7zz"); err == nil {
		return p
	}
	if p, err := exec.LookPath("7z"); err == nil {
		return p
	}
	t.Skip("当前测试环境未安装 7zz/7z，跳过真实双层 7z 解压集成测试")
	return ""
}

// TestDoubleLayerSameNameExtractionAndCleanup 验证最严苛的真实场景：
// 1. 外层无后缀加密 7z 文件名 == 内层无后缀加密 7z 文件名 == 内层作品目录名（三重同名碰撞 + Foo/Foo 套娃）；
// 2. 内层混有 .RH.A 只读推广 .txt / .url / .html 垃圾文件，以及带网址前缀的真实图片 www.example.com_001.jpg；
// 3. 密码本未命中时安全报错 NEED_PASSWORD 且绝不删除源包；
// 4. 密码命中后自动解开两层、剔除全部垃圾、保留全部图片、原名原子落盘、物理删除两层压缩包并自动定向扫描入库。
func TestDoubleLayerSameNameExtractionAndCleanup(t *testing.T) {
	bin7z := find7zzOrSkip(t)
	dbURL := os.Getenv("TEST_DATABASE_URL")
	if dbURL == "" {
		t.Skip("未设置 TEST_DATABASE_URL，跳过双层解压全链路集成测试")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	st, err := store.Open(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	if _, err := st.Pool().Exec(ctx, `TRUNCATE cosers, collections, albums, album_sections, media_items, tags, album_tags, archive_packages, archive_passwords, archive_extraction_logs, junk_files RESTART IDENTITY CASCADE`); err != nil {
		t.Fatal(err)
	}

	mediaRoot := t.TempDir()
	buildTmp := t.TempDir()
	const testPwd = "unit_test_secret_123"

	// 构造内层源内容：套娃同名文件夹 "露露子 01E/露露子 01E/"
	nestedAlbumDir := filepath.Join(buildTmp, "payload", "露露子 01E", "露露子 01E")
	if err := os.MkdirAll(nestedAlbumDir, 0o755); err != nil {
		t.Fatal(err)
	}
	// 写入两张图片（其中一张带网址前缀，验证绝不会被垃圾规则误删）
	if err := os.WriteFile(filepath.Join(nestedAlbumDir, "www.example.com_001.jpg"), []byte("jpeg_image_bytes_001_valid_payload"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(nestedAlbumDir, "002.jpg"), []byte("jpeg_image_bytes_002_valid_payload"), 0o644); err != nil {
		t.Fatal(err)
	}
	// 写入三个推广垃圾文件（其中一个设为 0444 只读模拟 .RH.A）
	roTxt := filepath.Join(nestedAlbumDir, "网站地址www.example.com.txt")
	if err := os.WriteFile(roTxt, []byte("promo website link"), 0o444); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(nestedAlbumDir, "二次元天堂推广.url"), []byte("[InternetShortcut]\nURL=https://example.com"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(nestedAlbumDir, "最新地址跳转.html"), []byte("<html>promo</html>"), 0o644); err != nil {
		t.Fatal(err)
	}

	// 打包内层无后缀加密 7z：7zz a 默认会自动追加 .7z 后缀，打包后重命名剥离后缀以 1:1 复现真实无后缀伪装包
	innerStageDir := filepath.Join(buildTmp, "inner_stage")
	_ = os.MkdirAll(innerStageDir, 0o755)
	innerArchiveAbs := filepath.Join(innerStageDir, "露露子 01E")
	cmdInner := exec.Command(bin7z, "a", "-t7z", "-m0=Copy", "-p"+testPwd, "-mhe=on", innerArchiveAbs+".7z", filepath.Join(buildTmp, "payload", "露露子 01E"))
	if out, err := cmdInner.CombinedOutput(); err != nil {
		t.Fatalf("打包内层测试 7z 失败: %v\n%s", err, string(out))
	}
	if err := os.Rename(innerArchiveAbs+".7z", innerArchiveAbs); err != nil {
		t.Fatal(err)
	}

	// 打包外层无后缀同名加密 7z 到真实媒体库目录：001森萝财团/062-069 [FREE]/露露子 01E
	targetBatchDir := filepath.Join(mediaRoot, "001森萝财团", "062-069 [FREE]")
	if err := os.MkdirAll(targetBatchDir, 0o755); err != nil {
		t.Fatal(err)
	}
	outerArchiveAbs := filepath.Join(targetBatchDir, "露露子 01E")
	cmdOuter := exec.Command(bin7z, "a", "-t7z", "-m0=Copy", "-p"+testPwd, "-mhe=on", outerArchiveAbs+".7z", innerArchiveAbs)
	if out, err := cmdOuter.CombinedOutput(); err != nil {
		t.Fatalf("打包外层测试 7z 失败: %v\n%s", err, string(out))
	}
	if err := os.Rename(outerArchiveAbs+".7z", outerArchiveAbs); err != nil {
		t.Fatal(err)
	}

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	scanEngine := scanner.NewEngine(mediaRoot, st, logger)

	// 1. 首次全量扫描：应识别出 1 个无后缀 7z 归档包，0 套已解压作品
	if _, err := scanEngine.RunSync(ctx, scanner.ScanModeFull); err != nil {
		t.Fatalf("首次扫描失败: %v", err)
	}
	archives, err := st.ListArchives(ctx, nil)
	if err != nil || len(archives) != 1 {
		t.Fatalf("期望扫描出 1 个无后缀 7z 归档包，实际 len=%d err=%v", len(archives), err)
	}
	pkgID := archives[0].ID

	// 2. 先放入一个错误密码测试安全门禁：应标记 NEED_PASSWORD 且外层源包完好无损
	_, _ = st.SeedArchivePasswords(ctx, []string{"wrong_password"}, "错误密码测试")
	ext := NewExtractor(mediaRoot, logger)
	_, err = ext.Extract(ctx, archives[0], []string{"wrong_password"}, ExtractOptions{DeleteSource: true})
	if !errors.Is(err, ErrNeedPassword) {
		t.Fatalf("错误密码期望返回 ErrNeedPassword，实际: %v", err)
	}
	if _, statErr := os.Stat(outerArchiveAbs); statErr != nil {
		t.Fatalf("密码未命中时严禁删除外层源压缩包: %v", statErr)
	}

	// 3. 启动后台队列 Manager，传入正确密码并保存密码本、自动双层解压 + 清理垃圾 + 删两层源包 + 定向入库
	mgr := NewManager(mediaRoot, st, scanEngine, logger)
	mgr.Start(ctx)

	enqCount, _, err := mgr.Enqueue(ctx, EnqueueRequest{
		IDs:          []int64{pkgID},
		Password:     testPwd,
		SavePassword: true,
	})
	if err != nil || enqCount != 1 {
		t.Fatalf("入队解压失败: enq=%d err=%v", enqCount, err)
	}

	// 等待异步 Worker 完成
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		qSt := mgr.Status()
		if !qSt.Running && qSt.CompletedCount == 1 {
			break
		}
		if !qSt.Running && (qSt.FailedCount > 0 || qSt.NeedPasswordCount > 0) {
			logs, _ := st.ListExtractionLogs(ctx, 5)
			t.Fatalf("后台双层解压任务异常失败: status=%+v logs=%+v", qSt, logs)
		}
		time.Sleep(80 * time.Millisecond)
	}

	// 4. 校验物理磁盘结果：
	// (a) 原外层无后缀压缩包文件已被替换为原名作品文件夹（无 (2) 后缀，无套娃子目录！）
	finalAlbumDir := filepath.Join(targetBatchDir, "露露子 01E")
	dirInfo, err := os.Stat(finalAlbumDir)
	if err != nil || !dirInfo.IsDir() {
		t.Fatalf("期望原名作品目录落盘成功 (%s): err=%v", finalAlbumDir, err)
	}
	// (b) 两张有效图片（含带网址前缀的图片）均完好保留在作品目录直属层，无嵌套冗余目录
	if _, err := os.Stat(filepath.Join(finalAlbumDir, "www.example.com_001.jpg")); err != nil {
		t.Fatalf("带网址前缀的图片被误删或路径层级不对: %v", err)
	}
	if _, err := os.Stat(filepath.Join(finalAlbumDir, "002.jpg")); err != nil {
		t.Fatalf("图片 002.jpg 未正常落盘: %v", err)
	}
	// (c) 三个推广垃圾文件（含只读 .txt）全部被物理剔除
	for _, junkName := range []string{"网站地址www.example.com.txt", "二次元天堂推广.url", "最新地址跳转.html"} {
		if _, err := os.Stat(filepath.Join(finalAlbumDir, junkName)); !os.IsNotExist(err) {
			t.Fatalf("推广垃圾文件 %s 未被自动剔除", junkName)
		}
	}

	// 5. 校验数据库入库与战报状态：
	remArchives, _ := st.ListArchives(ctx, nil)
	if len(remArchives) != 0 {
		t.Fatalf("源压缩包删除后待解压列表应为 0，实际剩 %d", len(remArchives))
	}

	albs, err := st.ListAlbums(ctx, store.AlbumFilter{Limit: 10})
	if err != nil || albs.Total != 1 {
		t.Fatalf("期望自动定向扫描入库 1 套新作品，实际 total=%d err=%v", albs.Total, err)
	}
	if albs.Items[0].ImageCount != 2 {
		t.Fatalf("新入库作品图片数期望为 2，实际 %d", albs.Items[0].ImageCount)
	}

	logs, err := st.ListExtractionLogs(ctx, 10)
	if err != nil || len(logs) != 1 {
		t.Fatalf("期望生成 1 条解压成功战报，实际 len=%d err=%v", len(logs), err)
	}
	logItem := logs[0]
	if logItem.Status != "COMPLETED" || logItem.LayersExtracted != 2 || logItem.MediaExtracted != 2 || logItem.JunkRemoved != 3 || !logItem.SourceDeleted || len(logItem.ExtractedAlbumIDs) != 1 {
		t.Fatalf("解压战报统计与预期不符: %+v", logItem)
	}

	pws, _ := st.ListArchivePasswords(ctx, true)
	foundHit := false
	for _, p := range pws {
		if p.Password == testPwd && p.HitCount >= 1 {
			foundHit = true
		}
	}
	if !foundHit {
		t.Fatalf("密码本未自动保存或未记录命中热度: %+v", pws)
	}
}
