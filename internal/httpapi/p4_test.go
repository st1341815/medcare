package httpapi

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// 站内渠道是内置的，不能删；测试发送应写进收件箱。
func TestInAppChannelAndInbox(t *testing.T) {
	srv, c := newTestEnv(t)
	mustLogin(t, srv, c)

	code, list := request(t, c, http.MethodGet, srv.URL+"/api/channels", nil)
	if code != http.StatusOK {
		t.Fatalf("渠道列表 = %d %v", code, list)
	}
	items, _ := list["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("默认渠道数 = %d, 期望 1（站内）", len(items))
	}
	inapp := items[0].(map[string]any)
	if inapp["type"] != "inapp" {
		t.Errorf("默认渠道类型 = %v", inapp["type"])
	}
	if builtin, _ := inapp["builtin"].(bool); !builtin {
		t.Error("站内渠道应标记为内置")
	}
	inappID := int64(num(inapp, "id"))

	// 站内渠道不能删
	code, _ = request(t, c, http.MethodDelete, srv.URL+"/api/channels/"+itoa(inappID), nil)
	if code != http.StatusBadRequest {
		t.Errorf("删除站内渠道 = %d, 期望 400", code)
	}

	// 测试发送
	code, sent := request(t, c, http.MethodPost, srv.URL+"/api/channels/"+itoa(inappID)+"/test", nil)
	if code != http.StatusOK {
		t.Fatalf("测试发送 = %d %v", code, sent)
	}

	// 收件箱应有一条未读
	code, inbox := request(t, c, http.MethodGet, srv.URL+"/api/inbox", nil)
	if code != http.StatusOK {
		t.Fatalf("收件箱 = %d %v", code, inbox)
	}
	msgs, _ := inbox["items"].([]any)
	if len(msgs) != 1 {
		t.Fatalf("收件箱 = %d 条, 期望 1", len(msgs))
	}
	if num(inbox, "unread") != 1 {
		t.Errorf("未读数 = %v, 期望 1", inbox["unread"])
	}
	msg := msgs[0].(map[string]any)
	if !strings.Contains(msg["title"].(string), "测试") {
		t.Errorf("消息标题 = %v", msg["title"])
	}

	// 标记已读
	msgID := int64(num(msg, "id"))
	if code, _ := request(t, c, http.MethodPost, srv.URL+"/api/inbox/"+itoa(msgID)+"/read", nil); code != http.StatusOK {
		t.Fatalf("标记已读 = %d", code)
	}
	_, cnt := request(t, c, http.MethodGet, srv.URL+"/api/inbox/unread-count", nil)
	if num(cnt, "unread") != 0 {
		t.Errorf("已读后未读数 = %v, 期望 0", cnt["unread"])
	}
}

// Webhook 渠道：配置加密落库 → 解密 → 真实 HTTP 投递，全链路验证。
func TestWebhookChannelDelivers(t *testing.T) {
	srv, c := newTestEnv(t)
	mustLogin(t, srv, c)

	var got []string
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		got = append(got, string(body))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer mock.Close()

	code, created := request(t, c, http.MethodPost, srv.URL+"/api/channels", map[string]any{
		"type":    "webhook",
		"name":    "我的机器人",
		"enabled": true,
		"config":  map[string]any{"webhook": mock.URL},
	})
	if code != http.StatusCreated {
		t.Fatalf("建渠道 = %d %v", code, created)
	}
	chID := int64(num(created, "id"))
	if has, _ := created["has_config"].(bool); !has {
		t.Error("has_config 应为 true")
	}

	code, sent := request(t, c, http.MethodPost, srv.URL+"/api/channels/"+itoa(chID)+"/test", nil)
	if code != http.StatusOK {
		t.Fatalf("测试发送 = %d %v", code, sent)
	}
	if len(got) != 1 {
		t.Fatalf("webhook 收到 %d 次请求, 期望 1", len(got))
	}
	if !strings.Contains(got[0], "测试消息") {
		t.Errorf("webhook 收到内容 = %q", got[0])
	}

	// 删掉后应回到只剩站内
	if code, _ := request(t, c, http.MethodDelete, srv.URL+"/api/channels/"+itoa(chID), nil); code != http.StatusOK {
		t.Fatalf("删除渠道 = %d", code)
	}
	_, list := request(t, c, http.MethodGet, srv.URL+"/api/channels", nil)
	if items, _ := list["items"].([]any); len(items) != 1 {
		t.Errorf("删除后渠道数 = %d, 期望 1", len(items))
	}
}

// 配置不合法的渠道应在创建时就被拒绝，而不是等到发消息才炸。
func TestCreateChannelValidation(t *testing.T) {
	srv, c := newTestEnv(t)
	mustLogin(t, srv, c)

	cases := []map[string]any{
		{"type": "smtp", "name": "缺 host", "enabled": true, "config": map[string]any{"to": "a@b.com"}},
		{"type": "dingtalk", "name": "缺 webhook", "enabled": true, "config": map[string]any{}},
		{"type": "unknown", "name": "未知类型", "enabled": true, "config": map[string]any{}},
	}
	for _, in := range cases {
		code, body := request(t, c, http.MethodPost, srv.URL+"/api/channels", in)
		if code != http.StatusBadRequest {
			t.Errorf("创建 %v = %d, 期望 400: %v", in["type"], code, body)
		}
	}
}

// 投递记录接口应能查到测试消息。
func TestDeliveriesListed(t *testing.T) {
	srv, c := newTestEnv(t)
	mustLogin(t, srv, c)

	// 站内测试发送不会产生 job（直接写 inbox），所以先手动跑一次 worker 才有记录。
	// 这里只验证接口可用且返回结构正确。
	code, body := request(t, c, http.MethodGet, srv.URL+"/api/deliveries", nil)
	if code != http.StatusOK {
		t.Fatalf("投递记录 = %d %v", code, body)
	}
	if _, ok := body["items"]; !ok {
		t.Error("响应缺少 items 字段")
	}
}
