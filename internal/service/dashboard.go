package service

import (
	"context"
	"database/sql"
	"fmt"
	"sort"

	"medcare/internal/clock"
	"medcare/internal/model"
	"medcare/internal/store"
)

// Dashboard 今日看板聚合。
//
// 一次调用返回「事件 + 药品档案 + 库存角标 + 时段分组 + 逾期标记」，
// 避免前端为了渲染一屏去串行请求 3 个接口。
type Dashboard struct {
	DB        *sql.DB
	Events    *store.EventStore
	Medicines *store.MedicineStore
}

func NewDashboard(db *sql.DB) *Dashboard {
	return &Dashboard{
		DB:        db,
		Events:    store.NewEventStore(db),
		Medicines: store.NewMedicineStore(db),
	}
}

// DashboardItem 是看板上的一条。
type DashboardItem struct {
	Event          model.DoseEvent
	Medicine       model.Medicine
	Overdue        bool
	OverdueMinutes int
}

// SlotGroup 是按时间段分的组。顺序固定：早上 → 中午 → 下午 → 晚上 → 夜间。
type SlotGroup struct {
	Slot  string          `json:"slot"`
	Label string          `json:"label"`
	Items []DashboardItem `json:"items"`
}

// DashboardResult 是看板响应。
type DashboardResult struct {
	Date    string          `json:"date"`
	Now     string          `json:"now"`
	Counts  map[string]int  `json:"counts"`
	Items   []DashboardItem `json:"items"`
	Groups  []SlotGroup     `json:"groups"`
}

var slotOrder = []struct{ Key, Label string }{
	{"morning", "早上"},
	{"noon", "中午"},
	{"afternoon", "下午"},
	{"evening", "晚上"},
	{"night", "夜间"},
}

// Build 组装某天的看板。
//
// 排序规则：逾期未完成的置顶（它们最需要处理），其余按计划时间升序。
// 已完成的沉到各自时段内，不再占用顶部。
func (d *Dashboard) Build(ctx context.Context, date string) (*DashboardResult, error) {
	if _, err := clock.ParseDate(date); err != nil {
		return nil, fmt.Errorf("日期格式应为 YYYY-MM-DD")
	}
	events, err := d.Events.ListByDate(ctx, nil, date)
	if err != nil {
		return nil, err
	}

	ids := make([]int64, 0, len(events))
	seen := make(map[int64]bool, len(events))
	for _, e := range events {
		if !seen[e.MedicineID] {
			seen[e.MedicineID] = true
			ids = append(ids, e.MedicineID)
		}
	}
	meds, err := d.Medicines.ListByIDs(ctx, nil, ids)
	if err != nil {
		return nil, err
	}

	now := clock.NowUTC()
	counts := map[string]int{"total": 0, "done": 0, "missed": 0, "pending": 0, "skipped": 0, "overdue": 0}
	items := make([]DashboardItem, 0, len(events))

	for _, e := range events {
		it := DashboardItem{Event: e, Medicine: meds[e.MedicineID]}
		if e.Status == model.EventPending && e.ScheduledAt.Before(now) {
			it.Overdue = true
			it.OverdueMinutes = int(now.Sub(e.ScheduledAt).Minutes())
			counts["overdue"]++
		}
		counts["total"]++
		switch e.Status {
		case model.EventDone:
			counts["done"]++
		case model.EventMissed:
			counts["missed"]++
		case model.EventSkipped:
			counts["skipped"]++
		case model.EventPending:
			counts["pending"]++
		}
		items = append(items, it)
	}

	// 逾期置顶，其余按计划时间
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].Overdue != items[j].Overdue {
			return items[i].Overdue
		}
		return items[i].Event.ScheduledAt.Before(items[j].Event.ScheduledAt)
	})

	// 时段分组（组内保持时间顺序，不套用逾期置顶）
	groups := make([]SlotGroup, 0, len(slotOrder))
	for _, s := range slotOrder {
		var bucket []DashboardItem
		for _, it := range items {
			if clock.SlotOf(it.Event.ScheduledAt) == s.Key {
				bucket = append(bucket, it)
			}
		}
		if len(bucket) == 0 {
			continue
		}
		sort.SliceStable(bucket, func(i, j int) bool {
			return bucket[i].Event.ScheduledAt.Before(bucket[j].Event.ScheduledAt)
		})
		groups = append(groups, SlotGroup{Slot: s.Key, Label: s.Label, Items: bucket})
	}

	return &DashboardResult{
		Date:   date,
		Now:    clock.FormatTS(now),
		Counts: counts,
		Items:  items,
		Groups: groups,
	}, nil
}

// CalendarDay 是日历上的一天。
type CalendarDay struct {
	Date   string `json:"date"`
	Total  int    `json:"total"`
	Done   int    `json:"done"`
	Missed int    `json:"missed"`
	Pending int   `json:"pending"`
	Skipped int   `json:"skipped"`
	// Partial 是「完成了但实际剂量少于计划」的次数。
	// 它让热力图能区分「足量服用」和「吃了一点」。
	Partial        int     `json:"partial"`
	CompletionRate float64 `json:"completion_rate"`
}

// Calendar 是日历聚合结果。
type Calendar struct {
	From string        `json:"from"`
	To   string        `json:"to"`
	Days []CalendarDay `json:"days"`
}

// CalendarOf 按天聚合 [from, to] 区间。没有事件的日期也返回（total=0），
// 让前端不必自己补空档。
func (d *Dashboard) CalendarOf(ctx context.Context, from, to string) (*Calendar, error) {
	f, err := clock.ParseDate(from)
	if err != nil {
		return nil, fmt.Errorf("起始日期格式应为 YYYY-MM-DD")
	}
	t, err := clock.ParseDate(to)
	if err != nil {
		return nil, fmt.Errorf("结束日期格式应为 YYYY-MM-DD")
	}
	if t.Before(f) {
		return nil, fmt.Errorf("结束日期不能早于起始日期")
	}
	if int(t.Sub(f).Hours()/24) > 366 {
		return nil, fmt.Errorf("查询区间最长 366 天")
	}

	// 取事件列表而不是 COUNT 聚合：热力图要区分「足量」与「剂量不足」，
	// 必须读到 actual_amount 与 dose_amount 才能判断。
	events, err := d.Events.ListRange(ctx, nil, from, to)
	if err != nil {
		return nil, err
	}
	raw := make(map[string]map[string]int, len(events))
	partial := make(map[string]int, len(events))
	for _, e := range events {
		if raw[e.LocalDate] == nil {
			raw[e.LocalDate] = make(map[string]int)
		}
		raw[e.LocalDate][e.Status]++
		if e.Status == model.EventDone && e.ActualAmount != nil &&
			e.DoseAmount > 0 && *e.ActualAmount < e.DoseAmount-1e-6 {
			partial[e.LocalDate]++
		}
	}

	days := make([]CalendarDay, 0, 32)
	for cur := f; !cur.After(t); cur = cur.AddDate(0, 0, 1) {
		ds := cur.Format(clock.DateLayout)
		day := CalendarDay{Date: ds}
		if m, ok := raw[ds]; ok {
			day.Done = m[model.EventDone]
			day.Missed = m[model.EventMissed]
			day.Pending = m[model.EventPending]
			day.Skipped = m[model.EventSkipped]
			day.Partial = partial[ds]
			day.Total = day.Done + day.Missed + day.Pending + day.Skipped
		}
		// 口径：完成率 = done / (done + missed + skipped)，pending 不进分母
		denom := day.Done + day.Missed + day.Skipped
		if denom > 0 {
			day.CompletionRate = float64(day.Done) / float64(denom)
		}
		days = append(days, day)
	}

	return &Calendar{From: from, To: to, Days: days}, nil
}
