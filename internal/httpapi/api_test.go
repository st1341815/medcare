package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"testing"

	"medcare/internal/auth"
	"medcare/internal/clock"
	"medcare/internal/db"
	"medcare/internal/secure"
	"medcare/internal/service"
	"medcare/internal/store"
)

// daysFromToday 返回相对今天的日期串。
// 测试里的效期必须相对今天生成 —— 写死日期的话，跑到那个日期之后
// 「早到期批次」就变成「已过期批次」，测试会莫名其妙变红。
func daysFromToday(n int) string {
	d, err := clock.AddDays(clock.Today(), n)
	if err != nil {
		panic(err)
	}
	return d
}

const testPassword = "test-pass-1"

// newTestEnv 起一个真实的 HTTP 服务（内存里的 SQLite），返回带 cookie jar 的客户端。
func newTestEnv(t *testing.T) (*httptest.Server, *http.Client) {
	t.Helper()
	return newTestEnvWith(t, false)
}

// newTestEnvWith 允许指定初始账号是否处于「必须改密」状态。
func newTestEnvWith(t *testing.T, mustChange bool) (*httptest.Server, *http.Client) {
	t.Helper()
	dataDir := t.TempDir()
	d, err := db.Open(dataDir)
	if err != nil {
		t.Fatalf("打开测试库失败: %v", err)
	}
	t.Cleanup(func() { d.Close() })

	accounts := store.NewAccountStore(d)
	if _, err := accounts.Ensure(context.Background(), "admin", testPassword, mustChange); err != nil {
		t.Fatalf("创建测试账号失败: %v", err)
	}

	notifySvc := service.NewNotify(d, secure.DeriveKey("test-session-key"))
	if _, err := notifySvc.Channels.EnsureInApp(context.Background()); err != nil {
		t.Fatalf("创建站内渠道失败: %v", err)
	}

	deps := Deps{
		DB:        d,
		Version:   "test",
		WebDir:    t.TempDir(),
		Accounts:  accounts,
		Medicines: store.NewMedicineStore(d),
		Batches:   store.NewBatchStore(d),
		Movements: store.NewMovementStore(d),
		Events:    store.NewEventStore(d),
		Plans:     store.NewPlanStore(d),
		Stock:     service.NewStock(d),
		EventSvc:  service.NewEvent(d),
		PlanSvc:   service.NewPlan(d),
		Dashboard: service.NewDashboard(d),
		Notify:    notifySvc,
		Stats:     service.NewStats(d),
		Backup:    service.NewBackup(d, dataDir),
		Logs:      store.NewLogStore(d),
		Locations:      store.NewLocationStore(d),
		MedicineImages: service.NewMedicineImages(dataDir),
		Signer:         auth.NewSigner([]byte("test-session-key-0123456789abcdef")),
		Settings:       store.NewSettingStore(d),
	}
	srv := httptest.NewServer(New(deps))
	t.Cleanup(srv.Close)

	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatalf("创建 cookie jar 失败: %v", err)
	}
	return srv, &http.Client{Jar: jar}
}

func request(t *testing.T, c *http.Client, method, url string, body any) (int, map[string]any) {
	t.Helper()
	var rdr io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("序列化请求体失败: %v", err)
		}
		rdr = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, url, rdr)
	if err != nil {
		t.Fatalf("构造请求失败: %v", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.Do(req)
	if err != nil {
		t.Fatalf("请求失败 %s %s: %v", method, url, err)
	}
	defer resp.Body.Close()

	raw, _ := io.ReadAll(resp.Body)
	var out map[string]any
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &out)
	}
	return resp.StatusCode, out
}

func num(m map[string]any, key string) float64 {
	if m == nil {
		return -1
	}
	if v, ok := m[key].(float64); ok {
		return v
	}
	return -1
}

func mustLogin(t *testing.T, srv *httptest.Server, c *http.Client) {
	t.Helper()
	code, body := request(t, c, http.MethodPost, srv.URL+"/api/auth/login",
		map[string]any{"username": "admin", "password": testPassword})
	if code != http.StatusOK {
		t.Fatalf("登录失败: %d %v", code, body)
	}
}

func TestUnauthorized(t *testing.T) {
	srv, c := newTestEnv(t)
	code, _ := request(t, c, http.MethodGet, srv.URL+"/api/medicines", nil)
	if code != http.StatusUnauthorized {
		t.Errorf("未登录访问药品列表 = %d, 期望 401", code)
	}
}

func TestLoginRejectsWrongPassword(t *testing.T) {
	srv, c := newTestEnv(t)
	code, _ := request(t, c, http.MethodPost, srv.URL+"/api/auth/login",
		map[string]any{"username": "admin", "password": "wrong-password"})
	if code != http.StatusUnauthorized {
		t.Errorf("错误密码登录 = %d, 期望 401", code)
	}
}

// 验收主链：建药 → 入库 2 盒 × 24 粒 = 48 → 打卡扣 1 → 47 → 撤销 → 48。
func TestMedicineStockAndDoseFlow(t *testing.T) {
	srv, c := newTestEnv(t)
	mustLogin(t, srv, c)

	// ① 建药品，档案带「每包装 24 粒」
	code, med := request(t, c, http.MethodPost, srv.URL+"/api/medicines", map[string]any{
		"name":         "二甲双胍缓释片",
		"spec":         "0.5g×24片",
		"unit":         "片",
		"per_pack_qty": 24,
		"category":     "降糖",
	})
	if code != http.StatusCreated {
		t.Fatalf("建药品 = %d %v", code, med)
	}
	medID := int64(num(med, "id"))
	if medID <= 0 {
		t.Fatalf("药品 ID 无效: %v", med)
	}
	if num(med, "stock_quantity") != 0 {
		t.Errorf("新建药品库存应为 0, 实际 %v", med["stock_quantity"])
	}

	// ② 入库 2 盒（不给每包装含量，走档案里的 24）
	code, in := request(t, c, http.MethodPost, srv.URL+"/api/medicines/"+itoa(medID)+"/stock-in",
		map[string]any{"packs": 2, "batch_no": "B2026", "expiry_date": daysFromToday(200), "source": "pharmacy"})
	if code != http.StatusCreated {
		t.Fatalf("入库 = %d %v", code, in)
	}
	if got := num(in, "stock_quantity"); got != 48 {
		t.Fatalf("2 盒 × 24 粒 = 48, 实际 %v", got)
	}

	// ③ 建计划：每天 09:00，每次 1 片
	code, plan := request(t, c, http.MethodPost, srv.URL+"/api/plans", map[string]any{
		"medicine_id":    medID,
		"dose_amount":    1,
		"dose_unit":      "片",
		"frequency_type": "daily",
		"times":          []string{"09:00"},
	})
	if code != http.StatusCreated {
		t.Fatalf("建计划 = %d %v", code, plan)
	}

	// ④ 今日待办：懒生成
	code, evts := request(t, c, http.MethodGet, srv.URL+"/api/events", nil)
	if code != http.StatusOK {
		t.Fatalf("查今日待办 = %d %v", code, evts)
	}
	items, _ := evts["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("今日待办应有 1 条，实际 %d 条: %v", len(items), evts)
	}
	ev := items[0].(map[string]any)
	evID := int64(num(ev, "id"))
	if num(ev, "dose_amount") != 1 {
		t.Errorf("事件剂量快照 = %v, 期望 1", ev["dose_amount"])
	}

	// ⑤ 打卡：扣 1 片
	code, done := request(t, c, http.MethodPost, srv.URL+"/api/events/"+itoa(evID)+"/complete", nil)
	if code != http.StatusOK {
		t.Fatalf("打卡 = %d %v", code, done)
	}
	if changed, ok := done["changed"].(bool); !ok || !changed {
		t.Errorf("首次打卡应 changed=true, 实际 %v", done["changed"])
	}
	if got := stockOf(t, srv, c, medID); got != 47 {
		t.Fatalf("打卡后库存 = %v, 期望 47", got)
	}

	// ⑥ 重复打卡：幂等，不再扣库存
	code, again := request(t, c, http.MethodPost, srv.URL+"/api/events/"+itoa(evID)+"/complete", nil)
	if code != http.StatusOK {
		t.Fatalf("重复打卡 = %d %v", code, again)
	}
	if changed, _ := again["changed"].(bool); changed {
		t.Error("重复打卡应 changed=false")
	}
	if got := stockOf(t, srv, c, medID); got != 47 {
		t.Fatalf("重复打卡后库存 = %v, 期望仍为 47", got)
	}

	// ⑦ 撤销：库存回到 48
	code, undone := request(t, c, http.MethodPost, srv.URL+"/api/events/"+itoa(evID)+"/undo", nil)
	if code != http.StatusOK {
		t.Fatalf("撤销 = %d %v", code, undone)
	}
	if undone["status"] != "pending" {
		t.Errorf("撤销后状态 = %v, 期望 pending", undone["status"])
	}
	if got := stockOf(t, srv, c, medID); got != 48 {
		t.Fatalf("撤销后库存 = %v, 期望 48", got)
	}

	// ⑧ 流水应该有 3 条：入库 +1、用药完成 -1、撤销 +1
	code, mv := request(t, c, http.MethodGet, srv.URL+"/api/medicines/"+itoa(medID)+"/movements", nil)
	if code != http.StatusOK {
		t.Fatalf("查流水 = %d %v", code, mv)
	}
	mvItems, _ := mv["items"].([]any)
	if len(mvItems) != 3 {
		t.Fatalf("流水应有 3 条（入库/完成/撤销），实际 %d 条: %v", len(mvItems), mv)
	}
}

// 库存不足时打卡应 409，且不留下任何副作用。
func TestCompleteRejectsShortage(t *testing.T) {
	srv, c := newTestEnv(t)
	mustLogin(t, srv, c)

	_, med := request(t, c, http.MethodPost, srv.URL+"/api/medicines",
		map[string]any{"name": "布洛芬", "unit": "粒"})
	medID := int64(num(med, "id"))

	// 只入 1 粒，但每次要吃 5 粒
	request(t, c, http.MethodPost, srv.URL+"/api/medicines/"+itoa(medID)+"/stock-in",
		map[string]any{"quantity": 1})
	request(t, c, http.MethodPost, srv.URL+"/api/plans", map[string]any{
		"medicine_id": medID, "dose_amount": 5, "dose_unit": "粒",
		"frequency_type": "daily", "times": []string{"09:00"},
	})

	_, evts := request(t, c, http.MethodGet, srv.URL+"/api/events", nil)
	items, _ := evts["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("应有 1 条待办，实际 %d", len(items))
	}
	evID := int64(num(items[0].(map[string]any), "id"))

	code, body := request(t, c, http.MethodPost, srv.URL+"/api/events/"+itoa(evID)+"/complete", nil)
	if code != http.StatusConflict {
		t.Fatalf("库存不足打卡 = %d, 期望 409: %v", code, body)
	}
	errObj, _ := body["error"].(map[string]any)
	if errObj == nil || errObj["code"] != "stock_shortage" {
		t.Errorf("错误码 = %v, 期望 stock_shortage", errObj["code"])
	}
	if got := stockOf(t, srv, c, medID); got != 1 {
		t.Errorf("失败后库存应保持 1, 实际 %v", got)
	}

	// 允许缺货时应当成功，且库存归零
	code, ok := request(t, c, http.MethodPost, srv.URL+"/api/events/"+itoa(evID)+"/complete",
		map[string]any{"allow_shortage": true})
	if code != http.StatusOK {
		t.Fatalf("允许缺货打卡 = %d %v", code, ok)
	}
	if got := stockOf(t, srv, c, medID); got != 0 {
		t.Errorf("允许缺货后库存应归零, 实际 %v", got)
	}
}

// FEFO：两次入库，先扣早到期的那批。
func TestFEFODeductsEarliestBatch(t *testing.T) {
	srv, c := newTestEnv(t)
	mustLogin(t, srv, c)

	_, med := request(t, c, http.MethodPost, srv.URL+"/api/medicines",
		map[string]any{"name": "阿司匹林", "unit": "片"})
	medID := int64(num(med, "id"))

	// 先入晚到期的，再入早到期的（故意乱序）
	request(t, c, http.MethodPost, srv.URL+"/api/medicines/"+itoa(medID)+"/stock-in",
		map[string]any{"quantity": 10, "batch_no": "LATE", "expiry_date": daysFromToday(365)})
	request(t, c, http.MethodPost, srv.URL+"/api/medicines/"+itoa(medID)+"/stock-in",
		map[string]any{"quantity": 10, "batch_no": "EARLY", "expiry_date": daysFromToday(30)})

	request(t, c, http.MethodPost, srv.URL+"/api/plans", map[string]any{
		"medicine_id": medID, "dose_amount": 4, "dose_unit": "片",
		"frequency_type": "daily", "times": []string{"09:00"},
	})

	_, evts := request(t, c, http.MethodGet, srv.URL+"/api/events", nil)
	items, _ := evts["items"].([]any)
	evID := int64(num(items[0].(map[string]any), "id"))

	if code, body := request(t, c, http.MethodPost, srv.URL+"/api/events/"+itoa(evID)+"/complete", nil); code != http.StatusOK {
		t.Fatalf("打卡 = %d %v", code, body)
	}

	// EARLY 批次应剩 6，LATE 批次应仍为 10
	_, bs := request(t, c, http.MethodGet, srv.URL+"/api/medicines/"+itoa(medID)+"/batches", nil)
	batchItems, _ := bs["items"].([]any)
	if len(batchItems) != 2 {
		t.Fatalf("应有 2 个批次，实际 %d", len(batchItems))
	}
	byNo := map[string]float64{}
	for _, it := range batchItems {
		m := it.(map[string]any)
		byNo[m["batch_no"].(string)] = num(m, "quantity_remaining")
	}
	if byNo["EARLY"] != 6 {
		t.Errorf("早到期批次剩余 = %v, 期望 6", byNo["EARLY"])
	}
	if byNo["LATE"] != 10 {
		t.Errorf("晚到期批次剩余 = %v, 期望 10", byNo["LATE"])
	}
}

func TestChangePassword(t *testing.T) {
	srv, c := newTestEnv(t)
	mustLogin(t, srv, c)

	code, _ := request(t, c, http.MethodPost, srv.URL+"/api/auth/password",
		map[string]any{"old_password": testPassword, "new_password": "brand-new-pass"})
	if code != http.StatusOK {
		t.Fatalf("改密 = %d", code)
	}

	// 旧密码应失效
	code, _ = request(t, c, http.MethodPost, srv.URL+"/api/auth/login",
		map[string]any{"username": "admin", "password": testPassword})
	if code != http.StatusUnauthorized {
		t.Errorf("旧密码登录 = %d, 期望 401", code)
	}
	// 新密码可用
	code, _ = request(t, c, http.MethodPost, srv.URL+"/api/auth/login",
		map[string]any{"username": "admin", "password": "brand-new-pass"})
	if code != http.StatusOK {
		t.Errorf("新密码登录 = %d, 期望 200", code)
	}
}

func TestArchiveMedicineHidesFromList(t *testing.T) {
	srv, c := newTestEnv(t)
	mustLogin(t, srv, c)

	_, med := request(t, c, http.MethodPost, srv.URL+"/api/medicines", map[string]any{"name": "维生素C"})
	medID := int64(num(med, "id"))

	if code, _ := request(t, c, http.MethodDelete, srv.URL+"/api/medicines/"+itoa(medID), nil); code != http.StatusOK {
		t.Fatalf("归档失败: %d", code)
	}
	_, list := request(t, c, http.MethodGet, srv.URL+"/api/medicines", nil)
	if items, _ := list["items"].([]any); len(items) != 0 {
		t.Errorf("归档后列表应隐藏，实际 %d 条", len(items))
	}
	_, list2 := request(t, c, http.MethodGet, srv.URL+"/api/medicines?include_archived=1", nil)
	if items, _ := list2["items"].([]any); len(items) != 1 {
		t.Errorf("带 include_archived 应看到 1 条，实际 %d 条", len(items))
	}
}

// stockOf 读取药品当前库存。
func stockOf(t *testing.T, srv *httptest.Server, c *http.Client, medID int64) float64 {
	t.Helper()
	code, body := request(t, c, http.MethodGet, srv.URL+"/api/medicines/"+itoa(medID), nil)
	if code != http.StatusOK {
		t.Fatalf("读取药品 = %d %v", code, body)
	}
	m, _ := body["medicine"].(map[string]any)
	return num(m, "stock_quantity")
}

func itoa(v int64) string {
	if v == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	return string(buf[i:])
}

// 首次登录未改初始密码时，业务接口必须被拦下，只放行改密与登出。
func TestPasswordChangeRequired(t *testing.T) {
	srv, c := newTestEnvWith(t, true)
	mustLogin(t, srv, c)

	// 业务接口被拦
	code, body := request(t, c, http.MethodGet, srv.URL+"/api/medicines", nil)
	if code != http.StatusForbidden {
		t.Fatalf("未改密访问药品列表 = %d, 期望 403（body=%v）", code, body)
	}
	if errCode := errCodeOf(body); errCode != "password_change_required" {
		t.Errorf("错误码 = %q, 期望 password_change_required", errCode)
	}

	// 改密接口本身放行：原密码错时报 wrong_password 而不是被拦
	code, _ = request(t, c, http.MethodPost, srv.URL+"/api/auth/password",
		map[string]any{"old_password": "wrong", "new_password": "new-password-123"})
	if code != http.StatusForbidden {
		t.Errorf("原密码错误 = %d, 期望 403", code)
	}

	// 正确改密
	code, body = request(t, c, http.MethodPost, srv.URL+"/api/auth/password",
		map[string]any{"old_password": testPassword, "new_password": "new-password-123"})
	if code != http.StatusOK {
		t.Fatalf("改密失败: %d %v", code, body)
	}

	// 改完立刻恢复访问
	code, _ = request(t, c, http.MethodGet, srv.URL+"/api/medicines", nil)
	if code != http.StatusOK {
		t.Errorf("改密后访问药品列表 = %d, 期望 200", code)
	}

	// 标志位已清除
	code, body = request(t, c, http.MethodGet, srv.URL+"/api/auth/me", nil)
	if code != http.StatusOK {
		t.Fatalf("读身份失败: %d", code)
	}
	if v, ok := body["must_change_password"].(bool); !ok || v {
		t.Errorf("must_change_password 应为 false，实际 %v", body["must_change_password"])
	}
}

// errCodeOf 从错误响应里取 code。
func errCodeOf(body map[string]any) string {
	if e, ok := body["error"].(map[string]any); ok {
		if c, ok := e["code"].(string); ok {
			return c
		}
	}
	return ""
}
