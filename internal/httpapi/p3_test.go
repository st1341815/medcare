package httpapi

import (
	"net/http"
	"testing"
)

// 看板与日历的 HTTP 层。
func TestDashboardAndCalendarAPI(t *testing.T) {
	srv, c := newTestEnv(t)
	mustLogin(t, srv, c)

	_, med := request(t, c, http.MethodPost, srv.URL+"/api/medicines",
		map[string]any{"name": "看板测试药", "unit": "片", "low_stock_threshold": 5})
	medID := int64(num(med, "id"))
	request(t, c, http.MethodPost, srv.URL+"/api/medicines/"+itoa(medID)+"/stock-in",
		map[string]any{"quantity": 3}) // 低于阈值，验证 low_stock 角标

	request(t, c, http.MethodPost, srv.URL+"/api/plans", map[string]any{
		"medicine_id": medID, "dose_amount": 1, "dose_unit": "片",
		"frequency_type": "daily", "times": []string{"09:00", "20:00"},
	})

	code, dash := request(t, c, http.MethodGet, srv.URL+"/api/dashboard", nil)
	if code != http.StatusOK {
		t.Fatalf("看板 = %d %v", code, dash)
	}
	counts, _ := dash["counts"].(map[string]any)
	if num(counts, "total") != 2 {
		t.Errorf("看板总数 = %v, 期望 2", counts["total"])
	}
	items, _ := dash["items"].([]any)
	if len(items) != 2 {
		t.Fatalf("看板条目 = %d, 期望 2", len(items))
	}
	first := items[0].(map[string]any)
	if first["medicine_name"] != "看板测试药" {
		t.Errorf("条目未带出药品名: %v", first["medicine_name"])
	}
	if low, _ := first["low_stock"].(bool); !low {
		t.Errorf("库存 3 低于阈值 5，low_stock 应为 true")
	}
	if first["slot"] == "" {
		t.Error("条目缺少时段分组")
	}
	groups, _ := dash["groups"].([]any)
	if len(groups) == 0 {
		t.Error("groups 不应为空")
	}

	code, cal := request(t, c, http.MethodGet, srv.URL+"/api/calendar", nil)
	if code != http.StatusOK {
		t.Fatalf("日历 = %d %v", code, cal)
	}
	days, _ := cal["days"].([]any)
	if len(days) != 30 {
		t.Errorf("默认日历天数 = %d, 期望 30", len(days))
	}
	last := days[len(days)-1].(map[string]any)
	if num(last, "total") != 2 {
		t.Errorf("今天 total = %v, 期望 2", last["total"])
	}
}

// 计划编辑：改时间后旧待办被替换，返回影响面。
func TestPlanUpdateAndPreviewAPI(t *testing.T) {
	srv, c := newTestEnv(t)
	mustLogin(t, srv, c)

	_, med := request(t, c, http.MethodPost, srv.URL+"/api/medicines",
		map[string]any{"name": "改计划测试药", "unit": "片"})
	medID := int64(num(med, "id"))

	code, plan := request(t, c, http.MethodPost, srv.URL+"/api/plans", map[string]any{
		"medicine_id": medID, "dose_amount": 1, "dose_unit": "片",
		"frequency_type": "daily", "times": []string{"09:00"},
	})
	if code != http.StatusCreated {
		t.Fatalf("建计划 = %d %v", code, plan)
	}
	planID := int64(num(plan, "id"))

	// 预览 7 天 = 7 条
	code, pv := request(t, c, http.MethodGet, srv.URL+"/api/plans/"+itoa(planID)+"/preview?days=7", nil)
	if code != http.StatusOK {
		t.Fatalf("预览 = %d %v", code, pv)
	}
	if num(pv, "count") != 7 {
		t.Errorf("预览条数 = %v, 期望 7", pv["count"])
	}
	times, _ := pv["times"].([]any)
	if len(times) > 0 {
		if tm := times[0].(map[string]any); tm["time"] != "09:00" {
			t.Errorf("预览首个时刻 = %v, 期望 09:00", tm["time"])
		}
	}

	// 先触发一次懒生成，让今天有 09:00 的待办，才能验证「改计划会清理旧待办」
	if code, ev := request(t, c, http.MethodGet, srv.URL+"/api/events", nil); code != http.StatusOK {
		t.Fatalf("生成今日待办 = %d %v", code, ev)
	}

	// 改成 10:00
	code, upd := request(t, c, http.MethodPut, srv.URL+"/api/plans/"+itoa(planID), map[string]any{
		"medicine_id": medID, "dose_amount": 1, "dose_unit": "片",
		"frequency_type": "daily", "times": []string{"10:00"},
		"reason": "医生调整",
	})
	if code != http.StatusOK {
		t.Fatalf("改计划 = %d %v", code, upd)
	}
	if num(upd, "removed_events") < 1 {
		t.Errorf("removed_events = %v, 期望 >= 1", upd["removed_events"])
	}
	if num(upd, "created_events") < 1 {
		t.Errorf("created_events = %v, 期望 >= 1", upd["created_events"])
	}

	// 预览应变成 10:00
	_, pv2 := request(t, c, http.MethodGet, srv.URL+"/api/plans/"+itoa(planID)+"/preview?days=1", nil)
	times2, _ := pv2["times"].([]any)
	if len(times2) != 1 {
		t.Fatalf("1 天预览 = %d 条, 期望 1", len(times2))
	}
	if tm := times2[0].(map[string]any); tm["time"] != "10:00" {
		t.Errorf("改后预览时刻 = %v, 期望 10:00", tm["time"])
	}

	// 看板今天应只有 10:00 这一条（09:00 的 pending 已被清掉）
	_, dash := request(t, c, http.MethodGet, srv.URL+"/api/dashboard", nil)
	counts, _ := dash["counts"].(map[string]any)
	if num(counts, "total") != 1 {
		t.Errorf("改计划后今日待办 = %v, 期望 1（旧的已清理）", counts["total"])
	}
}

// 日历区间校验：结束早于开始应 400。
func TestCalendarRejectsBadRange(t *testing.T) {
	srv, c := newTestEnv(t)
	mustLogin(t, srv, c)
	code, _ := request(t, c, http.MethodGet,
		srv.URL+"/api/calendar?from=2026-12-10&to=2026-12-01", nil)
	if code != http.StatusBadRequest {
		t.Errorf("非法区间 = %d, 期望 400", code)
	}
}
