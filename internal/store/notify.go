package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"medcare/internal/clock"
	"medcare/internal/model"
)

// ChannelStore 通知渠道存取。
type ChannelStore struct{ db *sql.DB }

func NewChannelStore(db *sql.DB) *ChannelStore { return &ChannelStore{db: db} }

const channelCols = `id, type, name, config_encrypted, enabled, created_at, updated_at`

func scanChannel(row interface{ Scan(...any) error }) (*model.Channel, error) {
	var c model.Channel
	var enabled int
	var created, updated string
	err := row.Scan(&c.ID, &c.Type, &c.Name, &c.ConfigEncrypted, &enabled, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("读取渠道失败: %w", err)
	}
	c.Enabled = enabled != 0
	c.CreatedAt = parseTS(created)
	c.UpdatedAt = parseTS(updated)
	return &c, nil
}

func (s *ChannelStore) Create(ctx context.Context, ex Execer, c *model.Channel) error {
	now := clock.FormatTS(clock.NowUTC())
	res, err := pick(s.db, ex).ExecContext(ctx,
		`INSERT INTO channel(type, name, config_encrypted, enabled, created_at, updated_at)
		 VALUES(?,?,?,?,?,?)`,
		c.Type, c.Name, c.ConfigEncrypted, boolToInt(c.Enabled), now, now)
	if err != nil {
		return fmt.Errorf("创建渠道失败: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return fmt.Errorf("获取渠道 ID 失败: %w", err)
	}
	c.ID = id
	c.CreatedAt = parseTS(now)
	c.UpdatedAt = c.CreatedAt
	return nil
}

func (s *ChannelStore) Get(ctx context.Context, ex Execer, id int64) (*model.Channel, error) {
	row := pick(s.db, ex).QueryRowContext(ctx, `SELECT `+channelCols+` FROM channel WHERE id = ?`, id)
	return scanChannel(row)
}

func (s *ChannelStore) List(ctx context.Context, ex Execer, onlyEnabled bool) ([]model.Channel, error) {
	q := `SELECT ` + channelCols + ` FROM channel`
	if onlyEnabled {
		q += " WHERE enabled = 1"
	}
	q += " ORDER BY id"
	rows, err := pick(s.db, ex).QueryContext(ctx, q)
	if err != nil {
		return nil, fmt.Errorf("查询渠道失败: %w", err)
	}
	defer rows.Close()

	out := make([]model.Channel, 0, 4)
	for rows.Next() {
		c, err := scanChannel(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *c)
	}
	return out, rows.Err()
}

func (s *ChannelStore) Update(ctx context.Context, ex Execer, c *model.Channel) error {
	res, err := pick(s.db, ex).ExecContext(ctx,
		`UPDATE channel SET name = ?, config_encrypted = ?, enabled = ?, updated_at = ? WHERE id = ?`,
		c.Name, c.ConfigEncrypted, boolToInt(c.Enabled), ts(clock.NowUTC()), c.ID)
	if err != nil {
		return fmt.Errorf("更新渠道失败: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *ChannelStore) Delete(ctx context.Context, ex Execer, id int64) error {
	res, err := pick(s.db, ex).ExecContext(ctx, `DELETE FROM channel WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("删除渠道失败: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// EnsureInApp 保证站内渠道存在（id 固定，类型 inapp，无需配置）。
// 站内消息是兜底渠道：邮件/webhook 全挂时，至少打开应用能看到提醒。
func (s *ChannelStore) EnsureInApp(ctx context.Context) (*model.Channel, error) {
	var id int64
	err := s.db.QueryRowContext(ctx, `SELECT id FROM channel WHERE type = 'inapp' LIMIT 1`).Scan(&id)
	if err == nil {
		return s.Get(ctx, nil, id)
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("查询站内渠道失败: %w", err)
	}
	c := &model.Channel{Type: "inapp", Name: "站内消息", Enabled: true}
	if err := s.Create(ctx, nil, c); err != nil {
		return nil, err
	}
	return c, nil
}

// --- JobStore ----------------------------------------------------------

// JobStore 通知任务存取。
type JobStore struct{ db *sql.DB }

func NewJobStore(db *sql.DB) *JobStore { return &JobStore{db: db} }

const jobCols = `id, kind, event_id, channel_id, scheduled_at, run_at, status, attempts,
	next_retry_at, dedupe_key, payload_json, last_error, created_at, updated_at`

func scanJob(row interface{ Scan(...any) error }) (*model.NotificationJob, error) {
	var j model.NotificationJob
	var eventID sql.NullInt64
	var nextRetry sql.NullString
	var scheduled, runAt, created, updated string
	err := row.Scan(&j.ID, &j.Kind, &eventID, &j.ChannelID, &scheduled, &runAt, &j.Status,
		&j.Attempts, &nextRetry, &j.DedupeKey, &j.PayloadJSON, &j.LastError, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("读取通知任务失败: %w", err)
	}
	j.EventID = optInt64(eventID)
	j.ScheduledAt = parseTS(scheduled)
	j.RunAt = parseTS(runAt)
	j.NextRetryAt = optTime(nextRetry)
	j.CreatedAt = parseTS(created)
	j.UpdatedAt = parseTS(updated)
	return &j, nil
}

// CreateIfAbsent 按 dedupe_key 幂等插入，返回是否真的插入了。
// 这是「同一条提醒不发两次」的唯一保证 —— 靠数据库唯一索引，不靠内存状态。
func (s *JobStore) CreateIfAbsent(ctx context.Context, ex Execer, j *model.NotificationJob) (bool, error) {
	now := clock.FormatTS(clock.NowUTC())
	res, err := pick(s.db, ex).ExecContext(ctx,
		`INSERT OR IGNORE INTO notification_job
		   (kind, event_id, channel_id, scheduled_at, run_at, status, attempts, dedupe_key, payload_json, created_at, updated_at)
		 VALUES(?,?,?,?,?,?,0,?,?,?,?)`,
		j.Kind, j.EventID, j.ChannelID, clock.FormatTS(j.ScheduledAt), clock.FormatTS(j.RunAt),
		model.JobPending, j.DedupeKey, j.PayloadJSON, now, now)
	if err != nil {
		return false, fmt.Errorf("创建通知任务失败: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	return n > 0, nil
}

// Due 取到期任务。只取 pending，且 next_retry_at 已到（或为空）。
func (s *JobStore) Due(ctx context.Context, ex Execer, limit int) ([]model.NotificationJob, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	now := clock.FormatTS(clock.NowUTC())
	rows, err := pick(s.db, ex).QueryContext(ctx,
		`SELECT `+jobCols+` FROM notification_job
		  WHERE status = ? AND run_at <= ?
		    AND (next_retry_at IS NULL OR next_retry_at <= ?)
		  ORDER BY run_at LIMIT ?`,
		model.JobPending, now, now, limit)
	if err != nil {
		return nil, fmt.Errorf("查询到期任务失败: %w", err)
	}
	defer rows.Close()

	out := make([]model.NotificationJob, 0, 8)
	for rows.Next() {
		j, err := scanJob(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *j)
	}
	return out, rows.Err()
}

// Claim 把任务标记为 sending，防止多 worker 重复发送。
// 返回 false 表示已被别人抢走。
func (s *JobStore) Claim(ctx context.Context, ex Execer, id int64) (bool, error) {
	res, err := pick(s.db, ex).ExecContext(ctx,
		`UPDATE notification_job SET status = ?, updated_at = ?
		  WHERE id = ? AND status = ?`,
		model.JobSending, ts(clock.NowUTC()), id, model.JobPending)
	if err != nil {
		return false, fmt.Errorf("抢占任务失败: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	return n > 0, nil
}

// MarkSent 标记成功。
func (s *JobStore) MarkSent(ctx context.Context, ex Execer, id int64) error {
	_, err := pick(s.db, ex).ExecContext(ctx,
		`UPDATE notification_job SET status = ?, attempts = attempts + 1, last_error = '', updated_at = ?
		  WHERE id = ?`, model.JobSent, ts(clock.NowUTC()), id)
	if err != nil {
		return fmt.Errorf("标记任务成功失败: %w", err)
	}
	return nil
}

// MarkFailed 记录一次失败：还有重试机会就退回 pending 并设 next_retry_at，
// 否则置为 failed。
func (s *JobStore) MarkFailed(ctx context.Context, ex Execer, id int64, msg string, retryAt *time.Time, final bool) error {
	status := model.JobPending
	if final {
		status = model.JobFailed
	}
	var retry any
	if retryAt != nil {
		retry = clock.FormatTS(*retryAt)
	}
	_, err := pick(s.db, ex).ExecContext(ctx,
		`UPDATE notification_job
		    SET status = ?, attempts = attempts + 1, last_error = ?, next_retry_at = ?, updated_at = ?
		  WHERE id = ?`,
		status, msg, retry, ts(clock.NowUTC()), id)
	if err != nil {
		return fmt.Errorf("标记任务失败失败: %w", err)
	}
	return nil
}

// CancelByEvent 取消某事件尚未发送的任务（打卡后不该再提醒）。
func (s *JobStore) CancelByEvent(ctx context.Context, ex Execer, eventID int64) (int64, error) {
	res, err := pick(s.db, ex).ExecContext(ctx,
		`UPDATE notification_job SET status = ?, updated_at = ?
		  WHERE event_id = ? AND status = ?`,
		model.JobCanceled, ts(clock.NowUTC()), eventID, model.JobPending)
	if err != nil {
		return 0, fmt.Errorf("取消通知任务失败: %w", err)
	}
	n, _ := res.RowsAffected()
	return n, nil
}

// ResetByEvent 撤销打卡后重置该事件的通知任务：
// 删掉未成功的记录，让下一次 EnsureJobs 能重新生成提醒。
// 已成功投递（sent）的记录保留，那是历史。
func (s *JobStore) ResetByEvent(ctx context.Context, ex Execer, eventID int64) (int64, error) {
	res, err := pick(s.db, ex).ExecContext(ctx,
		`DELETE FROM notification_job
		  WHERE event_id = ? AND status IN (?, ?, ?)`,
		eventID, model.JobPending, model.JobCanceled, model.JobFailed)
	if err != nil {
		return 0, fmt.Errorf("重置通知任务失败: %w", err)
	}
	n, _ := res.RowsAffected()
	return n, nil
}

// ListRecent 最近的投递记录（含已发送/失败），供界面排查。
func (s *JobStore) ListRecent(ctx context.Context, ex Execer, limit int) ([]model.NotificationJob, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := pick(s.db, ex).QueryContext(ctx,
		`SELECT `+jobCols+` FROM notification_job ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, fmt.Errorf("查询投递记录失败: %w", err)
	}
	defer rows.Close()

	out := make([]model.NotificationJob, 0, 16)
	for rows.Next() {
		j, err := scanJob(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *j)
	}
	return out, rows.Err()
}

// --- AttemptStore ------------------------------------------------------

// AttemptStore 每次投递留痕。
type AttemptStore struct{ db *sql.DB }

func NewAttemptStore(db *sql.DB) *AttemptStore { return &AttemptStore{db: db} }

func (s *AttemptStore) Record(ctx context.Context, ex Execer, jobID, channelID int64, ok bool, errMsg string) error {
	_, err := pick(s.db, ex).ExecContext(ctx,
		`INSERT INTO notification_attempt(job_id, channel_id, ok, error, created_at) VALUES(?,?,?,?,?)`,
		jobID, channelID, boolToInt(ok), errMsg, ts(clock.NowUTC()))
	if err != nil {
		return fmt.Errorf("记录投递失败: %w", err)
	}
	return nil
}

// --- InboxStore --------------------------------------------------------

// InboxStore 站内消息。
type InboxStore struct{ db *sql.DB }

func NewInboxStore(db *sql.DB) *InboxStore { return &InboxStore{db: db} }

func (s *InboxStore) Create(ctx context.Context, ex Execer, m *model.Inbox) error {
	res, err := pick(s.db, ex).ExecContext(ctx,
		`INSERT INTO inbox(kind, title, body, event_id, created_at) VALUES(?,?,?,?,?)`,
		m.Kind, m.Title, m.Body, m.EventID, ts(clock.NowUTC()))
	if err != nil {
		return fmt.Errorf("写入站内消息失败: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return fmt.Errorf("获取站内消息 ID 失败: %w", err)
	}
	m.ID = id
	return nil
}

func (s *InboxStore) List(ctx context.Context, ex Execer, limit int, onlyUnread bool) ([]model.Inbox, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	q := `SELECT id, kind, title, body, event_id, read_at, created_at FROM inbox`
	if onlyUnread {
		q += " WHERE read_at IS NULL"
	}
	q += " ORDER BY id DESC LIMIT ?"
	rows, err := pick(s.db, ex).QueryContext(ctx, q, limit)
	if err != nil {
		return nil, fmt.Errorf("查询站内消息失败: %w", err)
	}
	defer rows.Close()

	out := make([]model.Inbox, 0, 16)
	for rows.Next() {
		var m model.Inbox
		var eventID sql.NullInt64
		var readAt sql.NullString
		var created string
		if err := rows.Scan(&m.ID, &m.Kind, &m.Title, &m.Body, &eventID, &readAt, &created); err != nil {
			return nil, fmt.Errorf("扫描站内消息失败: %w", err)
		}
		m.EventID = optInt64(eventID)
		m.ReadAt = optTime(readAt)
		m.CreatedAt = parseTS(created)
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s *InboxStore) MarkRead(ctx context.Context, ex Execer, id int64) error {
	_, err := pick(s.db, ex).ExecContext(ctx,
		`UPDATE inbox SET read_at = ? WHERE id = ? AND read_at IS NULL`, ts(clock.NowUTC()), id)
	if err != nil {
		return fmt.Errorf("标记已读失败: %w", err)
	}
	return nil
}

func (s *InboxStore) MarkAllRead(ctx context.Context, ex Execer) (int64, error) {
	res, err := pick(s.db, ex).ExecContext(ctx,
		`UPDATE inbox SET read_at = ? WHERE read_at IS NULL`, ts(clock.NowUTC()))
	if err != nil {
		return 0, fmt.Errorf("全部标记已读失败: %w", err)
	}
	n, _ := res.RowsAffected()
	return n, nil
}

func (s *InboxStore) UnreadCount(ctx context.Context, ex Execer) (int, error) {
	var n int
	err := pick(s.db, ex).QueryRowContext(ctx,
		`SELECT COUNT(*) FROM inbox WHERE read_at IS NULL`).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("统计未读失败: %w", err)
	}
	return n, nil
}
