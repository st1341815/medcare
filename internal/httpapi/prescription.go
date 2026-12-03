package httpapi

import (
	"net/http"

	"medcare/internal/model"
	"medcare/internal/service"
)

type prescriptionItemDTO struct {
	ID            int64    `json:"id"`
	MedicineID    int64    `json:"medicine_id"`
	MedicineName  string   `json:"medicine_name"`
	DoseAmount    float64  `json:"dose_amount"`
	DoseUnit      string   `json:"dose_unit"`
	Type          string   `json:"type"`
	FrequencyType string   `json:"frequency_type"`
	IntervalDays  int      `json:"interval_days"`
	IntervalHours int      `json:"interval_hours"`
	Weekdays      []int    `json:"weekdays"`
	Times         []string `json:"times"`
	Note          string   `json:"note"`
}

type prescriptionDTO struct {
	ID         int64                 `json:"id"`
	Title      string                `json:"title"`
	Hospital   string                `json:"hospital"`
	Department string                `json:"department"`
	Doctor     string                `json:"doctor"`
	Diagnosis  string                `json:"diagnosis"`
	StartDate  string                `json:"start_date"`
	EndDate    string                `json:"end_date"`
	Status     string                `json:"status"`
	VoidedAt   string                `json:"voided_at"`
	Note       string                `json:"note"`
	CreatedAt  string                `json:"created_at"`
	Items      []prescriptionItemDTO `json:"items"`
}

// toPrescriptionDTO 把处方转成响应结构，并补上药品名（前端要显示）。
func toPrescriptionDTO(p model.Prescription, names map[int64]string) prescriptionDTO {
	items := make([]prescriptionItemDTO, len(p.Items))
	for i, it := range p.Items {
		items[i] = prescriptionItemDTO{
			ID:            it.ID,
			MedicineID:    it.MedicineID,
			MedicineName:  names[it.MedicineID],
			DoseAmount:    it.DoseAmount,
			DoseUnit:      it.DoseUnit,
			Type:          it.Type,
			FrequencyType: it.FrequencyType,
			IntervalDays:  it.IntervalDays,
			IntervalHours: it.IntervalHours,
			Weekdays:      it.Weekdays,
			Times:         it.Times,
			Note:          it.Note,
		}
	}
	return prescriptionDTO{
		ID:         p.ID,
		Title:      p.Title,
		Hospital:   p.Hospital,
		Department: p.Department,
		Doctor:     p.Doctor,
		Diagnosis:  p.Diagnosis,
		StartDate:  p.StartDate,
		EndDate:    p.EndDate,
		Status:     p.Status,
		VoidedAt:   tsPtr(p.VoidedAt),
		Note:       p.Note,
		CreatedAt:  tsStr(p.CreatedAt),
		Items:      items,
	}
}

// medicineNames 收集处方项涉及的药品名，一次查完避免 N+1。
func (s *Server) medicineNames(r *http.Request, list []model.Prescription) map[int64]string {
	seen := map[int64]bool{}
	ids := make([]int64, 0, 8)
	for _, p := range list {
		for _, it := range p.Items {
			if !seen[it.MedicineID] {
				seen[it.MedicineID] = true
				ids = append(ids, it.MedicineID)
			}
		}
	}
	out := make(map[int64]string, len(ids))
	if len(ids) == 0 {
		return out
	}
	meds, err := s.Medicines.ListByIDs(r.Context(), nil, ids)
	if err != nil {
		return out
	}
	for id, m := range meds {
		out[id] = m.Name
	}
	return out
}

func (s *Server) handleListPrescriptions(w http.ResponseWriter, r *http.Request) {
	status := r.URL.Query().Get("status")
	list, err := s.Prescriptions.List(r.Context(), status)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	names := s.medicineNames(r, list)
	out := make([]prescriptionDTO, len(list))
	for i, p := range list {
		out[i] = toPrescriptionDTO(p, names)
	}
	writeOK(w, map[string]any{"items": out, "total": len(out)})
}

func (s *Server) handleGetPrescription(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid_id", "ID 无效")
		return
	}
	p, err := s.Prescriptions.Get(r.Context(), id)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	names := s.medicineNames(r, []model.Prescription{*p})
	writeOK(w, toPrescriptionDTO(*p, names))
}

// handleCreatePrescription 开处方。只支持新增 —— 没有 PUT。
func (s *Server) handleCreatePrescription(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Title      string `json:"title"`
		Hospital   string `json:"hospital"`
		Department string `json:"department"`
		Doctor     string `json:"doctor"`
		Diagnosis  string `json:"diagnosis"`
		StartDate  string `json:"start_date"`
		EndDate    string `json:"end_date"`
		Note       string `json:"note"`
		Items      []struct {
			MedicineID    int64    `json:"medicine_id"`
			DoseAmount    float64  `json:"dose_amount"`
			DoseUnit      string   `json:"dose_unit"`
			Type          string   `json:"type"`
			FrequencyType string   `json:"frequency_type"`
			IntervalDays  int      `json:"interval_days"`
			IntervalHours int      `json:"interval_hours"`
			Weekdays      []int    `json:"weekdays"`
			Times         []string `json:"times"`
			Note          string   `json:"note"`
		} `json:"items"`
	}
	if err := decodeJSON(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", "请求格式错误")
		return
	}

	input := service.PrescriptionInput{
		Title:      in.Title,
		Hospital:   in.Hospital,
		Department: in.Department,
		Doctor:     in.Doctor,
		Diagnosis:  in.Diagnosis,
		StartDate:  in.StartDate,
		EndDate:    in.EndDate,
		Note:       in.Note,
	}
	for _, it := range in.Items {
		input.Items = append(input.Items, service.PrescriptionItemInput{
			MedicineID:    it.MedicineID,
			DoseAmount:    it.DoseAmount,
			DoseUnit:      it.DoseUnit,
			Type:          it.Type,
			FrequencyType: it.FrequencyType,
			IntervalDays:  it.IntervalDays,
			IntervalHours: it.IntervalHours,
			Weekdays:      it.Weekdays,
			Times:         it.Times,
			Note:          it.Note,
		})
	}

	p, created, err := s.Prescriptions.Create(r.Context(), input)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	names := s.medicineNames(r, []model.Prescription{*p})
	writeJSON(w, http.StatusCreated, map[string]any{
		"prescription":   toPrescriptionDTO(*p, names),
		"created_events": created,
	})
}

// handleVoidPrescription 作废处方。只支持作废 —— 没有 DELETE。
func (s *Server) handleVoidPrescription(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid_id", "ID 无效")
		return
	}
	p, ended, err := s.Prescriptions.Void(r.Context(), id)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	names := s.medicineNames(r, []model.Prescription{*p})
	writeOK(w, map[string]any{
		"prescription":   toPrescriptionDTO(*p, names),
		"ended_plans":    ended,
	})
}
