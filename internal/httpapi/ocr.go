package httpapi

import (
	"errors"
	"net/http"

	"medcare/internal/ocr"
)

// handleOCRMedicine 对上传的药品包装照片做本地 OCR，返回提取到的字段。
//
// 只做识别，不落库 —— 前端拿到结果后填进表单，由用户核对后再保存。
// 这样识别错了也不会脏数据。
func (s *Server) handleOCRMedicine(w http.ResponseWriter, r *http.Request) {
	if s.OCR == nil || !s.OCR.Available() {
		writeError(w, http.StatusServiceUnavailable, "ocr_unavailable",
			"本机未探测到 OCR 引擎（需要 rapidocr 与可用的 Python 环境）")
		return
	}

	tmpPath, cleanup, err := saveUploadedImage(w, r)
	if err != nil {
		return
	}
	defer cleanup()

	lines, err := s.OCR.Recognize(r.Context(), tmpPath)
	if err != nil {
		if errors.Is(err, ocr.ErrUnavailable) {
			writeError(w, http.StatusServiceUnavailable, "ocr_unavailable", err.Error())
			return
		}
		writeError(w, http.StatusBadGateway, "ocr_failed", err.Error())
		return
	}

	ex := ocr.Extract(lines)
	writeOK(w, map[string]any{
		"extracted": ex,
		"engine":    s.OCR.Describe(),
		"line_count": len(lines),
	})
}
