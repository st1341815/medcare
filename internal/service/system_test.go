package service

import (
	"context"
	"testing"

	"medcare/internal/clock"
	"medcare/internal/db"
	"medcare/internal/model"
	"medcare/internal/store"
)

func TestSystemResetClearsBusinessData(t *testing.T) {
	dir := t.TempDir()
	d, err := db.Open(dir)
	if err != nil {
		t.Fatalf("打开测试库失败: %v", err)
	}
	defer d.Close()
	ctx := context.Background()

	// 造一点业务数据
	med := seedMedicine(t, d, "待清空的药")
	seedPlan(t, d, med.ID, []string{"09:00"}, 1)
	today := clock.Today()
	if _, err := NewPlan(d).EnsureEvents(ctx, today, today); err != nil {
		t.Fatalf("生成待办失败: %v", err)
	}
	if err := store.NewLocationStore(d).Create(ctx, nil, &model.Location{Name: "家里", Kind: "home"}); err != nil {
		t.Fatalf("建地点失败: %v", err)
	}
	// 账号也要建，验证重置后仍能登录
	accounts := store.NewAccountStore(d)
	if _, err := accounts.Ensure(ctx, "admin", "test-pass-1", false); err != nil {
		t.Fatalf("建账号失败: %v", err)
	}

	sys := NewSystem(d, dir)
	res, err := sys.Reset(ctx)
	if err != nil {
		t.Fatalf("重置失败: %v", err)
	}
	if res.Total == 0 {
		t.Error("应该报告删除了若干条数据")
	}

	// 业务表清空
	for _, table := range []string{"medicine", "plan", "dose_event", "location", "batch", "stock_movement"} {
		var n int
		if err := d.QueryRow(`SELECT count(*) FROM ` + table).Scan(&n); err != nil {
			t.Fatalf("查询 %s 失败: %v", table, err)
		}
		if n != 0 {
			t.Errorf("表 %s 还剩 %d 条，期望清空", table, n)
		}
	}

	// 账号保留
	if _, err := accounts.Get(ctx); err != nil {
		t.Errorf("重置后账号应保留，实际 %v", err)
	}

	// 站内渠道要补回来，否则提醒全哑
	var ch int
	if err := d.QueryRow(`SELECT count(*) FROM channel WHERE type = 'inapp'`).Scan(&ch); err != nil {
		t.Fatalf("查询渠道失败: %v", err)
	}
	if ch != 1 {
		t.Errorf("站内渠道数 = %d, 期望 1（重置后应自动重建）", ch)
	}
}

// 重置两次都不应报错（幂等）。
func TestSystemResetIsIdempotent(t *testing.T) {
	dir := t.TempDir()
	d, err := db.Open(dir)
	if err != nil {
		t.Fatalf("打开测试库失败: %v", err)
	}
	defer d.Close()
	ctx := context.Background()
	seedMedicine(t, d, "药")

	sys := NewSystem(d, dir)
	if _, err := sys.Reset(ctx); err != nil {
		t.Fatalf("第一次重置失败: %v", err)
	}
	// 第二次会删掉并重建站内渠道，所以 total 可能是 1 —— 关键是没有业务数据残留
	if _, err := sys.Reset(ctx); err != nil {
		t.Fatalf("第二次重置失败: %v", err)
	}
	var n int
	if err := d.QueryRow(`SELECT count(*) FROM medicine`).Scan(&n); err != nil {
		t.Fatalf("查询药品失败: %v", err)
	}
	if n != 0 {
		t.Errorf("第二次重置后药品数 = %d, 期望 0", n)
	}
	var ch int
	if err := d.QueryRow(`SELECT count(*) FROM channel WHERE type = 'inapp'`).Scan(&ch); err != nil {
		t.Fatalf("查询渠道失败: %v", err)
	}
	if ch != 1 {
		t.Errorf("站内渠道数 = %d, 期望 1", ch)
	}
}
