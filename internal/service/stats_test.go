package service

import (
	"context"
	"database/sql"
	"testing"

	"medcare/internal/clock"
	"medcare/internal/model"
)

// 用原始 SQL 造事件，避免为了统计测试去搭整套计划。
func insertEvent(t *testing.T, d *sql.DB, planID, medID int64, date, hhmm, status string, wasMissed bool) {
	t.Helper()
	tm, err := clock.AtLocal(date, hhmm)
	if err != nil {
		t.Fatalf("构造时间失败: %v", err)
	}
	now := clock.FormatTS(clock.NowUTC())
	_, err = d.Exec(
		`INSERT INTO dose_event(plan_id, medicine_id, dose_amount, local_date, scheduled_at,
		    status, was_missed, version, created_at, updated_at)
		 VALUES(?,?,1,?,?,?,?,1,?,?)`,
		planID, medID, date, clock.FormatTS(tm), status, boolToIntLocal(wasMissed), now, now)
	if err != nil {
		t.Fatalf("插入事件失败: %v", err)
	}
}

func boolToIntLocal(b bool) int {
	if b {
		return 1
	}
	return 0
}

// 完成率与按时率的口径：pending 不进分母，补打卡算完成但不算按时。
func TestStatsOverviewRates(t *testing.T) {
	d := openTestDB(t)
	ctx := context.Background()
	med := seedMedicine(t, d, "测试药")
	plan := seedPlan(t, d, med.ID, []string{"09:00"}, 1)

	today := clock.Today()
	d1, _ := clock.AddDays(today, -1)
	d2, _ := clock.AddDays(today, -2)
	d3, _ := clock.AddDays(today, -3)

	// 4 条已完成：1 按时 + 1 补打卡；1 漏服；1 跳过；1 待办
	insertEvent(t, d, plan.ID, med.ID, d3, "09:00", model.EventDone, false)
	insertEvent(t, d, plan.ID, med.ID, d2, "09:00", model.EventDone, true)
	insertEvent(t, d, plan.ID, med.ID, d1, "09:00", model.EventMissed, true)
	insertEvent(t, d, plan.ID, med.ID, today, "09:00", model.EventSkipped, false)
	insertEvent(t, d, plan.ID, med.ID, today, "10:00", model.EventPending, false)

	from, _ := clock.AddDays(today, -7)
	stats := NewStats(d)
	ov, err := stats.Overview(ctx, from, today)
	if err != nil {
		t.Fatalf("统计失败: %v", err)
	}

	if ov.Total != 5 {
		t.Errorf("total = %d, 期望 5", ov.Total)
	}
	if ov.Done != 2 || ov.Missed != 1 || ov.Skipped != 1 || ov.Pending != 1 {
		t.Errorf("状态分布 = done:%d missed:%d skipped:%d pending:%d, 期望 2/1/1/1",
			ov.Done, ov.Missed, ov.Skipped, ov.Pending)
	}
	// 完成率 = 2 / (2 + 1 + 1) = 0.5（pending 不进分母）
	if diff := ov.CompletionRate - 0.5; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("completion_rate = %v, 期望 0.5", ov.CompletionRate)
	}
	// 按时率 = 1 / (2 + 1) ≈ 0.3333
	wantOnTime := 1.0 / 3.0
	if diff := ov.OnTimeRate - wantOnTime; diff > 1e-9 || diff < -1e-9 {
		t.Errorf("on_time_rate = %v, 期望 %v", ov.OnTimeRate, wantOnTime)
	}
	if ov.MissedEver != 2 {
		t.Errorf("missed_ever = %d, 期望 2（含补打卡那条）", ov.MissedEver)
	}
	if ov.MissedDays != 1 {
		t.Errorf("missed_days = %d, 期望 1", ov.MissedDays)
	}
	if ov.Definitions["completion_rate"] == "" {
		t.Error("应下发口径说明")
	}
}

// 连续无漏服：从截止日往前数，无安排的天跳过。
func TestCleanStreak(t *testing.T) {
	d := openTestDB(t)
	ctx := context.Background()
	med := seedMedicine(t, d, "测试药")
	plan := seedPlan(t, d, med.ID, []string{"09:00"}, 1)

	today := clock.Today()
	d1, _ := clock.AddDays(today, -1)
	d2, _ := clock.AddDays(today, -2)
	d3, _ := clock.AddDays(today, -3)

	// 今天完成、昨天完成、前天漏服 → streak = 2
	insertEvent(t, d, plan.ID, med.ID, today, "09:00", model.EventDone, false)
	insertEvent(t, d, plan.ID, med.ID, d1, "09:00", model.EventDone, false)
	insertEvent(t, d, plan.ID, med.ID, d2, "09:00", model.EventMissed, true)
	insertEvent(t, d, plan.ID, med.ID, d3, "09:00", model.EventDone, false)

	from, _ := clock.AddDays(today, -7)
	ov, err := NewStats(d).Overview(ctx, from, today)
	if err != nil {
		t.Fatalf("统计失败: %v", err)
	}
	if ov.CleanStreakDays != 2 {
		t.Errorf("clean_streak_days = %d, 期望 2", ov.CleanStreakDays)
	}
}

// 趋势：每天一个点，没有事件的天也要有（total=0）。
func TestStatsTrendFillsGaps(t *testing.T) {
	d := openTestDB(t)
	ctx := context.Background()
	med := seedMedicine(t, d, "测试药")
	plan := seedPlan(t, d, med.ID, []string{"09:00"}, 1)

	today := clock.Today()
	insertEvent(t, d, plan.ID, med.ID, today, "09:00", model.EventDone, false)

	from, _ := clock.AddDays(today, -4)
	points, err := NewStats(d).Trend(ctx, from, today)
	if err != nil {
		t.Fatalf("趋势失败: %v", err)
	}
	if len(points) != 5 {
		t.Fatalf("趋势点数 = %d, 期望 5", len(points))
	}
	if points[len(points)-1].Done != 1 {
		t.Errorf("今天完成数 = %d, 期望 1", points[len(points)-1].Done)
	}
	if points[0].Total != 0 {
		t.Errorf("最早一天 total = %d, 期望 0", points[0].Total)
	}
}

// 分布：按药品与时段聚合。
func TestStatsBreakdown(t *testing.T) {
	d := openTestDB(t)
	ctx := context.Background()
	med := seedMedicine(t, d, "二甲双胍")
	plan := seedPlan(t, d, med.ID, []string{"08:00", "20:00"}, 1)

	today := clock.Today()
	insertEvent(t, d, plan.ID, med.ID, today, "08:00", model.EventDone, false)
	insertEvent(t, d, plan.ID, med.ID, today, "20:00", model.EventMissed, true)

	from, _ := clock.AddDays(today, -1)
	bd, err := NewStats(d).Breakdown(ctx, from, today)
	if err != nil {
		t.Fatalf("分布失败: %v", err)
	}
	if len(bd.ByMedicine) != 1 {
		t.Fatalf("按药品行数 = %d, 期望 1", len(bd.ByMedicine))
	}
	if bd.ByMedicine[0].Label != "二甲双胍" {
		t.Errorf("药品名 = %q", bd.ByMedicine[0].Label)
	}
	if bd.ByMedicine[0].Total != 2 || bd.ByMedicine[0].Done != 1 {
		t.Errorf("按药品统计 = %+v", bd.ByMedicine[0])
	}
	// 时段：早上 1 条、晚上 1 条
	var morning, evening int
	for _, r := range bd.BySlot {
		switch r.Key {
		case "morning":
			morning = r.Total
		case "evening":
			evening = r.Total
		}
	}
	if morning != 1 || evening != 1 {
		t.Errorf("时段分布 = morning:%d evening:%d, 期望各 1", morning, evening)
	}
	if len(bd.ByWeekday) != 7 {
		t.Errorf("星期分布行数 = %d, 期望 7", len(bd.ByWeekday))
	}
}

// 区间校验：超过 366 天应报错。
func TestStatsRangeValidation(t *testing.T) {
	d := openTestDB(t)
	stats := NewStats(d)
	if _, err := stats.Overview(context.Background(), "2020-01-01", "2026-01-01"); err == nil {
		t.Error("超过 366 天的区间应报错")
	}
	if _, err := stats.Overview(context.Background(), "2026-12-10", "2026-12-01"); err == nil {
		t.Error("结束早于开始应报错")
	}
}
