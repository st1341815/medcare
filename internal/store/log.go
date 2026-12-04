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
//
// From / To 用 RFC3339（UTC）字符串，与 created_at 的存储格式一致，
// 直接做字符串比较即可 —— 这样不用在 SQL 里做时区换算。
type LogFilter struct {
	Entity  string
	Action  string
	From    string
	To      string
	Keyword string // 模糊匹配 detail_json
	Limit   int
	Offset  int
}

// buildWhere 把筛选条件拼成 WHERE 子句。
func (f LogFilter) buildWhere() (string, []any) {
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
	if f.From != "" {
		where = append(where, "created_at >= ?")
		args = append(args, f.From)
	}
	if f.To != "" {
		where = append(where, "created_at <= ?")
		args = append(args, f.To)
	}
	if f.Keyword != "" {
		where = append(where, "detail_json LIKE ?")
		args = append(args, "%"+f.Keyword+"%")
	}
	if len(where) == 0 {
		return "", nil
	}
	return " WHERE " + strings.Join(where, " AND "), args
}

// List 按时间倒序返回一页操作日志，同时返回符合条件的总数（用于分页）。
func (s *LogStore) List(ctx context.Context, ex Execer, f LogFilter) ([]model.OperationLog, int, error) {
	where, args := f.buildWhere()

	var total int
	countQ := `SELECT count(*) FROM operation_log` + where
	if err := pick(s.db, ex).QueryRowContext(ctx, countQ, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("统计操作日志失败: %w", err)
	}

	limit := f.Limit
	if limit <= 0 || limit > 500 {
		limit = 50
	}
	offset := f.Offset
	if offset < 0 {
		offset = 0
	}

	q := `SELECT id, entity, entity_id, action, detail_json, created_at FROM operation_log` +
		where + ` ORDER BY id DESC LIMIT ? OFFSET ?`
	rows, err := pick(s.db, ex).QueryContext(ctx, q, append(args, limit, offset)...)
	if err != nil {
		return nil, 0, fmt.Errorf("查询操作日志失败: %w", err)
	}
	defer rows.Close()

	out := make([]model.OperationLog, 0, 32)
	for rows.Next() {
		var l model.OperationLog
		var created string
		if err := rows.Scan(&l.ID, &l.Entity, &l.EntityID, &l.Action, &l.DetailJSON, &created); err != nil {
			return nil, 0, fmt.Errorf("扫描操作日志失败: %w", err)
		}
		l.CreatedAt = parseTS(created)
		out = append(out, l)
	}
	return out, total, rows.Err()
}

// Clear 清空全部操作日志，返回删除条数。
func (s *LogStore) Clear(ctx context.Context, ex Execer) (int64, error) {
	res, err := pick(s.db, ex).ExecContext(ctx, `DELETE FROM operation_log`)
	if err != nil {
		return 0, fmt.Errorf("清空操作日志失败: %w", err)
	}
	n, _ := res.RowsAffected()
	return n, nil
}

// Entities 返回出现过的实体类型及条数，供前端筛选下拉用。
func (s *LogStore) Entities(ctx context.Context, ex Execer) (map[string]int, error) {
	rows, err := pick(s.db, ex).QueryContext(ctx,
		`SELECT entity, count(*) FROM operation_log GROUP BY entity ORDER BY count(*) DESC`)
	if err != nil {
		return nil, fmt.Errorf("统计日志实体失败: %w", err)
	}
	defer rows.Close()

	out := map[string]int{}
	for rows.Next() {
		var k string
		var n int
		if err := rows.Scan(&k, &n); err != nil {
			return nil, fmt.Errorf("扫描日志实体失败: %w", err)
		}
		out[k] = n
	}
	return out, rows.Err()
}

// Write 写一条操作日志。
//
// 与包级的 logOp 区别：这里在 ex 为 nil 时自动走连接池，
// 所以 HTTP 层（没有现成事务）可以直接调用，不会踩空指针。
func (s *LogStore) Write(ctx context.Context, ex Execer, entity string, entityID int64, action, detail string) error {
	if detail == "" {
		detail = "{}"
	}
	_, err := pick(s.db, ex).ExecContext(ctx,
		`INSERT INTO operation_log(entity, entity_id, action, detail_json, created_at) VALUES(?,?,?,?,?)`,
		entity, entityID, action, detail, ts(clock.NowUTC()))
	if err != nil {
		return fmt.Errorf("写操作日志失败: %w", err)
	}
	return nil
}

// Log 是写操作日志的便捷函数，供 service 层（有事务）调用。
//
// 注意：ex 不能为 nil —— 包级函数拿不到连接池。
// HTTP 层请用 LogStore.Write。
func Log(ctx context.Context, ex Execer, entity string, entityID int64, action, detail string) error {
	if ex == nil {
		return fmt.Errorf("写操作日志失败: 需要传入事务或连接")
	}
	return logOp(ctx, ex, entity, entityID, action, detail)
}

// NowForLog 暴露给 service 层拼 detail 用。
func NowForLog() string { return clock.FormatTS(clock.NowUTC()) }
