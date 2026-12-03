package httpapi

import (
	"log/slog"
	"net/http"
	"time"

	"medcare/internal/clock"
	"medcare/internal/domain"
)

func (s *Server) handleListEvents(w http.ResponseWriter, r *http.Request) {
	date := r.URL.Query().Get("date")
	if date == "" {
		date = clock.Today()
	}
	if _, err := clock.ParseDate(date); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_date", "日期格式应为 YYYY-MM-DD")
		return
	}
	// 懒生成：看某天时先补齐该天的待办，省掉一个必须常驻的生成任务。
	// 幂等由 UNIQUE(plan_id, scheduled_at) 保证，重复调用不会重复插入。
	if _, err := s.PlanSvc.EnsureEvents(r.Context(), date, date); err != nil {
		slog.Warn("生成待办事件失败", "date", date, "err", err)
	}
	list, err := s.EventSvc.ListByDate(r.Context(), date)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeOK(w, map[string]any{"items": toEventDTOs(list), "total": len(list), "date": date})
}

type completeInput struct {
	Version       int      `json:"version"`
	DeductStock   *bool    `json:"deduct_stock"`
	AllowShortage bool     `json:"allow_shortage"`
	Note          string   `json:"note"`
	Amount        *float64 `json:"amount"`
	Unit          string   `json:"unit"`
}

func (s *Server) handleCompleteEvent(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid_id", "ID 无效")
		return
	}
	var in completeInput
	// 允许空 body：打卡是最常用操作，不该因为没传 JSON 就失败
	if r.ContentLength > 0 {
		if err := decodeJSON(w, r, &in); err != nil {
			writeError(w, http.StatusBadRequest, "invalid_body", "请求格式错误")
			return
		}
	}
	deduct := true
	if in.DeductStock != nil {
		deduct = *in.DeductStock
	}
	out, err := s.EventSvc.Complete(r.Context(), id, domain.CompleteInput{
		Version:       in.Version,
		DeductStock:   deduct,
		AllowShortage: in.AllowShortage,
		Note:          in.Note,
		Amount:        in.Amount,
		Unit:          in.Unit,
	})
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeOK(w, map[string]any{
		"event":   toEventDTO(out.Event),
		"changed": out.Changed,
	})
}

func (s *Server) handleUndoEvent(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid_id", "ID 无效")
		return
	}
	ev, err := s.EventSvc.Undo(r.Context(), id)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeOK(w, toEventDTO(ev))
}

type skipInput struct {
	Reason string `json:"reason"`
}

func (s *Server) handleSkipEvent(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid_id", "ID 无效")
		return
	}
	var in skipInput
	if r.ContentLength > 0 {
		_ = decodeJSON(w, r, &in)
	}
	ev, err := s.EventSvc.Skip(r.Context(), id, in.Reason)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeOK(w, toEventDTO(ev))
}

func (s *Server) handleMissEvent(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid_id", "ID 无效")
		return
	}
	ev, err := s.EventSvc.Miss(r.Context(), id)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeOK(w, toEventDTO(ev))
}

type snoozeInput struct {
	Minutes int    `json:"minutes"`
	Until   string `json:"until"` // RFC3339，可选；与 minutes 二选一
}

func (s *Server) handleSnoozeEvent(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid_id", "ID 无效")
		return
	}
	var in snoozeInput
	if err := decodeJSON(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", "请求格式错误")
		return
	}

	var until time.Time
	if in.Until != "" {
		t, err := clock.ParseTS(in.Until)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_until", "时间格式应为 RFC3339")
			return
		}
		until = t
	} else {
		if in.Minutes <= 0 {
			in.Minutes = 15
		}
		until = clock.NowUTC().Add(time.Duration(in.Minutes) * time.Minute)
	}

	ev, err := s.EventSvc.Snooze(r.Context(), id, until)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeOK(w, toEventDTO(ev))
}
