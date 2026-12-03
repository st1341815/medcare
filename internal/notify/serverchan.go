package notify

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// sendServerChan 通过 Server 酱（sctapi.ftqq.com）推送。
//
// 免费版对频率有限制（约每分钟 1 条），发太频繁会被限流，
// 所以失败时把服务端的错误原文带出来，方便用户判断是不是被限流了。
func (d *Dispatcher) sendServerChan(ctx context.Context, cfg Config, msg Message) error {
	key := strings.TrimSpace(cfg.SendKey)
	if key == "" {
		return fmt.Errorf("Server 酱 SendKey 未配置")
	}
	base := strings.TrimRight(strings.TrimSpace(cfg.SendEndpoint), "/")
	if base == "" {
		base = "https://sctapi.ftqq.com"
	}
	endpoint := base + "/" + url.PathEscape(key) + ".send"

	form := url.Values{}
	form.Set("title", msg.Title)
	form.Set("desp", msg.Text())

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return fmt.Errorf("构造请求失败: %w", err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	client := d.Client
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("请求 Server 酱失败: %w", err)
	}
	defer resp.Body.Close()

	// Server 酱即使出错也常返 200，错误信息在 body 里
	var out struct {
		Code int    `json:"code"`
		Msg  string `json:"message"`
		Data struct {
			ErrNo  int    `json:"errno"`
			ErrMsg string `json:"error"`
		} `json:"data"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&out)
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("Server 酱返回 HTTP %d", resp.StatusCode)
	}
	if out.Code != 0 {
		return fmt.Errorf("Server 酱拒绝: %s", out.Msg)
	}
	if out.Data.ErrNo != 0 {
		return fmt.Errorf("Server 酱拒绝: %s", out.Data.ErrMsg)
	}
	return nil
}
