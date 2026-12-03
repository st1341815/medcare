package httpapi

import (
	"net/http"
	"strings"
)

// handleUploadMedicineImage 上传/替换药品图片。
//
// multipart 字段名固定为 "file"。上传成功会替换旧图并删除旧文件。
func (s *Server) handleUploadMedicineImage(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid_id", "ID 无效")
		return
	}
	med, err := s.Medicines.Get(r.Context(), nil, id)
	if err != nil {
		writeServiceError(w, err)
		return
	}

	// 比 service 层上限再放宽 1MB，留给 multipart 的边界与其它字段
	if err := r.ParseMultipartForm(9 << 20); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_upload", "上传内容过大或格式错误")
		return
	}
	file, _, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "missing_file", "请选择要上传的图片")
		return
	}
	defer file.Close()

	name, err := s.MedicineImages.Save(id, file)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_image", err.Error())
		return
	}

	old := med.ImagePath
	med.ImagePath = name
	if err := s.Medicines.Update(r.Context(), nil, med); err != nil {
		_ = s.MedicineImages.Delete(name) // 更新失败就把新图删掉，别留孤儿文件
		writeServiceError(w, err)
		return
	}
	if old != "" && old != name {
		_ = s.MedicineImages.Delete(old)
	}

	updated, err := s.Medicines.Get(r.Context(), nil, id)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeOK(w, toMedicineDTO(*updated))
}

// handleDeleteMedicineImage 删除药品图片。
func (s *Server) handleDeleteMedicineImage(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid_id", "ID 无效")
		return
	}
	med, err := s.Medicines.Get(r.Context(), nil, id)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	if med.ImagePath != "" {
		_ = s.MedicineImages.Delete(med.ImagePath)
		med.ImagePath = ""
		if err := s.Medicines.Update(r.Context(), nil, med); err != nil {
			writeServiceError(w, err)
			return
		}
	}
	writeOK(w, map[string]any{"ok": true})
}

// handleGetMedicineImage 返回图片文件。
//
// 走 requireAuth 而不是静态目录：药品照片可能包含处方信息，不该裸奔。
// 前端用 <img src> 请求时同源会自动带上 Cookie。
func (s *Server) handleGetMedicineImage(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid_id", "ID 无效")
		return
	}
	med, err := s.Medicines.Get(r.Context(), nil, id)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	if med.ImagePath == "" {
		writeError(w, http.StatusNotFound, "no_image", "该药品没有图片")
		return
	}
	path, err := s.MedicineImages.Abs(med.ImagePath)
	if err != nil {
		writeError(w, http.StatusNotFound, "no_image", "图片不存在")
		return
	}

	// 图片内容不会变（换图就是换文件名），可以长缓存
	w.Header().Set("Cache-Control", "private, max-age=86400")
	w.Header().Set("Content-Type", contentTypeOf(med.ImagePath))
	http.ServeFile(w, r, path)
}

func contentTypeOf(name string) string {
	switch {
	case strings.HasSuffix(name, ".png"):
		return "image/png"
	case strings.HasSuffix(name, ".webp"):
		return "image/webp"
	default:
		return "image/jpeg"
	}
}
