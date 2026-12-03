package httpapi

import (
	"net/http"

	"medcare/internal/clock"
	"medcare/internal/service"
)

type stockInInput struct {
	Packs      float64 `json:"packs"`
	PerPack    float64 `json:"per_pack"`
	Quantity   float64 `json:"quantity"`
	BatchNo    string  `json:"batch_no"`
	ExpiryDate string  `json:"expiry_date"`
	Supplier   string  `json:"supplier"`
	Source     string  `json:"source"`
	Reason     string  `json:"reason"`
}

func (s *Server) handleStockIn(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid_id", "ID 无效")
		return
	}
	var in stockInInput
	if err := decodeJSON(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", "请求格式错误")
		return
	}
	batch, newStock, err := s.Stock.StockIn(r.Context(), service.StockInInput{
		MedicineID: id,
		Packs:      in.Packs,
		PerPack:    in.PerPack,
		Quantity:   in.Quantity,
		BatchNo:    in.BatchNo,
		ExpiryDate: in.ExpiryDate,
		Supplier:   in.Supplier,
		Source:     in.Source,
		Reason:     in.Reason,
	})
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"batch":          toBatchDTO(*batch, clock.Today(), 0),
		"stock_quantity": newStock,
	})
}

type stockOutInput struct {
	Quantity      float64 `json:"quantity"`
	Reason        string  `json:"reason"`
	AllowShortage bool    `json:"allow_shortage"`
}

func (s *Server) handleStockOut(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid_id", "ID 无效")
		return
	}
	var in stockOutInput
	if err := decodeJSON(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", "请求格式错误")
		return
	}
	newStock, err := s.Stock.StockOut(r.Context(), id, in.Quantity, in.Reason, in.AllowShortage)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeOK(w, map[string]any{"stock_quantity": newStock})
}

type adjustInput struct {
	Quantity float64 `json:"quantity"` // 目标总量
	Reason   string  `json:"reason"`
}

func (s *Server) handleAdjustStock(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid_id", "ID 无效")
		return
	}
	var in adjustInput
	if err := decodeJSON(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", "请求格式错误")
		return
	}
	newStock, err := s.Stock.Adjust(r.Context(), id, in.Quantity, in.Reason)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeOK(w, map[string]any{"stock_quantity": newStock})
}

type stocktakeItem struct {
	BatchID   int64   `json:"batch_id"`
	ActualQty float64 `json:"actual_qty"`
}

type stocktakeInput struct {
	Items  []stocktakeItem `json:"items"`
	Reason string          `json:"reason"`
}

func (s *Server) handleStocktake(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid_id", "ID 无效")
		return
	}
	var in stocktakeInput
	if err := decodeJSON(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", "请求格式错误")
		return
	}
	items := make([]service.StocktakeItem, len(in.Items))
	for i, it := range in.Items {
		items[i] = service.StocktakeItem{BatchID: it.BatchID, ActualQty: it.ActualQty}
	}
	newStock, err := s.Stock.Stocktake(r.Context(), id, items, in.Reason)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeOK(w, map[string]any{"stock_quantity": newStock})
}
