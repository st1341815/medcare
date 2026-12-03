// Package notify 负责「把提醒发出去」：渠道配置、消息渲染、投递与重试。
//
// 分层：
//   - providers.go：各渠道的发送实现（站内/邮件/钉钉/飞书/通用 webhook）
//   - worker.go：任务生成（EnsureJobs）与到期投递（RunDue）
//
// 关键约束：网络 IO 永远不在数据库事务里做。SQLite 单连接，
// 一次 30 秒的 SMTP 超时会把整个应用卡死。
package notify

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/smtp"
	"net/url"
	"strings"
	"time"

	"medcare/internal/clock"
	"medcare/internal/model"
	"medcare/internal/secure"
	"medcare/internal/store"
)

// Config 是渠道配置的明文形态（落库前加密）。
type Config struct {
	// SMTP
	Host     string `json:"host,omitempty"`
	Port     int    `json:"port,omitempty"`
	Username string `json:"username,omitempty"`
	Password string `json:"password,omitempty"`
	From     string `json:"from,omitempty"`
	To       string `json:"to,omitempty"`
	UseTLS   bool   `json:"use_tls,omitempty"` // true=465 直连 TLS

	// 钉钉 / 飞书 / 通用 webhook
	Webhook string `json:"webhook,omitempty"`
	Secret  string `json:"secret,omitempty"`
	Keyword string `json:"keyword,omitempty"`

	// 短信：provider=aliyun 用 AccessKey+SignName+TemplateCode；
	// provider=tencent 额外需要 SmsAppID 与 Region。
	SmsProvider  string `json:"sms_provider,omitempty"`
	SmsAccessKey string `json:"sms_access_key,omitempty"`
	SmsSecretKey string `json:"sms_secret_key,omitempty"`
	SmsSignName  string `json:"sms_sign_name,omitempty"`
	SmsTemplate  string `json:"sms_template,omitempty"`
	SmsPhone     string `json:"sms_phone,omitempty"`
	SmsRegion    string `json:"sms_region,omitempty"`
	SmsAppID     string `json:"sms_app_id,omitempty"`

	// Server 酱（SendEndpoint 留空走官方 sctapi.ftqq.com）
	SendKey      string `json:"send_key,omitempty"`
	SendEndpoint string `json:"send_endpoint,omitempty"`

	// 短信网关地址留空走厂商官方域名；
	// 填了可以指向私有化网关（也方便单元测试用 mock 服务）
	SmsEndpoint string `json:"sms_endpoint,omitempty"`
}

// Message 是一条待发送的消息。合并提醒时 Items 会有多条。
type Message struct {
	Title string
	Body  string
	Kind  string
	Items []string // 合并提醒的条目，已渲染成文本行
}

// Text 渲染成纯文本正文。
func (m Message) Text() string {
	var b strings.Builder
	b.WriteString(m.Title)
	b.WriteString("\n\n")
	if len(m.Items) > 0 {
		for i, it := range m.Items {
			fmt.Fprintf(&b, "%d. %s\n", i+1, it)
		}
		if m.Body != "" {
			b.WriteString("\n")
		}
	}
	if m.Body != "" {
		b.WriteString(m.Body)
	}
	return strings.TrimSpace(b.String())
}

// Dispatcher 按渠道类型分发消息。
type Dispatcher struct {
	DB     *store.InboxStore
	Key    []byte
	Client *http.Client
	Now    func() time.Time
}

func NewDispatcher(inbox *store.InboxStore, key []byte) *Dispatcher {
	return &Dispatcher{
		DB:     inbox,
		Key:    key,
		Client: &http.Client{Timeout: 15 * time.Second},
		Now:    clock.NowUTC,
	}
}

// Send 解密渠道配置并投递。错误信息会原样写进投递记录，便于排查。
func (d *Dispatcher) Send(ctx context.Context, ch model.Channel, msg Message) error {
	switch ch.Type {
	case "inapp":
		return d.sendInApp(ctx, msg)
	case "smtp":
		cfg, err := d.decode(ch)
		if err != nil {
			return err
		}
		return d.sendSMTP(ctx, cfg, msg)
	case "dingtalk":
		cfg, err := d.decode(ch)
		if err != nil {
			return err
		}
		return d.sendDingTalk(ctx, cfg, msg)
	case "feishu":
		cfg, err := d.decode(ch)
		if err != nil {
			return err
		}
		return d.sendFeishu(ctx, cfg, msg)
	case "webhook":
		cfg, err := d.decode(ch)
		if err != nil {
			return err
		}
		return d.sendWebhook(ctx, cfg, msg)
	case "sms":
		cfg, err := d.decode(ch)
		if err != nil {
			return err
		}
		return d.sendSMS(ctx, cfg, msg)
	case "serverchan":
		cfg, err := d.decode(ch)
		if err != nil {
			return err
		}
		return d.sendServerChan(ctx, cfg, msg)
	default:
		return fmt.Errorf("不支持的渠道类型 %q", ch.Type)
	}
}

func (d *Dispatcher) decode(ch model.Channel) (Config, error) {
	var cfg Config
	if ch.ConfigEncrypted == "" {
		return cfg, fmt.Errorf("渠道 %q 尚未配置", ch.Name)
	}
	plain, err := secure.Decrypt(d.Key, ch.ConfigEncrypted)
	if err != nil {
		return cfg, err
	}
	if err := json.Unmarshal([]byte(plain), &cfg); err != nil {
		return cfg, fmt.Errorf("渠道配置格式错误: %w", err)
	}
	return cfg, nil
}

// --- 站内 --------------------------------------------------------------

func (d *Dispatcher) sendInApp(ctx context.Context, msg Message) error {
	if d.DB == nil {
		return fmt.Errorf("站内渠道未初始化")
	}
	return d.DB.Create(ctx, nil, &model.Inbox{
		Kind:  msg.Kind,
		Title: msg.Title,
		Body:  msg.Text(),
	})
}

// --- 邮件 --------------------------------------------------------------

func (d *Dispatcher) sendSMTP(ctx context.Context, cfg Config, msg Message) error {
	if cfg.Host == "" || cfg.To == "" {
		return fmt.Errorf("SMTP 配置不完整（host / to 必填）")
	}
	port := cfg.Port
	if port == 0 {
		port = 587
	}
	from := cfg.From
	if from == "" {
		from = cfg.Username
	}
	addr := net.JoinHostPort(cfg.Host, fmt.Sprint(port))

	subject := mimeEncode(msg.Title)
	body := buildRFC822(from, cfg.To, subject, msg.Text())

	// 465 是「连接即 TLS」，标准库的 SendMail 只做 STARTTLS，所以单独处理。
	if cfg.UseTLS || port == 465 {
		return d.smtpImplicitTLS(ctx, cfg, addr, from, body)
	}

	var auth smtp.Auth
	if cfg.Username != "" {
		auth = smtp.PlainAuth("", cfg.Username, cfg.Password, cfg.Host)
	}
	if err := smtp.SendMail(addr, auth, from, []string{cfg.To}, body); err != nil {
		return fmt.Errorf("SMTP 发送失败: %w", err)
	}
	return nil
}

func (d *Dispatcher) smtpImplicitTLS(ctx context.Context, cfg Config, addr, from string, body []byte) error {
	dialer := &net.Dialer{Timeout: 10 * time.Second}
	conn, err := tls.DialWithDialer(dialer, "tcp", addr, &tls.Config{ServerName: cfg.Host})
	if err != nil {
		return fmt.Errorf("SMTP TLS 连接失败: %w", err)
	}
	defer conn.Close()

	c, err := smtp.NewClient(conn, cfg.Host)
	if err != nil {
		return fmt.Errorf("SMTP 握手失败: %w", err)
	}
	defer c.Close()

	if cfg.Username != "" {
		if err := c.Auth(smtp.PlainAuth("", cfg.Username, cfg.Password, cfg.Host)); err != nil {
			return fmt.Errorf("SMTP 认证失败: %w", err)
		}
	}
	if err := c.Mail(from); err != nil {
		return fmt.Errorf("SMTP MAIL FROM 失败: %w", err)
	}
	if err := c.Rcpt(cfg.To); err != nil {
		return fmt.Errorf("SMTP RCPT TO 失败: %w", err)
	}
	w, err := c.Data()
	if err != nil {
		return fmt.Errorf("SMTP DATA 失败: %w", err)
	}
	if _, err := w.Write(body); err != nil {
		return fmt.Errorf("SMTP 写入正文失败: %w", err)
	}
	if err := w.Close(); err != nil {
		return fmt.Errorf("SMTP 结束正文失败: %w", err)
	}
	return c.Quit()
}

func buildRFC822(from, to, subject, text string) []byte {
	var b bytes.Buffer
	fmt.Fprintf(&b, "From: %s\r\n", from)
	fmt.Fprintf(&b, "To: %s\r\n", to)
	fmt.Fprintf(&b, "Subject: %s\r\n", subject)
	fmt.Fprintf(&b, "Date: %s\r\n", time.Now().Format(time.RFC1123Z))
	b.WriteString("MIME-Version: 1.0\r\n")
	b.WriteString("Content-Type: text/plain; charset=UTF-8\r\n")
	b.WriteString("Content-Transfer-Encoding: 8bit\r\n\r\n")
	b.WriteString(strings.ReplaceAll(text, "\n", "\r\n"))
	return b.Bytes()
}

func mimeEncode(s string) string {
	if s == "" {
		return ""
	}
	return "=?UTF-8?B?" + base64.StdEncoding.EncodeToString([]byte(s)) + "?="
}

// --- 钉钉 --------------------------------------------------------------

func (d *Dispatcher) sendDingTalk(ctx context.Context, cfg Config, msg Message) error {
	if cfg.Webhook == "" {
		return fmt.Errorf("钉钉 Webhook 未配置")
	}
	text := msg.Text()
	if cfg.Keyword != "" && !strings.Contains(text, cfg.Keyword) {
		text = cfg.Keyword + "\n" + text
	}
	endpoint := cfg.Webhook
	if cfg.Secret != "" {
		ts := fmt.Sprint(time.Now().UnixMilli())
		sign := dingTalkSign(ts, cfg.Secret)
		sep := "?"
		if strings.Contains(endpoint, "?") {
			sep = "&"
		}
		endpoint = endpoint + sep + "timestamp=" + ts + "&sign=" + url.QueryEscape(sign)
	}
	payload := map[string]any{
		"msgtype": "text",
		"text":    map[string]string{"content": text},
	}
	return d.postJSON(ctx, endpoint, payload)
}

func dingTalkSign(timestamp, secret string) string {
	h := hmac.New(sha256.New, []byte(secret))
	h.Write([]byte(timestamp + "\n" + secret))
	return base64.StdEncoding.EncodeToString(h.Sum(nil))
}

// --- 飞书 --------------------------------------------------------------

func (d *Dispatcher) sendFeishu(ctx context.Context, cfg Config, msg Message) error {
	if cfg.Webhook == "" {
		return fmt.Errorf("飞书 Webhook 未配置")
	}
	text := msg.Text()
	if cfg.Keyword != "" && !strings.Contains(text, cfg.Keyword) {
		text = cfg.Keyword + "\n" + text
	}
	payload := map[string]any{
		"msg_type": "text",
		"content":  map[string]string{"text": text},
	}
	if cfg.Secret != "" {
		ts := fmt.Sprint(time.Now().Unix())
		payload["timestamp"] = ts
		payload["sign"] = feishuSign(ts, cfg.Secret)
	}
	return d.postJSON(ctx, cfg.Webhook, payload)
}

// feishuSign：以 "timestamp\nsecret" 为 key，对空串做 HMAC-SHA256。
func feishuSign(timestamp, secret string) string {
	h := hmac.New(sha256.New, []byte(timestamp+"\n"+secret))
	h.Write([]byte{})
	return base64.StdEncoding.EncodeToString(h.Sum(nil))
}

// --- 通用 webhook ------------------------------------------------------

func (d *Dispatcher) sendWebhook(ctx context.Context, cfg Config, msg Message) error {
	if cfg.Webhook == "" {
		return fmt.Errorf("Webhook 地址未配置")
	}
	payload := map[string]any{
		"title": msg.Title,
		"text":  msg.Text(),
		"kind":  msg.Kind,
	}
	return d.postJSON(ctx, cfg.Webhook, payload)
}

func (d *Dispatcher) postJSON(ctx context.Context, endpoint string, payload any) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("序列化消息失败: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("构造请求失败: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	client := d.Client
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("请求失败: %w", err)
	}
	defer resp.Body.Close()

	// 钉钉/飞书都可能在 HTTP 200 里返回业务错误码，必须读响应体判断。
	var buf bytes.Buffer
	_, _ = buf.ReadFrom(resp.Body)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("HTTP %d: %s", resp.StatusCode, truncate(buf.String(), 200))
	}
	raw := buf.String()
	if strings.Contains(raw, `"errcode":`) && !strings.Contains(raw, `"errcode":0`) {
		return fmt.Errorf("渠道返回错误: %s", truncate(raw, 200))
	}
	if strings.Contains(raw, `"code":`) && !strings.Contains(raw, `"code":0`) {
		return fmt.Errorf("渠道返回错误: %s", truncate(raw, 200))
	}
	return nil
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
