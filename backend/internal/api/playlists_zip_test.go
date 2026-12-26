package api

import (
	"archive/zip"
	"bytes"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestStreamFilesAsZipStoreModeAndDedup(t *testing.T) {
	dir := t.TempDir()
	f1 := filepath.Join(dir, "01.jpg")
	f2 := filepath.Join(dir, "sub_01.jpg")
	if err := os.WriteFile(f1, []byte("photo_one_raw_4k_bytes"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f2, []byte("photo_two_duplicate_name_bytes"), 0o644); err != nil {
		t.Fatal(err)
	}

	var buf bytes.Buffer
	sources := []ZipSourceFile{
		{AbsPath: f1, EntryPathHint: "精选/01.jpg"},
		// 故意传入重名 EntryPathHint 验证自动防覆盖重命名 01_2.jpg
		{AbsPath: f2, EntryPathHint: "精选/01.jpg"},
		// 不存在的文件应安全跳过而不破坏整个流
		{AbsPath: filepath.Join(dir, "missing.jpg"), EntryPathHint: "精选/missing.jpg"},
	}

	written, err := StreamFilesAsZip(&buf, sources)
	if err != nil {
		t.Fatalf("StreamFilesAsZip 失败: %v", err)
	}
	if written != 2 {
		t.Fatalf("期望写入 2 个有效文件, got=%d", written)
	}

	zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatalf("解析输出 ZIP 流失败: %v", err)
	}
	if len(zr.File) != 2 {
		t.Fatalf("ZIP 归档内应有 2 个条目, got=%d", len(zr.File))
	}

	gotEntries := make(map[string]string)
	for _, zf := range zr.File {
		if zf.Method != zip.Store {
			t.Fatalf("媒体文件应采用零压缩 zip.Store 模式, got=%d", zf.Method)
		}
		rc, err := zf.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(rc)
		_ = rc.Close()
		gotEntries[zf.Name] = string(b)
	}

	if gotEntries["精选/01.jpg"] != "photo_one_raw_4k_bytes" {
		t.Fatalf("首个文件内容不匹配: %v", gotEntries)
	}
	if gotEntries["精选/01_2.jpg"] != "photo_two_duplicate_name_bytes" {
		t.Fatalf("重名文件未自动重命名为 精选/01_2.jpg: %v", gotEntries)
	}
}
