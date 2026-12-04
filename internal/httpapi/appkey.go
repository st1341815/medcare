package httpapi

import (
	"net/http"
	"strconv"
	"strings"

	"medcare/internal/model"
	"medcare/internal/store"
)

// App 接入密钥：给安卓客户端换短期 token 用。
//
// 密钥的明文用 AES-GCM 加密存在库里，设置页可以「查看」；
// 校验永远走哈希比对，不会拿明文去比。

type appKeyDTO struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Prefix   string `json:"prefix"`
	CreatedAt string `json:"created_at"`
	// 访问统计：谁、什么时候、来过几次
	FirstUsedAt string `json:"first_used_at"`
	LastUsedAt  string `json:"last_used_at"`
	AccessCount int    `json:"access_count"`
	LastIP      string `json:"last_ip"`
	LastUA      string `json:"last_ua"`
	LastClient  string `json:"last_client"`
	// HasPlain=false 表示这是旧版本生成的密钥，明文没保存，只能重新生成
	HasPlain bool   `json:"has_plain"`
	Revoked  bool   `json:"revoked"`
	RevokedAt string `json:"revoked_at"`
}

func toAppKeyDTO(k model.AppKey) appKeyDTO {
	return appKeyDTO{
		ID:          k.ID,
		Name:        k.Name,
		Prefix:      k.Prefix,
		CreatedAt:   tsStr(k.CreatedAt),
		FirstUsedAt: tsPtr(k.FirstUsedAt),
		LastUsedAt:  tsPtr(k.LastUsedAt),
		AccessCount: k.AccessCount,
		LastIP:      k.LastIP,
		LastUA:      k.LastUA,
		LastClient:  k.LastClient,
		HasPlain:    k.KeyEnc != "",
		Revoked:     k.Revoked(),
		RevokedAt:   tsPtr(k.RevokedAt),
	}
}

func (s *Server) handleListAppKeys(w http.ResponseWriter, r *http.Request) {
	includeRevoked := r.URL.Query().Get("include_revoked") == "1"
	keys, err := s.AppKeys.List(r.Context(), nil, includeRevoked)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	out := make([]appKeyDTO, len(keys))
	for i, k := range keys {
		out[i] = toAppKeyDTO(k)
	}
	writeOK(w, map[string]any{"ok": true, "items": out})
}

type appKeyInput struct {
	Name string `json:"name"`
}

func (s *Server) handleCreateAppKey(w http.ResponseWriter, r *http.Request) {
	var in appKeyInput
	if err := decodeJSON(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", "请求格式错误")
		return
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = "安卓客户端"
	}
	if len([]rune(name)) > 40 {
		name = string([]rune(name)[:40])
	}

	key, _, err := store.GenerateAppKey()
	if err != nil {
		writeServiceError(w, err)
		return
	}
	k, err := s.AppKeys.Create(r.Context(), nil, name, key)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeOK(w, map[string]any{
		"ok":         true,
		"id":         k.ID,
		"name":       k.Name,
		"prefix":     k.Prefix,
		"key":        key,
		"created_at": tsStr(k.CreatedAt),
		"message":    "密钥已生成，之后随时可以在列表里点「查看」再复制",
	})
}

// handleRevealAppKey 解密并返回完整密钥。
//
// 这是敏感动作：会写一条操作日志，方便日后回看「什么时候看过密钥」。
func (s *Server) handleRevealAppKey(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "invalid_id", "ID 不合法")
		return
	}
	plain, err := s.AppKeys.Reveal(r.Context(), nil, id)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	_ = s.Logs.Write(r.Context(), nil, "app_key", id, "reveal", `{"what":"查看密钥"}`)
	writeOK(w, map[string]any{"ok": true, "key": plain})
}

// handleRenameAppKey 给密钥改名，用于区分不同设备。
func (s *Server) handleRenameAppKey(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "invalid_id", "ID 不合法")
		return
	}
	var in appKeyInput
	if err := decodeJSON(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", "请求格式错误")
		return
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		writeError(w, http.StatusBadRequest, "invalid_name", "名称不能为空")
		return
	}
	if len([]rune(name)) > 40 {
		name = string([]rune(name)[:40])
	}
	if err := s.AppKeys.Rename(r.Context(), nil, id, name); err != nil {
		writeServiceError(w, err)
		return
	}
	writeOK(w, map[string]any{"ok": true, "name": name})
}

func (s *Server) handleRevokeAppKey(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusBadRequest, "invalid_id", "ID 不合法")
		return
	}
	if err := s.AppKeys.Revoke(r.Context(), nil, id); err != nil {
		writeServiceError(w, err)
		return
	}
	writeOK(w, map[string]any{"ok": true, "message": "已撤销，该密钥立即失效"})
}

// handleVerifyAppKey 校验客户端提交的 API Key，并记录客户端信息。
//
// 这是唯一一个不要求登录的 app-key 接口 —— 它本身就是「用密钥证明身份」。
// 因此按 IP 做失败限流，防止有人拿它当爆破入口。
//
// body 里可以带 ip / ua / client 三个字段（由 bridge 从真实请求还原），
// 用来记录「哪台设备、什么时候、来过几次」；缺省时退回连接来源 IP。
func (s *Server) handleVerifyAppKey(w http.ResponseWriter, r *http.Request) {
	limiterKey := "appkey:" + clientIP(r)
	if !s.limiter.allow(limiterKey) {
		writeError(w, http.StatusTooManyRequests, "too_many_attempts", "尝试过多，请稍后再试")
		return
	}
	var in struct {
		Key    string `json:"key"`
		IP     string `json:"ip"`
		UA     string `json:"ua"`
		Client string `json:"client"`
	}
	if err := decodeJSON(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", "请求格式错误")
		return
	}
	k, err := s.AppKeys.FindByKey(r.Context(), nil, strings.TrimSpace(in.Key))
	if err != nil {
		s.limiter.fail(limiterKey)
		writeError(w, http.StatusUnauthorized, "invalid_key", "API Key 无效")
		return
	}
	s.limiter.clear(limiterKey)

	info := store.AccessInfo{
		IP:     strings.TrimSpace(in.IP),
		UA:     truncate(strings.TrimSpace(in.UA), 200),
		Client: truncate(strings.TrimSpace(in.Client), 80),
	}
	if info.IP == "" {
		info.IP = clientIP(r)
	}
	// 访问统计写失败不该拦人打卡
	_ = s.AppKeys.RecordAccess(r.Context(), nil, k.ID, info)

	writeOK(w, map[string]any{"ok": true, "id": k.ID, "name": k.Name})
}

// truncate 按字符数截断（避免把超长 UA 塞进库）。
func truncate(s string, n int) string {
	if len([]rune(s)) <= n {
		return s
	}
	return string([]rune(s)[:n])
}
