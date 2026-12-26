package maintenance

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestVisitorPinLifecycleAndBruteForceLockout(t *testing.T) {
	cacheDir := t.TempDir()
	mgr := NewManager(nil, nil, nil, cacheDir, "0.4.0", nil)

	if mgr.IsPinEnabled() {
		t.Fatalf("初始状态下 PIN 门禁应为未开启")
	}
	if !mgr.VerifySessionToken("") {
		t.Fatalf("未开启 PIN 时空令牌应直接放行")
	}

	// 非 4 位数字应被拒绝
	for _, invalid := range []string{"123", "12345", "12a4", "abcd"} {
		if _, err := mgr.SetVisitorPin(context.Background(), invalid); err == nil {
			t.Fatalf("非法 PIN %q 应返回校验错误", invalid)
		}
	}

	// 设置合法 4 位 PIN
	token1, err := mgr.SetVisitorPin(context.Background(), "2580")
	if err != nil || token1 == "" {
		t.Fatalf("设置合法 4 位 PIN 失败: token=%q err=%v", token1, err)
	}
	if !mgr.IsPinEnabled() {
		t.Fatalf("设置 PIN 后 IsPinEnabled 应为 true")
	}
	if mgr.VerifySessionToken("") {
		t.Fatalf("启用 PIN 后空令牌应拒绝")
	}
	if !mgr.VerifySessionToken(token1) {
		t.Fatalf("启用 PIN 后下发的会话令牌应校验通过")
	}

	// 验证正确 PIN
	gotToken, ok, retrySec := mgr.VerifyVisitorPin("192.168.9.88", "2580")
	if !ok || retrySec != 0 || gotToken != token1 {
		t.Fatalf("正确 PIN 校验异常: ok=%v retry=%d token=%q", ok, retrySec, gotToken)
	}

	// 验证连续 5 次错误触发 60 秒防暴力锁定
	attackerIP := "192.168.9.99"
	for i := 1; i <= 4; i++ {
		_, ok, retry := mgr.VerifyVisitorPin(attackerIP, "0000")
		if ok || retry != 0 {
			t.Fatalf("第 %d 次错误不应提前锁定: ok=%v retry=%d", i, ok, retry)
		}
	}
	_, ok, retry := mgr.VerifyVisitorPin(attackerIP, "0000")
	if ok || retry <= 0 {
		t.Fatalf("第 5 次连续错误应触发 60 秒锁定，实际 ok=%v retry=%d", ok, retry)
	}
	// 锁定期间即使输入正确 PIN 也应拒绝，其他正常设备不受影响
	if _, ok, retry := mgr.VerifyVisitorPin(attackerIP, "2580"); ok || retry <= 0 {
		t.Fatalf("被锁定 IP 在冷却期内应被拒绝")
	}
	if _, ok, _ := mgr.VerifyVisitorPin("192.168.9.88", "2580"); !ok {
		t.Fatalf("其他正常 IP 不应受锁定影响")
	}

	// 更换新 PIN 后旧设备令牌立即失效
	token2, err := mgr.SetVisitorPin(context.Background(), "8095")
	if err != nil {
		t.Fatalf("更换新 PIN 失败: %v", err)
	}
	if mgr.VerifySessionToken(token1) {
		t.Fatalf("更换 PIN 后旧会话令牌应立即失效")
	}
	if !mgr.VerifySessionToken(token2) {
		t.Fatalf("新会话令牌应校验通过")
	}

	// 关闭 PIN 门禁
	if _, err := mgr.SetVisitorPin(context.Background(), ""); err != nil {
		t.Fatalf("关闭 PIN 门禁失败: %v", err)
	}
	if mgr.IsPinEnabled() {
		t.Fatalf("关闭后 IsPinEnabled 应为 false")
	}
}

func TestSnapshotPruneAndSafePath(t *testing.T) {
	cacheDir := t.TempDir()
	mgr := NewManager(nil, nil, nil, cacheDir, "0.4.0", nil)
	backupDir := filepath.Join(cacheDir, "backups")

	// 构造 4 份自动快照 + 1 份手动快照
	files := []string{
		"coshub-backup-auto-20261220-010000.json",
		"coshub-backup-auto-20261221-010000.json",
		"coshub-backup-manual-20261222-010000.json",
		"coshub-backup-auto-20261223-010000.json",
		"coshub-backup-auto-20261224-010000.json",
	}
	baseTime := time.Now().Add(-5 * time.Hour)
	for i, name := range files {
		abs := filepath.Join(backupDir, name)
		content := []byte(`{"schemaVersion":1,"summary":{"cosers":12,"albums":350}}`)
		if err := os.WriteFile(abs, content, 0o644); err != nil {
			t.Fatal(err)
		}
		mt := baseTime.Add(time.Duration(i) * time.Hour)
		_ = os.Chtimes(abs, mt, mt)
	}

	// 限制自动快照仅保留最新 2 份（手动快照应始终保留）
	keep := 2
	if _, err := mgr.UpdateSettings(context.Background(), UpdateSettingsInput{
		AutoBackupKeepCount: &keep,
	}); err != nil {
		t.Fatalf("更新保留份数失败: %v", err)
	}

	remaining, err := mgr.ListSnapshots()
	if err != nil {
		t.Fatalf("列出快照失败: %v", err)
	}
	if len(remaining) != 3 {
		t.Fatalf("期望保留 2 份最新自动快照 + 1 份手动快照 = 3 份，实际=%d", len(remaining))
	}
	hasManual := false
	for _, entry := range remaining {
		if !entry.IsAuto {
			hasManual = true
		}
		if entry.Summary == nil || entry.Summary.Albums != 350 {
			t.Fatalf("期望解析出快照 summary.albums=350，实际=%+v", entry.Summary)
		}
	}
	if !hasManual {
		t.Fatalf("手动快照不应被自动滚动淘汰策略误删")
	}

	// 验证路径穿越防护
	for _, unsafeName := range []string{"../secret.json", "sub/a.json", "notjson.txt", ".."} {
		if _, err := mgr.ReadSnapshotBytes(unsafeName); err == nil {
			t.Fatalf("期望路径穿越文件名 %q 被拦截", unsafeName)
		}
	}
}
