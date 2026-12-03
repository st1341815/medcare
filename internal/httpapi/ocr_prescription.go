package httpapi

import (
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"medcare/internal/ocr"
	"medcare/internal/service"
	"medcare/internal/store"
)

// prescriptionItemOCR 是识别结果里的一行药，附带「匹配到的药品档案」。
type prescriptionItemOCR struct {
	ocr.PrescriptionItem
	MatchedMedicineID   int64  `json:"matched_medicine_id"`
	MatchedMedicineName string `json:"matched_medicine_name"`
}

// handleOCRPrescription 对上传的处方笺照片做本地 OCR，返回抬头信息与药品行。
//
// 与药品识别一样：只识别不落库。识别出的药名会尝试匹配现有药品档案，
// 匹配不上的留给前端让用户手动选，绝不自动创建药品。
func (s *Server) handleOCRPrescription(w http.ResponseWriter, r *http.Request) {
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

	ex := ocr.ExtractPrescription(lines)

	// 拿全部药品档案做匹配（单人场景药品不多，一次取回即可）
	meds, err := s.Medicines.List(r.Context(), nil, store.MedicineFilter{Limit: 500})
	if err != nil {
		writeServiceError(w, err)
		return
	}
	items := make([]prescriptionItemOCR, len(ex.Items))
	for i, it := range ex.Items {
		out := prescriptionItemOCR{PrescriptionItem: it}
		if m := service.MatchMedicine(meds, it.Name); m != nil {
			out.MatchedMedicineID = m.ID
			out.MatchedMedicineName = m.Name
		}
		items[i] = out
	}

	writeOK(w, map[string]any{
		"prescription": map[string]any{
			"hospital":   ex.Hospital,
			"department": ex.Department,
			"doctor":     ex.Doctor,
			"diagnosis":  ex.Diagnosis,
			"date":       ex.Date,
		},
		"items":      items,
		"engine":     s.OCR.Describe(),
		"line_count": len(lines),
		"raw":        ex.Raw,
	})
}

// saveUploadedImage 把 multipart 里的图片落到临时文件，保留原扩展名
// （OCR 引擎按扩展名判断解码方式）。返回路径与清理函数。
func saveUploadedImage(w http.ResponseWriter, r *http.Request) (string, func(), error) {
	if err := r.ParseMultipartForm(9 << 20); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_upload", "上传内容过大或格式错误")
		return "", func() {}, err
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "missing_file", "请选择要识别的图片")
		return "", func() {}, err
	}
	defer file.Close()

	ext := strings.ToLower(filepath.Ext(header.Filename))
	switch ext {
	case ".jpg", ".jpeg", ".png", ".webp", ".bmp":
	default:
		ext = ".jpg"
	}
	tmp, err := os.CreateTemp("", "medcare-ocr-*"+ext)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "无法创建临时文件")
		return "", func() {}, err
	}
	if _, err := io.Copy(tmp, file); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		writeError(w, http.StatusBadRequest, "invalid_image", "读取图片失败")
		return "", func() {}, err
	}
	tmp.Close()
	name := tmp.Name()
	return name, func() { os.Remove(name) }, nil
}
