package httpapi

import (
	"net/http"
	"testing"
)

// 统计与操作日志：一次完整操作后，数字与日志都要对得上。
func TestStatsAndLogsAPI(t *testing.T) {
	srv, c := newTestEnv(t)
	mustLogin(t, srv, c)

	_, med := request(t, c, http.MethodPost, srv.URL+"/api/medicines",
		map[string]any{"name": "统计测试药", "unit": "片"})
	medID := int64(num(med, "id"))
	request(t, c, http.MethodPost, srv.URL+"/api/medicines/"+itoa(medID)+"/stock-in",
		map[string]any{"quantity": 10})
	request(t, c, http.MethodPost, srv.URL+"/api/plans", map[string]any{
		"medicine_id": medID, "dose_amount": 1, "dose_unit": "片",
		"frequency_type": "daily", "times": []string{"09:00"},
	})
	_, evts := request(t, c, http.MethodGet, srv.URL+"/api/events", nil)
	items, _ := evts["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("待办数 = %d", len(items))
	}
	evID := int64(num(items[0].(map[string]any), "id"))
	if code, body := request(t, c, http.MethodPost, srv.URL+"/api/events/"+itoa(evID)+"/complete", nil); code != http.StatusOK {
		t.Fatalf("打卡 = %d %v", code, body)
	}

	// 统计
	code, ov := request(t, c, http.MethodGet, srv.URL+"/api/stats/overview", nil)
	if code != http.StatusOK {
		t.Fatalf("统计 = %d %v", code, ov)
	}
	if num(ov, "total") != 1 || num(ov, "done") != 1 {
		t.Errorf("统计 = total:%v done:%v, 期望 1/1", ov["total"], ov["done"])
	}
	if num(ov, "completion_rate") != 1 {
		t.Errorf("完成率 = %v, 期望 1", ov["completion_rate"])
	}
	if defs, ok := ov["definitions"].(map[string]any); !ok || len(defs) == 0 {
		t.Error("应下发口径说明")
	}

	// 趋势
	code, tr := request(t, c, http.MethodGet, srv.URL+"/api/stats/trend", nil)
	if code != http.StatusOK {
		t.Fatalf("趋势 = %d %v", code, tr)
	}
	if points, _ := tr["points"].([]any); len(points) != 30 {
		t.Errorf("趋势点数 = %d, 期望 30", len(points))
	}

	// 分布
	code, bd := request(t, c, http.MethodGet, srv.URL+"/api/stats/breakdown", nil)
	if code != http.StatusOK {
		t.Fatalf("分布 = %d %v", code, bd)
	}
	if rows, _ := bd["by_medicine"].([]any); len(rows) != 1 {
		t.Errorf("按药品行数 = %d, 期望 1", len(rows))
	}

	// 库存统计
	code, st := request(t, c, http.MethodGet, srv.URL+"/api/stats/stock", nil)
	if code != http.StatusOK {
		t.Fatalf("库存统计 = %d %v", code, st)
	}
	if num(st, "total_medicines") != 1 {
		t.Errorf("药品数 = %v, 期望 1", st["total_medicines"])
	}

	// 操作日志：入库 + 打卡至少两条
	code, logs := request(t, c, http.MethodGet, srv.URL+"/api/logs", nil)
	if code != http.StatusOK {
		t.Fatalf("日志 = %d %v", code, logs)
	}
	logItems, _ := logs["items"].([]any)
	if len(logItems) < 2 {
		t.Errorf("日志条数 = %d, 期望 >= 2（入库 + 打卡）", len(logItems))
	}
	actions := map[string]bool{}
	for _, it := range logItems {
		actions[it.(map[string]any)["action"].(string)] = true
	}
	if !actions["stock_in"] {
		t.Error("缺少 stock_in 日志")
	}
	if !actions["complete"] {
		t.Error("缺少 complete 日志")
	}
}

// 备份：创建 → 改数据 → 恢复 → 数据回到快照状态。
func TestBackupAPI(t *testing.T) {
	srv, c := newTestEnv(t)
	mustLogin(t, srv, c)

	_, med := request(t, c, http.MethodPost, srv.URL+"/api/medicines",
		map[string]any{"name": "备份测试药"})
	medID := int64(num(med, "id"))

	code, bk := request(t, c, http.MethodPost, srv.URL+"/api/backups", nil)
	if code != http.StatusCreated {
		t.Fatalf("创建备份 = %d %v", code, bk)
	}
	name, _ := bk["name"].(string)
	if name == "" {
		t.Fatal("备份名为空")
	}
	if num(bk, "size") <= 0 {
		t.Errorf("备份大小 = %v", bk["size"])
	}

	// 归档药品
	if code, _ := request(t, c, http.MethodDelete, srv.URL+"/api/medicines/"+itoa(medID), nil); code != http.StatusOK {
		t.Fatalf("归档 = %d", code)
	}

	// 列表
	code, list := request(t, c, http.MethodGet, srv.URL+"/api/backups", nil)
	if code != http.StatusOK {
		t.Fatalf("备份列表 = %d %v", code, list)
	}
	if items, _ := list["items"].([]any); len(items) != 1 {
		t.Fatalf("备份数 = %d, 期望 1", len(items))
	}

	// 恢复
	code, res := request(t, c, http.MethodPost, srv.URL+"/api/backups/"+name+"/restore", nil)
	if code != http.StatusOK {
		t.Fatalf("恢复 = %d %v", code, res)
	}
	if relogin, _ := res["relogin"].(bool); !relogin {
		t.Error("恢复后应提示重新登录")
	}

	// 恢复会清 cookie，重新登录
	mustLogin(t, srv, c)

	code, got := request(t, c, http.MethodGet, srv.URL+"/api/medicines/"+itoa(medID), nil)
	if code != http.StatusOK {
		t.Fatalf("恢复后读取药品 = %d %v", code, got)
	}
	m, _ := got["medicine"].(map[string]any)
	if archived, _ := m["archived"].(bool); archived {
		t.Error("恢复后药品应回到未归档状态")
	}
}

// 路径穿越与不存在的备份应返回 404。
func TestBackupPathSafety(t *testing.T) {
	srv, c := newTestEnv(t)
	mustLogin(t, srv, c)

	for _, name := range []string{"nope.db", "..%2Fetc%2Fpasswd"} {
		code, _ := request(t, c, http.MethodGet, srv.URL+"/api/backups/"+name, nil)
		if code != http.StatusNotFound {
			t.Errorf("下载 %q = %d, 期望 404", name, code)
		}
	}
}
