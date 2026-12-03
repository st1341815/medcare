// Package clock 是全项目唯一的时间来源。
//
// 约定（与原项目一致，且不可违反）：
//   - 存储与比较一律 UTC（RFC3339）；
//   - 展示与「哪一天」一律北京时间（Asia/Shanghai）；
//   - local_date 是北京时间的日期串，绝不能用 UTC 日期截断，
//     否则 00:00-08:00 的用药会被算到前一天。
package clock

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

const (
	DateLayout  = "2006-01-02"
	ClockLayout = "15:04"
	TSLayout    = time.RFC3339
)

// Loc 是业务时区。用药提醒跨时区是伪需求，固定北京时间。
var Loc = mustLoad("Asia/Shanghai")

func mustLoad(name string) *time.Location {
	loc, err := time.LoadLocation(name)
	if err != nil {
		// 容器里缺 tzdata 时退回固定偏移，避免整个服务起不来。
		return time.FixedZone("CST", 8*3600)
	}
	return loc
}

// NowUTC 返回当前时刻（UTC）。测试可替换。
var NowUTC = func() time.Time { return time.Now().UTC() }

// NowLocal 返回当前时刻（北京时间）。
func NowLocal() time.Time { return NowUTC().In(Loc) }

// Today 返回北京时间的今天日期串。
func Today() string { return LocalDate(NowUTC()) }

// LocalDate 把任意时刻转成北京时间的日期串。
func LocalDate(t time.Time) string { return t.In(Loc).Format(DateLayout) }

// ParseDate 解析日期串为北京时间当日 00:00。
func ParseDate(s string) (time.Time, error) {
	return time.ParseInLocation(DateLayout, strings.TrimSpace(s), Loc)
}

// StartOfDay 返回某日北京时间 00:00。
func StartOfDay(date string) (time.Time, error) {
	return ParseDate(date)
}

// AtLocal 把「日期 + HH:MM」组合成北京时间的具体时刻，返回 UTC。
func AtLocal(date, hhmm string) (time.Time, error) {
	d, err := ParseDate(date)
	if err != nil {
		return time.Time{}, err
	}
	h, m, err := ParseClock(hhmm)
	if err != nil {
		return time.Time{}, err
	}
	return time.Date(d.Year(), d.Month(), d.Day(), h, m, 0, 0, Loc).UTC(), nil
}

// ParseClock 解析 "HH:MM"，并校验范围。
func ParseClock(s string) (hour, minute int, err error) {
	parts := strings.Split(strings.TrimSpace(s), ":")
	if len(parts) != 2 {
		return 0, 0, fmt.Errorf("时间格式应为 HH:MM，得到 %q", s)
	}
	h, err1 := strconv.Atoi(strings.TrimSpace(parts[0]))
	m, err2 := strconv.Atoi(strings.TrimSpace(parts[1]))
	if err1 != nil || err2 != nil {
		return 0, 0, fmt.Errorf("时间格式应为 HH:MM，得到 %q", s)
	}
	if h < 0 || h > 23 || m < 0 || m > 59 {
		return 0, 0, fmt.Errorf("时间超出范围 %q", s)
	}
	return h, m, nil
}

// SlotOf 返回北京时间下的时段分组：早上/中午/下午/晚上/夜间。
// 分界沿用原项目，前端按这个顺序展示。
func SlotOf(t time.Time) string {
	switch h := t.In(Loc).Hour(); {
	case h < 5:
		return "night"
	case h < 11:
		return "morning"
	case h < 13:
		return "noon"
	case h < 18:
		return "afternoon"
	case h < 22:
		return "evening"
	default:
		return "night"
	}
}

// AddDays 按日历日加减，跨月跨年由 time 包处理。
func AddDays(date string, n int) (string, error) {
	d, err := ParseDate(date)
	if err != nil {
		return "", err
	}
	return d.AddDate(0, 0, n).Format(DateLayout), nil
}

// DaysBetween 返回两个日期串之间的天数（b - a）。
func DaysBetween(a, b string) (int, error) {
	da, err := ParseDate(a)
	if err != nil {
		return 0, err
	}
	db, err := ParseDate(b)
	if err != nil {
		return 0, err
	}
	return int(db.Sub(da).Hours() / 24), nil
}

// FormatTS 把时刻格式化成存储用的 UTC RFC3339。
func FormatTS(t time.Time) string { return t.UTC().Format(TSLayout) }

// ParseTS 解析存储的 RFC3339 时间戳。
func ParseTS(s string) (time.Time, error) { return time.Parse(TSLayout, s) }
