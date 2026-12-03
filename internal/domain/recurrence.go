// Package domain 存放纯业务算法：不碰数据库、不碰 HTTP、不依赖全局状态。
//
// 为什么单独成包：原项目把 expandPlan 绑在 GORM 模型和 HTTP 上下文上，
// 导致排程逻辑只能靠起服务点接口来验证。这里全部做成纯函数，
// 输入结构体、输出结构体，用表驱动测试锁死边界。
package domain

import (
	"fmt"
	"math"
	"sort"
	"time"

	"medcare/internal/clock"
	"medcare/internal/model"
)

// DefaultLimit 是单次展开的硬上限，防止「每 N 小时 + 十年疗程」把内存打爆。
const DefaultLimit = 2000

// ExpandInput 是排程展开的全部输入，与存储层完全解耦。
type ExpandInput struct {
	FrequencyType  string
	Times          []string           // "HH:MM"
	IntervalDays   int                // every_n_days
	IntervalHours  int                // interval_hours
	Weekdays       []int              // 1=周一 … 7=周日
	CustomSchedule []model.ScheduleDay // custom_dates
	AnchorDate     string             // every_n_days 的锚点，空则用 StartDate
	StartDate      string             // 空表示不限
	EndDate        string             // 空表示不限
	StartAt        *time.Time         // interval_hours 的起点（任意时区，内部转北京时间）
	Limit          int                // 0 表示用 DefaultLimit
}

// ExpandPlan 展开 [fromDate, toDate] 区间内的全部用药时刻。
//
// 返回的 time.Time 一律是 UTC，且已按时间升序去重。
// 区间为空（toDate < fromDate，或被 StartDate/EndDate 截断成空）时返回空切片而非 nil，
// 让调用方可以无条件 range。
func ExpandPlan(in ExpandInput, fromDate, toDate string) ([]time.Time, error) {
	from, err := clock.ParseDate(fromDate)
	if err != nil {
		return nil, fmt.Errorf("起始日期无效 %q: %w", fromDate, err)
	}
	to, err := clock.ParseDate(toDate)
	if err != nil {
		return nil, fmt.Errorf("结束日期无效 %q: %w", toDate, err)
	}

	// 疗程边界：只在疗程内排
	if in.StartDate != "" {
		start, err := clock.ParseDate(in.StartDate)
		if err != nil {
			return nil, fmt.Errorf("计划开始日期无效 %q: %w", in.StartDate, err)
		}
		if from.Before(start) {
			from = start
		}
	}
	if in.EndDate != "" {
		end, err := clock.ParseDate(in.EndDate)
		if err != nil {
			return nil, fmt.Errorf("计划结束日期无效 %q: %w", in.EndDate, err)
		}
		if to.After(end) {
			to = end
		}
	}
	if to.Before(from) {
		return []time.Time{}, nil
	}

	limit := in.Limit
	if limit <= 0 {
		limit = DefaultLimit
	}

	out := make([]time.Time, 0, 16)

	// add 把一个「日期 + HH:MM」落成北京时间的具体时刻，再转 UTC。
	// 时间点脏（不是 HH:MM）时跳过而不是报错：一条脏数据不该让整个看板打不开。
	add := func(d time.Time, hhmm string) {
		if len(out) >= limit {
			return
		}
		h, m, err := clock.ParseClock(hhmm)
		if err != nil {
			return
		}
		out = append(out, time.Date(d.Year(), d.Month(), d.Day(), h, m, 0, 0, clock.Loc).UTC())
	}

	switch in.FrequencyType {
	case model.FreqCustomDates:
		for _, sd := range in.CustomSchedule {
			d, err := clock.ParseDate(sd.Date)
			if err != nil || d.Before(from) || d.After(to) {
				continue
			}
			for _, t := range sd.Times {
				add(d, t)
			}
		}

	case model.FreqDaily, model.FreqEveryNDays, model.FreqWeekly:
		weekdays := make(map[int]bool, len(in.Weekdays))
		for _, wd := range in.Weekdays {
			weekdays[wd] = true
		}
		anchorStr := in.AnchorDate
		if anchorStr == "" {
			anchorStr = in.StartDate
		}

		for d := from; !d.After(to); d = d.AddDate(0, 0, 1) {
			ok := true
			switch in.FrequencyType {
			case model.FreqEveryNDays:
				// 用「与锚点的日期差」取模，而不是日期序数取模：
				// 后者会随起点漂移，锚点定不住。
				if anchorStr == "" || in.IntervalDays <= 0 {
					ok = false
					break
				}
				diff, err := clock.DaysBetween(anchorStr, d.Format(clock.DateLayout))
				if err != nil || diff < 0 || diff%in.IntervalDays != 0 {
					ok = false
				}
			case model.FreqWeekly:
				wd := int(d.Weekday())
				if wd == 0 {
					wd = 7 // Go 里周日是 0，业务里统一成 7
				}
				ok = weekdays[wd]
			}
			if !ok {
				continue
			}
			for _, t := range in.Times {
				add(d, t)
			}
		}

	case model.FreqIntervalHours:
		if in.StartAt == nil || in.IntervalHours <= 0 {
			return []time.Time{}, nil
		}
		step := time.Duration(in.IntervalHours) * time.Hour
		cur := in.StartAt.In(clock.Loc)

		// 起点早于区间时，直接跳到区间内，而不是一步步循环推进 ——
		// 否则一条跑了三年的每 1 小时计划会空转两万多次。
		if cur.Before(from) {
			delta := from.Sub(cur)
			n := int(math.Ceil(float64(delta) / float64(step)))
			cur = cur.Add(time.Duration(n) * step)
		}

		fromStr := from.Format(clock.DateLayout)
		toStr := to.Format(clock.DateLayout)
		for len(out) < limit {
			ld := clock.LocalDate(cur)
			if ld > toStr {
				break
			}
			if ld >= fromStr {
				out = append(out, cur.UTC())
			}
			cur = cur.Add(step)
		}

	default:
		return nil, fmt.Errorf("未知频率类型 %q", in.FrequencyType)
	}

	sort.Slice(out, func(i, j int) bool { return out[i].Before(out[j]) })

	// 去重：同一时刻被重复配置（比如 times 里写了两次 09:00）
	dedup := out[:0]
	for _, t := range out {
		if len(dedup) == 0 || !dedup[len(dedup)-1].Equal(t) {
			dedup = append(dedup, t)
		}
	}
	return dedup, nil
}

// Upcoming 是 ExpandPlan 的便捷封装：从今天起取 n 天，用于「未来 7 天预览」。
func Upcoming(in ExpandInput, fromDate string, days int) ([]time.Time, error) {
	if days <= 0 {
		days = 7
	}
	toDate, err := clock.AddDays(fromDate, days-1)
	if err != nil {
		return nil, err
	}
	return ExpandPlan(in, fromDate, toDate)
}
