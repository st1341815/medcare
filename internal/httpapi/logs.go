package httpapi

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"medcare/internal/clock"
	"medcare/internal/model"
	"medcare/internal/store"
)

// 操作日志：把 operation_log 里干巴巴的 entity/action/entity_id
// 翻译成「谁、对什么、做了什么、什么时候」的人话，并支持筛选与分页。

// entityLabels 实体类型的中文名。
var entityLabels = map[string]string{
	"medicine":     "药品",
	"plan":         "计划",
	"event":        "用药记录",
	"batch":        "批次",
	"movement":     "库存流水",
	"prescription": "处方",
	"channel":      "通知渠道",
	"location":     "地点",
	"app_key":      "App 密钥",
	"account":      "账号",
	"system":       "系统",
}

// actionLabels 动作的中文名。
var actionLabels = map[string]string{
	"create":        "新增",
	"update":        "修改",
	"delete":        "删除",
	"archive":       "归档",
	"restore":       "恢复",
	"complete":      "打卡",
	"undo":          "撤销打卡",
	"skip":          "跳过",
	"miss":          "标记漏服",
	"snooze":        "稍后提醒",
	"stock_in":      "入库",
	"stock_out":     "出库",
	"stock_adjust":  "调整库存",
	"stocktake":     "盘点",
	"pause":         "暂停计划",
	"resume":        "恢复计划",
	"end":           "结束计划",
	"void":          "作废处方",
	"expire":        "处方到期",
	"reset":         "重置数据",
	"revoke":        "撤销密钥",
	"generate":      "生成密钥",
	"reveal":        "查看密钥",
	"test":          "测试渠道",
	"password":      "修改密码",
	"restore_backup": "恢复备份",
}

func entityLabel(e string) string {
	if v, ok := entityLabels[e]; ok {
		return v
	}
	return e
}

func actionLabel(a string) string {
	if v, ok := actionLabels[a]; ok {
		return v
	}
	return a
}

type opLogDTO struct {
	ID          int64  `json:"id"`
	Entity      string `json:"entity"`
	EntityLabel string `json:"entity_label"`
	EntityID    int64  `json:"entity_id"`
	Action      string `json:"action"`
	ActionLabel string `json:"action_label"`
	// Summary 是被操作对象的中文描述，例如「枸橡酸托法替布片 · 12-04 20:00 · 1片」
	Summary   string `json:"summary"`
	Detail    string `json:"detail"`
	CreatedAt string `json:"created_at"`
}

// handleListLogs 分页返回操作日志。
//
// 支持 entity / action / from / to / keyword / limit / offset 筛选，
// from 与 to 用 RFC3339（UTC），与库里的存储格式一致，直接字符串比较。
func (s *Server) handleListLogs(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	offset, _ := strconv.Atoi(q.Get("offset"))

	list, total, err := s.Logs.List(r.Context(), nil, store.LogFilter{
		Entity:  strings.TrimSpace(q.Get("entity")),
		Action:  strings.TrimSpace(q.Get("action")),
		From:    strings.TrimSpace(q.Get("from")),
		To:      strings.TrimSpace(q.Get("to")),
		Keyword: strings.TrimSpace(q.Get("keyword")),
		Limit:   limit,
		Offset:  offset,
	})
	if err != nil {
		writeServiceError(w, err)
		return
	}

	summaries := s.logSummaries(r.Context(), list)
	out := make([]opLogDTO, len(list))
	for i, l := range list {
		out[i] = opLogDTO{
			ID:          l.ID,
			Entity:      l.Entity,
			EntityLabel: entityLabel(l.Entity),
			EntityID:    l.EntityID,
			Action:      l.Action,
			ActionLabel: actionLabel(l.Action),
			Summary:     summaries[l.ID],
			Detail:      l.DetailJSON,
			CreatedAt:   tsStr(l.CreatedAt),
		}
	}

	// facets 给前端做筛选下拉：出现过的实体类型与动作
	writeOK(w, map[string]any{
		"items":  out,
		"total":  total,
		"limit":  limit,
		"offset": offset,
	})
}

// handleLogFacets 返回筛选下拉的候选项（实体类型与动作及其条数）。
func (s *Server) handleLogFacets(w http.ResponseWriter, r *http.Request) {
	counts, err := s.Logs.Entities(r.Context(), nil)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	entities := make([]map[string]any, 0, len(counts))
	for k, n := range counts {
		entities = append(entities, map[string]any{
			"value": k, "label": entityLabel(k), "count": n,
		})
	}
	actions := make([]map[string]any, 0, len(actionLabels))
	for k, v := range actionLabels {
		actions = append(actions, map[string]any{"value": k, "label": v})
	}
	writeOK(w, map[string]any{"ok": true, "entities": entities, "actions": actions})
}

// clearLogConfirmText 与「重置数据」一致的做法：要求手打确认词。
const clearLogConfirmText = "清空日志"

func (s *Server) handleClearLogs(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Confirm string `json:"confirm"`
	}
	if err := decodeJSON(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_body", "请求格式错误")
		return
	}
	if strings.TrimSpace(in.Confirm) != clearLogConfirmText {
		writeError(w, http.StatusBadRequest, "confirm_mismatch",
			"确认文字不正确，请输入「"+clearLogConfirmText+"」")
		return
	}
	n, err := s.Logs.Clear(r.Context(), nil)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeOK(w, map[string]any{"ok": true, "deleted": n, "message": fmt.Sprintf("已清空 %d 条日志", n)})
}

// ---------------------------------------------------------------- 摘要
//
// 日志表里只有 entity_id，光看数字没法判断「这是哪颗药」。
// 这里按实体类型批量回查一次名称，拼成一句人话。
// 批量而不是逐条：100 条日志最多 6 次查询，不会变成 N+1。

func (s *Server) logSummaries(ctx context.Context, logs []model.OperationLog) map[int64]string {
	out := make(map[int64]string, len(logs))
	if len(logs) == 0 {
		return out
	}

	byEntity := map[string][]int64{}
	for _, l := range logs {
		if l.EntityID > 0 {
			byEntity[l.Entity] = append(byEntity[l.Entity], l.EntityID)
		}
	}

	medicines := s.lookupNames(ctx,
		"SELECT id, name FROM medicine WHERE id IN (%s)", byEntity["medicine"])
	plans := s.lookupNames(ctx,
		"SELECT id, title FROM plan WHERE id IN (%s)", byEntity["plan"])
	prescriptions := s.lookupNames(ctx,
		"SELECT id, title FROM prescription WHERE id IN (%s)", byEntity["prescription"])
	channels := s.lookupNames(ctx,
		"SELECT id, name FROM channel WHERE id IN (%s)", byEntity["channel"])
	locations := s.lookupNames(ctx,
		"SELECT id, name FROM location WHERE id IN (%s)", byEntity["location"])
	appKeys := s.lookupNames(ctx,
		"SELECT id, name FROM app_key WHERE id IN (%s)", byEntity["app_key"])
	batches := s.lookupNames(ctx,
		"SELECT id, batch_no FROM batch WHERE id IN (%s)", byEntity["batch"])
	events := s.lookupEvents(ctx, byEntity["event"])
	movements := s.lookupMovementMedicine(ctx, byEntity["movement"])

	for _, l := range logs {
		var desc string
		switch l.Entity {
		case "event":
			desc = events[l.EntityID]
		case "medicine":
			desc = medicines[l.EntityID]
		case "plan":
			desc = plans[l.EntityID]
		case "prescription":
			desc = prescriptions[l.EntityID]
		case "channel":
			desc = channels[l.EntityID]
		case "location":
			desc = locations[l.EntityID]
		case "app_key":
			desc = appKeys[l.EntityID]
		case "batch":
			if v := batches[l.EntityID]; v != "" {
				desc = "批次 " + v
			}
		case "movement":
			desc = movements[l.EntityID]
		}
		if desc == "" && l.EntityID > 0 {
			desc = "#" + strconv.FormatInt(l.EntityID, 10)
		}
		out[l.ID] = desc
	}
	return out
}

// lookupNames 批量查 id → 单列名称。
func (s *Server) lookupNames(ctx context.Context, tmpl string, ids []int64) map[int64]string {
	out := map[int64]string{}
	if len(ids) == 0 {
		return out
	}
	rows, err := s.DB.QueryContext(ctx, fmt.Sprintf(tmpl, placeholders(len(ids))), toAny(ids)...)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var name sql.NullString
		if err := rows.Scan(&id, &name); err == nil {
			out[id] = name.String
		}
	}
	return out
}

// lookupEvents 用药事件的摘要：药名 · 计划时间 · 剂量。
func (s *Server) lookupEvents(ctx context.Context, ids []int64) map[int64]string {
	out := map[int64]string{}
	if len(ids) == 0 {
		return out
	}
	q := fmt.Sprintf(`
		SELECT e.id, m.name, e.dose_amount, m.unit, e.scheduled_at
		FROM dose_event e LEFT JOIN medicine m ON m.id = e.medicine_id
		WHERE e.id IN (%s)`, placeholders(len(ids)))
	rows, err := s.DB.QueryContext(ctx, q, toAny(ids)...)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var name, unit, sched sql.NullString
		var amount sql.NullFloat64
		if err := rows.Scan(&id, &name, &amount, &unit, &sched); err != nil {
			continue
		}
		parts := []string{}
		if name.String != "" {
			parts = append(parts, name.String)
		}
		if sched.Valid {
			if t, err := clock.ParseTS(sched.String); err == nil {
				parts = append(parts, t.Local().Format("01-02 15:04"))
			}
		}
		if amount.Valid && amount.Float64 != 0 {
			parts = append(parts, trimFloat(amount.Float64)+unit.String)
		}
		out[id] = strings.Join(parts, " · ")
	}
	return out
}

// lookupMovementMedicine 库存流水 → 药品名。
func (s *Server) lookupMovementMedicine(ctx context.Context, ids []int64) map[int64]string {
	out := map[int64]string{}
	if len(ids) == 0 {
		return out
	}
	q := fmt.Sprintf(`
		SELECT mv.id, m.name
		FROM stock_movement mv LEFT JOIN medicine m ON m.id = mv.medicine_id
		WHERE mv.id IN (%s)`, placeholders(len(ids)))
	rows, err := s.DB.QueryContext(ctx, q, toAny(ids)...)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var name sql.NullString
		if err := rows.Scan(&id, &name); err == nil {
			out[id] = name.String
		}
	}
	return out
}

func placeholders(n int) string {
	if n <= 0 {
		return ""
	}
	return strings.TrimSuffix(strings.Repeat("?,", n), ",")
}

func toAny(ids []int64) []any {
	out := make([]any, len(ids))
	for i, v := range ids {
		out[i] = v
	}
	return out
}

func trimFloat(v float64) string {
	return strconv.FormatFloat(v, 'f', -1, 64)
}
