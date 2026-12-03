package service

import (
	"strings"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"

	"medcare/internal/model"
	"medcare/internal/notify"
	"medcare/internal/secure"
	"medcare/internal/store"
)

// Notify 通知渠道与站内消息服务。
type Notify struct {
	DB         *sql.DB
	Channels   *store.ChannelStore
	Inbox      *store.InboxStore
	Jobs       *store.JobStore
	Key        []byte
	Dispatcher *notify.Dispatcher
}

func NewNotify(db *sql.DB, key []byte) *Notify {
	inbox := store.NewInboxStore(db)
	return &Notify{
		DB:         db,
		Channels:   store.NewChannelStore(db),
		Inbox:      inbox,
		Jobs:       store.NewJobStore(db),
		Key:        key,
		Dispatcher: notify.NewDispatcher(inbox, key),
	}
}

// 支持的渠道类型。inapp 由系统内置，不允许手工创建。
var channelTypes = map[string]bool{
	"smtp":     true,
	"dingtalk":   true,
	"feishu":     true,
	"webhook":    true,
	"sms":        true,
	"serverchan": true,
}

// ChannelInput 是创建/更新渠道的输入。
type ChannelInput struct {
	Type    string
	Name    string
	Enabled bool
	Config  notify.Config
}

// CreateChannel 新建渠道。配置加密后落库，明文只在内存里存在。
func (s *Notify) CreateChannel(ctx context.Context, in ChannelInput) (*model.Channel, error) {
	if !channelTypes[in.Type] {
		return nil, fmt.Errorf("不支持的渠道类型 %q", in.Type)
	}
	if err := validateChannelConfig(in.Type, in.Config); err != nil {
		return nil, err
	}
	plain, err := json.Marshal(in.Config)
	if err != nil {
		return nil, fmt.Errorf("序列化渠道配置失败: %w", err)
	}
	enc, err := secure.Encrypt(s.Key, string(plain))
	if err != nil {
		return nil, fmt.Errorf("加密渠道配置失败: %w", err)
	}
	c := &model.Channel{
		Type:            in.Type,
		Name:            orDefaultName(in.Name, in.Type),
		ConfigEncrypted: enc,
		Enabled:         in.Enabled,
	}
	if err := s.Channels.Create(ctx, nil, c); err != nil {
		return nil, err
	}
	return c, nil
}

// UpdateChannel 更新渠道。Config 为零值时保留原配置（允许只改名字/开关）。
func (s *Notify) UpdateChannel(ctx context.Context, id int64, in ChannelInput) (*model.Channel, error) {
	old, err := s.Channels.Get(ctx, nil, id)
	if err != nil {
		return nil, err
	}
	if old.Type == "inapp" {
		// 站内渠道只允许改名字和开关
		old.Name = orDefaultName(in.Name, old.Name)
		old.Enabled = in.Enabled
		if err := s.Channels.Update(ctx, nil, old); err != nil {
			return nil, err
		}
		return old, nil
	}

	if err := validateChannelConfig(old.Type, in.Config); err != nil {
		return nil, err
	}
	plain, err := json.Marshal(in.Config)
	if err != nil {
		return nil, fmt.Errorf("序列化渠道配置失败: %w", err)
	}
	enc, err := secure.Encrypt(s.Key, string(plain))
	if err != nil {
		return nil, fmt.Errorf("加密渠道配置失败: %w", err)
	}
	old.Name = orDefaultName(in.Name, old.Name)
	old.ConfigEncrypted = enc
	old.Enabled = in.Enabled
	if err := s.Channels.Update(ctx, nil, old); err != nil {
		return nil, err
	}
	return old, nil
}

func (s *Notify) DeleteChannel(ctx context.Context, id int64) error {
	c, err := s.Channels.Get(ctx, nil, id)
	if err != nil {
		return err
	}
	if c.Type == "inapp" {
		return fmt.Errorf("站内渠道是兜底通道，不能删除")
	}
	return s.Channels.Delete(ctx, nil, id)
}

// TestChannel 发一条测试消息，验证配置是否可用。
func (s *Notify) TestChannel(ctx context.Context, id int64) error {
	c, err := s.Channels.Get(ctx, nil, id)
	if err != nil {
		return err
	}
	msg := notify.Message{
		Title: "用药管理 · 测试消息",
		Body:  "如果你看到这条消息，说明该渠道配置正确。",
		Kind:  "test",
	}
	return s.Dispatcher.Send(ctx, *c, msg)
}

func validateChannelConfig(kind string, cfg notify.Config) error {
	switch kind {
	case "smtp":
		if cfg.Host == "" {
			return fmt.Errorf("请填写 SMTP 服务器地址")
		}
		if cfg.To == "" {
			return fmt.Errorf("请填写收件邮箱")
		}
	case "dingtalk", "feishu":
		if cfg.Webhook == "" {
			return fmt.Errorf("请填写机器人 Webhook 地址")
		}
	case "webhook":
		if cfg.Webhook == "" {
			return fmt.Errorf("请填写 Webhook 地址")
		}
	case "sms":
		if strings.TrimSpace(cfg.SmsPhone) == "" {
			return fmt.Errorf("请填写接收短信的手机号")
		}
		if cfg.SmsAccessKey == "" || cfg.SmsSecretKey == "" {
			return fmt.Errorf("请填写短信服务的 AccessKey / SecretKey")
		}
		if cfg.SmsSignName == "" {
			return fmt.Errorf("请填写短信签名")
		}
		if cfg.SmsTemplate == "" {
			return fmt.Errorf("请填写短信模板 Code / ID")
		}
		if strings.EqualFold(cfg.SmsProvider, "tencent") && cfg.SmsAppID == "" {
			return fmt.Errorf("腾讯云短信需要填写 SdkAppId")
		}
		if cfg.SmsProvider != "" && !strings.EqualFold(cfg.SmsProvider, "aliyun") &&
			!strings.EqualFold(cfg.SmsProvider, "tencent") {
			return fmt.Errorf("短信服务商只能是 aliyun 或 tencent")
		}
	case "serverchan":
		if strings.TrimSpace(cfg.SendKey) == "" {
			return fmt.Errorf("请填写 Server 酱 SendKey")
		}
	}
	return nil
}

func orDefaultName(name, fallback string) string {
	if name == "" {
		return fallback
	}
	return name
}
