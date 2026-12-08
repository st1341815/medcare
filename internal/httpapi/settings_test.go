package httpapi

import (
	"net/http"
	"testing"
)

// 偏好开关：默认关闭、可写、未知键拒绝。
func TestPrefsAPI(t *testing.T) {
	srv, c := newTestEnv(t)
	mustLogin(t, srv, c)

	// 默认值：补录必须默认关闭，否则等于把「误操作」入口默认打开
	code, res := request(t, c, http.MethodGet, srv.URL+"/api/settings/prefs", nil)
	if code != http.StatusOK {
		t.Fatalf("读取偏好 = %d %v", code, res)
	}
	prefs, _ := res["prefs"].(map[string]any)
	if v, ok := prefs["backfill_enabled"]; !ok {
		t.Fatal("响应缺少 backfill_enabled")
	} else if b, _ := v.(bool); b {
		t.Error("backfill_enabled 默认应为 false")
	}

	// 打开
	code, res = request(t, c, http.MethodPut, srv.URL+"/api/settings/prefs",
		map[string]any{"backfill_enabled": true})
	if code != http.StatusOK {
		t.Fatalf("写入偏好 = %d %v", code, res)
	}
	prefs, _ = res["prefs"].(map[string]any)
	if b, _ := prefs["backfill_enabled"].(bool); !b {
		t.Error("写入后 backfill_enabled 应为 true")
	}

	// 重新读取：必须持久化
	_, res = request(t, c, http.MethodGet, srv.URL+"/api/settings/prefs", nil)
	prefs, _ = res["prefs"].(map[string]any)
	if b, _ := prefs["backfill_enabled"].(bool); !b {
		t.Error("重新读取后 backfill_enabled 应为 true（未落库）")
	}

	// 再关掉
	_, res = request(t, c, http.MethodPut, srv.URL+"/api/settings/prefs",
		map[string]any{"backfill_enabled": false})
	prefs, _ = res["prefs"].(map[string]any)
	if b, _ := prefs["backfill_enabled"].(bool); b {
		t.Error("关闭后 backfill_enabled 应为 false")
	}

	// 白名单之外一律拒绝，避免变成任意 key-value 写入口
	code, res = request(t, c, http.MethodPut, srv.URL+"/api/settings/prefs",
		map[string]any{"session_key": true})
	if code != http.StatusBadRequest {
		t.Errorf("写入未知键 = %d, 期望 400", code)
	}
	if errObj, _ := res["error"].(map[string]any); errObj["code"] != "unknown_pref" {
		t.Errorf("未知键错误码 = %v, 期望 unknown_pref", errObj["code"])
	}

	// 类型不对：白名单键但值不是布尔
	code, res = request(t, c, http.MethodPut, srv.URL+"/api/settings/prefs",
		map[string]any{"backfill_enabled": "yes"})
	if code != http.StatusBadRequest {
		t.Errorf("错误类型 = %d, 期望 400", code)
	}
	if errObj, _ := res["error"].(map[string]any); errObj["code"] != "invalid_value" {
		t.Errorf("类型错误码 = %v, 期望 invalid_value", errObj["code"])
	}
}
