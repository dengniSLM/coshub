package archive

import "testing"

func TestParse7zzSLTOutput(t *testing.T) {
	sample := `7-Zip (z) 24.08 (x64)
Listing archive: /data/cosplay/001/070

--
Path = /data/cosplay/001/070
Type = 7z
Encrypted = -

----------
Path = 070
Size = 2850000000
Folder = -
Encrypted = +

Path = 二次元天堂-专注分享.url
Size = 128
Folder = -
Encrypted = +

Path = 正片
Size = 0
Folder = +
Encrypted = -

Path = 正片/001.jpg
Size = 12500000
Folder = -
Encrypted = +

Path = 正片/dance.mp4
Size = 180000000
Folder = -
Encrypted = +
`

	got := Parse7zzSLTOutput(sample, 50)
	if !got.ContentEncrypted {
		t.Fatalf("应识别出内容加密标记 Encrypted = +")
	}
	if got.TotalFiles != 4 || got.TotalFolders != 1 {
		t.Fatalf("文件/文件夹计数错误: files=%d folders=%d", got.TotalFiles, got.TotalFolders)
	}
	if got.MediaCount != 2 || got.NestedArchiveCount != 1 || got.JunkCount != 1 {
		t.Fatalf("条目智能分类错误: media=%d nested=%d junk=%d", got.MediaCount, got.NestedArchiveCount, got.JunkCount)
	}
}
