package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"medcare/internal/clock"
)

// ErrNotFound 表示记录不存在（或被归档）。HTTP 层映射成 404。
var ErrNotFound = errors.New("记录不存在")

// Execer 是 *sql.DB 与 *sql.Tx 的公共子集。
//
// 所有写方法都接收它：传 tx 就参与调用方的事务，传 nil 就用 store 自己的连接。
// 这样「一次操作要么全成要么全败」由 service 层掌控，store 不替业务做决定。
type Execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func pick(db *sql.DB, ex Execer) Execer {
	if ex != nil {
		return ex
	}
	return db
}

// ts 把时刻格式化成存储用的 UTC RFC3339。
func ts(t time.Time) string { return clock.FormatTS(t) }

// parseTS 解析存储的时间戳；脏数据返回零值而不是让整个查询失败。
func parseTS(s string) time.Time {
	t, err := clock.ParseTS(s)
	if err != nil {
		return time.Time{}
	}
	return t
}

// optTime 把可空时间列转成指针。
func optTime(ns sql.NullString) *time.Time {
	if !ns.Valid || ns.String == "" {
		return nil
	}
	t, err := clock.ParseTS(ns.String)
	if err != nil {
		return nil
	}
	return &t
}

// optInt64 把可空整数列转成指针。
func optInt64(ni sql.NullInt64) *int64 {
	if !ni.Valid {
		return nil
	}
	v := ni.Int64
	return &v
}

// optFloat 把可空实数转成指针。
func optFloat(nf sql.NullFloat64) *float64 {
	if !nf.Valid {
		return nil
	}
	v := nf.Float64
	return &v
}

// logOp 写一条操作日志。单人版就是「我自己的变更史」。
func logOp(ctx context.Context, ex Execer, entity string, entityID int64, action, detail string) error {
	if detail == "" {
		detail = "{}"
	}
	_, err := ex.ExecContext(ctx,
		`INSERT INTO operation_log(entity, entity_id, action, detail_json, created_at) VALUES(?,?,?,?,?)`,
		entity, entityID, action, detail, ts(clock.NowUTC()))
	if err != nil {
		return fmt.Errorf("写操作日志失败: %w", err)
	}
	return nil
}
