package service

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"medcare/internal/clock"
	"medcare/internal/db"
	"medcare/internal/domain"
	"medcare/internal/model"
	"medcare/internal/store"
)

func openTestDB(t *testing.T) *sql.DB {
	t.Helper()
	d, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatalf("打开测试库失败: %v", err)
	}
	t.Cleanup(func() { d.Close() })
	return d
}

func seedMedicine(t *testing.T, d *sql.DB, name string) *model.Medicine {
	t.Helper()
	ms := store.NewMedicineStore(d)
	m := &model.Medicine{Name: name, Unit: "片"}
	if err := ms.Create(context.Background(), nil, m); err != nil {
		t.Fatalf("建药品失败: %v", err)
	}
	return m
}

func seedPlan(t *testing.T, d *sql.DB, medID int64, times []string, dose float64) *model.Plan {
	t.Helper()
	ps := store.NewPlanStore(d)
	p := &model.Plan{
		MedicineID:           medID,
		DoseAmount:           dose,
		DoseUnit:             "片",
		FrequencyType:        model.FreqDaily,
		Times:                times,
		Status:               model.PlanActive,
		NotificationsEnabled: true,
	}
	if err := ps.Create(context.Background(), nil, p); err != nil {
		t.Fatalf("建计划失败: %v", err)
	}
	return p
}

// 看板：逾期置顶、时段分组、计数。
func TestDashboardOverdueAndGroups(t *testing.T) {
	d := openTestDB(t)
	ctx := context.Background()
	med := seedMedicine(t, d, "二甲双胍")
	plan := seedPlan(t, d, med.ID, []string{"00:00", "23:59"}, 1)

	// 直接插两条今天的待办：一条一定已过（00:00），一条一定未到（23:59）
	today := clock.Today()
	early, err := clock.AtLocal(today, "00:00")
	if err != nil {
		t.Fatalf("构造时间失败: %v", err)
	}
	late, err := clock.AtLocal(today, "23:59")
	if err != nil {
		t.Fatalf("构造时间失败: %v", err)
	}
	es := store.NewEventStore(d)
	for _, tm := range []time.Time{early, late} {
		ok, err := es.CreatePending(ctx, nil, &model.DoseEvent{
			PlanID: plan.ID, MedicineID: med.ID, DoseAmount: 1,
			LocalDate: today, ScheduledAt: tm,
		})
		if err != nil || !ok {
			t.Fatalf("插入待办失败: ok=%v err=%v", ok, err)
		}
	}

	dash := NewDashboard(d)
	res, err := dash.Build(ctx, today)
	if err != nil {
		t.Fatalf("构建看板失败: %v", err)
	}

	if res.Counts["total"] != 2 {
		t.Errorf("总数 = %d, 期望 2", res.Counts["total"])
	}
	if res.Counts["pending"] != 2 {
		t.Errorf("待办 = %d, 期望 2", res.Counts["pending"])
	}
	if res.Counts["overdue"] != 1 {
		t.Errorf("逾期 = %d, 期望 1", res.Counts["overdue"])
	}
	if len(res.Items) != 2 {
		t.Fatalf("条目 = %d, 期望 2", len(res.Items))
	}
	// 逾期置顶：第一条必须是 00:00 那条
	if !res.Items[0].Overdue {
		t.Error("逾期条目应排在最前")
	}
	if res.Items[0].OverdueMinutes <= 0 {
		t.Error("逾期分钟数应大于 0")
	}
	// 分组：00:00 属于 night，23:59 也属于 night，应合成一组
	if len(res.Groups) != 1 {
		t.Errorf("分组数 = %d, 期望 1（都在夜间）", len(res.Groups))
	}
	if len(res.Groups) > 0 && res.Groups[0].Slot != "night" {
		t.Errorf("分组 = %s, 期望 night", res.Groups[0].Slot)
	}
	// 药品信息应被带出来
	if res.Items[0].Medicine.Name != "二甲双胍" {
		t.Errorf("药品名 = %q", res.Items[0].Medicine.Name)
	}
}

// 日历：没有事件的日期也要返回，且完成率口径正确。
func TestCalendarIncludesEmptyDays(t *testing.T) {
	d := openTestDB(t)
	ctx := context.Background()
	med := seedMedicine(t, d, "测试药")
	plan := seedPlan(t, d, med.ID, []string{"09:00"}, 1)

	today := clock.Today()
	es := store.NewEventStore(d)
	tm, _ := clock.AtLocal(today, "09:00")
	if _, err := es.CreatePending(ctx, nil, &model.DoseEvent{
		PlanID: plan.ID, MedicineID: med.ID, DoseAmount: 1,
		LocalDate: today, ScheduledAt: tm,
	}); err != nil {
		t.Fatalf("插入待办失败: %v", err)
	}

	from, _ := clock.AddDays(today, -2)
	dash := NewDashboard(d)
	cal, err := dash.CalendarOf(ctx, from, today)
	if err != nil {
		t.Fatalf("日历失败: %v", err)
	}
	if len(cal.Days) != 3 {
		t.Fatalf("天数 = %d, 期望 3（含两个空日）", len(cal.Days))
	}
	if cal.Days[0].Total != 0 || cal.Days[1].Total != 0 {
		t.Error("无事件的日期 total 应为 0")
	}
	if cal.Days[2].Total != 1 || cal.Days[2].Pending != 1 {
		t.Errorf("今天 total=%d pending=%d, 期望 1/1", cal.Days[2].Total, cal.Days[2].Pending)
	}
	// pending 不进完成率分母
	if cal.Days[2].CompletionRate != 0 {
		t.Errorf("只有 pending 时完成率 = %v, 期望 0", cal.Days[2].CompletionRate)
	}
}

// 日终结算：只动「今天之前」的 pending，今天的不能碰。
func TestSettleMissedOnlyPast(t *testing.T) {
	d := openTestDB(t)
	ctx := context.Background()
	med := seedMedicine(t, d, "测试药")
	plan := seedPlan(t, d, med.ID, []string{"09:00"}, 1)

	today := clock.Today()
	yesterday, _ := clock.AddDays(today, -1)
	es := store.NewEventStore(d)

	for _, date := range []string{yesterday, today} {
		tm, _ := clock.AtLocal(date, "09:00")
		if _, err := es.CreatePending(ctx, nil, &model.DoseEvent{
			PlanID: plan.ID, MedicineID: med.ID, DoseAmount: 1,
			LocalDate: date, ScheduledAt: tm,
		}); err != nil {
			t.Fatalf("插入待办失败: %v", err)
		}
	}

	ev := NewEvent(d)
	n, err := ev.SettleMissed(ctx, today)
	if err != nil {
		t.Fatalf("结算失败: %v", err)
	}
	if n != 1 {
		t.Errorf("结算条数 = %d, 期望 1（只结算昨天）", n)
	}

	// 昨天应为 missed，今天仍 pending
	prev, _ := es.ListByDate(ctx, nil, yesterday)
	if len(prev) != 1 || prev[0].Status != model.EventMissed || !prev[0].WasMissed {
		t.Errorf("昨天的状态 = %+v, 期望 missed 且 was_missed", prev)
	}
	cur, _ := es.ListByDate(ctx, nil, today)
	if len(cur) != 1 || cur[0].Status != model.EventPending {
		t.Errorf("今天的状态 = %+v, 期望 pending（不能提前结算）", cur)
	}
}

// 改计划：未来 pending 被替换，已完成的历史保留，调整记录落库。
func TestUpdatePlanKeepsHistory(t *testing.T) {
	d := openTestDB(t)
	ctx := context.Background()
	med := seedMedicine(t, d, "测试药")
	plan := seedPlan(t, d, med.ID, []string{"09:00"}, 1)

	today := clock.Today()
	tomorrow, _ := clock.AddDays(today, 1)

	ps := NewPlan(d)
	if _, err := ps.EnsureEvents(ctx, today, tomorrow); err != nil {
		t.Fatalf("生成待办失败: %v", err)
	}

	// 把今天 09:00 那条打卡，制造一条历史
	es := store.NewEventStore(d)
	todayEvents, _ := es.ListByDate(ctx, nil, today)
	if len(todayEvents) != 1 {
		t.Fatalf("今天应有 1 条待办，实际 %d", len(todayEvents))
	}
	evSvc := NewEvent(d)
	if _, err := evSvc.Complete(ctx, todayEvents[0].ID, domainCompleteInput()); err != nil {
		t.Fatalf("打卡失败: %v", err)
	}

	// 把计划从 09:00 改成 10:00
	updated, removed, created, err := ps.Update(ctx, plan.ID, PlanUpdateInput{
		MedicineID:           med.ID,
		DoseAmount:           1,
		DoseUnit:             "片",
		Type:                 "oral",
		FrequencyType:        model.FreqDaily,
		Times:                []string{"10:00"},
		NotificationsEnabled: true,
		Reason:               "医生调整服药时间",
	})
	if err != nil {
		t.Fatalf("更新计划失败: %v", err)
	}
	if removed != 1 {
		t.Errorf("清理的旧待办 = %d, 期望 1（明天那条 pending）", removed)
	}
	if created == 0 {
		t.Error("应重建出新待办")
	}
	if len(updated.Times) != 1 || updated.Times[0] != "10:00" {
		t.Errorf("新时间点 = %v, 期望 [10:00]", updated.Times)
	}

	// 今天：09:00 的 done 必须还在，同时新增 10:00 的 pending
	todayAfter, _ := es.ListByDate(ctx, nil, today)
	if len(todayAfter) != 2 {
		t.Fatalf("今天事件数 = %d, 期望 2（历史 done + 新 pending）", len(todayAfter))
	}
	var hasDone, hasNewPending bool
	for _, e := range todayAfter {
		if e.Status == model.EventDone {
			hasDone = true
		}
		if e.Status == model.EventPending && e.ScheduledAt.Equal(mustLocal(t, today, "10:00")) {
			hasNewPending = true
		}
	}
	if !hasDone {
		t.Error("已完成的 09:00 记录被改计划删掉了 —— 历史被破坏")
	}
	if !hasNewPending {
		t.Error("没有生成 10:00 的新待办")
	}

	// 明天：旧 09:00 已删，只剩 10:00
	tomorrowAfter, _ := es.ListByDate(ctx, nil, tomorrow)
	if len(tomorrowAfter) != 1 {
		t.Fatalf("明天事件数 = %d, 期望 1", len(tomorrowAfter))
	}
	if !tomorrowAfter[0].ScheduledAt.Equal(mustLocal(t, tomorrow, "10:00")) {
		t.Errorf("明天的时刻 = %s, 期望 10:00", tomorrowAfter[0].ScheduledAt)
	}

	// 调整记录
	var n int
	if err := d.QueryRow(`SELECT COUNT(*) FROM plan_adjustment WHERE plan_id = ?`, plan.ID).Scan(&n); err != nil {
		t.Fatalf("查询调整记录失败: %v", err)
	}
	if n != 1 {
		t.Errorf("调整记录 = %d 条, 期望 1", n)
	}
}

// 暂停计划后编辑：旧待办清掉，但不再重建。
func TestUpdatePausedPlanDoesNotRebuild(t *testing.T) {
	d := openTestDB(t)
	ctx := context.Background()
	med := seedMedicine(t, d, "测试药")
	plan := seedPlan(t, d, med.ID, []string{"09:00"}, 1)

	today := clock.Today()
	ps := NewPlan(d)
	if _, err := ps.EnsureEvents(ctx, today, today); err != nil {
		t.Fatalf("生成待办失败: %v", err)
	}
	if err := store.NewPlanStore(d).SetStatus(ctx, nil, plan.ID, model.PlanPaused); err != nil {
		t.Fatalf("暂停失败: %v", err)
	}

	_, removed, created, err := ps.Update(ctx, plan.ID, PlanUpdateInput{
		MedicineID: med.ID, DoseAmount: 1, DoseUnit: "片", Type: "oral",
		FrequencyType: model.FreqDaily, Times: []string{"11:00"},
		NotificationsEnabled: true,
	})
	if err != nil {
		t.Fatalf("更新失败: %v", err)
	}
	if removed != 1 {
		t.Errorf("清理数 = %d, 期望 1", removed)
	}
	if created != 0 {
		t.Errorf("暂停的计划不该重建待办，实际新建 %d 条", created)
	}
}

// 预览：未来 7 天，每天 2 次 → 14 条。
func TestPreviewPlan(t *testing.T) {
	d := openTestDB(t)
	ctx := context.Background()
	med := seedMedicine(t, d, "测试药")
	plan := seedPlan(t, d, med.ID, []string{"08:00", "20:00"}, 1)

	ps := NewPlan(d)
	times, err := ps.Preview(ctx, plan.ID, 7)
	if err != nil {
		t.Fatalf("预览失败: %v", err)
	}
	if len(times) != 14 {
		t.Errorf("预览条数 = %d, 期望 14", len(times))
	}
	// 必须严格升序
	for i := 1; i < len(times); i++ {
		if !times[i].After(times[i-1]) {
			t.Fatalf("预览结果未升序")
		}
	}
}

func mustLocal(t *testing.T, date, hhmm string) time.Time {
	t.Helper()
	tm, err := clock.AtLocal(date, hhmm)
	if err != nil {
		t.Fatalf("构造时间失败: %v", err)
	}
	return tm
}

// domainCompleteInput 打卡但不扣库存：这些用例只关心事件与计划的关系，
// 库存扣减已有独立用例覆盖。
func domainCompleteInput() domain.CompleteInput {
	return domain.CompleteInput{DeductStock: false}
}
