package httpapi

import (
	"log/slog"
	"net/http"

	"medcare/internal/clock"
	"medcare/internal/service"
)

type dashboardItemDTO struct {
	eventDTO
	MedicineName   string  `json:"medicine_name"`
	MedicineSpec   string  `json:"medicine_spec"`
	MedicineUnit   string  `json:"medicine_unit"`
	StockQuantity  float64 `json:"stock_quantity"`
	LowStock       bool    `json:"low_stock"`
	Overdue        bool    `json:"overdue"`
	OverdueMinutes int     `json:"overdue_minutes"`
}

func toDashboardItem(it service.DashboardItem) dashboardItemDTO {
	return dashboardItemDTO{
		eventDTO:       toEventDTO(it.Event),
		MedicineName:   it.Medicine.Name,
		MedicineSpec:   it.Medicine.Spec,
		MedicineUnit:   it.Medicine.Unit,
		StockQuantity:  it.Medicine.StockQuantity,
		LowStock:       it.Medicine.LowStockThreshold > 0 && it.Medicine.StockQuantity <= it.Medicine.LowStockThreshold,
		Overdue:        it.Overdue,
		OverdueMinutes: it.OverdueMinutes,
	}
}

func toDashboardDTO(res *service.DashboardResult) map[string]any {
	items := make([]dashboardItemDTO, len(res.Items))
	for i, it := range res.Items {
		items[i] = toDashboardItem(it)
	}
	groups := make([]map[string]any, 0, len(res.Groups))
	for _, g := range res.Groups {
		gItems := make([]dashboardItemDTO, len(g.Items))
		for i, it := range g.Items {
			gItems[i] = toDashboardItem(it)
		}
		groups = append(groups, map[string]any{
			"slot":  g.Slot,
			"label": g.Label,
			"items": gItems,
		})
	}
	return map[string]any{
		"date":   res.Date,
		"now":    res.Now,
		"counts": res.Counts,
		"items":  items,
		"groups": groups,
	}
}

// handleDashboard 今日看板：一次返回事件 + 药品 + 库存角标 + 时段分组 + 逾期标记。
func (s *Server) handleDashboard(w http.ResponseWriter, r *http.Request) {
	date := r.URL.Query().Get("date")
	if date == "" {
		date = clock.Today()
	}
	if _, err := clock.ParseDate(date); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_date", "日期格式应为 YYYY-MM-DD")
		return
	}
	// 懒生成：看哪天的看板就先补齐哪天的待办
	if _, err := s.PlanSvc.EnsureEvents(r.Context(), date, date); err != nil {
		slog.Warn("生成待办事件失败", "date", date, "err", err)
	}

	res, err := s.Dashboard.Build(r.Context(), date)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeOK(w, toDashboardDTO(res))
}

// handleCalendar 日历聚合：按天返回完成率。
func (s *Server) handleCalendar(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	to := q.Get("to")
	if to == "" {
		to = clock.Today()
	}
	from := q.Get("from")
	if from == "" {
		d, err := clock.AddDays(to, -29)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_date", "日期格式应为 YYYY-MM-DD")
			return
		}
		from = d
	}
	res, err := s.Dashboard.CalendarOf(r.Context(), from, to)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeOK(w, res)
}
