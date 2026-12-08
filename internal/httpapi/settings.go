package httpapi

import (
	"context"
	"net/http"
	"strings"

	"medcare/internal/store"
)

// 偏好设置：存在 setting 表里的少量开关。
//
// 与「对象存储配置」这类结构化配置分开：这里只放零散的布尔开关，
// 用白名单控制可读写的键，避免变成任意的 key-value 后门。
const prefBackfillEnabled = "backfill_enabled"

// prefDefaults 是白名单键及其默认值（未写入时返回默认值）。
var prefDefaults = map[string]bool{
	// 补录默认关闭：历史日期打卡会真实扣库存并影响统计，
	// 只有明确开启后才在「今天」页出现日期切换与「待补录」区块。
	prefBackfillEnabled: false,
}

// prefWritable 只允许写白名单里的键。
func prefWritable(key string) bool {
	_, ok := prefDefaults[key]
	return ok
}

func (s *Server) loadPrefs(ctx context.Context) (map[string]bool, error) {
	out := make(map[string]bool, len(prefDefaults))
	for k, def := range prefDefaults {
		v, err := s.Settings.Get(ctx, nil, k)
		if err != nil {
			return nil, err
		}
		out[k] = def
		if v != "" {
			out[k] = v == "1" || v == "true"
		}
	}
	return out, nil
}

// handleGetPrefs 返回全部开关（含默认值）。
func (s *Server) handleGetPrefs(w http.ResponseWriter, r *http.Request) {
	prefs, err := s.loadPrefs(r.Context())
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeOK(w, map[string]any{"prefs": prefs})
}

// handlePutPrefs 局部更新开关：只处理请求体里出现的白名单键。
//
// 用 map[string]any 而不是 map[string]bool：先判键、再判类型，
// 未知键能给出 unknown_pref，而不是笼统的「请求格式错误」。
func (s *Server) handlePutPrefs(w http.ResponseWriter, r *http.Request) {
	var body map[string]any
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", "请求格式错误")
		return
	}
	changed := make([]string, 0, len(body))
	for k, raw := range body {
		if !prefWritable(k) {
			writeError(w, http.StatusBadRequest, "unknown_pref", "不支持的设置项："+k)
			return
		}
		v, ok := raw.(bool)
		if !ok {
			writeError(w, http.StatusBadRequest, "invalid_value", "设置项 "+k+" 需要布尔值")
			return
		}
		val := "0"
		if v {
			val = "1"
		}
		if err := s.Settings.Set(r.Context(), nil, k, val); err != nil {
			writeServiceError(w, err)
			return
		}
		changed = append(changed, k)
	}
	prefs, err := s.loadPrefs(r.Context())
	if err != nil {
		writeServiceError(w, err)
		return
	}
	if len(changed) > 0 {
		_ = store.Log(r.Context(), s.DB, "setting", 0, "update_prefs",
			`{"changed":"`+strings.Join(changed, ",")+`"}`)
	}
	writeOK(w, map[string]any{"prefs": prefs})
}
