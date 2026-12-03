package httpapi

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"medcare/internal/clock"
	"medcare/internal/domain"
	"medcare/internal/model"
	"medcare/internal/store"
)

// addDaysStr 返回 date + n 天的日期串；解析失败时原样返回。
func addDaysStr(date string, n int) string {
	out, err := clock.AddDays(date, n)
	if err != nil {
		return date
	}
	return out
}

func parseID(r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		return 0, false
	}
	return id, true
}

// writeServiceError 把领域/存储错误映射成 HTTP 状态码。
func writeServiceError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", "记录不存在")
	case errors.Is(err, domain.ErrInvalidTransition):
		writeError(w, http.StatusConflict, "invalid_transition", err.Error())
	case errors.Is(err, domain.ErrVersionConflict):
		writeError(w, http.StatusConflict, "version_conflict", err.Error())
	case errors.Is(err, domain.ErrStockShortage):
		writeError(w, http.StatusConflict, "stock_shortage", err.Error())
	case errors.Is(err, domain.ErrStockExpired):
		writeError(w, http.StatusConflict, "stock_expired", err.Error())
	default:
		// service 层的其余错误都是可展示的业务校验（参数不合法、状态不对等）。
		// 真正的内部错误由 recover 中间件兜底成 500。
		writeError(w, http.StatusBadRequest, "bad_request", err.Error())
	}
}

// --- 药品 ---------------------------------------------------------------

type medicineInput struct {
	Name              string  `json:"name"`
	GenericName       string  `json:"generic_name"`
	Spec              string  `json:"spec"`
	Form              string  `json:"form"`
	Route             string  `json:"route"`
	Category          string  `json:"category"`
	Manufacturer      string  `json:"manufacturer"`
	Unit              string  `json:"unit"`
	PerPackQty        float64 `json:"per_pack_qty"`
	LowStockThreshold float64 `json:"low_stock_threshold"`
	ExpiryWarnDays    int     `json:"expiry_warn_days"`
	Note              string  `json:"note"`
}

func (in medicineInput) apply(m *model.Medicine) {
	m.Name = strings.TrimSpace(in.Name)
	m.GenericName = strings.TrimSpace(in.GenericName)
	m.Spec = strings.TrimSpace(in.Spec)
	m.Form = strings.TrimSpace(in.Form)
	m.Route = strings.TrimSpace(in.Route)
	m.Category = strings.TrimSpace(in.Category)
	m.Manufacturer = strings.TrimSpace(in.Manufacturer)
	m.Unit = strings.TrimSpace(in.Unit)
	m.PerPackQty = in.PerPackQty
	m.LowStockThreshold = in.LowStockThreshold
	m.ExpiryWarnDays = in.ExpiryWarnDays
	m.Note = strings.TrimSpace(in.Note)
}

func (s *Server) handleListMedicines(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	list, err := s.Medicines.List(r.Context(), nil, store.MedicineFilter{
		Keyword:         q.Get("keyword"),
		Category:        q.Get("category"),
		IncludeArchived: q.Get("include_archived") == "1",
		OnlyLowStock:    q.Get("low_stock") == "1",
	})
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeOK(w, map[string]any{"items": toMedicineDTOs(list), "total": len(list)})
}

func (s *Server) handleCreateMedicine(w http.ResponseWriter, r *http.Request) {
	var in medicineInput
	if err := decodeJSON(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", "请求格式错误")
		return
	}
	if strings.TrimSpace(in.Name) == "" {
		writeError(w, http.StatusBadRequest, "invalid_name", "药品名称不能为空")
		return
	}
	m := &model.Medicine{}
	in.apply(m)
	if err := s.Medicines.Create(r.Context(), nil, m); err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, toMedicineDTO(*m))
}

func (s *Server) handleGetMedicine(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid_id", "ID 无效")
		return
	}
	m, err := s.Medicines.Get(r.Context(), nil, id)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	batches, err := s.Batches.ListByMedicine(r.Context(), nil, id, true)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	today := clock.Today()
	bs := make([]batchDTO, len(batches))
	for i, b := range batches {
		bs[i] = toBatchDTO(b, today, m.ExpiryWarnDays)
	}
	writeOK(w, map[string]any{
		"medicine": toMedicineDTO(*m),
		"batches":  bs,
	})
}

func (s *Server) handleUpdateMedicine(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid_id", "ID 无效")
		return
	}
	var in medicineInput
	if err := decodeJSON(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", "请求格式错误")
		return
	}
	if strings.TrimSpace(in.Name) == "" {
		writeError(w, http.StatusBadRequest, "invalid_name", "药品名称不能为空")
		return
	}
	m, err := s.Medicines.Get(r.Context(), nil, id)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	in.apply(m)
	if err := s.Medicines.Update(r.Context(), nil, m); err != nil {
		writeServiceError(w, err)
		return
	}
	updated, err := s.Medicines.Get(r.Context(), nil, id)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeOK(w, toMedicineDTO(*updated))
}

func (s *Server) handleArchiveMedicine(w http.ResponseWriter, r *http.Request) {
	s.setArchived(w, r, true)
}

func (s *Server) handleRestoreMedicine(w http.ResponseWriter, r *http.Request) {
	s.setArchived(w, r, false)
}

func (s *Server) setArchived(w http.ResponseWriter, r *http.Request, archived bool) {
	id, ok := parseID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid_id", "ID 无效")
		return
	}
	if err := s.Medicines.Archive(r.Context(), nil, id, archived); err != nil {
		writeServiceError(w, err)
		return
	}
	writeOK(w, map[string]any{"ok": true, "archived": archived})
}

func (s *Server) handleListBatches(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid_id", "ID 无效")
		return
	}
	m, err := s.Medicines.Get(r.Context(), nil, id)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	batches, err := s.Batches.ListByMedicine(r.Context(), nil, id, true)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	today := clock.Today()
	out := make([]batchDTO, len(batches))
	for i, b := range batches {
		out[i] = toBatchDTO(b, today, m.ExpiryWarnDays)
	}
	writeOK(w, map[string]any{"items": out, "total": len(out)})
}

func (s *Server) handleListMovements(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid_id", "ID 无效")
		return
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	list, err := s.Movements.ListByMedicine(r.Context(), nil, id, limit)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeOK(w, map[string]any{"items": toMovementDTOs(list), "total": len(list)})
}
