package httpapi

import (
	"time"

	"medcare/internal/clock"
	"medcare/internal/model"
)

// DTO 层：控制 API 输出形状，避免把 model 直接暴露出去
// （model 里有 PasswordHash 这类不该上线的字段）。

func tsStr(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

func tsPtr(t *time.Time) string {
	if t == nil {
		return ""
	}
	return tsStr(*t)
}

type medicineDTO struct {
	ID                int64   `json:"id"`
	Name              string  `json:"name"`
	GenericName       string  `json:"generic_name"`
	Spec              string  `json:"spec"`
	Form              string  `json:"form"`
	Route             string  `json:"route"`
	Category          string  `json:"category"`
	Manufacturer      string  `json:"manufacturer"`
	ImagePath         string  `json:"image_path"`
	HasImage          bool    `json:"has_image"`
	Unit              string  `json:"unit"`
	PerPackQty        float64 `json:"per_pack_qty"`
	StockQuantity     float64 `json:"stock_quantity"`
	LowStockThreshold float64 `json:"low_stock_threshold"`
	ExpiryWarnDays    int     `json:"expiry_warn_days"`
	Note              string  `json:"note"`
	Archived          bool    `json:"archived"`
	LowStock          bool    `json:"low_stock"`
	CreatedAt         string  `json:"created_at"`
	UpdatedAt         string  `json:"updated_at"`
}

func toMedicineDTO(m model.Medicine) medicineDTO {
	return medicineDTO{
		ID:                m.ID,
		Name:              m.Name,
		GenericName:       m.GenericName,
		Spec:              m.Spec,
		Form:              m.Form,
		Route:             m.Route,
		Category:          m.Category,
		Manufacturer:      m.Manufacturer,
		ImagePath:         m.ImagePath,
		HasImage:          m.ImagePath != "",
		Unit:              m.Unit,
		PerPackQty:        m.PerPackQty,
		StockQuantity:     m.StockQuantity,
		LowStockThreshold: m.LowStockThreshold,
		ExpiryWarnDays:    m.ExpiryWarnDays,
		Note:              m.Note,
		Archived:          m.Archived(),
		LowStock:          m.LowStockThreshold > 0 && m.StockQuantity <= m.LowStockThreshold,
		CreatedAt:         tsStr(m.CreatedAt),
		UpdatedAt:         tsStr(m.UpdatedAt),
	}
}

func toMedicineDTOs(ms []model.Medicine) []medicineDTO {
	out := make([]medicineDTO, len(ms))
	for i, m := range ms {
		out[i] = toMedicineDTO(m)
	}
	return out
}

type batchDTO struct {
	ID                int64   `json:"id"`
	MedicineID        int64   `json:"medicine_id"`
	BatchNo           string  `json:"batch_no"`
	QuantityRemaining float64 `json:"quantity_remaining"`
	ExpiryDate        string  `json:"expiry_date"`
	Supplier          string  `json:"supplier"`
	Source            string  `json:"source"`
	Expired           bool    `json:"expired"`
	ExpiringSoon      bool    `json:"expiring_soon"`
	CreatedAt         string  `json:"created_at"`
}

func toBatchDTO(b model.Batch, today string, warnDays int) batchDTO {
	expired := b.ExpiryDate != "" && b.ExpiryDate < today
	soon := false
	if !expired && b.ExpiryDate != "" && warnDays > 0 {
		// 到期日在 warnDays 之内：字符串比较只对 YYYY-MM-DD 有效
		soon = b.ExpiryDate <= addDaysStr(today, warnDays)
	}
	return batchDTO{
		ID:                b.ID,
		MedicineID:        b.MedicineID,
		BatchNo:           b.BatchNo,
		QuantityRemaining: b.QuantityRemaining,
		ExpiryDate:        b.ExpiryDate,
		Supplier:          b.Supplier,
		Source:            b.Source,
		Expired:           expired,
		ExpiringSoon:      soon,
		CreatedAt:         tsStr(b.CreatedAt),
	}
}

type movementDTO struct {
	ID            int64   `json:"id"`
	MedicineID    int64   `json:"medicine_id"`
	BatchID       *int64  `json:"batch_id"`
	EventID       *int64  `json:"event_id"`
	Type          string  `json:"type"`
	QuantityDelta float64 `json:"quantity_delta"`
	QuantityAfter float64 `json:"quantity_after"`
	Reason        string  `json:"reason"`
	EntrySource   string  `json:"entry_source"`
	CreatedAt     string  `json:"created_at"`
}

func toMovementDTO(m model.StockMovement) movementDTO {
	return movementDTO{
		ID:            m.ID,
		MedicineID:    m.MedicineID,
		BatchID:       m.BatchID,
		EventID:       m.EventID,
		Type:          m.Type,
		QuantityDelta: m.QuantityDelta,
		QuantityAfter: m.QuantityAfter,
		Reason:        m.Reason,
		EntrySource:   m.EntrySource,
		CreatedAt:     tsStr(m.CreatedAt),
	}
}

func toMovementDTOs(ms []model.StockMovement) []movementDTO {
	out := make([]movementDTO, len(ms))
	for i, m := range ms {
		out[i] = toMovementDTO(m)
	}
	return out
}

type eventDTO struct {
	ID           int64    `json:"id"`
	PlanID       int64    `json:"plan_id"`
	MedicineID   int64    `json:"medicine_id"`
	DoseAmount   float64  `json:"dose_amount"`
	LocalDate    string   `json:"local_date"`
	ScheduledAt  string   `json:"scheduled_at"`
	Status       string   `json:"status"`
	WasMissed    bool     `json:"was_missed"`
	CompletedAt  string   `json:"completed_at"`
	ActualAmount *float64 `json:"actual_amount"`
	ActualUnit   string   `json:"actual_unit"`
	Note         string   `json:"note"`
	Version      int      `json:"version"`
	Slot         string   `json:"slot"`
}

func toEventDTO(e model.DoseEvent) eventDTO {
	return eventDTO{
		ID:           e.ID,
		PlanID:       e.PlanID,
		MedicineID:   e.MedicineID,
		DoseAmount:   e.DoseAmount,
		LocalDate:    e.LocalDate,
		ScheduledAt:  tsStr(e.ScheduledAt),
		Status:       e.Status,
		WasMissed:    e.WasMissed,
		CompletedAt:  tsPtr(e.CompletedAt),
		ActualAmount: e.ActualAmount,
		ActualUnit:   e.ActualUnit,
		Note:         e.Note,
		Version:      e.Version,
		Slot:         clock.SlotOf(e.ScheduledAt),
	}
}

func toEventDTOs(es []model.DoseEvent) []eventDTO {
	out := make([]eventDTO, len(es))
	for i, e := range es {
		out[i] = toEventDTO(e)
	}
	return out
}
