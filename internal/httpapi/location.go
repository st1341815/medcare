package httpapi

import (
	"net/http"
	"strings"

	"medcare/internal/model"
)

type locationDTO struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Kind     string `json:"kind"`
	Address  string `json:"address"`
	Archived bool   `json:"archived"`
}

func toLocationDTO(l model.Location) locationDTO {
	return locationDTO{
		ID:       l.ID,
		Name:     l.Name,
		Kind:     l.Kind,
		Address:  l.Address,
		Archived: l.ArchivedAt != nil,
	}
}

// 地点类型：与计划绑定时的用途一致。
var validKinds = map[string]bool{
	"home": true, "clinic": true, "hospital": true, "pharmacy": true, "other": true,
}

type locationInput struct {
	Name    string `json:"name"`
	Kind    string `json:"kind"`
	Address string `json:"address"`
}

func (s *Server) handleListLocations(w http.ResponseWriter, r *http.Request) {
	includeArchived := r.URL.Query().Get("include_archived") == "1"
	list, err := s.Locations.List(r.Context(), nil, includeArchived)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	out := make([]locationDTO, len(list))
	for i, l := range list {
		out[i] = toLocationDTO(l)
	}
	writeOK(w, map[string]any{"items": out, "total": len(out)})
}

func (s *Server) handleCreateLocation(w http.ResponseWriter, r *http.Request) {
	var in locationInput
	if err := decodeJSON(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", "请求格式错误")
		return
	}
	if strings.TrimSpace(in.Name) == "" {
		writeError(w, http.StatusBadRequest, "invalid_name", "地点名称不能为空")
		return
	}
	if in.Kind == "" {
		in.Kind = "other"
	}
	if !validKinds[in.Kind] {
		writeError(w, http.StatusBadRequest, "invalid_kind", "地点类型不支持")
		return
	}
	l := &model.Location{
		Name:    strings.TrimSpace(in.Name),
		Kind:    in.Kind,
		Address: strings.TrimSpace(in.Address),
	}
	if err := s.Locations.Create(r.Context(), nil, l); err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, toLocationDTO(*l))
}

func (s *Server) handleUpdateLocation(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid_id", "ID 无效")
		return
	}
	var in locationInput
	if err := decodeJSON(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", "请求格式错误")
		return
	}
	if strings.TrimSpace(in.Name) == "" {
		writeError(w, http.StatusBadRequest, "invalid_name", "地点名称不能为空")
		return
	}
	if in.Kind != "" && !validKinds[in.Kind] {
		writeError(w, http.StatusBadRequest, "invalid_kind", "地点类型不支持")
		return
	}
	l, err := s.Locations.Get(r.Context(), nil, id)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	l.Name = strings.TrimSpace(in.Name)
	if in.Kind != "" {
		l.Kind = in.Kind
	}
	l.Address = strings.TrimSpace(in.Address)
	if err := s.Locations.Update(r.Context(), nil, l); err != nil {
		writeServiceError(w, err)
		return
	}
	writeOK(w, toLocationDTO(*l))
}

func (s *Server) handleArchiveLocation(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid_id", "ID 无效")
		return
	}
	archived := r.Method == http.MethodDelete
	if err := s.Locations.Archive(r.Context(), nil, id, archived); err != nil {
		writeServiceError(w, err)
		return
	}
	writeOK(w, map[string]any{"ok": true, "archived": archived})
}
