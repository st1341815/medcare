package httpapi

import (
	"net/http"
	"strconv"
	"strings"

	"medcare/internal/clock"
	"medcare/internal/model"
	"medcare/internal/service"
)

type planDTO struct {
	ID                   int64    `json:"id"`
	MedicineID           int64    `json:"medicine_id"`
	Title                string   `json:"title"`
	DoseAmount           float64  `json:"dose_amount"`
	DoseUnit             string   `json:"dose_unit"`
	Type                 string   `json:"type"`
	FrequencyType        string   `json:"frequency_type"`
	IntervalDays         int      `json:"interval_days"`
	IntervalHours        int      `json:"interval_hours"`
	Weekdays             []int    `json:"weekdays"`
	Times                []string `json:"times"`
	AnchorDate           string   `json:"anchor_date"`
	StartDate            string   `json:"start_date"`
	EndDate              string   `json:"end_date"`
	Status               string   `json:"status"`
	NotificationsEnabled bool     `json:"notifications_enabled"`
	Note                 string   `json:"note"`
	CreatedAt            string   `json:"created_at"`
}

func toPlanDTO(p model.Plan) planDTO {
	return planDTO{
		ID:                   p.ID,
		MedicineID:           p.MedicineID,
		Title:                p.Title,
		DoseAmount:           p.DoseAmount,
		DoseUnit:             p.DoseUnit,
		Type:                 p.Type,
		FrequencyType:        p.FrequencyType,
		IntervalDays:         p.IntervalDays,
		IntervalHours:        p.IntervalHours,
		Weekdays:             p.Weekdays,
		Times:                p.Times,
		AnchorDate:           p.AnchorDate,
		StartDate:            p.StartDate,
		EndDate:              p.EndDate,
		Status:               p.Status,
		NotificationsEnabled: p.NotificationsEnabled,
		Note:                 p.Note,
		CreatedAt:            tsStr(p.CreatedAt),
	}
}

type planInput struct {
	MedicineID           int64    `json:"medicine_id"`
	Title                string   `json:"title"`
	DoseAmount           float64  `json:"dose_amount"`
	DoseUnit             string   `json:"dose_unit"`
	Type                 string   `json:"type"`
	FrequencyType        string   `json:"frequency_type"`
	IntervalDays         int      `json:"interval_days"`
	IntervalHours        int      `json:"interval_hours"`
	Weekdays             []int    `json:"weekdays"`
	Times                []string `json:"times"`
	AnchorDate           string   `json:"anchor_date"`
	StartDate            string   `json:"start_date"`
	EndDate              string   `json:"end_date"`
	NotificationsEnabled *bool    `json:"notifications_enabled"`
	Note                 string   `json:"note"`
}

var validFrequencies = map[string]bool{
	model.FreqDaily:         true,
	model.FreqEveryNDays:    true,
	model.FreqWeekly:        true,
	model.FreqIntervalHours: true,
	model.FreqCustomDates:   true,
}

func (s *Server) handleListPlans(w http.ResponseWriter, r *http.Request) {
	list, err := s.Plans.ListActive(r.Context(), nil)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	out := make([]planDTO, len(list))
	for i, p := range list {
		out[i] = toPlanDTO(p)
	}
	writeOK(w, map[string]any{"items": out, "total": len(out)})
}

func (s *Server) handleCreatePlan(w http.ResponseWriter, r *http.Request) {
	var in planInput
	if err := decodeJSON(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", "请求格式错误")
		return
	}
	if in.FrequencyType == "" {
		in.FrequencyType = model.FreqDaily
	}
	if !validFrequencies[in.FrequencyType] {
		writeError(w, http.StatusBadRequest, "invalid_frequency", "频率类型不支持")
		return
	}
	if in.MedicineID <= 0 {
		writeError(w, http.StatusBadRequest, "invalid_medicine", "请选择药品")
		return
	}
	if _, err := s.Medicines.Get(r.Context(), nil, in.MedicineID); err != nil {
		writeServiceError(w, err)
		return
	}
	for _, t := range in.Times {
		if _, _, err := clock.ParseClock(t); err != nil {
			writeError(w, http.StatusBadRequest, "invalid_time", "时间点格式应为 HH:MM")
			return
		}
	}
	if in.StartDate != "" {
		if _, err := clock.ParseDate(in.StartDate); err != nil {
			writeError(w, http.StatusBadRequest, "invalid_date", "开始日期格式应为 YYYY-MM-DD")
			return
		}
	}
	if in.EndDate != "" {
		if _, err := clock.ParseDate(in.EndDate); err != nil {
			writeError(w, http.StatusBadRequest, "invalid_date", "结束日期格式应为 YYYY-MM-DD")
			return
		}
	}

	p := &model.Plan{
		MedicineID:    in.MedicineID,
		Title:         strings.TrimSpace(in.Title),
		DoseAmount:    in.DoseAmount,
		DoseUnit:      in.DoseUnit,
		Type:          orDefault(in.Type, "oral"),
		FrequencyType: in.FrequencyType,
		IntervalDays:  in.IntervalDays,
		IntervalHours: in.IntervalHours,
		Weekdays:      in.Weekdays,
		Times:         in.Times,
		AnchorDate:    in.AnchorDate,
		StartDate:     in.StartDate,
		EndDate:       in.EndDate,
		Status:        model.PlanActive,
		Note:          in.Note,
	}
	p.NotificationsEnabled = true
	if in.NotificationsEnabled != nil {
		p.NotificationsEnabled = *in.NotificationsEnabled
	}

	if err := s.Plans.Create(r.Context(), nil, p); err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, toPlanDTO(*p))
}

func (s *Server) handleGetPlan(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid_id", "ID 无效")
		return
	}
	p, err := s.Plans.Get(r.Context(), nil, id)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeOK(w, toPlanDTO(*p))
}

func (s *Server) handlePlanStatus(w http.ResponseWriter, r *http.Request, status string) {
	id, ok := parseID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid_id", "ID 无效")
		return
	}
	if err := s.Plans.SetStatus(r.Context(), nil, id, status); err != nil {
		writeServiceError(w, err)
		return
	}
	p, err := s.Plans.Get(r.Context(), nil, id)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeOK(w, toPlanDTO(*p))
}

func (s *Server) handlePausePlan(w http.ResponseWriter, r *http.Request) {
	s.handlePlanStatus(w, r, model.PlanPaused)
}

func (s *Server) handleResumePlan(w http.ResponseWriter, r *http.Request) {
	s.handlePlanStatus(w, r, model.PlanActive)
}

func (s *Server) handleEndPlan(w http.ResponseWriter, r *http.Request) {
	s.handlePlanStatus(w, r, model.PlanEnded)
}

func orDefault(v, def string) string {
	if strings.TrimSpace(v) == "" {
		return def
	}
	return v
}

// validatePlanInput 校验频率、时间点与日期，返回错误提示（空串表示通过）。
func validatePlanInput(in planInput) string {
	freq := in.FrequencyType
	if freq == "" {
		freq = model.FreqDaily
	}
	if !validFrequencies[freq] {
		return "频率类型不支持"
	}
	if in.MedicineID <= 0 {
		return "请选择药品"
	}
	for _, t := range in.Times {
		if _, _, err := clock.ParseClock(t); err != nil {
			return "时间点格式应为 HH:MM"
		}
	}
	if in.StartDate != "" {
		if _, err := clock.ParseDate(in.StartDate); err != nil {
			return "开始日期格式应为 YYYY-MM-DD"
		}
	}
	if in.EndDate != "" {
		if _, err := clock.ParseDate(in.EndDate); err != nil {
			return "结束日期格式应为 YYYY-MM-DD"
		}
	}
	return ""
}

type planUpdateInput struct {
	planInput
	Reason string `json:"reason"`
}

// handleUpdatePlan 编辑计划：改完立即重建未来待办，历史记录不动。
func (s *Server) handleUpdatePlan(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid_id", "ID 无效")
		return
	}
	var in planUpdateInput
	if err := decodeJSON(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", "请求格式错误")
		return
	}
	if msg := validatePlanInput(in.planInput); msg != "" {
		writeError(w, http.StatusBadRequest, "invalid_plan", msg)
		return
	}
	if _, err := s.Medicines.Get(r.Context(), nil, in.MedicineID); err != nil {
		writeServiceError(w, err)
		return
	}

	notif := true
	if in.NotificationsEnabled != nil {
		notif = *in.NotificationsEnabled
	}
	freq := in.FrequencyType
	if freq == "" {
		freq = model.FreqDaily
	}

	p, removed, created, err := s.PlanSvc.Update(r.Context(), id, service.PlanUpdateInput{
		MedicineID:           in.MedicineID,
		Title:                strings.TrimSpace(in.Title),
		DoseAmount:           in.DoseAmount,
		DoseUnit:             in.DoseUnit,
		Type:                 orDefault(in.Type, "oral"),
		FrequencyType:        freq,
		IntervalDays:         in.IntervalDays,
		IntervalHours:        in.IntervalHours,
		Weekdays:             in.Weekdays,
		Times:                in.Times,
		AnchorDate:           in.AnchorDate,
		StartDate:            in.StartDate,
		EndDate:              in.EndDate,
		NotificationsEnabled: notif,
		Note:                 in.Note,
		Reason:               in.Reason,
	})
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeOK(w, map[string]any{
		"plan":           toPlanDTO(*p),
		"removed_events": removed,
		"created_events": created,
	})
}

// handlePreviewPlan 未来 N 天预览（默认 7 天）。
func (s *Server) handlePreviewPlan(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid_id", "ID 无效")
		return
	}
	days := 7
	if v := r.URL.Query().Get("days"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			days = n
		}
	}
	times, err := s.PlanSvc.Preview(r.Context(), id, days)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	out := make([]map[string]string, len(times))
	for i, t := range times {
		out[i] = map[string]string{
			"at":   clock.FormatTS(t),
			"date": clock.LocalDate(t),
			"time": t.In(clock.Loc).Format("15:04"),
		}
	}
	writeOK(w, map[string]any{"days": days, "count": len(out), "times": out})
}
