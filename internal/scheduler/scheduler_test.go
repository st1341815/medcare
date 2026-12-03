package scheduler

import (
	"context"
	"testing"
	"time"

	"medcare/internal/clock"
)

func TestNextDailyIsInFutureWithCorrectTime(t *testing.T) {
	now := time.Now().In(clock.Loc)
	next := nextDaily("00:10")

	if !next.After(now) {
		t.Errorf("下一个触发时刻 %v 应在当前时间 %v 之后", next, now)
	}
	if next.Sub(now) > 25*time.Hour {
		t.Errorf("下一个触发时刻太远: %v", next.Sub(now))
	}
	if next.Hour() != 0 || next.Minute() != 10 {
		t.Errorf("时刻 = %02d:%02d, 期望 00:10", next.Hour(), next.Minute())
	}
}

func TestNextDailyInvalidFallsBack(t *testing.T) {
	start := time.Now()
	next := nextDaily("25:99")
	if next.Sub(start) < 59*time.Minute {
		t.Errorf("无效配置应退回约一小时后（避免死循环），实际 %v", next.Sub(start))
	}
}

func TestSchedulerRunsAndStopsCleanly(t *testing.T) {
	s := New()
	ran := make(chan struct{}, 4)
	s.Add(Job{
		Name:     "ticker",
		Interval: 10 * time.Millisecond,
		Run: func(ctx context.Context) error {
			select {
			case ran <- struct{}{}:
			default:
			}
			return nil
		},
	})
	s.Start(context.Background())

	select {
	case <-ran:
	case <-time.After(2 * time.Second):
		t.Fatal("任务未在预期时间内执行")
	}

	done := make(chan struct{})
	go func() {
		s.Stop()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Stop 未能干净退出（goroutine 泄漏）")
	}
}

// panic 的任务不能带走整个调度器。
func TestSchedulerSurvivesPanic(t *testing.T) {
	s := New()
	after := make(chan struct{}, 1)
	var first bool
	s.Add(Job{
		Name:     "panicky",
		Interval: 10 * time.Millisecond,
		Run: func(ctx context.Context) error {
			if !first {
				first = true
				panic("boom")
			}
			select {
			case after <- struct{}{}:
			default:
			}
			return nil
		},
	})
	s.Start(context.Background())
	defer s.Stop()

	select {
	case <-after:
	case <-time.After(2 * time.Second):
		t.Fatal("panic 之后任务没有再执行，调度器被带走了")
	}
}

func TestRunAtStart(t *testing.T) {
	s := New()
	ran := make(chan struct{}, 1)
	s.Add(Job{
		Name:       "once",
		Daily:      "00:10",
		RunAtStart: true,
		Run: func(ctx context.Context) error {
			select {
			case ran <- struct{}{}:
			default:
			}
			return nil
		},
	})
	s.Start(context.Background())
	defer s.Stop()

	select {
	case <-ran:
	case <-time.After(2 * time.Second):
		t.Fatal("RunAtStart 未在启动时执行")
	}
}
