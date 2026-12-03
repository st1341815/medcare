package service

import (
	"context"
	"strings"
	"testing"

	"medcare/internal/clock"
	"medcare/internal/domain"
	"medcare/internal/model"
	"medcare/internal/notify"
	"medcare/internal/store"
)

// 打卡后，该事件尚未发送的提醒应被取消 —— 吃了就不该再响。
func TestCompleteCancelsPendingNotifications(t *testing.T) {
	d := openTestDB(t)
	ctx := context.Background()
	med := seedMedicine(t, d, "测试药")
	seedPlan(t, d, med.ID, []string{"09:00"}, 1)

	today := clock.Today()
	ps := NewPlan(d)
	if _, err := ps.EnsureEvents(ctx, today, today); err != nil {
		t.Fatalf("生成待办失败: %v", err)
	}
	es := store.NewEventStore(d)
	events, _ := es.ListByDate(ctx, nil, today)
	if len(events) != 1 {
		t.Fatalf("事件数 = %d, 期望 1", len(events))
	}
	ev := events[0]

	cs := store.NewChannelStore(d)
	ch, err := cs.EnsureInApp(ctx)
	if err != nil {
		t.Fatalf("建渠道失败: %v", err)
	}

	js := store.NewJobStore(d)
	job := &model.NotificationJob{
		Kind:        model.JobDue,
		EventID:     &ev.ID,
		ChannelID:   ch.ID,
		ScheduledAt: ev.ScheduledAt,
		RunAt:       ev.ScheduledAt,
		DedupeKey:   "due:cancel-test",
		PayloadJSON: `{"title":"t","body":"b"}`,
	}
	if ok, err := js.CreateIfAbsent(ctx, nil, job); err != nil || !ok {
		t.Fatalf("造任务失败: ok=%v err=%v", ok, err)
	}

	evSvc := NewEvent(d)
	if _, err := evSvc.Complete(ctx, ev.ID, domain.CompleteInput{DeductStock: false}); err != nil {
		t.Fatalf("打卡失败: %v", err)
	}

	jobs, _ := js.ListRecent(ctx, nil, 10)
	if len(jobs) != 1 {
		t.Fatalf("任务数 = %d", len(jobs))
	}
	if jobs[0].Status != model.JobCanceled {
		t.Errorf("打卡后任务状态 = %s, 期望 canceled", jobs[0].Status)
	}
}

// 撤销打卡后，提醒任务应被重置，让后续能重新提醒。
func TestUndoResetsNotifications(t *testing.T) {
	d := openTestDB(t)
	ctx := context.Background()
	med := seedMedicine(t, d, "测试药")
	seedPlan(t, d, med.ID, []string{"09:00"}, 1)

	today := clock.Today()
	ps := NewPlan(d)
	if _, err := ps.EnsureEvents(ctx, today, today); err != nil {
		t.Fatalf("生成待办失败: %v", err)
	}
	es := store.NewEventStore(d)
	events, _ := es.ListByDate(ctx, nil, today)
	ev := events[0]

	cs := store.NewChannelStore(d)
	ch, _ := cs.EnsureInApp(ctx)
	js := store.NewJobStore(d)

	evSvc := NewEvent(d)
	if _, err := evSvc.Complete(ctx, ev.ID, domain.CompleteInput{DeductStock: false}); err != nil {
		t.Fatalf("打卡失败: %v", err)
	}

	// 打卡后插一条被取消的任务，模拟历史
	job := &model.NotificationJob{
		Kind: model.JobDue, EventID: &ev.ID, ChannelID: ch.ID,
		ScheduledAt: ev.ScheduledAt, RunAt: ev.ScheduledAt,
		DedupeKey: "due:undo-test", PayloadJSON: `{}`,
	}
	_, _ = js.CreateIfAbsent(ctx, nil, job)
	_, _ = js.CancelByEvent(ctx, nil, ev.ID)

	if _, err := evSvc.Undo(ctx, ev.ID); err != nil {
		t.Fatalf("撤销失败: %v", err)
	}

	jobs, _ := js.ListRecent(ctx, nil, 10)
	if len(jobs) != 0 {
		t.Errorf("撤销后未成功的任务应被清掉，实际剩 %d 条", len(jobs))
	}
}

// 渠道配置落库后应是密文，明文不落盘。
func TestChannelConfigIsEncrypted(t *testing.T) {
	d := openTestDB(t)
	ctx := context.Background()

	n := NewNotify(d, []byte("01234567890123456789012345678901"))
	c, err := n.CreateChannel(ctx, ChannelInput{
		Type: "smtp", Name: "邮件", Enabled: true,
		Config: notifyConfig("smtp.example.com", "secret-pass"),
	})
	if err != nil {
		t.Fatalf("建渠道失败: %v", err)
	}

	var stored string
	if err := d.QueryRow(`SELECT config_encrypted FROM channel WHERE id = ?`, c.ID).Scan(&stored); err != nil {
		t.Fatalf("读取配置失败: %v", err)
	}
	if stored == "" {
		t.Fatal("配置为空")
	}
	for _, leak := range []string{"smtp.example.com", "secret-pass"} {
		if strings.Contains(stored, leak) {
			t.Errorf("密文里出现了明文片段 %q", leak)
		}
	}
}

// 缺少必填项时创建渠道应失败。
func TestCreateChannelRequiresConfig(t *testing.T) {
	d := openTestDB(t)
	ctx := context.Background()
	n := NewNotify(d, []byte("01234567890123456789012345678901"))

	if _, err := n.CreateChannel(ctx, ChannelInput{Type: "smtp", Enabled: true}); err == nil {
		t.Error("缺 host 的 SMTP 渠道应创建失败")
	}
	if _, err := n.CreateChannel(ctx, ChannelInput{Type: "nope", Enabled: true}); err == nil {
		t.Error("未知类型应创建失败")
	}
}

func notifyConfig(host, pass string) notify.Config {
	return notify.Config{
		Host: host, Port: 587, Username: "u@example.com", Password: pass, To: "me@example.com",
	}
}
