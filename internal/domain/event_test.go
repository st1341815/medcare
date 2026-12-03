package domain

import (
	"errors"
	"testing"
	"time"

	"medcare/internal/model"
)

var (
	fixedScheduled = time.Date(2026, 1, 1, 1, 0, 0, 0, time.UTC) // 北京 09:00
	fixedNow       = time.Date(2026, 1, 1, 2, 0, 0, 0, time.UTC) // 北京 10:00
)

func newEvent(status string) model.DoseEvent {
	return model.DoseEvent{
		ID:          7,
		PlanID:      1,
		MedicineID:  2,
		LocalDate:   "2026-01-01",
		ScheduledAt: fixedScheduled,
		Status:      status,
		Version:     3,
	}
}

func TestCompleteFromPending(t *testing.T) {
	out, err := ApplyComplete(newEvent(model.EventPending), CompleteInput{Version: 3, Now: fixedNow})
	if err != nil {
		t.Fatalf("打卡失败: %v", err)
	}
	if !out.Changed {
		t.Error("pending → done 应标记 Changed=true")
	}
	if out.Event.Status != model.EventDone {
		t.Errorf("状态 = %s, 期望 done", out.Event.Status)
	}
	if out.Event.CompletedAt == nil || !out.Event.CompletedAt.Equal(fixedNow) {
		t.Errorf("completed_at = %v, 期望 %v", out.Event.CompletedAt, fixedNow)
	}
	if out.Event.Version != 4 {
		t.Errorf("version = %d, 期望 4（乐观锁自增）", out.Event.Version)
	}
}

// 双击/双标签页重复打卡：不报错、不重复计次、不改 version。
func TestCompleteIsIdempotent(t *testing.T) {
	ev := newEvent(model.EventPending)
	first, err := ApplyComplete(ev, CompleteInput{Version: 3, Now: fixedNow})
	if err != nil {
		t.Fatalf("首次打卡失败: %v", err)
	}

	later := fixedNow.Add(time.Minute)
	second, err := ApplyComplete(first.Event, CompleteInput{Version: 4, Now: later})
	if err != nil {
		t.Fatalf("重复打卡应幂等返回，实际报错: %v", err)
	}
	if second.Changed {
		t.Error("重复打卡 Changed 应为 false")
	}
	if second.Event.Version != first.Event.Version {
		t.Errorf("重复打卡不应改 version：%d → %d", first.Event.Version, second.Event.Version)
	}
	if second.Event.CompletedAt == nil || !second.Event.CompletedAt.Equal(fixedNow) {
		t.Error("重复打卡不应改写 completed_at")
	}
}

func TestCompleteRejectsSkipped(t *testing.T) {
	_, err := ApplyComplete(newEvent(model.EventSkipped), CompleteInput{Version: 3, Now: fixedNow})
	if !errors.Is(err, ErrInvalidTransition) {
		t.Errorf("已跳过的事件打卡应返回 ErrInvalidTransition，实际 %v", err)
	}
}

func TestCompleteVersionConflict(t *testing.T) {
	_, err := ApplyComplete(newEvent(model.EventPending), CompleteInput{Version: 2, Now: fixedNow})
	if !errors.Is(err, ErrVersionConflict) {
		t.Errorf("版本不符应返回 ErrVersionConflict，实际 %v", err)
	}
}

func TestCompleteWithoutVersionSkipsCheck(t *testing.T) {
	// Version=0 表示客户端不参与乐观锁（例如后台任务）
	if _, err := ApplyComplete(newEvent(model.EventPending), CompleteInput{Version: 0, Now: fixedNow}); err != nil {
		t.Errorf("Version=0 不应做版本校验，实际报错: %v", err)
	}
}

// 漏服后补打卡：状态变 done，但 was_missed 保留，统计里算「补记」不算「按时」。
func TestCompleteAfterMissKeepsFlag(t *testing.T) {
	ev := newEvent(model.EventMissed)
	out, err := ApplyComplete(ev, CompleteInput{Version: 3, Now: fixedNow})
	if err != nil {
		t.Fatalf("补打卡失败: %v", err)
	}
	if out.Event.Status != model.EventDone {
		t.Errorf("状态 = %s, 期望 done", out.Event.Status)
	}
	if !out.Event.WasMissed {
		t.Error("曾漏服的事件补打卡后 was_missed 应保持 true")
	}
}

func TestCompleteNoteHandling(t *testing.T) {
	ev := newEvent(model.EventPending)
	ev.Note = "先写好的备注"

	// 空备注不覆盖
	out, _ := ApplyComplete(ev, CompleteInput{Version: 3, Now: fixedNow})
	if out.Event.Note != "先写好的备注" {
		t.Errorf("空备注不应覆盖，得到 %q", out.Event.Note)
	}

	// 非空备注覆盖
	out2, _ := ApplyComplete(ev, CompleteInput{Version: 3, Note: "饭后吃的", Now: fixedNow})
	if out2.Event.Note != "饭后吃的" {
		t.Errorf("备注 = %q, 期望 饭后吃的", out2.Event.Note)
	}
}

func TestCompleteActualAmount(t *testing.T) {
	amount := 1.5
	out, err := ApplyComplete(newEvent(model.EventPending), CompleteInput{
		Version: 3, Amount: &amount, Unit: "片", Now: fixedNow,
	})
	if err != nil {
		t.Fatalf("打卡失败: %v", err)
	}
	if out.Event.ActualAmount == nil || *out.Event.ActualAmount != 1.5 {
		t.Error("实际剂量未记录")
	}
	if out.Event.ActualUnit != "片" {
		t.Errorf("单位 = %q, 期望 片", out.Event.ActualUnit)
	}
}

func TestUndo(t *testing.T) {
	ev := newEvent(model.EventDone)
	now := fixedNow
	ev.CompletedAt = &now
	ev.WasMissed = true

	got, err := ApplyUndo(ev, fixedNow.Add(time.Hour))
	if err != nil {
		t.Fatalf("撤销失败: %v", err)
	}
	if got.Status != model.EventPending {
		t.Errorf("状态 = %s, 期望 pending", got.Status)
	}
	if got.CompletedAt != nil {
		t.Error("撤销后 completed_at 应清空")
	}
	if !got.WasMissed {
		t.Error("撤销不应抹掉漏服史（was_missed 应保留）")
	}
	if got.Version != 4 {
		t.Errorf("version = %d, 期望 4", got.Version)
	}
}

func TestUndoRejectsNonDone(t *testing.T) {
	for _, st := range []string{model.EventPending, model.EventSkipped, model.EventMissed} {
		if _, err := ApplyUndo(newEvent(st), fixedNow); !errors.Is(err, ErrInvalidTransition) {
			t.Errorf("状态 %s 撤销应返回 ErrInvalidTransition，实际 %v", st, err)
		}
	}
}

func TestSkip(t *testing.T) {
	got, err := ApplySkip(newEvent(model.EventPending), "医嘱停药一天", fixedNow)
	if err != nil {
		t.Fatalf("跳过失败: %v", err)
	}
	if got.Status != model.EventSkipped {
		t.Errorf("状态 = %s, 期望 skipped", got.Status)
	}
	if got.Note != "医嘱停药一天" {
		t.Errorf("备注 = %q", got.Note)
	}
}

func TestSkipRejectsDoneAndSkipped(t *testing.T) {
	for _, st := range []string{model.EventDone, model.EventSkipped} {
		if _, err := ApplySkip(newEvent(st), "", fixedNow); !errors.Is(err, ErrInvalidTransition) {
			t.Errorf("状态 %s 跳过应报错，实际 %v", st, err)
		}
	}
}

func TestMiss(t *testing.T) {
	got, err := ApplyMiss(newEvent(model.EventPending), fixedNow)
	if err != nil {
		t.Fatalf("标记漏服失败: %v", err)
	}
	if got.Status != model.EventMissed {
		t.Errorf("状态 = %s, 期望 missed", got.Status)
	}
	if !got.WasMissed {
		t.Error("标记漏服后 was_missed 应为 true")
	}
}

func TestMissRejectsDone(t *testing.T) {
	if _, err := ApplyMiss(newEvent(model.EventDone), fixedNow); !errors.Is(err, ErrInvalidTransition) {
		t.Errorf("已完成事件标漏服应报错，实际 %v", err)
	}
}

func TestSnoozeKeepsLocalDate(t *testing.T) {
	// 23:50 的药稍后到次日 00:10：local_date 必须留在原日期，
	// 否则统计会凭空多一次漏服、少一次用药。
	ev := newEvent(model.EventPending)
	ev.LocalDate = "2026-01-01"
	ev.ScheduledAt = time.Date(2026, 1, 1, 15, 50, 0, 0, time.UTC) // 北京 23:50

	until := time.Date(2026, 1, 1, 16, 10, 0, 0, time.UTC) // 北京次日 00:10
	got, err := ApplySnooze(ev, until, fixedNow)
	if err != nil {
		t.Fatalf("稍后提醒失败: %v", err)
	}
	if !got.ScheduledAt.Equal(until) {
		t.Errorf("scheduled_at = %s, 期望 %s", got.ScheduledAt, until)
	}
	if got.LocalDate != "2026-01-01" {
		t.Errorf("local_date = %s, 期望保持不变 2026-01-01", got.LocalDate)
	}
	if got.Version != 4 {
		t.Errorf("version = %d, 期望 4", got.Version)
	}
}

func TestSnoozeRejectsEarlierTime(t *testing.T) {
	ev := newEvent(model.EventPending)
	earlier := fixedScheduled.Add(-time.Hour)
	if _, err := ApplySnooze(ev, earlier, fixedNow); err == nil {
		t.Error("稍后提醒目标时间早于原计划时间应报错")
	}
}

func TestSnoozeRejectsNonPending(t *testing.T) {
	for _, st := range []string{model.EventDone, model.EventSkipped, model.EventMissed} {
		if _, err := ApplySnooze(newEvent(st), fixedScheduled.Add(time.Hour), fixedNow); !errors.Is(err, ErrInvalidTransition) {
			t.Errorf("状态 %s 稍后提醒应报错，实际 %v", st, err)
		}
	}
}

func TestStatusPredicates(t *testing.T) {
	if !IsFinal(model.EventSkipped) {
		t.Error("skipped 应为终态")
	}
	for _, st := range []string{model.EventPending, model.EventDone, model.EventMissed} {
		if IsFinal(st) {
			t.Errorf("%s 不应是终态", st)
		}
	}
	if !IsActionable(model.EventPending) || !IsActionable(model.EventMissed) {
		t.Error("pending 与 missed 应可继续打卡")
	}
	if IsActionable(model.EventDone) || IsActionable(model.EventSkipped) {
		t.Error("done 与 skipped 不应可打卡")
	}
}

// 零值时间应回落到「现在」，而不是把 completed_at 写成 0001-01-01。
func TestCompleteDefaultsNow(t *testing.T) {
	out, err := ApplyComplete(newEvent(model.EventPending), CompleteInput{Version: 3})
	if err != nil {
		t.Fatalf("打卡失败: %v", err)
	}
	if out.Event.CompletedAt == nil {
		t.Fatal("completed_at 未设置")
	}
	if out.Event.CompletedAt.Year() < 2020 {
		t.Errorf("completed_at = %v, 说明零值时间没有被替换成当前时间", out.Event.CompletedAt)
	}
}

func TestSnoozeRequiresTarget(t *testing.T) {
	if _, err := ApplySnooze(newEvent(model.EventPending), time.Time{}, fixedNow); err == nil {
		t.Error("缺少目标时间应报错")
	}
}

func TestUndoDefaultsNow(t *testing.T) {
	ev := newEvent(model.EventDone)
	got, err := ApplyUndo(ev, time.Time{})
	if err != nil {
		t.Fatalf("撤销失败: %v", err)
	}
	if got.UpdatedAt.Year() < 2020 {
		t.Errorf("updated_at = %v, 零值时间未被替换", got.UpdatedAt)
	}
}
