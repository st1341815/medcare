package httpapi

import (
	"net/http"
	"strconv"

	"medcare/internal/clock"
	"medcare/internal/service"
)

// parsePathID 解析任意命名的路径参数。
func parsePathID(r *http.Request, name string) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue(name), 10, 64)
	if err != nil || id <= 0 {
		return 0, false
	}
	return id, true
}

type batchUpdateInput struct {
	BatchNo    string   `json:"batch_no"`
	ExpiryDate string   `json:"expiry_date"`
	Supplier   string   `json:"supplier"`
	Quantity   *float64 `json:"quantity"` // 不传表示不修改数量
}

// handleUpdateBatch 编辑批次：批号 / 效期 / 供应商 / 数量。
// 改数量会同步汇总库存并记一条调整流水。
func (s *Server) handleUpdateBatch(w http.ResponseWriter, r *http.Request) {
	medID, ok := parseID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid_id", "药品 ID 无效")
		return
	}
	batchID, ok := parsePathID(r, "batchId")
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid_id", "批次 ID 无效")
		return
	}
	var in batchUpdateInput
	if err := decodeJSON(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", "请求格式错误")
		return
	}
	b, newStock, err := s.Stock.UpdateBatch(r.Context(), medID, batchID, service.BatchUpdateInput{
		BatchNo:    in.BatchNo,
		ExpiryDate: in.ExpiryDate,
		Supplier:   in.Supplier,
		Quantity:   in.Quantity,
	})
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeOK(w, map[string]any{
		"batch":          toBatchDTO(*b, clock.Today(), 0),
		"stock_quantity": newStock,
	})
}

// handleDeleteBatch 删除批次。被用药记录引用时会拒绝。
func (s *Server) handleDeleteBatch(w http.ResponseWriter, r *http.Request) {
	medID, ok := parseID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid_id", "药品 ID 无效")
		return
	}
	batchID, ok := parsePathID(r, "batchId")
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid_id", "批次 ID 无效")
		return
	}
	newStock, err := s.Stock.DeleteBatch(r.Context(), medID, batchID)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeOK(w, map[string]any{"ok": true, "stock_quantity": newStock})
}

// handleDeleteMovement 删除一条出入库记录（只删记录，不动库存）。
func (s *Server) handleDeleteMovement(w http.ResponseWriter, r *http.Request) {
	medID, ok := parseID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid_id", "药品 ID 无效")
		return
	}
	mvID, ok := parsePathID(r, "movementId")
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid_id", "记录 ID 无效")
		return
	}
	if err := s.Stock.DeleteMovement(r.Context(), medID, mvID); err != nil {
		writeServiceError(w, err)
		return
	}
	writeOK(w, map[string]any{"ok": true})
}
