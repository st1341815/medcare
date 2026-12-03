package service

import (
	"context"
	"testing"
	"time"

	"medcare/internal/db"
)

func newBackupForTest(t *testing.T) *Backup {
	t.Helper()
	dir := t.TempDir()
	d, err := db.Open(dir)
	if err != nil {
		t.Fatalf("打开测试库失败: %v", err)
	}
	t.Cleanup(func() { d.Close() })
	return NewBackup(d, dir)
}

// 配置能存能读，但密钥不回传。
func TestS3ConfigRoundtrip(t *testing.T) {
	b := newBackupForTest(t)
	ctx := context.Background()

	if err := b.SaveS3Config(ctx, S3Config{
		Enabled:   true,
		Endpoint:  "http://127.0.0.1:9100",
		Bucket:    "medcare-backup",
		Prefix:    "medcare",
		AccessKey: "AK123",
		SecretKey: "SK456",
		PathStyle: true,
	}); err != nil {
		t.Fatalf("保存配置失败: %v", err)
	}

	got := b.S3Config(ctx)
	if !got.Enabled || got.Endpoint != "http://127.0.0.1:9100" {
		t.Errorf("读回的配置不对: %+v", got)
	}
	if got.Prefix != "medcare/" {
		t.Errorf("Prefix 应自动补斜杠，实际 %q", got.Prefix)
	}
	if !got.HasSecret {
		t.Error("应标记为已设置密钥")
	}
	if got.SecretKey != "" {
		t.Error("密钥不应回传到前端")
	}
}

// 前端拿到的是掩码值（空），留空保存不能把真密钥覆盖掉。
func TestSaveS3ConfigKeepsSecretWhenBlank(t *testing.T) {
	b := newBackupForTest(t)
	ctx := context.Background()

	if err := b.SaveS3Config(ctx, S3Config{
		Enabled: true, Endpoint: "http://127.0.0.1:9100",
		Bucket: "bk", AccessKey: "AK", SecretKey: "REAL-SECRET",
	}); err != nil {
		t.Fatalf("首次保存失败: %v", err)
	}

	// 模拟前端编辑：密钥框留空
	if err := b.SaveS3Config(ctx, S3Config{
		Enabled: true, Endpoint: "http://127.0.0.1:9100",
		Bucket: "bk2", AccessKey: "AK", SecretKey: "",
	}); err != nil {
		t.Fatalf("再次保存失败: %v", err)
	}

	if got := b.get(ctx, settingS3SecretKey, ""); got != "REAL-SECRET" {
		t.Errorf("密钥被覆盖成了 %q，应保持原值", got)
	}
	if got := b.S3Config(ctx); got.Bucket != "bk2" {
		t.Errorf("其它字段应更新，实际 bucket=%q", got.Bucket)
	}
}

// 首次启用必须给密钥。
func TestSaveS3ConfigRequiresSecretOnFirstEnable(t *testing.T) {
	b := newBackupForTest(t)
	err := b.SaveS3Config(context.Background(), S3Config{
		Enabled: true, Endpoint: "http://127.0.0.1:9100",
		Bucket: "bk", AccessKey: "AK",
	})
	if err == nil {
		t.Error("首次启用且没给密钥时应报错")
	}
}

// Endpoint 必须带 http(s)://。
func TestSaveS3ConfigValidatesEndpoint(t *testing.T) {
	b := newBackupForTest(t)
	err := b.SaveS3Config(context.Background(), S3Config{
		Enabled: false, Endpoint: "127.0.0.1:9100",
	})
	if err == nil {
		t.Error("缺少 scheme 的 Endpoint 应被拒绝")
	}
}

// 到点判断：命中 HH:MM 且今天没跑过。
func TestShouldRunNow(t *testing.T) {
	b := newBackupForTest(t)
	ctx := context.Background()

	if err := b.SaveScheduleConfig(ctx, ScheduleConfig{Enabled: true, Time: "03:00", Keep: 7}); err != nil {
		t.Fatalf("保存定时配置失败: %v", err)
	}

	at3 := time.Date(2026, 12, 3, 3, 0, 0, 0, time.Local)
	if !b.ShouldRunNow(ctx, at3) {
		t.Error("03:00 应触发")
	}
	if b.ShouldRunNow(ctx, at3.Add(time.Minute)) {
		t.Error("03:01 不应触发")
	}

	// 跑过之后当天不再触发
	_ = b.set(ctx, settingLastRunDate, "2026-12-03")
	if b.ShouldRunNow(ctx, at3) {
		t.Error("当天已跑过，不应重复触发")
	}

	// 关闭开关后永不触发
	_ = b.SaveScheduleConfig(ctx, ScheduleConfig{Enabled: false, Time: "03:00"})
	_ = b.set(ctx, settingLastRunDate, "")
	if b.ShouldRunNow(ctx, at3) {
		t.Error("开关关闭时不应触发")
	}
}

// 时间格式校验。
func TestSaveScheduleConfigValidatesTime(t *testing.T) {
	b := newBackupForTest(t)
	for _, bad := range []string{"25:00", "3:70", "abc", "03-00"} {
		if err := b.SaveScheduleConfig(context.Background(), ScheduleConfig{Enabled: true, Time: bad}); err == nil {
			t.Errorf("时间 %q 应被拒绝", bad)
		}
	}
}

// 清理旧备份只保留最近 N 份。
func TestPruneOldKeepsNewest(t *testing.T) {
	b := newBackupForTest(t)
	ctx := context.Background()

	for i := 0; i < 5; i++ {
		if _, err := b.Create(ctx); err != nil {
			t.Fatalf("创建备份失败: %v", err)
		}
		// 备份名精度到秒，拉开时间避免同名覆盖
		time.Sleep(1100 * time.Millisecond)
	}
	before, _ := b.List()
	if len(before) < 5 {
		t.Fatalf("备份数 = %d, 期望至少 5", len(before))
	}

	b.pruneOld(ctx, 2)
	after, _ := b.List()
	if len(after) != 2 {
		t.Errorf("清理后备份数 = %d, 期望 2", len(after))
	}
}
