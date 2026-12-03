package httpapi

import (
	"log/slog"
	"net/http"
	"strings"
)

const maxBackupUpload = 200 << 20 // 200 MiB

func (s *Server) handleListBackups(w http.ResponseWriter, r *http.Request) {
	list, err := s.Backup.List()
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeOK(w, map[string]any{"items": list, "total": len(list)})
}

func (s *Server) handleCreateBackup(w http.ResponseWriter, r *http.Request) {
	f, err := s.Backup.Create(r.Context())
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, f)
}

func (s *Server) handleDownloadBackup(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	path, err := s.Backup.Path(name)
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "备份不存在")
		return
	}
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	w.Header().Set("Content-Type", "application/octet-stream")
	http.ServeFile(w, r, path)
}

func (s *Server) handleDeleteBackup(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if err := s.Backup.Delete(name); err != nil {
		writeError(w, http.StatusNotFound, "not_found", err.Error())
		return
	}
	writeOK(w, map[string]any{"ok": true})
}

// handleRestoreBackup 用指定快照覆盖当前数据库。
//
// 恢复会替换会话密钥，因此当前登录必然失效 —— 返回里明确提示前端跳登录页。
func (s *Server) handleRestoreBackup(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if err := s.Backup.Restore(r.Context(), name); err != nil {
		writeError(w, http.StatusBadRequest, "restore_failed", err.Error())
		return
	}
	slog.Warn("数据库已从备份恢复", "backup", name)
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		MaxAge:   -1,
	})
	writeOK(w, map[string]any{
		"ok":      true,
		"message": "恢复完成，请重新登录",
		"relogin": true,
	})
}

// handleUploadBackup 接收上传的数据库文件，存为一份快照（不自动恢复）。
func (s *Server) handleUploadBackup(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseMultipartForm(maxBackupUpload); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_upload", "上传内容过大或格式错误")
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "missing_file", "请选择要上传的备份文件")
		return
	}
	defer file.Close()

	name := header.Filename
	if !strings.HasSuffix(name, ".db") {
		name = name + ".db"
	}
	f, err := s.Backup.SaveUpload(r.Context(), file, name)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_backup", err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, f)
}
