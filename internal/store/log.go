package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"medcare/internal/clock"
	"medcare/internal/model"
)

// LogStore 操作日志的读取端（写入见 logOp）。
type LogStore struct{ db *sql.DB }

func NewLogStore(db *sql.DB) *LogStore { return &LogStore{db: db} }

// LogFilter 是查询条件。
type LogFilter struct {
	Entity string
	Action string
	Limit  int
}

// List 按时间倒序返回操作日志。
func (s *LogStore) List(ctx context.Context, ex Execer, f LogFilter) ([]model.OperationLog, error) {
	var where []string
	var args []any
	if f.Entity != "" {
		where = append(where, "entity = ?")
		args = append(args, f.Entity)
	}
	if f.Action != "" {
		where = append(where, "action = ?")
		args = append(args, f.Action)
	}
	q := `SELECT id, entity, entity_id, action, detail_json, created_at FROM operation_log`
	if len(where) > 0 {
		q += " WHERE " + strings.Join(where, " AND ")
	}
	q += " ORDER BY id DESC LIMIT ?"
	limit := f.Limit
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	args = append(args, limit)

	rows, err := pick(s.db, ex).QueryContext(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("查询操作日志失败: %w", err)
	}
	defer rows.Close()

	out := make([]model.OperationLog, 0, 32)
	for rows.Next() {
		var l model.OperationLog
		var created string
		if err := rows.Scan(&l.ID, &l.Entity, &l.EntityID, &l.Action, &l.DetailJSON, &created); err != nil {
			return nil, fmt.Errorf("扫描操作日志失败: %w", err)
		}
		l.CreatedAt = parseTS(created)
		out = append(out, l)
	}
	return out, rows.Err()
}

// Log 是写操作日志的便捷函数，供 service 层调用。
func Log(ctx context.Context, ex Execer, entity string, entityID int64, action, detail string) error {
	return logOp(ctx, ex, entity, entityID, action, detail)
}

// NowForLog 暴露给 service 层拼 detail 用。
func NowForLog() string { return clock.FormatTS(clock.NowUTC()) }
