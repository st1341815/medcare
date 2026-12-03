package httpapi

import (
	"net/http"
	"strconv"

	"medcare/internal/clock"
	"medcare/internal/store"
)

// statsRange 解析统计区间：默认最近 30 天。
func statsRange(r *http.Request) (string, string, bool) {
	q := r.URL.Query()
	to := q.Get("to")
	if to == "" {
		to = clock.Today()
	}
	from := q.Get("from")
	if from == "" {
		d, err := clock.AddDays(to, -29)
		if err != nil {
			return "", "", false
		}
		from = d
	}
	return from, to, true
}

func (s *Server) handleStatsOverview(w http.ResponseWriter, r *http.Request) {
	from, to, ok := statsRange(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid_date", "日期格式应为 YYYY-MM-DD")
		return
	}
	res, err := s.Stats.Overview(r.Context(), from, to)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeOK(w, res)
}

func (s *Server) handleStatsTrend(w http.ResponseWriter, r *http.Request) {
	from, to, ok := statsRange(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid_date", "日期格式应为 YYYY-MM-DD")
		return
	}
	points, err := s.Stats.Trend(r.Context(), from, to)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeOK(w, map[string]any{"from": from, "to": to, "points": points})
}

func (s *Server) handleStatsBreakdown(w http.ResponseWriter, r *http.Request) {
	from, to, ok := statsRange(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid_date", "日期格式应为 YYYY-MM-DD")
		return
	}
	res, err := s.Stats.Breakdown(r.Context(), from, to)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeOK(w, res)
}

func (s *Server) handleStatsStock(w http.ResponseWriter, r *http.Request) {
	res, err := s.Stats.Stock(r.Context())
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeOK(w, res)
}

// --- 操作日志 -----------------------------------------------------------

type opLogDTO struct {
	ID        int64  `json:"id"`
	Entity    string `json:"entity"`
	EntityID  int64  `json:"entity_id"`
	Action    string `json:"action"`
	Detail    string `json:"detail"`
	CreatedAt string `json:"created_at"`
}

func (s *Server) handleListLogs(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	list, err := s.Logs.List(r.Context(), nil, store.LogFilter{
		Entity: q.Get("entity"),
		Action: q.Get("action"),
		Limit:  limit,
	})
	if err != nil {
		writeServiceError(w, err)
		return
	}
	out := make([]opLogDTO, len(list))
	for i, l := range list {
		out[i] = opLogDTO{
			ID:        l.ID,
			Entity:    l.Entity,
			EntityID:  l.EntityID,
			Action:    l.Action,
			Detail:    l.DetailJSON,
			CreatedAt: tsStr(l.CreatedAt),
		}
	}
	writeOK(w, map[string]any{"items": out, "total": len(out)})
}
