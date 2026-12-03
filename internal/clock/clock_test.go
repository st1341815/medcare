package clock

import (
	"testing"
	"time"
)

// 最关键的时区边界：UTC 16:30 已经是北京时间次日 00:30，
// 若按 UTC 截断日期，这条用药会被算到前一天。
func TestLocalDateCrossesDayBoundary(t *testing.T) {
	utc := time.Date(2026, 12, 3, 16, 30, 0, 0, time.UTC)
	if got := LocalDate(utc); got != "2026-12-04" {
		t.Errorf("LocalDate(%s) = %s, 期望 2026-12-04", utc, got)
	}

	early := time.Date(2026, 12, 3, 15, 59, 0, 0, time.UTC) // 北京 23:59
	if got := LocalDate(early); got != "2026-12-03" {
		t.Errorf("LocalDate(%s) = %s, 期望 2026-12-03", early, got)
	}
}

func TestAtLocal(t *testing.T) {
	got, err := AtLocal("2026-12-04", "00:30")
	if err != nil {
		t.Fatalf("AtLocal 失败: %v", err)
	}
	want := time.Date(2026, 12, 3, 16, 30, 0, 0, time.UTC)
	if !got.Equal(want) {
		t.Errorf("AtLocal = %s, 期望 %s", got, want)
	}
	if got.Location() != time.UTC {
		t.Errorf("AtLocal 应返回 UTC，实际时区 %s", got.Location())
	}
}

func TestParseClock(t *testing.T) {
	cases := []struct {
		in      string
		h, m    int
		wantErr bool
	}{
		{"09:00", 9, 0, false},
		{" 23:59 ", 23, 59, false},
		{"0:05", 0, 5, false},
		{"24:00", 0, 0, true},
		{"12:60", 0, 0, true},
		{"12", 0, 0, true},
		{"ab:cd", 0, 0, true},
		{"", 0, 0, true},
	}
	for _, c := range cases {
		h, m, err := ParseClock(c.in)
		if c.wantErr {
			if err == nil {
				t.Errorf("ParseClock(%q) 应报错", c.in)
			}
			continue
		}
		if err != nil {
			t.Errorf("ParseClock(%q) 意外报错: %v", c.in, err)
			continue
		}
		if h != c.h || m != c.m {
			t.Errorf("ParseClock(%q) = %d:%d, 期望 %d:%d", c.in, h, m, c.h, c.m)
		}
	}
}

func TestSlotOf(t *testing.T) {
	cases := []struct {
		hhmm string
		want string
	}{
		{"00:30", "night"},
		{"04:59", "night"},
		{"05:00", "morning"},
		{"10:59", "morning"},
		{"11:00", "noon"},
		{"12:59", "noon"},
		{"13:00", "afternoon"},
		{"17:59", "afternoon"},
		{"18:00", "evening"},
		{"21:59", "evening"},
		{"22:00", "night"},
		{"23:59", "night"},
	}
	for _, c := range cases {
		tm, err := AtLocal("2026-06-01", c.hhmm)
		if err != nil {
			t.Fatalf("构造时间失败: %v", err)
		}
		if got := SlotOf(tm); got != c.want {
			t.Errorf("SlotOf(%s) = %s, 期望 %s", c.hhmm, got, c.want)
		}
	}
}

func TestDaysBetween(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"2026-01-01", "2026-01-01", 0},
		{"2026-01-01", "2026-01-02", 1},
		{"2026-01-31", "2026-02-01", 1},
		{"2026-12-31", "2027-01-01", 1},
		{"2026-01-01", "2026-12-31", 364},
	}
	for _, c := range cases {
		got, err := DaysBetween(c.a, c.b)
		if err != nil {
			t.Fatalf("DaysBetween(%s,%s) 失败: %v", c.a, c.b, err)
		}
		if got != c.want {
			t.Errorf("DaysBetween(%s,%s) = %d, 期望 %d", c.a, c.b, got, c.want)
		}
	}
}

func TestAddDaysAcrossMonth(t *testing.T) {
	got, err := AddDays("2026-01-31", 1)
	if err != nil {
		t.Fatalf("AddDays 失败: %v", err)
	}
	if got != "2026-02-01" {
		t.Errorf("AddDays(2026-01-31, 1) = %s, 期望 2026-02-01", got)
	}
}
