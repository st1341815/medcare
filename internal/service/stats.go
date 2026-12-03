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

// Stats 依从性统计。
//
// 口径统一在这里定义，并随接口下发（Definitions），页面上能解释每个数字怎么来的。
type Stats struct {
	DB        *sql.DB
	Events    *store.EventStore
	Medicines *store.MedicineStore
	Batches   *store.BatchStore
}

func NewStats(db *sql.DB) *Stats {
	return &Stats{
		DB:        db,
		Events:    store.NewEventStore(db),
		Medicines: store.NewMedicineStore(db),
		Batches:   store.NewBatchStore(db),
	}
}

// 口径说明，随 overview 一起返回。
var statDefinitions = map[string]string{
	"completion_rate":   "完成率 = 完成 /（完成 + 漏服 + 跳过），待办不计入分母",
	"on_time_rate":      "按时率 = 按时完成 /（完成 + 漏服），漏服后补打卡不算按时",
	"missed_days":       "有漏服记录的天数（同一天多次漏服算一天）",
	"clean_streak_days": "从截止日往前数，连续没有漏服的天数；没有安排的天跳过",
	"missed_ever":       "曾经漏服过的次数，包含之后补打卡的记录",
}

// Overview 是总览。
type Overview struct {
	From            string            `json:"from"`
	To              string            `json:"to"`
	Total           int               `json:"total"`
	Done            int               `json:"done"`
	Missed          int               `json:"missed"`
	Skipped         int               `json:"skipped"`
	Pending         int               `json:"pending"`
	MissedEver      int               `json:"missed_ever"`
	OnTime          int               `json:"on_time"`
	CompletionRate  float64           `json:"completion_rate"`
	OnTimeRate      float64           `json:"on_time_rate"`
	MissedDays      int               `json:"missed_days"`
	CleanStreakDays int               `json:"clean_streak_days"`
	Definitions     map[string]string `json:"definitions"`
}

func (s *Stats) rangeEvents(ctx context.Context, from, to string) ([]model.DoseEvent, error) {
	if _, err := clock.ParseDate(from); err != nil {
		return nil, fmt.Errorf("起始日期格式应为 YYYY-MM-DD")
	}
	if _, err := clock.ParseDate(to); err != nil {
		return nil, fmt.Errorf("结束日期格式应为 YYYY-MM-DD")
	}
	f, _ := clock.ParseDate(from)
	t, _ := clock.ParseDate(to)
	if t.Before(f) {
		return nil, fmt.Errorf("结束日期不能早于起始日期")
	}
	if int(t.Sub(f).Hours()/24) > 366 {
		return nil, fmt.Errorf("统计区间最长 366 天")
	}
	return s.Events.ListRange(ctx, nil, from, to)
}

// Overview 计算总览。
func (s *Stats) Overview(ctx context.Context, from, to string) (*Overview, error) {
	events, err := s.rangeEvents(ctx, from, to)
	if err != nil {
		return nil, err
	}
	out := &Overview{From: from, To: to, Definitions: statDefinitions}

	missedDaySet := map[string]bool{}
	byDate := map[string][]model.DoseEvent{}
	for _, e := range events {
		out.Total++
		byDate[e.LocalDate] = append(byDate[e.LocalDate], e)
		switch e.Status {
		case model.EventDone:
			out.Done++
			if !e.WasMissed {
				out.OnTime++
			}
		case model.EventMissed:
			out.Missed++
			missedDaySet[e.LocalDate] = true
		case model.EventSkipped:
			out.Skipped++
		case model.EventPending:
			out.Pending++
		}
		if e.WasMissed {
			out.MissedEver++
		}
	}

	// 完成率：pending 不进分母
	if denom := out.Done + out.Missed + out.Skipped; denom > 0 {
		out.CompletionRate = float64(out.Done) / float64(denom)
	}
	// 按时率：漏服后补打卡算完成但不算按时
	if denom := out.Done + out.Missed; denom > 0 {
		out.OnTimeRate = float64(out.OnTime) / float64(denom)
	}
	out.MissedDays = len(missedDaySet)
	out.CleanStreakDays = cleanStreak(byDate, to)

	return out, nil
}

// cleanStreak 从 to 往前数连续无漏服的天数。没有安排的天跳过（不计入也不中断）。
func cleanStreak(byDate map[string][]model.DoseEvent, to string) int {
	streak := 0
	cur, err := clock.ParseDate(to)
	if err != nil {
		return 0
	}
	for i := 0; i < 366; i++ {
		ds := cur.Format(clock.DateLayout)
		events := byDate[ds]
		if len(events) > 0 {
			missed := false
			for _, e := range events {
				if e.Status == model.EventMissed || e.WasMissed {
					missed = true
					break
				}
			}
			if missed {
				break
			}
			streak++
		}
		cur = cur.AddDate(0, 0, -1)
	}
	return streak
}

// TrendPoint 是趋势图上的一天。
type TrendPoint struct {
	Date   string  `json:"date"`
	Total  int     `json:"total"`
	Done   int     `json:"done"`
	Missed int     `json:"missed"`
	Rate   float64 `json:"rate"`
}

// Trend 按天返回完成率。
func (s *Stats) Trend(ctx context.Context, from, to string) ([]TrendPoint, error) {
	events, err := s.rangeEvents(ctx, from, to)
	if err != nil {
		return nil, err
	}
	byDate := map[string]*TrendPoint{}
	f, _ := clock.ParseDate(from)
	t, _ := clock.ParseDate(to)
	for cur := f; !cur.After(t); cur = cur.AddDate(0, 0, 1) {
		ds := cur.Format(clock.DateLayout)
		byDate[ds] = &TrendPoint{Date: ds}
	}
	for _, e := range events {
		p, ok := byDate[e.LocalDate]
		if !ok {
			continue
		}
		p.Total++
		switch e.Status {
		case model.EventDone:
			p.Done++
		case model.EventMissed:
			p.Missed++
		}
	}
	out := make([]TrendPoint, 0, len(byDate))
	for _, p := range byDate {
		if denom := p.Done + p.Missed; denom > 0 {
			p.Rate = float64(p.Done) / float64(denom)
		}
		out = append(out, *p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Date < out[j].Date })
	return out, nil
}

// BreakdownRow 是分布统计的一行。
type BreakdownRow struct {
	Key     string  `json:"key"`
	Label   string  `json:"label"`
	Total   int     `json:"total"`
	Done    int     `json:"done"`
	Missed  int     `json:"missed"`
	Skipped int     `json:"skipped"`
	Rate    float64 `json:"rate"`
}

// Breakdown 是分布统计。
type Breakdown struct {
	ByMedicine []BreakdownRow `json:"by_medicine"`
	BySlot     []BreakdownRow `json:"by_slot"`
	ByWeekday  []BreakdownRow `json:"by_weekday"`
}

var slotLabels = []struct{ Key, Label string }{
	{"morning", "早上"}, {"noon", "中午"}, {"afternoon", "下午"},
	{"evening", "晚上"}, {"night", "夜间"},
}

var weekdayLabels = []string{"", "周一", "周二", "周三", "周四", "周五", "周六", "周日"}

// Breakdown 按药品、时段、星期分布。
func (s *Stats) Breakdown(ctx context.Context, from, to string) (*Breakdown, error) {
	events, err := s.rangeEvents(ctx, from, to)
	if err != nil {
		return nil, err
	}

	ids := make([]int64, 0, 8)
	seen := map[int64]bool{}
	for _, e := range events {
		if !seen[e.MedicineID] {
			seen[e.MedicineID] = true
			ids = append(ids, e.MedicineID)
		}
	}
	meds, err := s.Medicines.ListByIDs(ctx, nil, ids)
	if err != nil {
		return nil, err
	}

	byMed := map[int64]*BreakdownRow{}
	for _, e := range events {
		row, ok := byMed[e.MedicineID]
		if !ok {
			name := meds[e.MedicineID].Name
			if name == "" {
				name = "药品已删除"
			}
			row = &BreakdownRow{Key: fmt.Sprint(e.MedicineID), Label: name}
			byMed[e.MedicineID] = row
		}
		addRow(row, e)
	}

	bySlot := map[string]*BreakdownRow{}
	for _, sl := range slotLabels {
		bySlot[sl.Key] = &BreakdownRow{Key: sl.Key, Label: sl.Label}
	}
	byWeekday := map[int]*BreakdownRow{}
	for i := 1; i <= 7; i++ {
		byWeekday[i] = &BreakdownRow{Key: fmt.Sprint(i), Label: weekdayLabels[i]}
	}

	for _, e := range events {
		if row, ok := bySlot[clock.SlotOf(e.ScheduledAt)]; ok {
			addRow(row, e)
		}
		if d, err := clock.ParseDate(e.LocalDate); err == nil {
			wd := int(d.Weekday())
			if wd == 0 {
				wd = 7
			}
			if row, ok := byWeekday[wd]; ok {
				addRow(row, e)
			}
		}
	}

	out := &Breakdown{
		ByMedicine: make([]BreakdownRow, 0, len(byMed)),
		BySlot:     make([]BreakdownRow, 0, len(bySlot)),
		ByWeekday:  make([]BreakdownRow, 0, len(byWeekday)),
	}
	for _, row := range byMed {
		finalize(row)
		out.ByMedicine = append(out.ByMedicine, *row)
	}
	sort.Slice(out.ByMedicine, func(i, j int) bool {
		return out.ByMedicine[i].Total > out.ByMedicine[j].Total
	})
	for _, sl := range slotLabels {
		row := bySlot[sl.Key]
		finalize(row)
		out.BySlot = append(out.BySlot, *row)
	}
	for i := 1; i <= 7; i++ {
		row := byWeekday[i]
		finalize(row)
		out.ByWeekday = append(out.ByWeekday, *row)
	}
	return out, nil
}

func addRow(row *BreakdownRow, e model.DoseEvent) {
	row.Total++
	switch e.Status {
	case model.EventDone:
		row.Done++
	case model.EventMissed:
		row.Missed++
	case model.EventSkipped:
		row.Skipped++
	}
}

func finalize(row *BreakdownRow) {
	if denom := row.Done + row.Missed + row.Skipped; denom > 0 {
		row.Rate = float64(row.Done) / float64(denom)
	}
}

// LowStockItem 低库存药品。
type LowStockItem struct {
	MedicineID int64   `json:"medicine_id"`
	Name       string  `json:"name"`
	Stock      float64 `json:"stock"`
	Threshold  float64 `json:"threshold"`
}

// ExpiringItem 临期或过期批次。
type ExpiringItem struct {
	MedicineID   int64   `json:"medicine_id"`
	MedicineName string  `json:"medicine_name"`
	BatchID      int64   `json:"batch_id"`
	BatchNo      string  `json:"batch_no"`
	ExpiryDate   string  `json:"expiry_date"`
	Quantity     float64 `json:"quantity"`
	DaysLeft     int     `json:"days_left"`
	Expired      bool    `json:"expired"`
}

// StockStats 库存概览。
type StockStats struct {
	TotalMedicines int            `json:"total_medicines"`
	TotalBatches   int            `json:"total_batches"`
	LowStock       []LowStockItem `json:"low_stock"`
	Expiring       []ExpiringItem `json:"expiring"`
	ExpiredBatches int            `json:"expired_batches"`
}

// Stock 汇总库存风险：低库存、临期、过期。
func (s *Stats) Stock(ctx context.Context) (*StockStats, error) {
	meds, err := s.Medicines.List(ctx, nil, store.MedicineFilter{})
	if err != nil {
		return nil, err
	}
	batches, err := s.Batches.ListActiveWithMedicine(ctx, nil)
	if err != nil {
		return nil, err
	}

	today := clock.Today()
	out := &StockStats{TotalMedicines: len(meds), TotalBatches: len(batches)}

	for _, m := range meds {
		if m.LowStockThreshold > 0 && m.StockQuantity <= m.LowStockThreshold {
			out.LowStock = append(out.LowStock, LowStockItem{
				MedicineID: m.ID, Name: m.Name,
				Stock: m.StockQuantity, Threshold: m.LowStockThreshold,
			})
		}
	}
	sort.Slice(out.LowStock, func(i, j int) bool {
		return out.LowStock[i].Stock < out.LowStock[j].Stock
	})

	for _, b := range batches {
		if b.ExpiryDate == "" {
			continue
		}
		daysLeft, err := clock.DaysBetween(today, b.ExpiryDate)
		if err != nil {
			continue
		}
		expired := b.ExpiryDate < today
		// 临期：没过期且剩余天数在预警范围内
		near := !expired && b.ExpiryWarnDays > 0 && daysLeft <= b.ExpiryWarnDays
		if !expired && !near {
			continue
		}
		if expired {
			out.ExpiredBatches++
		}
		out.Expiring = append(out.Expiring, ExpiringItem{
			MedicineID: b.MedicineID, MedicineName: b.MedicineName,
			BatchID: b.ID, BatchNo: b.BatchNo, ExpiryDate: b.ExpiryDate,
			Quantity: b.QuantityRemaining, DaysLeft: daysLeft, Expired: expired,
		})
	}
	sort.Slice(out.Expiring, func(i, j int) bool {
		return out.Expiring[i].ExpiryDate < out.Expiring[j].ExpiryDate
	})
	return out, nil
}
