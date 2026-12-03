package httpapi

import (
	"net/http"
	"strings"
)

// resetConfirmText 是用户必须原样输入的确认词。
//
// 之所以不用「点两次确定」：跟着肌肉记忆连点两下就清空了。
// 要求手打一段固定文字，逼用户停下来读清楚自己在做什么。
const resetConfirmText = "重置全部数据"

type resetInput struct {
	Confirm string `json:"confirm"`
}

// handleResetSystem 清空全部业务数据。
//
// 保护措施：
//  1. 必须 POST 且 body 里的 confirm 与固定文本完全一致；
//  2. 保留账号、系统配置与备份文件（见 service.System.Reset）。
func (s *Server) handleResetSystem(w http.ResponseWriter, r *http.Request) {
	var in resetInput
	if err := decodeJSON(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", "请求格式错误")
		return
	}
	if strings.TrimSpace(in.Confirm) != resetConfirmText {
		writeError(w, http.StatusBadRequest, "confirm_mismatch",
			"确认文字不正确，请输入「"+resetConfirmText+"」")
		return
	}
	if s.System == nil {
		writeError(w, http.StatusServiceUnavailable, "not_available", "系统维护功能未启用")
		return
	}

	res, err := s.System.Reset(r.Context())
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeOK(w, map[string]any{
		"ok":      true,
		"deleted": res.Deleted,
		"total":   res.Total,
		"images_removed": res.ImagesRemoved,
		"backups_kept":   res.BackupsKept,
		"message": "已重置，账号与系统配置保留，备份文件已保留",
	})
}
