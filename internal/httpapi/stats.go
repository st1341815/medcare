package httpapi

import (
	"net/http"

	"medcare/internal/clock"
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

