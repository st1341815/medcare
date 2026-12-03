package domain

import (
	"testing"
	"time"

	"medcare/internal/clock"
	"medcare/internal/model"
)

func mustUTC(t *testing.T, s string) time.Time {
	t.Helper()
	tm, err := time.Parse(time.RFC3339, s)
	if err != nil {
		t.Fatalf("测试数据时间格式错误 %q: %v", s, err)
	}
	return tm.UTC()
}

func assertTimes(t *testing.T, got []time.Time, want ...string) {
	t.Helper()
	if len(got) != len(want) {
		t.Errorf("数量 = %d, 期望 %d\n实际: %s", len(got), len(want), formatAll(got))
		return
	}
	for i := range want {
		w := mustUTC(t, want[i])
		if !got[i].Equal(w) {
			t.Errorf("第 %d 个 = %s, 期望 %s", i, got[i].Format(time.RFC3339), want[i])
		}
	}
}

func formatAll(ts []time.Time) string {
	s := ""
	for _, t := range ts {
		s += t.Format(time.RFC3339) + " "
	}
	return s
}

// 北京时间 09:00 = UTC 01:00；18:00 = UTC 10:00。
func TestExpandDaily(t *testing.T) {
	got, err := ExpandPlan(ExpandInput{
		FrequencyType: model.FreqDaily,
		Times:         []string{"09:00", "18:00"},
	}, "2026-01-01", "2026-01-03")
	if err != nil {
		t.Fatalf("展开失败: %v", err)
	}
	assertTimes(t, got,
		"2026-01-01T01:00:00Z", "2026-01-01T10:00:00Z",
		"2026-01-02T01:00:00Z", "2026-01-02T10:00:00Z",
		"2026-01-03T01:00:00Z", "2026-01-03T10:00:00Z",
	)
}

func TestExpandEveryNDaysAnchored(t *testing.T) {
	// 锚点 01-01，每 3 天：01, 04, 07, 10
	got, err := ExpandPlan(ExpandInput{
		FrequencyType: model.FreqEveryNDays,
		Times:         []string{"08:00"},
		IntervalDays:  3,
		AnchorDate:    "2026-01-01",
	}, "2026-01-01", "2026-01-10")
	if err != nil {
		t.Fatalf("展开失败: %v", err)
	}
	assertTimes(t, got,
		"2026-01-01T00:00:00Z", "2026-01-04T00:00:00Z",
		"2026-01-07T00:00:00Z", "2026-01-10T00:00:00Z",
	)
}

func TestExpandEveryNDaysFromLaterRange(t *testing.T) {
	// 区间从 01-05 开始，锚点仍是 01-01，每 3 天 → 01-07, 01-10
	got, err := ExpandPlan(ExpandInput{
		FrequencyType: model.FreqEveryNDays,
		Times:         []string{"08:00"},
		IntervalDays:  3,
		AnchorDate:    "2026-01-01",
	}, "2026-01-05", "2026-01-11")
	if err != nil {
		t.Fatalf("展开失败: %v", err)
	}
	assertTimes(t, got, "2026-01-07T00:00:00Z", "2026-01-10T00:00:00Z")
}

func TestExpandWeeklySunday(t *testing.T) {
	// 2026-01-04 与 01-11 是周日。Go 的 Weekday() 对周日返回 0，业务侧应识别为 7。
	got, err := ExpandPlan(ExpandInput{
		FrequencyType: model.FreqWeekly,
		Times:         []string{"20:00"},
		Weekdays:      []int{7},
	}, "2026-01-01", "2026-01-11")
	if err != nil {
		t.Fatalf("展开失败: %v", err)
	}
	assertTimes(t, got, "2026-01-04T12:00:00Z", "2026-01-11T12:00:00Z")
}

func TestExpandWeeklyMultiDays(t *testing.T) {
	// 周一 + 周四，区间 01-01(周四) .. 01-08(周四)
	got, err := ExpandPlan(ExpandInput{
		FrequencyType: model.FreqWeekly,
		Times:         []string{"09:00"},
		Weekdays:      []int{1, 4},
	}, "2026-01-01", "2026-01-08")
	if err != nil {
		t.Fatalf("展开失败: %v", err)
	}
	assertTimes(t, got,
		"2026-01-01T01:00:00Z", // 周四
		"2026-01-05T01:00:00Z", // 周一
		"2026-01-08T01:00:00Z", // 周四
	)
}

func TestExpandIntervalHoursCrossesMidnight(t *testing.T) {
	// 起点 UTC 01-01T00:00（北京 08:00），每 8 小时，区间两天。
	// 北京 08:00 / 16:00 / 次日 00:00 / 08:00 / 16:00 共 5 次。
	start := mustUTC(t, "2026-01-01T00:00:00Z")
	got, err := ExpandPlan(ExpandInput{
		FrequencyType: model.FreqIntervalHours,
		IntervalHours: 8,
		StartAt:       &start,
	}, "2026-01-01", "2026-01-02")
	if err != nil {
		t.Fatalf("展开失败: %v", err)
	}
	assertTimes(t, got,
		"2026-01-01T00:00:00Z", "2026-01-01T08:00:00Z", "2026-01-01T16:00:00Z",
		"2026-01-02T00:00:00Z", "2026-01-02T08:00:00Z",
	)
}

func TestExpandIntervalHoursJumpsIntoRange(t *testing.T) {
	// 起点在区间之前很久，每 6 小时。应直接跳到区间内，不循环空转。
	start := mustUTC(t, "2020-01-01T00:00:00Z")
	got, err := ExpandPlan(ExpandInput{
		FrequencyType: model.FreqIntervalHours,
		IntervalHours: 6,
		StartAt:       &start,
	}, "2026-01-01", "2026-01-01")
	if err != nil {
		t.Fatalf("展开失败: %v", err)
	}
	if len(got) != 4 {
		t.Errorf("一天 4 次（每 6 小时），实际 %d 次: %s", len(got), formatAll(got))
	}
	// 起点有 8 小时偏移，跳进区间后落在北京时间 02:00 网格上；
	// 关键是全部落在同一天，且没有从 2020 年一路循环过来。
	for _, tm := range got {
		if ld := tm.In(clock.Loc).Format(clock.DateLayout); ld != "2026-01-01" {
			t.Errorf("展开出区间外的日期 %s", ld)
		}
	}
}

func TestExpandRespectsEndDate(t *testing.T) {
	got, err := ExpandPlan(ExpandInput{
		FrequencyType: model.FreqDaily,
		Times:         []string{"09:00"},
		StartDate:     "2026-01-01",
		EndDate:       "2026-01-03",
	}, "2026-01-01", "2026-01-10")
	if err != nil {
		t.Fatalf("展开失败: %v", err)
	}
	assertTimes(t, got,
		"2026-01-01T01:00:00Z", "2026-01-02T01:00:00Z", "2026-01-03T01:00:00Z",
	)
}

func TestExpandStartDateClipsFrom(t *testing.T) {
	got, err := ExpandPlan(ExpandInput{
		FrequencyType: model.FreqDaily,
		Times:         []string{"09:00"},
		StartDate:     "2026-01-05",
	}, "2026-01-01", "2026-01-06")
	if err != nil {
		t.Fatalf("展开失败: %v", err)
	}
	assertTimes(t, got, "2026-01-05T01:00:00Z", "2026-01-06T01:00:00Z")
}

func TestExpandSkipsBadClock(t *testing.T) {
	// 脏时间点跳过，不报错 —— 一条脏数据不该让整个看板打不开
	got, err := ExpandPlan(ExpandInput{
		FrequencyType: model.FreqDaily,
		Times:         []string{"09:00", "bad", "25:00", "12:60", ""},
	}, "2026-01-01", "2026-01-02")
	if err != nil {
		t.Fatalf("展开失败: %v", err)
	}
	assertTimes(t, got, "2026-01-01T01:00:00Z", "2026-01-02T01:00:00Z")
}

func TestExpandDeduplicates(t *testing.T) {
	got, err := ExpandPlan(ExpandInput{
		FrequencyType: model.FreqDaily,
		Times:         []string{"09:00", "09:00", "9:0"},
	}, "2026-01-01", "2026-01-01")
	if err != nil {
		t.Fatalf("展开失败: %v", err)
	}
	assertTimes(t, got, "2026-01-01T01:00:00Z")
}

func TestExpandEmptyRange(t *testing.T) {
	got, err := ExpandPlan(ExpandInput{
		FrequencyType: model.FreqDaily,
		Times:         []string{"09:00"},
	}, "2026-01-10", "2026-01-01")
	if err != nil {
		t.Fatalf("展开失败: %v", err)
	}
	if got == nil {
		t.Error("空区间应返回空切片而非 nil")
	}
	if len(got) != 0 {
		t.Errorf("空区间应无结果，实际 %d 条", len(got))
	}
}

func TestExpandLimit(t *testing.T) {
	got, err := ExpandPlan(ExpandInput{
		FrequencyType: model.FreqDaily,
		Times:         []string{"09:00", "18:00"},
		Limit:         10,
	}, "2026-01-01", "2026-01-31")
	if err != nil {
		t.Fatalf("展开失败: %v", err)
	}
	if len(got) != 10 {
		t.Errorf("Limit=10 时结果 = %d 条", len(got))
	}
}

func TestExpandCustomDates(t *testing.T) {
	got, err := ExpandPlan(ExpandInput{
		FrequencyType: model.FreqCustomDates,
		CustomSchedule: []model.ScheduleDay{
			{Date: "2026-01-02", Times: []string{"08:00", "20:00"}},
			{Date: "2026-01-05", Times: []string{"12:00"}},
			{Date: "2026-02-01", Times: []string{"08:00"}}, // 区间外，忽略
			{Date: "bad-date", Times: []string{"08:00"}},   // 脏日期，忽略
		},
	}, "2026-01-01", "2026-01-31")
	if err != nil {
		t.Fatalf("展开失败: %v", err)
	}
	assertTimes(t, got,
		"2026-01-02T00:00:00Z", "2026-01-02T12:00:00Z", "2026-01-05T04:00:00Z",
	)
}

func TestExpandUnknownFrequency(t *testing.T) {
	if _, err := ExpandPlan(ExpandInput{FrequencyType: "hourly-ish"}, "2026-01-01", "2026-01-02"); err == nil {
		t.Error("未知频率类型应报错")
	}
}

func TestExpandInvalidDate(t *testing.T) {
	if _, err := ExpandPlan(ExpandInput{FrequencyType: model.FreqDaily}, "2026-13-01", "2026-01-02"); err == nil {
		t.Error("非法日期应报错")
	}
}

func TestUpcomingSevenDays(t *testing.T) {
	got, err := Upcoming(ExpandInput{
		FrequencyType: model.FreqDaily,
		Times:         []string{"09:00"},
	}, "2026-01-01", 7)
	if err != nil {
		t.Fatalf("Upcoming 失败: %v", err)
	}
	if len(got) != 7 {
		t.Errorf("未来 7 天应有 7 次，实际 %d 次", len(got))
	}
}

func TestUpcomingDefaultsToSevenDays(t *testing.T) {
	for _, days := range []int{0, -1} {
		got, err := Upcoming(ExpandInput{
			FrequencyType: model.FreqDaily,
			Times:         []string{"09:00"},
		}, "2026-01-01", days)
		if err != nil {
			t.Fatalf("Upcoming(days=%d) 失败: %v", days, err)
		}
		if len(got) != 7 {
			t.Errorf("days=%d 应回落到 7 天，实际 %d 次", days, len(got))
		}
	}
}

// 交叉验证：每天 3 次 × 30 天，必须严格升序且无重复。
func TestExpandSortedAndUnique(t *testing.T) {
	got, err := ExpandPlan(ExpandInput{
		FrequencyType: model.FreqDaily,
		Times:         []string{"20:00", "08:00", "12:00"}, // 故意乱序
	}, "2026-01-01", "2026-01-30")
	if err != nil {
		t.Fatalf("展开失败: %v", err)
	}
	if len(got) != 90 {
		t.Fatalf("数量 = %d, 期望 90", len(got))
	}
	for i := 1; i < len(got); i++ {
		if !got[i].After(got[i-1]) {
			t.Fatalf("第 %d 个未严格升序: %s 在 %s 之后",
				i, got[i].Format(time.RFC3339), got[i-1].Format(time.RFC3339))
		}
	}
}
