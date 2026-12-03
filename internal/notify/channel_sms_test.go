package notify

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"medcare/internal/model"
	"medcare/internal/secure"
)

// ── Server 酱 ──────────────────────────────────────────

func TestServerChanSuccess(t *testing.T) {
	var gotTitle, gotDesp string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("方法 = %s, 期望 POST", r.Method)
		}
		if !strings.HasSuffix(r.URL.Path, "/SCT123.send") {
			t.Errorf("路径 = %s, 期望以 SendKey.send 结尾", r.URL.Path)
		}
		_ = r.ParseForm()
		gotTitle = r.PostForm.Get("title")
		gotDesp = r.PostForm.Get("desp")
		_, _ = w.Write([]byte(`{"code":0,"message":"","data":{"errno":0}}`))
	}))
	defer srv.Close()

	d := &Dispatcher{Client: srv.Client()}
	cfg := Config{SendKey: "SCT123", SendEndpoint: srv.URL}
	err := d.sendServerChan(context.Background(), cfg,
		Message{Title: "用药提醒", Body: "阿莫西林 08:00"})
	if err != nil {
		t.Fatalf("发送失败: %v", err)
	}
	if gotTitle != "用药提醒" {
		t.Errorf("title = %q", gotTitle)
	}
	if !strings.Contains(gotDesp, "阿莫西林") {
		t.Errorf("desp 缺少正文: %q", gotDesp)
	}
}

func TestServerChanRejectsWithHTTP200(t *testing.T) {
	// Server 酱限流时仍返回 200，错误在 body 里 —— 不能当成功
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"code":0,"data":{"errno":40001,"error":"超过发送频率限制"}}`))
	}))
	defer srv.Close()

	d := &Dispatcher{Client: srv.Client()}
	err := d.sendServerChan(context.Background(),
		Config{SendKey: "K", SendEndpoint: srv.URL}, Message{Title: "t"})
	if err == nil {
		t.Fatal("应报告限流错误")
	}
	if !strings.Contains(err.Error(), "频率") {
		t.Errorf("错误信息应带出服务端原因，实际: %v", err)
	}
}

func TestServerChanRequiresKey(t *testing.T) {
	d := &Dispatcher{}
	if err := d.sendServerChan(context.Background(), Config{}, Message{}); err == nil {
		t.Error("缺少 SendKey 应报错")
	}
}

// ── 阿里云短信 ──────────────────────────────────────────

func TestAliyunSMSRequestShape(t *testing.T) {
	var (
		authHeader string
		form       string
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		authHeader = r.Header.Get("Authorization")
		b, _ := io.ReadAll(r.Body)
		form = string(b)
		// 必须带这几个签名头
		for _, h := range []string{"x-acs-action", "x-acs-version", "x-acs-date", "x-acs-signature-nonce", "x-acs-content-sha256"} {
			if r.Header.Get(h) == "" {
				t.Errorf("缺少签名头 %s", h)
			}
		}
		_, _ = w.Write([]byte(`{"Code":"OK","Message":"OK"}`))
	}))
	defer srv.Close()

	d := &Dispatcher{Client: srv.Client()}
	err := d.sendSMS(context.Background(), Config{
		SmsProvider:  "aliyun",
		SmsAccessKey: "AK_TEST",
		SmsSecretKey: "SK_TEST",
		SmsSignName:  "用药管理",
		SmsTemplate:  "SMS_123",
		SmsPhone:     "13800138000",
		SmsEndpoint:  srv.URL,
	}, Message{Title: "吃药提醒", Body: "阿莫西林 1 片"})
	if err != nil {
		t.Fatalf("发送失败: %v", err)
	}

	if !strings.HasPrefix(authHeader, "ACS3-HMAC-SHA256 Credential=AK_TEST,SignedHeaders=") {
		t.Errorf("Authorization 格式不对: %s", authHeader)
	}
	if !strings.Contains(authHeader, "Signature=") {
		t.Errorf("Authorization 缺少签名: %s", authHeader)
	}
	// 签名是 64 位十六进制
	sig := authHeader[strings.LastIndex(authHeader, "Signature=")+len("Signature="):]
	if len(sig) != 64 {
		t.Errorf("签名长度 = %d, 期望 64: %s", len(sig), sig)
	}
	if !strings.Contains(form, "PhoneNumbers=13800138000") {
		t.Errorf("表单缺少号码: %s", form)
	}
	if !strings.Contains(form, "TemplateCode=SMS_123") {
		t.Errorf("表单缺少模板: %s", form)
	}
}

func TestAliyunSMSReportsErrorCode(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"Code":"isv.BUSINESS_LIMIT_CONTROL","Message":"触发小时级流控"}`))
	}))
	defer srv.Close()

	d := &Dispatcher{Client: srv.Client()}
	err := d.sendSMSAliyun(context.Background(), Config{
		SmsAccessKey: "a", SmsSecretKey: "b", SmsSignName: "s", SmsTemplate: "t",
		SmsPhone: "13800138000", SmsEndpoint: srv.URL,
	}, Message{Title: "x"})
	if err == nil || !strings.Contains(err.Error(), "BUSINESS_LIMIT_CONTROL") {
		t.Errorf("应带出阿里云错误码，实际: %v", err)
	}
}

// ── 腾讯云短信 ──────────────────────────────────────────

func TestTencentSMSRequestShape(t *testing.T) {
	var auth, action, version, phone string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth = r.Header.Get("Authorization")
		action = r.Header.Get("X-TC-Action")
		version = r.Header.Get("X-TC-Version")
		b, _ := io.ReadAll(r.Body)
		var payload struct {
			PhoneNumberSet []string `json:"PhoneNumberSet"`
			TemplateParamSet []string `json:"TemplateParamSet"`
		}
		_ = json.Unmarshal(b, &payload)
		if len(payload.PhoneNumberSet) > 0 {
			phone = payload.PhoneNumberSet[0]
		}
		_, _ = w.Write([]byte(`{"Response":{"SendStatusSet":[{"Code":"Ok","Message":"send success"}],"RequestId":"x"}}`))
	}))
	defer srv.Close()

	d := &Dispatcher{Client: srv.Client()}
	err := d.sendSMS(context.Background(), Config{
		SmsProvider:  "tencent",
		SmsAccessKey: "AKID_TEST",
		SmsSecretKey: "SK_TEST",
		SmsAppID:     "1400000000",
		SmsSignName:  "用药管理",
		SmsTemplate:  "123456",
		SmsPhone:     "13800138000",
		SmsEndpoint:  srv.URL,
	}, Message{Title: "吃药提醒", Body: "布洛芬 1 粒"})
	if err != nil {
		t.Fatalf("发送失败: %v", err)
	}

	if action != "SendSms" || version != "2021-01-11" {
		t.Errorf("X-TC-Action/Version = %s/%s", action, version)
	}
	if !strings.HasPrefix(auth, "TC3-HMAC-SHA256 Credential=AKID_TEST/") {
		t.Errorf("Authorization 格式不对: %s", auth)
	}
	if !strings.Contains(auth, "/sms/tc3_request") {
		t.Errorf("scope 应为 sms/tc3_request: %s", auth)
	}
	// 号码必须补国家码
	if phone != "+8613800138000" {
		t.Errorf("号码 = %q, 期望带 +86", phone)
	}
}

func TestTencentSMSReportsError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"Response":{"Error":{"Code":"LimitExceeded.PhoneNumberDailyLimit","Message":"超出日限制"}}}`))
	}))
	defer srv.Close()

	d := &Dispatcher{Client: srv.Client()}
	err := d.sendSMSTencent(context.Background(), Config{
		SmsAccessKey: "a", SmsSecretKey: "b", SmsAppID: "1", SmsSignName: "s",
		SmsTemplate: "t", SmsPhone: "13800138000", SmsEndpoint: srv.URL,
	}, Message{Title: "x"})
	if err == nil || !strings.Contains(err.Error(), "DailyLimit") {
		t.Errorf("应带出腾讯云错误码，实际: %v", err)
	}
}

// ── 通用校验 ────────────────────────────────────────────

func TestSMSRequiresPhone(t *testing.T) {
	d := &Dispatcher{}
	err := d.sendSMS(context.Background(), Config{SmsProvider: "aliyun"}, Message{})
	if err == nil || !strings.Contains(err.Error(), "号码") {
		t.Errorf("缺少号码应报错，实际: %v", err)
	}
}

func TestSMSParsesPhoneList(t *testing.T) {
	got := splitPhones("13800138000, 13900139000；13700137000 13600136000")
	if len(got) != 4 {
		t.Fatalf("解析出 %d 个号码，期望 4: %v", len(got), got)
	}
	if got[0] != "13800138000" || got[3] != "13600136000" {
		t.Errorf("解析结果不对: %v", got)
	}
}

func TestUnknownSMSProvider(t *testing.T) {
	d := &Dispatcher{}
	err := d.sendSMS(context.Background(),
		Config{SmsProvider: "huawei", SmsPhone: "1"}, Message{})
	if err == nil || !strings.Contains(err.Error(), "不支持") {
		t.Errorf("未知厂商应报错，实际: %v", err)
	}
}

// 签名算法的确定性：同样的 key 与数据必须得到同样的结果。
func TestHMACDeterministic(t *testing.T) {
	a := hmacSHA256([]byte("secret"), []byte("data"))
	b := hmacSHA256([]byte("secret"), []byte("data"))
	if len(a) != 32 || string(a) != string(b) {
		t.Error("HMAC 结果不稳定")
	}
	if sha256Hex([]byte("abc")) != "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad" {
		t.Error("SHA-256 计算不对")
	}
}

// header 必须按字典序拼接，否则签名对不上。
func TestCanonicalizeSortsHeaders(t *testing.T) {
	signed, canon := canonicalize(map[string]string{
		"x-acs-version": "2017-05-25",
		"host":          "dysmsapi.aliyuncs.com",
		"x-acs-action":  "SendSms",
	})
	if signed != "host;x-acs-action;x-acs-version" {
		t.Errorf("signedHeaders = %q", signed)
	}
	want := "host:dysmsapi.aliyuncs.com\nx-acs-action:SendSms\nx-acs-version:2017-05-25\n"
	if canon != want {
		t.Errorf("canonicalHeaders = %q, 期望 %q", canon, want)
	}
}

// 短信模板变量会被运营商截断，超长正文要提前压缩。
func TestSMSTemplateParamTruncates(t *testing.T) {
	long := strings.Repeat("药", 300)
	param := smsTemplateParam(Message{Title: "t", Body: long})
	var parsed map[string]string
	if err := json.Unmarshal([]byte(param), &parsed); err != nil {
		t.Fatalf("模板参数不是合法 JSON: %v", err)
	}
	if n := len([]rune(parsed["body"])); n > 101 {
		t.Errorf("正文长度 %d，未截断", n)
	}
}

// 渠道类型必须能被分发到（防止有实现没接线）。
func TestDispatcherRoutesNewChannels(t *testing.T) {
	d := &Dispatcher{Key: secure.DeriveKey("test-key")}
	for _, typ := range []string{"sms", "serverchan"} {
		ch := model.Channel{Name: typ, Type: typ}
		if err := d.Send(context.Background(), ch, Message{Title: "t"}); err == nil {
			t.Errorf("%s 渠道未配置时也应报错（说明已接入分发）", typ)
		} else if strings.Contains(err.Error(), "不支持") {
			t.Errorf("%s 未接入分发: %v", typ, err)
		}
	}
}
