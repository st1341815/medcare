package httpapi

import (
	"net/http"
	"strconv"

	"medcare/internal/model"
	"medcare/internal/notify"
	"medcare/internal/service"
)

type channelDTO struct {
	ID        int64  `json:"id"`
	Type      string `json:"type"`
	Name      string `json:"name"`
	Enabled   bool   `json:"enabled"`
	HasConfig bool   `json:"has_config"`
	Builtin   bool   `json:"builtin"` // 站内渠道，不可删除
}

func toChannelDTO(c model.Channel) channelDTO {
	return channelDTO{
		ID:        c.ID,
		Type:      c.Type,
		Name:      c.Name,
		Enabled:   c.Enabled,
		HasConfig: c.ConfigEncrypted != "",
		Builtin:   c.Type == "inapp",
	}
}

type channelInput struct {
	Type    string        `json:"type"`
	Name    string        `json:"name"`
	Enabled bool          `json:"enabled"`
	Config  notify.Config `json:"config"`
}

func (s *Server) handleListChannels(w http.ResponseWriter, r *http.Request) {
	list, err := s.Notify.Channels.List(r.Context(), nil, false)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	out := make([]channelDTO, len(list))
	for i, c := range list {
		out[i] = toChannelDTO(c)
	}
	writeOK(w, map[string]any{"items": out, "total": len(out)})
}

func (s *Server) handleCreateChannel(w http.ResponseWriter, r *http.Request) {
	var in channelInput
	if err := decodeJSON(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", "请求格式错误")
		return
	}
	c, err := s.Notify.CreateChannel(r.Context(), service.ChannelInput{
		Type: in.Type, Name: in.Name, Enabled: in.Enabled, Config: in.Config,
	})
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, toChannelDTO(*c))
}

func (s *Server) handleUpdateChannel(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid_id", "ID 无效")
		return
	}
	var in channelInput
	if err := decodeJSON(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", "请求格式错误")
		return
	}
	c, err := s.Notify.UpdateChannel(r.Context(), id, service.ChannelInput{
		Type: in.Type, Name: in.Name, Enabled: in.Enabled, Config: in.Config,
	})
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeOK(w, toChannelDTO(*c))
}

func (s *Server) handleDeleteChannel(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid_id", "ID 无效")
		return
	}
	if err := s.Notify.DeleteChannel(r.Context(), id); err != nil {
		writeServiceError(w, err)
		return
	}
	writeOK(w, map[string]any{"ok": true})
}

// handleTestChannel 发一条测试消息，把渠道的真实错误原样返回给用户。
func (s *Server) handleTestChannel(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid_id", "ID 无效")
		return
	}
	if err := s.Notify.TestChannel(r.Context(), id); err != nil {
		writeError(w, http.StatusBadGateway, "delivery_failed", err.Error())
		return
	}
	writeOK(w, map[string]any{"ok": true, "message": "测试消息已发送"})
}

// --- 站内消息 -----------------------------------------------------------

type inboxDTO struct {
	ID        int64  `json:"id"`
	Kind      string `json:"kind"`
	Title     string `json:"title"`
	Body      string `json:"body"`
	Read      bool   `json:"read"`
	CreatedAt string `json:"created_at"`
}

func toInboxDTO(m model.Inbox) inboxDTO {
	return inboxDTO{
		ID:        m.ID,
		Kind:      m.Kind,
		Title:     m.Title,
		Body:      m.Body,
		Read:      m.ReadAt != nil,
		CreatedAt: tsStr(m.CreatedAt),
	}
}

func (s *Server) handleListInbox(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	onlyUnread := r.URL.Query().Get("unread") == "1"
	list, err := s.Notify.Inbox.List(r.Context(), nil, limit, onlyUnread)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	out := make([]inboxDTO, len(list))
	for i, m := range list {
		out[i] = toInboxDTO(m)
	}
	unread, _ := s.Notify.Inbox.UnreadCount(r.Context(), nil)
	writeOK(w, map[string]any{"items": out, "total": len(out), "unread": unread})
}

func (s *Server) handleUnreadCount(w http.ResponseWriter, r *http.Request) {
	n, err := s.Notify.Inbox.UnreadCount(r.Context(), nil)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeOK(w, map[string]any{"unread": n})
}

func (s *Server) handleReadInbox(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid_id", "ID 无效")
		return
	}
	if err := s.Notify.Inbox.MarkRead(r.Context(), nil, id); err != nil {
		writeServiceError(w, err)
		return
	}
	writeOK(w, map[string]any{"ok": true})
}

func (s *Server) handleReadAllInbox(w http.ResponseWriter, r *http.Request) {
	n, err := s.Notify.Inbox.MarkAllRead(r.Context(), nil)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeOK(w, map[string]any{"ok": true, "updated": n})
}

// --- 投递记录 -----------------------------------------------------------

type deliveryDTO struct {
	ID        int64  `json:"id"`
	Kind      string `json:"kind"`
	EventID   *int64 `json:"event_id"`
	ChannelID int64  `json:"channel_id"`
	Status    string `json:"status"`
	Attempts  int    `json:"attempts"`
	RunAt     string `json:"run_at"`
	LastError string `json:"last_error"`
	CreatedAt string `json:"created_at"`
}

func toDeliveryDTO(j model.NotificationJob) deliveryDTO {
	return deliveryDTO{
		ID:        j.ID,
		Kind:      j.Kind,
		EventID:   j.EventID,
		ChannelID: j.ChannelID,
		Status:    j.Status,
		Attempts:  j.Attempts,
		RunAt:     tsStr(j.RunAt),
		LastError: j.LastError,
		CreatedAt: tsStr(j.CreatedAt),
	}
}

func (s *Server) handleListDeliveries(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	list, err := s.Notify.Jobs.ListRecent(r.Context(), nil, limit)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	out := make([]deliveryDTO, len(list))
	for i, j := range list {
		out[i] = toDeliveryDTO(j)
	}
	writeOK(w, map[string]any{"items": out, "total": len(out)})
}
