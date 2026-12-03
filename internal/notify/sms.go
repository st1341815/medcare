package notify

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// 短信渠道：阿里云与腾讯云。
//
// 两家都要求对请求做 HMAC 签名，官方 SDK 会拖进很深的依赖树（体积翻倍），
// 这里按两家的公开签名规范自己算 —— 都是标准 HMAC-SHA256，几十行能写完，
// 且能用固定的测试向量验证正确性。

const (
	smsProviderAliyun  = "aliyun"
	smsProviderTencent = "tencent"
)

// sendSMS 按配置的厂商分发。
func (d *Dispatcher) sendSMS(ctx context.Context, cfg Config, msg Message) error {
	if len(splitPhones(cfg.SmsPhone)) == 0 {
		return fmt.Errorf("短信接收号码未配置")
	}
	switch strings.ToLower(strings.TrimSpace(cfg.SmsProvider)) {
	case smsProviderAliyun, "":
		return d.sendSMSAliyun(ctx, cfg, msg)
	case smsProviderTencent:
		return d.sendSMSTencent(ctx, cfg, msg)
	default:
		return fmt.Errorf("不支持的短信厂商 %q（可选 aliyun / tencent）", cfg.SmsProvider)
	}
}

func splitPhones(s string) []string {
	out := make([]string, 0, 2)
	for _, p := range strings.FieldsFunc(s, func(r rune) bool {
		return r == ',' || r == '，' || r == ';' || r == '；' || r == ' ' || r == '\n'
	}) {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

// smsTemplateParam 把消息塞进模板变量。
//
// 短信模板必须提前在运营商侧审核，变量数量与名称是固定的，
// 所以这里统一用两个变量：title 与 body。用户建模板时按这两个名字写即可。
func smsTemplateParam(msg Message) string {
	b, _ := json.Marshal(map[string]string{
		"title": msg.Title,
		"body":  truncateRunes(msg.Text(), 100),
	})
	return string(b)
}

func truncateRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

// ── 阿里云 ─────────────────────────────────────────────
//
// 走 OpenAPI V3 签名（ACS3-HMAC-SHA256）：
// 参数放在 form body 里，签名覆盖 method/path/query/headers/hashedBody。

const aliyunSMSHost = "dysmsapi.aliyuncs.com"
const aliyunSMSVersion = "2017-05-25"

func (d *Dispatcher) sendSMSAliyun(ctx context.Context, cfg Config, msg Message) error {
	ak := strings.TrimSpace(cfg.SmsAccessKey)
	sk := strings.TrimSpace(cfg.SmsSecretKey)
	if ak == "" || sk == "" {
		return fmt.Errorf("阿里云 AccessKey 未配置")
	}
	if cfg.SmsSignName == "" || cfg.SmsTemplate == "" {
		return fmt.Errorf("阿里云短信需要配置签名与模板 Code")
	}

	form := url.Values{}
	form.Set("PhoneNumbers", strings.Join(splitPhones(cfg.SmsPhone), ","))
	form.Set("SignName", cfg.SmsSignName)
	form.Set("TemplateCode", cfg.SmsTemplate)
	form.Set("TemplateParam", smsTemplateParam(msg))
	body := form.Encode()

	now := time.Now().UTC()
	date := now.Format("2006-01-02T15:04:05Z")
	nonce := fmt.Sprintf("%d", now.UnixNano())
	bodyHash := sha256Hex([]byte(body))

	// 参与签名的 header 必须全部小写并按字典序拼接
	headers := map[string]string{
		"host":                 aliyunSMSHost,
		"x-acs-action":         "SendSms",
		"x-acs-version":        aliyunSMSVersion,
		"x-acs-date":           date,
		"x-acs-signature-nonce": nonce,
		"x-acs-content-sha256": bodyHash,
	}
	signedHeaders, canonicalHeaders := canonicalize(headers)

	canonicalRequest := strings.Join([]string{
		http.MethodPost,
		"/",
		"", // 参数都在 body 里，query 为空
		canonicalHeaders,
		signedHeaders,
		bodyHash,
	}, "\n")

	stringToSign := "ACS3-HMAC-SHA256\n" + sha256Hex([]byte(canonicalRequest))
	signature := hex.EncodeToString(hmacSHA256([]byte(sk), []byte(stringToSign)))

	endpoint := strings.TrimRight(strings.TrimSpace(cfg.SmsEndpoint), "/")
	if endpoint == "" {
		endpoint = "https://" + aliyunSMSHost
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		endpoint+"/", strings.NewReader(body))
	if err != nil {
		return fmt.Errorf("构造请求失败: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	req.Header.Set("Authorization", fmt.Sprintf(
		"ACS3-HMAC-SHA256 Credential=%s,SignedHeaders=%s,Signature=%s",
		ak, signedHeaders, signature))

	payload, err := doRequest(d.Client, req)
	if err != nil {
		return fmt.Errorf("请求阿里云短信失败: %w", err)
	}

	var out struct {
		Code    string `json:"Code"`
		Message string `json:"Message"`
	}
	if err := json.Unmarshal(payload, &out); err != nil {
		return fmt.Errorf("阿里云返回无法解析: %s", truncateRunes(string(payload), 200))
	}
	if out.Code != "" && out.Code != "OK" {
		return fmt.Errorf("阿里云短信失败: %s %s", out.Code, out.Message)
	}
	return nil
}

// ── 腾讯云 ─────────────────────────────────────────────
//
// 走 TC3-HMAC-SHA256：body 是 JSON，签名链是
// SecretDate → SecretService → SecretSigning，再对 StringToSign 做 HMAC。

const tencentSMSHost = "sms.tencentcloudapi.com"
const tencentSMSVersion = "2021-01-11"
const tencentSMSService = "sms"

func (d *Dispatcher) sendSMSTencent(ctx context.Context, cfg Config, msg Message) error {
	ak := strings.TrimSpace(cfg.SmsAccessKey)
	sk := strings.TrimSpace(cfg.SmsSecretKey)
	if ak == "" || sk == "" {
		return fmt.Errorf("腾讯云 SecretId/SecretKey 未配置")
	}
	if cfg.SmsAppID == "" || cfg.SmsSignName == "" || cfg.SmsTemplate == "" {
		return fmt.Errorf("腾讯云短信需要配置 SdkAppId、签名与模板 ID")
	}
	region := cfg.SmsRegion
	if region == "" {
		region = "ap-guangzhou"
	}

	payload := map[string]any{
		"SmsSdkAppId": cfg.SmsAppID,
		"SignName":    cfg.SmsSignName,
		"TemplateId":  cfg.SmsTemplate,
		"PhoneNumberSet": prefixPhones(splitPhones(cfg.SmsPhone)),
		"TemplateParamSet": []string{
			truncateRunes(msg.Title, 40),
			truncateRunes(msg.Text(), 100),
		},
	}
	bodyBytes, _ := json.Marshal(payload)
	body := string(bodyBytes)

	now := time.Now().Unix()
	date := time.Unix(now, 0).UTC().Format("2006-01-02")

	// 参与签名的 header 只有 content-type 与 host
	signedHeaders := "content-type;host"
	canonicalHeaders := "content-type:application/json; charset=utf-8\nhost:" + tencentSMSHost + "\n"
	canonicalRequest := strings.Join([]string{
		http.MethodPost,
		"/",
		"",
		canonicalHeaders,
		signedHeaders,
		sha256Hex([]byte(body)),
	}, "\n")

	scope := date + "/" + tencentSMSService + "/tc3_request"
	stringToSign := strings.Join([]string{
		"TC3-HMAC-SHA256",
		fmt.Sprintf("%d", now),
		scope,
		sha256Hex([]byte(canonicalRequest)),
	}, "\n")

	secretDate := hmacSHA256([]byte("TC3"+sk), []byte(date))
	secretService := hmacSHA256(secretDate, []byte(tencentSMSService))
	secretSigning := hmacSHA256(secretService, []byte("tc3_request"))
	signature := hex.EncodeToString(hmacSHA256(secretSigning, []byte(stringToSign)))

	endpoint := strings.TrimRight(strings.TrimSpace(cfg.SmsEndpoint), "/")
	if endpoint == "" {
		endpoint = "https://" + tencentSMSHost
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		endpoint+"/", strings.NewReader(body))
	if err != nil {
		return fmt.Errorf("构造请求失败: %w", err)
	}
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	req.Header.Set("Host", tencentSMSHost)
	req.Header.Set("X-TC-Action", "SendSms")
	req.Header.Set("X-TC-Version", tencentSMSVersion)
	req.Header.Set("X-TC-Region", region)
	req.Header.Set("X-TC-Timestamp", fmt.Sprintf("%d", now))
	req.Header.Set("Authorization", fmt.Sprintf(
		"TC3-HMAC-SHA256 Credential=%s/%s, SignedHeaders=%s, Signature=%s",
		ak, scope, signedHeaders, signature))

	respBody, err := doRequest(d.Client, req)
	if err != nil {
		return fmt.Errorf("请求腾讯云短信失败: %w", err)
	}

	var out struct {
		Response struct {
			Error *struct {
				Code    string `json:"Code"`
				Message string `json:"Message"`
			} `json:"Error"`
			SendStatusSet []struct {
				Code    string `json:"Code"`
				Message string `json:"Message"`
			} `json:"SendStatusSet"`
		} `json:"Response"`
	}
	if err := json.Unmarshal(respBody, &out); err != nil {
		return fmt.Errorf("腾讯云返回无法解析: %s", truncateRunes(string(respBody), 200))
	}
	if out.Response.Error != nil {
		return fmt.Errorf("腾讯云短信失败: %s %s", out.Response.Error.Code, out.Response.Error.Message)
	}
	for _, st := range out.Response.SendStatusSet {
		if st.Code != "" && st.Code != "Ok" {
			return fmt.Errorf("腾讯云短信失败: %s %s", st.Code, st.Message)
		}
	}
	return nil
}

// prefixPhones 腾讯云要求号码带国家码（+86）。
func prefixPhones(phones []string) []string {
	out := make([]string, len(phones))
	for i, p := range phones {
		if strings.HasPrefix(p, "+") {
			out[i] = p
		} else {
			out[i] = "+86" + p
		}
	}
	return out
}

// ── 通用工具 ───────────────────────────────────────────

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func hmacSHA256(key, data []byte) []byte {
	m := hmac.New(sha256.New, key)
	m.Write(data)
	return m.Sum(nil)
}

// canonicalize 生成 (signedHeaders, canonicalHeaders)，两者都按 key 字典序。
func canonicalize(headers map[string]string) (string, string) {
	keys := make([]string, 0, len(headers))
	for k := range headers {
		keys = append(keys, k)
	}
	// 简单插入排序：header 数量极少（6 个），不值得引入 sort 包的复杂度差异
	for i := 1; i < len(keys); i++ {
		for j := i; j > 0 && keys[j] < keys[j-1]; j-- {
			keys[j], keys[j-1] = keys[j-1], keys[j]
		}
	}
	var signed, canon strings.Builder
	for i, k := range keys {
		if i > 0 {
			signed.WriteString(";")
		}
		signed.WriteString(k)
		canon.WriteString(k)
		canon.WriteString(":")
		canon.WriteString(strings.TrimSpace(headers[k]))
		canon.WriteString("\n")
	}
	return signed.String(), canon.String()
}

func doRequest(client *http.Client, req *http.Request) ([]byte, error) {
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode/100 != 2 {
		return body, fmt.Errorf("HTTP %d: %s", resp.StatusCode, truncateRunes(string(body), 200))
	}
	return body, nil
}
