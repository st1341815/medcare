// Package scheduler 是一个极简定时任务器：只支持「固定间隔」和「每天某个时刻」。
//
// 为什么不用 cron 库：这里只有两个任务（每分钟生成待办、每天 00:10 结算），
// 引入第三方 cron 只为了两行配置，不划算。每个任务一个 goroutine，互相隔离。
package scheduler

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"medcare/internal/clock"
)

// Job 是一个定时任务。Interval 与 Daily 二选一。
type Job struct {
	Name       string
	Interval   time.Duration // 固定间隔
	Daily      string        // "HH:MM"（北京时间）
	RunAtStart bool          // 启动时先跑一次
	Run        func(ctx context.Context) error
}

// Scheduler 管理一组任务。
type Scheduler struct {
	jobs   []Job
	cancel context.CancelFunc
	wg     sync.WaitGroup
}

func New() *Scheduler { return &Scheduler{} }

func (s *Scheduler) Add(j Job) { s.jobs = append(s.jobs, j) }

// Start 启动所有任务。每个任务在独立 goroutine 中运行。
func (s *Scheduler) Start(parent context.Context) {
	ctx, cancel := context.WithCancel(parent)
	s.cancel = cancel
	for _, j := range s.jobs {
		s.wg.Add(1)
		go func(j Job) {
			defer s.wg.Done()
			s.run(ctx, j)
		}(j)
	}
}

// Stop 停止并等待所有任务退出。
func (s *Scheduler) Stop() {
	if s.cancel != nil {
		s.cancel()
	}
	s.wg.Wait()
}

func (s *Scheduler) run(ctx context.Context, j Job) {
	if j.RunAtStart {
		s.invoke(ctx, j)
	}

	if j.Interval > 0 {
		t := time.NewTicker(j.Interval)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				s.invoke(ctx, j)
			}
		}
	}

	if j.Daily != "" {
		for {
			next := nextDaily(j.Daily)
			timer := time.NewTimer(time.Until(next))
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
				s.invoke(ctx, j)
			}
		}
	}
}

// invoke 执行任务并吞掉 panic —— 一个任务炸了不该带走整个服务。
func (s *Scheduler) invoke(ctx context.Context, j Job) {
	defer func() {
		if rec := recover(); rec != nil {
			slog.Error("定时任务 panic 已恢复", "job", j.Name, "panic", rec)
		}
	}()

	start := time.Now()
	if err := j.Run(ctx); err != nil {
		slog.Error("定时任务失败", "job", j.Name, "err", err,
			"ms", time.Since(start).Milliseconds())
		return
	}
	slog.Debug("定时任务完成", "job", j.Name, "ms", time.Since(start).Milliseconds())
}

// nextDaily 计算下一个 HH:MM（北京时间）对应的绝对时刻。
func nextDaily(hhmm string) time.Time {
	h, m, err := clock.ParseClock(hhmm)
	if err != nil {
		// 配置写错时退回一小时后，避免死循环空转
		slog.Error("定时任务时刻配置无效，退回一小时后", "daily", hhmm, "err", err)
		return time.Now().Add(time.Hour)
	}
	now := time.Now().In(clock.Loc)
	next := time.Date(now.Year(), now.Month(), now.Day(), h, m, 0, 0, clock.Loc)
	if !next.After(now) {
		next = next.AddDate(0, 0, 1)
	}
	return next
}
