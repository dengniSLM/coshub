package store

import (
	"context"
	"os"
	"testing"
)

func TestArchivePasswordsAndExtractionLogs(t *testing.T) {
	dbURL := os.Getenv("TEST_DATABASE_URL")
	if dbURL == "" {
		t.Skip("未设置 TEST_DATABASE_URL，跳过密码本与解压战报集成测试")
	}

	ctx := context.Background()
	st, err := Open(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	if _, err := st.Pool().Exec(ctx, `TRUNCATE archive_passwords, archive_extraction_logs, cosers RESTART IDENTITY CASCADE`); err != nil {
		t.Fatal(err)
	}

	// 1. 测试幂等种子化
	seeded, err := st.SeedArchivePasswords(ctx, []string{"test_pwd_alpha", "test_pwd_beta", "test_pwd_alpha"}, "环境变量预置")
	if err != nil || seeded != 2 {
		t.Fatalf("首次种子化期望插入 2 条，实际 seeded=%d err=%v", seeded, err)
	}
	seededAgain, err := st.SeedArchivePasswords(ctx, []string{"test_pwd_alpha"}, "环境变量预置")
	if err != nil || seededAgain != 0 {
		t.Fatalf("重复种子化期望插入 0 条，实际 seeded=%d err=%v", seededAgain, err)
	}

	// 2. 测试命中热度累加与按热度降序读取
	if err := st.RecordArchivePasswordHit(ctx, "test_pwd_beta"); err != nil {
		t.Fatal(err)
	}
	if err := st.RecordArchivePasswordHit(ctx, "test_pwd_beta"); err != nil {
		t.Fatal(err)
	}

	list, err := st.ListArchivePasswords(ctx, true)
	if err != nil || len(list) != 2 {
		t.Fatalf("查询启用密码失败: len=%d err=%v", len(list), err)
	}
	if list[0].Password != "test_pwd_beta" || list[0].HitCount != 2 {
		t.Fatalf("期望热度最高的密码排在首位: got=%+v", list[0])
	}

	// 3. 测试停用、Upsert 重新启用与删除
	disabled := false
	newNote := "暂时停用"
	patched, err := st.PatchArchivePassword(ctx, list[1].ID, PatchArchivePasswordInput{
		Note:    &newNote,
		Enabled: &disabled,
	})
	if err != nil || patched.Enabled || patched.Note != "暂时停用" {
		t.Fatalf("停用密码失败: %+v err=%v", patched, err)
	}

	enabledList, err := st.ListArchivePasswords(ctx, true)
	if err != nil || len(enabledList) != 1 {
		t.Fatalf("过滤启用密码期望剩 1 条，实际 %d", len(enabledList))
	}

	reEnabled, err := st.UpsertArchivePassword(ctx, "test_pwd_alpha", "手动恢复启用")
	if err != nil || !reEnabled.Enabled || reEnabled.Note != "手动恢复启用" {
		t.Fatalf("Upsert 恢复启用失败: %+v err=%v", reEnabled, err)
	}

	if err := st.DeleteArchivePassword(ctx, reEnabled.ID); err != nil {
		t.Fatalf("删除密码失败: %v", err)
	}

	// 4. 测试解压历史战报写入与读取
	archID := int64(63)
	logEntry, err := st.InsertExtractionLog(ctx, CreateExtractionLogInput{
		ArchiveID:         &archID,
		CoserName:         "森萝财团",
		BatchLabel:        "062-069 [FREE]",
		RelPath:           "001森萝财团/062-069 [FREE]/063",
		FileName:          "063",
		Status:            "COMPLETED",
		LayersExtracted:   2,
		MediaExtracted:    15,
		JunkRemoved:       4,
		JunkFreedBytes:    2140,
		SourceDeleted:     true,
		SourceFreedBytes:  83723498,
		ExtractedPaths:    []string{"001森萝财团/062-069 [FREE]/NO.063_测试套图 [15P]"},
		ExtractedAlbumIDs: []int64{3401},
		DurationMs:        420,
	})
	if err != nil || logEntry.ID <= 0 {
		t.Fatalf("写入解压战报失败: %v", err)
	}

	logs, err := st.ListExtractionLogs(ctx, 10)
	if err != nil || len(logs) != 1 {
		t.Fatalf("读取解压战报失败: len=%d err=%v", len(logs), err)
	}
	if logs[0].LayersExtracted != 2 || logs[0].JunkRemoved != 4 || !logs[0].SourceDeleted || len(logs[0].ExtractedAlbumIDs) != 1 {
		t.Fatalf("解压战报字段不匹配: %+v", logs[0])
	}
}
