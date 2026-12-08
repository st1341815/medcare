package notify

import (
	"context"
	"database/sql"
	"strings"
	"testing"
	"time"

	"medcare/internal/clock"
	"medcare/internal/db"
	"medcare/internal/model"
	"medcare/internal/secure"
	"medcare/internal/store"
)

func openTestDB(t *testing.T) *sql.DB {
	t.Helper()
	d, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatalf("打开测试库失败: %v", err)
	}
	t.Cleanup(func() { d.Close() })
	return d
}

// seedEvent 建一条「30 分钟前」的待办，并建好站内渠道。
func seedEvent(t *testing.T, d *sql.DB) (*model.DoseEvent, *model.Channel) {
	t.Helper()
	ctx := context.Background()

	ms := store.NewMedicineStore(d)
	med := &model.Medicine{Name: "二甲双胍", Unit: "片"}
	if err := ms.Create(ctx, nil, med); err != nil {
		t.Fatalf("建药品失败: %v", err)
	}

	ps := store.NewPlanStore(d)
	plan := &model.Plan{
		MedicineID: med.ID, DoseAmount: 1, DoseUnit: "片",
		FrequencyType: model.FreqDaily, Times: []string{"09:00"},
		Status: model.PlanActive, NotificationsEnabled: true,
	}
	if err := ps.Create(ctx, nil, plan); err != nil {
		t.Fatalf("建计划失败: %v", err)
	}

	scheduled := clock.NowUTC().Add(-30 * time.Minute)
	es := store.NewEventStore(d)
	if _, err := es.CreatePending(ctx, nil, &model.DoseEvent{
		PlanID: plan.ID, MedicineID: med.ID, DoseAmount: 1,
		LocalDate: clock.LocalDate(scheduled), ScheduledAt: scheduled,
	}); err != nil {
		t.Fatalf("建事件失败: %v", err)
	}
	list, _ := es.ListByDate(ctx, nil, clock.LocalDate(scheduled))
	if len(list) != 1 {
		t.Fatalf("事件数 = %d, 期望 1", len(list))
	}

	cs := store.NewChannelStore(d)
	ch, err := cs.EnsureInApp(ctx)
	if err != nil {
		t.Fatalf("建站内渠道失败: %v", err)
	}
	return &list[0], ch
}

func newTestWorker(t *testing.T, d *sql.DB) *Worker {
	t.Helper()
	key := secure.DeriveKey("test-key")
	inbox := store.NewInboxStore(d)
	w := NewWorker(d, NewDispatcher(inbox, key))
	return w
}

// 到点与提前两类任务都应生成，且各渠道各一条。
func TestEnsureJobsCreatesDueAndLead(t *testing.T) {
	d := openTestDB(t)
	seedEvent(t, d)
	w := newTestWorker(t, d)

	n, err := w.EnsureJobs(context.Background())
	if err != nil {
		t.Fatalf("生成任务失败: %v", err)
	}
	if n != 2 {
		t.Errorf("生成任务数 = %d, 期望 2（due + lead）", n)
	}

	jobs, _ := w.Jobs.ListRecent(context.Background(), nil, 10)
	if len(jobs) != 2 {
		t.Fatalf("任务总数 = %d", len(jobs))
	}
	kinds := map[string]int{}
	for _, j := range jobs {
		kinds[j.Kind]++
	}
	if kinds[model.JobDue] != 1 || kinds[model.JobLead] != 1 {
		t.Errorf("任务类型分布 = %v, 期望各 1 条", kinds)
	}
}

// 重复生成不应重复插入 —— 靠 dedupe_key 唯一索引。
func TestEnsureJobsIsIdempotent(t *testing.T) {
	d := openTestDB(t)
	seedEvent(t, d)
	w := newTestWorker(t, d)
	ctx := context.Background()

	first, _ := w.EnsureJobs(ctx)
	second, err := w.EnsureJobs(ctx)
	if err != nil {
		t.Fatalf("第二次生成失败: %v", err)
	}
	if first == 0 {
		t.Fatal("首次应生成任务")
	}
	if second != 0 {
		t.Errorf("第二次生成 = %d, 期望 0（已存在）", second)
	}
}

// 逾期提醒按阈值各生成一条：15 分钟阈值已过，60 分钟还没到。
func TestEnsureOverdueRespectsThresholds(t *testing.T) {
	d := openTestDB(t)
	seedEvent(t, d) // 事件在 30 分钟前
	w := newTestWorker(t, d)
	ctx := context.Background()

	n, err := w.EnsureOverdue(ctx)
	if err != nil {
		t.Fatalf("生成逾期任务失败: %v", err)
	}
	if n != 1 {
		t.Errorf("逾期任务数 = %d, 期望 1（只有 15 分钟阈值）", n)
	}

	// 60 分钟阈值：把时间推后 40 分钟再看
	w.Now = func() time.Time { return clock.NowUTC().Add(40 * time.Minute) }
	n2, err := w.EnsureOverdue(ctx)
	if err != nil {
		t.Fatalf("第二次生成失败: %v", err)
	}
	if n2 != 1 {
		t.Errorf("推后 40 分钟后新增 = %d, 期望 1（60 分钟阈值）", n2)
	}
}

// 多条逾期任务应合并成一条消息投递，而不是刷屏。
func TestRunDueMergesMessages(t *testing.T) {
	d := openTestDB(t)
	ev, _ := seedEvent(t, d)
	w := newTestWorker(t, d)
	ctx := context.Background()

	// 手工造 3 条 overdue 任务，模拟三个不同事件
	for i := 0; i < 3; i++ {
		job := &model.NotificationJob{
			Kind:        model.JobOverdue,
			EventID:     int64Ptr(ev.ID),
			ChannelID:   1,
			ScheduledAt: ev.ScheduledAt,
			RunAt:       clock.NowUTC().Add(-time.Minute),
			DedupeKey:   "overdue:test:" + string(rune('a'+i)),
			PayloadJSON: `{"title":"已逾期 15 分钟","body":"测试药 1 片"}`,
		}
		if ok, err := w.Jobs.CreateIfAbsent(ctx, nil, job); err != nil || !ok {
			t.Fatalf("造任务失败: ok=%v err=%v", ok, err)
		}
	}

	sent, err := w.RunDue(ctx)
	if err != nil {
		t.Fatalf("投递失败: %v", err)
	}
	if sent != 3 {
		t.Errorf("投递数 = %d, 期望 3", sent)
	}

	// 站内只应有一条合并消息
	inbox := store.NewInboxStore(d)
	msgs, _ := inbox.List(ctx, nil, 10, false)
	if len(msgs) != 1 {
		t.Fatalf("站内消息 = %d 条, 期望 1 条（合并后）", len(msgs))
	}
	if msgs[0].Title != "逾期提醒（3 项）" {
		t.Errorf("合并标题 = %q", msgs[0].Title)
	}
}

// 渠道不可用时记录失败并安排退避重试。
func TestRunDueRetriesWithBackoff(t *testing.T) {
	d := openTestDB(t)
	ev, _ := seedEvent(t, d)
	ctx := context.Background()

	// 换成一个配置错误的 SMTP 渠道
	cs := store.NewChannelStore(d)
	bad := &model.Channel{Type: "smtp", Name: "坏渠道", Enabled: true, ConfigEncrypted: ""}
	if err := cs.Create(ctx, nil, bad); err != nil {
		t.Fatalf("建渠道失败: %v", err)
	}

	w := newTestWorker(t, d)
	job := &model.NotificationJob{
		Kind: model.JobDue, EventID: int64Ptr(ev.ID), ChannelID: bad.ID,
		ScheduledAt: ev.ScheduledAt, RunAt: clock.NowUTC().Add(-time.Minute),
		DedupeKey: "due:retry-test", PayloadJSON: `{"title":"t","body":"b"}`,
	}
	if ok, _ := w.Jobs.CreateIfAbsent(ctx, nil, job); !ok {
		t.Fatal("造任务失败")
	}

	sent, err := w.RunDue(ctx)
	if err != nil {
		t.Fatalf("投递返回错误: %v", err)
	}
	if sent != 0 {
		t.Errorf("失败时投递数 = %d, 期望 0", sent)
	}

	jobs, _ := w.Jobs.ListRecent(ctx, nil, 10)
	if len(jobs) != 1 {
		t.Fatalf("任务数 = %d", len(jobs))
	}
	j := jobs[0]
	if j.Attempts != 1 {
		t.Errorf("attempts = %d, 期望 1", j.Attempts)
	}
	if j.Status != model.JobPending {
		t.Errorf("status = %s, 期望 pending（等待重试）", j.Status)
	}
	if j.NextRetryAt == nil {
		t.Fatal("未设置 next_retry_at")
	}
	// 第一次退避是 1 分钟
	delta := j.NextRetryAt.Sub(time.Now())
	if delta < 30*time.Second || delta > 2*time.Minute {
		t.Errorf("退避间隔 = %v, 期望约 1 分钟", delta)
	}
	if j.LastError == "" {
		t.Error("last_error 应记录失败原因")
	}
}

// 连续失败到上限后置为 failed，不再重试。
func TestRunDueGivesUpAfterMaxAttempts(t *testing.T) {
	d := openTestDB(t)
	ev, _ := seedEvent(t, d)
	ctx := context.Background()

	cs := store.NewChannelStore(d)
	bad := &model.Channel{Type: "smtp", Name: "坏渠道", Enabled: true}
	_ = cs.Create(ctx, nil, bad)

	w := newTestWorker(t, d)
	w.MaxAttempts = 2
	w.Backoff = []time.Duration{time.Millisecond}
	job := &model.NotificationJob{
		Kind: model.JobDue, EventID: int64Ptr(ev.ID), ChannelID: bad.ID,
		ScheduledAt: ev.ScheduledAt, RunAt: clock.NowUTC().Add(-time.Minute),
		DedupeKey: "due:giveup-test", PayloadJSON: `{"title":"t","body":"b"}`,
	}
	_, _ = w.Jobs.CreateIfAbsent(ctx, nil, job)

	// 第一轮失败
	_, _ = w.RunDue(ctx)
	// 把 next_retry_at 拨回过去，模拟时间流逝
	_, _ = d.Exec(`UPDATE notification_job SET next_retry_at = NULL`)
	// 第二轮失败 → 达到上限
	_, _ = w.RunDue(ctx)

	jobs, _ := w.Jobs.ListRecent(ctx, nil, 10)
	if len(jobs) != 1 {
		t.Fatalf("任务数 = %d", len(jobs))
	}
	if jobs[0].Status != model.JobFailed {
		t.Errorf("status = %s, 期望 failed（达到上限）", jobs[0].Status)
	}
	if jobs[0].Attempts < 2 {
		t.Errorf("attempts = %d, 期望 >= 2", jobs[0].Attempts)
	}
}

// 消息渲染：单条与合并。
func TestBuildMessage(t *testing.T) {
	single := buildMessage([]model.NotificationJob{{
		Kind: model.JobDue, PayloadJSON: `{"title":"该吃药了","body":"二甲双胍 1片"}`,
	}}, "inapp")
	if single.Title != "该吃药了" || single.Body != "二甲双胍 1片" {
		t.Errorf("单条渲染 = %+v", single)
	}

	merged := buildMessage([]model.NotificationJob{
		{Kind: model.JobOverdue, PayloadJSON: `{"title":"逾期","body":"A 1片"}`},
		{Kind: model.JobOverdue, PayloadJSON: `{"title":"逾期","body":"B 2片"}`},
	}, "inapp")
	if merged.Title != "逾期提醒（2 项）" {
		t.Errorf("合并标题 = %q", merged.Title)
	}
	if len(merged.Items) != 2 {
		t.Errorf("合并条目 = %d, 期望 2", len(merged.Items))
	}
	if txt := merged.Text(); txt == "" {
		t.Error("合并文本为空")
	}

	// 外发渠道：合并标题不得出现「用药」这类健康暗示。
	external := buildMessage([]model.NotificationJob{
		{Kind: model.JobOverdue, PayloadJSON: `{"title":"逾期","body":"计划 09:00"}`},
		{Kind: model.JobOverdue, PayloadJSON: `{"title":"逾期","body":"计划 21:00"}`},
	}, "smtp")
	if strings.Contains(external.Title, "用药") || strings.Contains(external.Title, "药") {
		t.Errorf("外发合并标题泄露健康信息: %q", external.Title)
	}
	if !strings.Contains(external.Title, "2 项") {
		t.Errorf("外发合并标题应带条数: %q", external.Title)
	}
}
