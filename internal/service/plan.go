package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"medcare/internal/clock"
	"medcare/internal/domain"
	"medcare/internal/model"
	"medcare/internal/store"
)

// Plan 用药计划服务：排程展开 + 生成待办事件。
type Plan struct {
	DB      *sql.DB
	Plans   *store.PlanStore
	Events  *store.EventStore
}

func NewPlan(db *sql.DB) *Plan {
	return &Plan{
		DB:     db,
		Plans:  store.NewPlanStore(db),
		Events: store.NewEventStore(db),
	}
}

// EnsureEvents 为 [fromDate, toDate] 生成待办事件。
//
// 幂等：靠 dose_event 的 UNIQUE(plan_id, scheduled_at) + INSERT OR IGNORE，
// 重复调用只会补新增的时刻，不会重复插入、也不会覆盖已有打卡记录。
// 返回新建条数。
func (s *Plan) EnsureEvents(ctx context.Context, fromDate, toDate string) (int, error) {
	plans, err := s.Plans.ListActive(ctx, nil)
	if err != nil {
		return 0, err
	}
	if len(plans) == 0 {
		return 0, nil
	}

	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("开启事务失败: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	created := 0
	for _, p := range plans {
		in := ExpandInputOf(p)
		times, err := domain.ExpandPlan(in, fromDate, toDate)
		if err != nil {
			// 单个计划配置有问题时跳过它，不影响其他计划的待办生成。
			continue
		}
		for _, t := range times {
			ev := &model.DoseEvent{
				PlanID:      p.ID,
				MedicineID:  p.MedicineID,
				DoseAmount:  p.DoseAmount,
				LocalDate:   clock.LocalDate(t),
				ScheduledAt: t,
			}
			ok, err := s.Events.CreatePending(ctx, tx, ev)
			if err != nil {
				return created, err
			}
			if ok {
				created++
			}
		}
	}
	if err := tx.Commit(); err != nil {
		return created, fmt.Errorf("提交事务失败: %w", err)
	}
	return created, nil
}

// ExpandInputOf 把存储模型转成排程纯函数的输入。
func ExpandInputOf(p model.Plan) domain.ExpandInput {
	return domain.ExpandInput{
		FrequencyType:  p.FrequencyType,
		Times:          p.Times,
		IntervalDays:   p.IntervalDays,
		IntervalHours:  p.IntervalHours,
		Weekdays:       p.Weekdays,
		CustomSchedule: p.CustomSchedule,
		AnchorDate:     p.AnchorDate,
		StartDate:      p.StartDate,
		EndDate:        p.EndDate,
		StartAt:        p.StartAt,
	}
}

// PlanUpdateInput 是计划编辑的输入。
type PlanUpdateInput struct {
	MedicineID           int64
	Title                string
	DoseAmount           float64
	DoseUnit             string
	Type                 string
	FrequencyType        string
	IntervalDays         int
	IntervalHours        int
	Weekdays             []int
	Times                []string
	CustomSchedule       []model.ScheduleDay
	AnchorDate           string
	StartDate            string
	EndDate              string
	StartAt              *time.Time
	LocationID           *int64
	NotificationsEnabled bool
	Note                 string
	Reason               string
}

// Update 更新计划并重建未来待办，返回（新计划，清理的旧待办数，新建数）。
//
// 这是原项目踩坑最多的地方，规则如下：
//   - 只删「今天及以后」的 pending：过去的和已完成的都是历史，不能动；
//   - 重建也从今天开始：不往过去补造待办，否则一改计划就凭空多出一堆「漏服」；
//   - 暂停/结束的计划不重建：留着旧事件反而是错的，所以先删后不建；
//   - 改前改后都写进 plan_adjustment，历史不覆盖。
func (s *Plan) Update(ctx context.Context, id int64, in PlanUpdateInput) (*model.Plan, int, int, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, 0, 0, fmt.Errorf("开启事务失败: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	old, err := s.Plans.Get(ctx, tx, id)
	if err != nil {
		return nil, 0, 0, err
	}

	updated := *old
	updated.MedicineID = in.MedicineID
	updated.Title = in.Title
	updated.DoseAmount = in.DoseAmount
	updated.DoseUnit = in.DoseUnit
	updated.Type = in.Type
	updated.FrequencyType = in.FrequencyType
	updated.IntervalDays = in.IntervalDays
	updated.IntervalHours = in.IntervalHours
	updated.Weekdays = in.Weekdays
	updated.Times = in.Times
	updated.CustomSchedule = in.CustomSchedule
	updated.AnchorDate = in.AnchorDate
	updated.StartDate = in.StartDate
	updated.EndDate = in.EndDate
	updated.StartAt = in.StartAt
	updated.LocationID = in.LocationID
	updated.NotificationsEnabled = in.NotificationsEnabled
	updated.Note = in.Note

	if err := s.Plans.Update(ctx, tx, &updated); err != nil {
		return nil, 0, 0, err
	}

	today := clock.Today()
	removed, err := s.Events.DeleteFuturePending(ctx, tx, id, today)
	if err != nil {
		return nil, 0, 0, err
	}

	created := 0
	if updated.Status == model.PlanActive {
		toDate, err := clock.AddDays(today, 30)
		if err != nil {
			return nil, 0, 0, err
		}
		times, err := domain.ExpandPlan(ExpandInputOf(updated), today, toDate)
		if err != nil {
			return nil, 0, 0, fmt.Errorf("新配置无法排出用药时间: %w", err)
		}
		for _, t := range times {
			ev := &model.DoseEvent{
				PlanID:      updated.ID,
				MedicineID:  updated.MedicineID,
				DoseAmount:  updated.DoseAmount,
				LocalDate:   clock.LocalDate(t),
				ScheduledAt: t,
			}
			ok, err := s.Events.CreatePending(ctx, tx, ev)
			if err != nil {
				return nil, 0, 0, err
			}
			if ok {
				created++
			}
		}
	}

	before, _ := json.Marshal(old)
	after, _ := json.Marshal(updated)
	if err := store.LogAdjustment(ctx, tx, id, string(before), string(after), in.Reason); err != nil {
		return nil, 0, 0, err
	}

	if err := tx.Commit(); err != nil {
		return nil, 0, 0, fmt.Errorf("提交事务失败: %w", err)
	}
	return &updated, int(removed), created, nil
}

// Preview 返回计划从今天起未来 days 天的全部用药时刻（UTC 存储，前端按北京时间展示）。
func (s *Plan) Preview(ctx context.Context, id int64, days int) ([]time.Time, error) {
	p, err := s.Plans.Get(ctx, nil, id)
	if err != nil {
		return nil, err
	}
	if days <= 0 || days > 60 {
		days = 7
	}
	today := clock.Today()
	toDate, err := clock.AddDays(today, days-1)
	if err != nil {
		return nil, err
	}
	return domain.ExpandPlan(ExpandInputOf(*p), today, toDate)
}
