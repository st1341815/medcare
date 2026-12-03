package httpapi

import (
	"net/http"

	"medcare/internal/service"
)

// handleGetS3Config 读对象存储备份配置（密钥不回传）。
func (s *Server) handleGetS3Config(w http.ResponseWriter, r *http.Request) {
	writeOK(w, s.Backup.S3Config(r.Context()))
}

// handleSaveS3Config 保存配置。secret_key 留空表示沿用已存的密钥。
func (s *Server) handleSaveS3Config(w http.ResponseWriter, r *http.Request) {
	var in service.S3Config
	if err := decodeJSON(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", "请求格式错误")
		return
	}
	if err := s.Backup.SaveS3Config(r.Context(), in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_config", err.Error())
		return
	}
	writeOK(w, map[string]any{"ok": true, "config": s.Backup.S3Config(r.Context())})
}

// handleTestS3 测试连通性并确保桶可用。
func (s *Server) handleTestS3(w http.ResponseWriter, r *http.Request) {
	msg, err := s.Backup.S3Test(r.Context())
	if err != nil {
		writeError(w, http.StatusBadGateway, "s3_test_failed", err.Error())
		return
	}
	writeOK(w, map[string]any{"ok": true, "message": msg})
}

// handleListRemoteBackups 列出对象存储上的备份。
func (s *Server) handleListRemoteBackups(w http.ResponseWriter, r *http.Request) {
	list, err := s.Backup.ListRemote(r.Context())
	if err != nil {
		writeError(w, http.StatusBadGateway, "s3_list_failed", err.Error())
		return
	}
	writeOK(w, map[string]any{"items": list, "total": len(list)})
}

// handleUploadBackup 把指定本地备份上传到对象存储。
func (s *Server) handleUploadBackupS3(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name string `json:"name"`
	}
	if err := decodeJSON(w, r, &in); err != nil || in.Name == "" {
		writeError(w, http.StatusBadRequest, "invalid_body", "请指定要上传的备份文件名")
		return
	}
	key, err := s.Backup.UploadToS3(r.Context(), in.Name)
	if err != nil {
		writeError(w, http.StatusBadGateway, "upload_failed", err.Error())
		return
	}
	writeOK(w, map[string]any{"ok": true, "key": key})
}

// handleRestoreFromS3 从对象存储下载备份并恢复。
func (s *Server) handleRestoreFromS3(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Key string `json:"key"`
	}
	if err := decodeJSON(w, r, &in); err != nil || in.Key == "" {
		writeError(w, http.StatusBadRequest, "invalid_body", "请指定要恢复的远端对象")
		return
	}
	name, err := s.Backup.RestoreFromS3(r.Context(), in.Key)
	if err != nil {
		writeError(w, http.StatusBadGateway, "restore_failed", err.Error())
		return
	}
	writeOK(w, map[string]any{"ok": true, "name": name,
		"message": "已从对象存储恢复，刷新页面查看数据"})
}

// handleGetSchedule 读定时备份配置。
func (s *Server) handleGetSchedule(w http.ResponseWriter, r *http.Request) {
	writeOK(w, s.Backup.ScheduleConfig(r.Context()))
}

// handleSaveSchedule 保存定时备份配置。
func (s *Server) handleSaveSchedule(w http.ResponseWriter, r *http.Request) {
	var in service.ScheduleConfig
	if err := decodeJSON(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", "请求格式错误")
		return
	}
	if err := s.Backup.SaveScheduleConfig(r.Context(), in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_schedule", err.Error())
		return
	}
	writeOK(w, map[string]any{"ok": true, "config": s.Backup.ScheduleConfig(r.Context())})
}

// handleRunBackupNow 立即执行一次「备份（可选上传）」。
func (s *Server) handleRunBackupNow(w http.ResponseWriter, r *http.Request) {
	f, err := s.Backup.RunScheduled(r.Context())
	if err != nil {
		// 本地备份可能已经成功，只是上传失败 —— 把情况说清楚
		if f != nil {
			writeError(w, http.StatusBadGateway, "upload_failed", err.Error())
			return
		}
		writeServiceError(w, err)
		return
	}
	writeOK(w, map[string]any{"ok": true, "file": f})
}
