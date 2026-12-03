package service

import (
	"context"
	"testing"

	"medcare/internal/clock"
	"medcare/internal/model"
	"medcare/internal/store"
)

// 开处方会为每种药生成一条计划，并排出待办。
func TestCreatePrescriptionGeneratesPlans(t *testing.T) {
	d := openTestDB(t)
	ctx := context.Background()
	m1 := seedMedicine(t, d, "二甲双胍")
	m2 := seedMedicine(t, d, "阿托伐他汀")

	svc := NewPrescription(d, nil)
	today := clock.Today()
	end, _ := clock.AddDays(today, 6)

	p, events, err := svc.Create(ctx, PrescriptionInput{
		Title:     "12 月复诊处方",
		Hospital:  "社区医院",
		Doctor:    "张医生",
		StartDate: today,
		EndDate:   end,
		Items: []PrescriptionItemInput{
			{MedicineID: m1.ID, DoseAmount: 1, DoseUnit: "片", FrequencyType: model.FreqDaily, Times: []string{"08:00", "20:00"}},
			{MedicineID: m2.ID, DoseAmount: 1, DoseUnit: "片", FrequencyType: model.FreqDaily, Times: []string{"12:30"}},
		},
	})
	if err != nil {
		t.Fatalf("开处方失败: %v", err)
	}
	if p.ID == 0 {
		t.Fatal("处方 ID 为空")
	}
	if len(p.Items) != 2 {
		t.Fatalf("处方项 = %d, 期望 2", len(p.Items))
	}
	if events == 0 {
		t.Error("应该排出了待办事件")
	}

	// 每条处方项都对应一条计划
	plans, err := store.NewPlanStore(d).ListByPrescription(ctx, nil, p.ID)
	if err != nil {
		t.Fatalf("查询处方计划失败: %v", err)
	}
	if len(plans) != 2 {
		t.Fatalf("处方计划 = %d 条, 期望 2", len(plans))
	}
	for _, pl := range plans {
		if pl.PrescriptionID == nil || *pl.PrescriptionID != p.ID {
			t.Errorf("计划 %d 未关联处方", pl.ID)
		}
		if pl.EndDate != end {
			t.Errorf("计划结束日期 = %q, 期望 %q", pl.EndDate, end)
		}
	}

	// 今天的待办应该已经生成
	todays, _ := store.NewEventStore(d).ListByDate(ctx, nil, today)
	if len(todays) != 3 { // 2 + 1
		t.Errorf("今日待办 = %d 条, 期望 3", len(todays))
	}
}

// 空处方应被拒绝。
func TestCreatePrescriptionRequiresItems(t *testing.T) {
	d := openTestDB(t)
	svc := NewPrescription(d, nil)
	if _, _, err := svc.Create(context.Background(), PrescriptionInput{Title: "空处方"}); err == nil {
		t.Error("没有药品的处方应被拒绝")
	}
}

// 结束日期早于开始日期应被拒绝。
func TestCreatePrescriptionRejectsBadRange(t *testing.T) {
	d := openTestDB(t)
	ctx := context.Background()
	m := seedMedicine(t, d, "测试药")
	svc := NewPrescription(d, nil)

	_, _, err := svc.Create(ctx, PrescriptionInput{
		StartDate: "2026-12-10",
		EndDate:   "2026-12-01",
		Items:     []PrescriptionItemInput{{MedicineID: m.ID, DoseAmount: 1, Times: []string{"09:00"}}},
	})
	if err == nil {
		t.Error("结束早于开始应报错")
	}
}

// 作废处方：关联计划结束、未来待办清空、不能重复作废。
func TestVoidPrescription(t *testing.T) {
	d := openTestDB(t)
	ctx := context.Background()
	m := seedMedicine(t, d, "测试药")
	svc := NewPrescription(d, nil)

	today := clock.Today()
	p, _, err := svc.Create(ctx, PrescriptionInput{
		Title:     "待作废处方",
		StartDate: today,
		Items: []PrescriptionItemInput{
			{MedicineID: m.ID, DoseAmount: 1, DoseUnit: "片", FrequencyType: model.FreqDaily, Times: []string{"09:00"}},
		},
	})
	if err != nil {
		t.Fatalf("开处方失败: %v", err)
	}

	got, ended, err := svc.Void(ctx, p.ID)
	if err != nil {
		t.Fatalf("作废失败: %v", err)
	}
	if got.Status != model.PrescriptionVoided {
		t.Errorf("状态 = %s, 期望 voided", got.Status)
	}
	if got.VoidedAt == nil {
		t.Error("作废时间未记录")
	}
	if ended != 1 {
		t.Errorf("结束计划数 = %d, 期望 1", ended)
	}

	// 计划应为 ended
	plans, _ := store.NewPlanStore(d).ListByPrescription(ctx, nil, p.ID)
	for _, pl := range plans {
		if pl.Status != model.PlanEnded {
			t.Errorf("计划状态 = %s, 期望 ended", pl.Status)
		}
	}

	// 今天及以后的待办应被清空
	todays, _ := store.NewEventStore(d).ListByDate(ctx, nil, today)
	if len(todays) != 0 {
		t.Errorf("作废后今日待办 = %d 条, 期望 0", len(todays))
	}

	// 重复作废应报错
	if _, _, err := svc.Void(ctx, p.ID); err == nil {
		t.Error("重复作废应报错")
	}
}

// 到期检查：end_date 是昨天的处方会被收尾并标记已通知。
func TestCheckExpired(t *testing.T) {
	d := openTestDB(t)
	ctx := context.Background()
	m := seedMedicine(t, d, "测试药")
	svc := NewPrescription(d, nil)

	today := clock.Today()
	yesterday, _ := clock.AddDays(today, -1)
	start, _ := clock.AddDays(today, -5)

	p, _, err := svc.Create(ctx, PrescriptionInput{
		Title:     "已到期处方",
		StartDate: start,
		EndDate:   yesterday,
		Items: []PrescriptionItemInput{
			{MedicineID: m.ID, DoseAmount: 1, DoseUnit: "片", FrequencyType: model.FreqDaily, Times: []string{"09:00"}},
		},
	})
	if err != nil {
		t.Fatalf("开处方失败: %v", err)
	}

	handled, _, err := svc.CheckExpired(ctx)
	if err != nil {
		t.Fatalf("到期检查失败: %v", err)
	}
	if handled != 1 {
		t.Errorf("处理数 = %d, 期望 1", handled)
	}

	got, _ := svc.Get(ctx, p.ID)
	if got.Status != model.PrescriptionExpired {
		t.Errorf("状态 = %s, 期望 expired", got.Status)
	}
	if got.NotifiedAt == nil {
		t.Error("应标记到期通知已推送")
	}

	// 再跑一次不应重复处理
	again, _, _ := svc.CheckExpired(ctx)
	if again != 0 {
		t.Errorf("重复检查处理数 = %d, 期望 0", again)
	}
}

// 今天到期的处方不该被提前收尾（最后一天的药还没吃）。
func TestCheckExpiredSkipsToday(t *testing.T) {
	d := openTestDB(t)
	ctx := context.Background()
	m := seedMedicine(t, d, "测试药")
	svc := NewPrescription(d, nil)

	today := clock.Today()
	if _, _, err := svc.Create(ctx, PrescriptionInput{
		Title:     "今天到期",
		StartDate: today,
		EndDate:   today,
		Items: []PrescriptionItemInput{
			{MedicineID: m.ID, DoseAmount: 1, Times: []string{"09:00"}},
		},
	}); err != nil {
		t.Fatalf("开处方失败: %v", err)
	}

	handled, _, err := svc.CheckExpired(ctx)
	if err != nil {
		t.Fatalf("到期检查失败: %v", err)
	}
	if handled != 0 {
		t.Errorf("今天到期的处方不应被处理，实际处理 %d 条", handled)
	}
}
