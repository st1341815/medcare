package notify

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"medcare/internal/clock"
	"medcare/internal/model"
	"medcare/internal/store"
)

// jobPayload 是 notification_job.payload_json 的结构。
type jobPayload struct {
	Title   string `json:"title"`
	Body    string `json:"body"`
	EventID int64  `json:"event_id"`
}

// Worker 负责两件事：生成提醒任务（EnsureJobs / EnsureOverdue）、投递到期任务（RunDue）。
type Worker struct {
	DB         *sql.DB
	Channels   *store.ChannelStore
	Jobs       *store.JobStore
	Attempts   *store.AttemptStore
	Events     *store.EventStore
	Medicines  *store.MedicineStore
	Dispatcher *Dispatcher

	LeadMinutes    int
	OverdueMinutes []int
	Backoff        []time.Duration
	MaxAttempts    int
	Now            func() time.Time

	// Phrases 决定外发渠道的提醒标题。为 nil 时用包级默认选择器。
	// 外发渠道不写药名，只发一句中性短句 + 计划时间。
	Phrases *PhrasePicker
}

func NewWorker(db *sql.DB, dispatcher *Dispatcher) *Worker {
	return &Worker{
		DB:             db,
		Channels:       store.NewChannelStore(db),
		Jobs:           store.NewJobStore(db),
		Attempts:       store.NewAttemptStore(db),
		Events:         store.NewEventStore(db),
		Medicines:      store.NewMedicineStore(db),
		Dispatcher:     dispatcher,
		LeadMinutes:    10,
		OverdueMinutes: []int{15, 60},
		// 指数退避：1 → 2 → 4 → 8 → 16 分钟，第 5 次失败放弃
		Backoff:     []time.Duration{time.Minute, 2 * time.Minute, 4 * time.Minute, 8 * time.Minute, 16 * time.Minute},
		MaxAttempts: 5,
		Now:         clock.NowUTC,
		Phrases:     NewPhrasePicker(),
	}
}

// RevealDetail 判断该渠道能否展示药名与剂量。
//
// 只有站内渠道（inapp）的数据始终留在自己的数据库和界面里；
// 短信、邮件、webhook、Server 酱等一旦发出去就不可撤回，一律脱敏。
func RevealDetail(chType string) bool {
	return chType == "inapp"
}

// revealDetail 是包内别名，保持调用点简短。
func revealDetail(chType string) bool { return RevealDetail(chType) }

// EnsureJobs 为今天和明天的待办生成「到点」与「提前」提醒。
//
// 只建 run_at 落在 [now-1h, now+24h] 的任务：
// 太远的不建（计划一改就全作废），太旧的不补（避免一启动就炸出一堆历史提醒）。
func (w *Worker) EnsureJobs(ctx context.Context) (int, error) {
	channels, err := w.Channels.List(ctx, nil, true)
	if err != nil {
		return 0, err
	}
	if len(channels) == 0 {
		return 0, nil
	}

	today := clock.Today()
	tomorrow, err := clock.AddDays(today, 1)
	if err != nil {
		return 0, err
	}
	var events []model.DoseEvent
	for _, d := range []string{today, tomorrow} {
		list, err := w.Events.ListByDate(ctx, nil, d)
		if err != nil {
			return 0, err
		}
		events = append(events, list...)
	}
	if len(events) == 0 {
		return 0, nil
	}

	meds, err := w.Medicines.ListByIDs(ctx, nil, medicineIDsOf(events))
	if err != nil {
		return 0, err
	}

	now := w.Now()
	low := now.Add(-time.Hour)
	high := now.Add(24 * time.Hour)
	created := 0

	for _, ev := range events {
		if ev.Status != model.EventPending {
			continue
		}
		med := meds[ev.MedicineID]
		for _, ch := range channels {
			reveal := revealDetail(ch.Type)
			// 到点提醒
			if inWindow(ev.ScheduledAt, low, high) {
				title := "该吃药了"
				if !reveal {
					title = w.phrase()
				}
				job := &model.NotificationJob{
					Kind:        model.JobDue,
					EventID:     int64Ptr(ev.ID),
					ChannelID:   ch.ID,
					ScheduledAt: ev.ScheduledAt,
					RunAt:       ev.ScheduledAt,
					DedupeKey:   fmt.Sprintf("due:e%d:c%d", ev.ID, ch.ID),
					PayloadJSON: payloadOf(ev, med, title, "", reveal),
				}
				if ok, err := w.Jobs.CreateIfAbsent(ctx, nil, job); err != nil {
					return created, err
				} else if ok {
					created++
				}
			}
			// 提前提醒
			if w.LeadMinutes > 0 {
				leadAt := ev.ScheduledAt.Add(-time.Duration(w.LeadMinutes) * time.Minute)
				if inWindow(leadAt, low, high) {
					title := fmt.Sprintf("%d 分钟后用药", w.LeadMinutes)
					if !reveal {
						title = w.phrase()
					}
					job := &model.NotificationJob{
						Kind:        model.JobLead,
						EventID:     int64Ptr(ev.ID),
						ChannelID:   ch.ID,
						ScheduledAt: ev.ScheduledAt,
						RunAt:       leadAt,
						DedupeKey:   fmt.Sprintf("lead:e%d:c%d", ev.ID, ch.ID),
						PayloadJSON: payloadOf(ev, med, title, fmt.Sprintf("%d 分钟后", w.LeadMinutes), reveal),
					}
					if ok, err := w.Jobs.CreateIfAbsent(ctx, nil, job); err != nil {
						return created, err
					} else if ok {
						created++
					}
				}
			}
		}
	}
	return created, nil
}

// EnsureOverdue 为「已过阈值仍未完成」的待办生成逾期提醒。
//
// 每个阈值（默认 15 / 60 分钟）每事件只发一次，靠 dedupe_key 保证。
// 合并发生在投递层（RunDue），不在生成层 —— 这样去重键仍然精确到事件。
func (w *Worker) EnsureOverdue(ctx context.Context) (int, error) {
	channels, err := w.Channels.List(ctx, nil, true)
	if err != nil {
		return 0, err
	}
	if len(channels) == 0 || len(w.OverdueMinutes) == 0 {
		return 0, nil
	}

	today := clock.Today()
	events, err := w.Events.ListByDate(ctx, nil, today)
	if err != nil {
		return 0, err
	}
	if len(events) == 0 {
		return 0, nil
	}
	meds, err := w.Medicines.ListByIDs(ctx, nil, medicineIDsOf(events))
	if err != nil {
		return 0, err
	}

	now := w.Now()
	created := 0
	for _, ev := range events {
		if ev.Status != model.EventPending {
			continue
		}
		med := meds[ev.MedicineID]
		for _, minutes := range w.OverdueMinutes {
			dueAt := ev.ScheduledAt.Add(time.Duration(minutes) * time.Minute)
			if dueAt.After(now) {
				continue // 还没到这个阈值
			}
			if dueAt.Before(now.Add(-24 * time.Hour)) {
				continue // 太久远，不补发历史提醒
			}
			for _, ch := range channels {
				reveal := revealDetail(ch.Type)
				title := fmt.Sprintf("已逾期 %d 分钟", minutes)
				if !reveal {
					title = w.phrase()
				}
				job := &model.NotificationJob{
					Kind:        model.JobOverdue,
					EventID:     int64Ptr(ev.ID),
					ChannelID:   ch.ID,
					ScheduledAt: ev.ScheduledAt,
					RunAt:       dueAt,
					DedupeKey:   fmt.Sprintf("overdue:e%d:m%d:c%d", ev.ID, minutes, ch.ID),
					PayloadJSON: payloadOf(ev, med, title, "已过计划时间", reveal),
				}
				if ok, err := w.Jobs.CreateIfAbsent(ctx, nil, job); err != nil {
					return created, err
				} else if ok {
					created++
				}
			}
		}
	}
	return created, nil
}

// RunDue 投递到期任务，返回成功投递的任务数。
//
// 合并策略：同渠道同类型的多条任务合成一条消息发送。
// 五条逾期提醒合成「逾期提醒（5 项）」，而不是轰炸五次。
func (w *Worker) RunDue(ctx context.Context) (int, error) {
	jobs, err := w.Jobs.Due(ctx, nil, 50)
	if err != nil {
		return 0, err
	}
	if len(jobs) == 0 {
		return 0, nil
	}

	groups := make(map[string][]model.NotificationJob)
	order := make([]string, 0, len(jobs))
	for _, j := range jobs {
		key := fmt.Sprintf("%d|%s", j.ChannelID, j.Kind)
		if _, ok := groups[key]; !ok {
			order = append(order, key)
		}
		groups[key] = append(groups[key], j)
	}

	sent := 0
	for _, key := range order {
		group := groups[key]

		// 逐条 claim，防止重复投递
		claimed := make([]model.NotificationJob, 0, len(group))
		for _, j := range group {
			ok, err := w.Jobs.Claim(ctx, nil, j.ID)
			if err != nil {
				slog.Warn("抢占通知任务失败", "job", j.ID, "err", err)
				continue
			}
			if ok {
				claimed = append(claimed, j)
			}
		}
		if len(claimed) == 0 {
			continue
		}

		ch, err := w.Channels.Get(ctx, nil, claimed[0].ChannelID)
		if err != nil {
			for _, j := range claimed {
				w.fail(ctx, j, "渠道不存在或已删除")
			}
			continue
		}

		msg := buildMessage(claimed, ch.Type)
		if err := w.Dispatcher.Send(ctx, *ch, msg); err != nil {
			for _, j := range claimed {
				w.fail(ctx, j, err.Error())
			}
			continue
		}

		for _, j := range claimed {
			if err := w.Jobs.MarkSent(ctx, nil, j.ID); err != nil {
				slog.Error("标记投递成功失败", "job", j.ID, "err", err)
			}
			_ = w.Attempts.Record(ctx, nil, j.ID, ch.ID, true, "")
			sent++
		}
	}
	return sent, nil
}

// fail 记录失败并安排重试。超过 MaxAttempts 后置为 failed。
func (w *Worker) fail(ctx context.Context, j model.NotificationJob, errMsg string) {
	final := j.Attempts+1 >= w.MaxAttempts
	var retryAt *time.Time
	if !final {
		idx := j.Attempts
		if idx >= len(w.Backoff) {
			idx = len(w.Backoff) - 1
		}
		t := w.Now().Add(w.Backoff[idx])
		retryAt = &t
	}
	if err := w.Jobs.MarkFailed(ctx, nil, j.ID, errMsg, retryAt, final); err != nil {
		slog.Error("标记投递失败失败", "job", j.ID, "err", err)
	}
	_ = w.Attempts.Record(ctx, nil, j.ID, j.ChannelID, false, errMsg)
	slog.Warn("通知投递失败", "job", j.ID, "attempt", j.Attempts+1, "final", final, "err", errMsg)
}

// buildMessage 把同渠道同类型的一批任务合成一条消息。
//
// channelType 决定合并标题的措辞：站内可以说「用药提醒」，
// 外发渠道只能给一句中性短句，否则标题本身就把「你在用药」泄露出去了。
func buildMessage(jobs []model.NotificationJob, channelType string) Message {
	if len(jobs) == 1 {
		var p jobPayload
		_ = json.Unmarshal([]byte(jobs[0].PayloadJSON), &p)
		return Message{Title: p.Title, Body: p.Body, Kind: jobs[0].Kind}
	}

	var title string
	if revealDetail(channelType) {
		title = "用药提醒"
		if jobs[0].Kind == model.JobOverdue {
			title = "逾期提醒"
		}
	} else {
		// 外发渠道：标题从短句池里随机取，连「用药」两个字都不出现。
		title = defaultPhrases.Next()
	}
	title = fmt.Sprintf("%s（%d 项）", title, len(jobs))

	items := make([]string, 0, len(jobs))
	for _, j := range jobs {
		var p jobPayload
		_ = json.Unmarshal([]byte(j.PayloadJSON), &p)
		items = append(items, p.Body)
	}
	return Message{Title: title, Kind: jobs[0].Kind, Items: items}
}

// payloadOf 生成通知载荷。
//
// detail=false（外发渠道）时，正文只保留「提示 + 计划时间」：
//
//	计划 09:10
//	10 分钟后 · 计划 09:10
//	已过计划时间 · 计划 09:10
//
// 药名、剂量、单位一律不出现。这是隐私边界，不是显示偏好——
// 外发渠道一旦发出去就收不回来了。
func payloadOf(ev model.DoseEvent, med model.Medicine, title, hint string, detail bool) string {
	when := ev.ScheduledAt.In(clock.Loc).Format("15:04")

	var body string
	switch {
	case detail:
		unit := med.Unit
		if unit == "" {
			unit = ev.ActualUnit
		}
		body = fmt.Sprintf("%s %g%s（计划 %s）", med.Name, ev.DoseAmount, unit, when)
	case hint != "":
		body = fmt.Sprintf("%s · 计划 %s", hint, when)
	default:
		body = fmt.Sprintf("计划 %s", when)
	}

	raw, err := json.Marshal(jobPayload{Title: title, Body: body, EventID: ev.ID})
	if err != nil {
		return "{}"
	}
	return string(raw)
}

func medicineIDsOf(events []model.DoseEvent) []int64 {
	seen := make(map[int64]bool, len(events))
	out := make([]int64, 0, len(events))
	for _, e := range events {
		if !seen[e.MedicineID] {
			seen[e.MedicineID] = true
			out = append(out, e.MedicineID)
		}
	}
	return out
}

func inWindow(t, low, high time.Time) bool {
	return !t.Before(low) && !t.After(high)
}

func int64Ptr(v int64) *int64 { return &v }
