package service

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"

	"medcare/internal/clock"
)

// 备份相关配置的存储键。
const (
	settingS3Enabled   = "backup_s3_enabled"
	settingS3Endpoint  = "backup_s3_endpoint"
	settingS3Bucket    = "backup_s3_bucket"
	settingS3Prefix    = "backup_s3_prefix"
	settingS3Region    = "backup_s3_region"
	settingS3AccessKey = "backup_s3_access_key"
	settingS3SecretKey = "backup_s3_secret_key"
	settingS3PathStyle = "backup_s3_path_style"

	settingSchedEnabled = "backup_schedule_enabled"
	settingSchedTime    = "backup_schedule_time"
	settingSchedKeep    = "backup_schedule_keep"
	settingLastRunDate  = "backup_last_run_date"
)

// S3Config 是对象存储备份的配置。
type S3Config struct {
	Enabled   bool   `json:"enabled"`
	Endpoint  string `json:"endpoint"`
	Bucket    string `json:"bucket"`
	Prefix    string `json:"prefix"`
	Region    string `json:"region"`
	AccessKey string `json:"access_key"`
	// SecretKey 读出去时会被掩码，只有写入时才带真值
	SecretKey string `json:"secret_key"`
	PathStyle bool   `json:"path_style"`
	// HasSecret 表示库里已经存过密钥（前端据此显示「已设置，留空则不修改」）
	HasSecret bool `json:"has_secret"`
}

// ScheduleConfig 是定时备份的配置。
type ScheduleConfig struct {
	Enabled   bool   `json:"enabled"`
	Time      string `json:"time"` // HH:MM
	Keep      int    `json:"keep"` // 本地保留份数
	LastRun   string `json:"last_run"`
	UploadS3  bool   `json:"upload_s3"` // 备份完是否同步上传
}

// RemoteBackup 是对象存储上的一个备份对象。
type RemoteBackup struct {
	Key          string `json:"key"`
	Name         string `json:"name"`
	Size         int64  `json:"size"`
	LastModified string `json:"last_modified"`
}

func (b *Backup) get(ctx context.Context, key, def string) string {
	v, err := b.Settings.Get(ctx, nil, key)
	if err != nil || v == "" {
		return def
	}
	return v
}

func (b *Backup) set(ctx context.Context, key, val string) error {
	return b.Settings.Set(ctx, nil, key, val)
}

// S3Config 读取对象存储配置。密钥不回传真值，只标记是否已设置。
func (b *Backup) S3Config(ctx context.Context) S3Config {
	cfg := S3Config{
		Enabled:   b.get(ctx, settingS3Enabled, "0") == "1",
		Endpoint:  b.get(ctx, settingS3Endpoint, ""),
		Bucket:    b.get(ctx, settingS3Bucket, "medcare-backup"),
		Prefix:    b.get(ctx, settingS3Prefix, "medcare/"),
		Region:    b.get(ctx, settingS3Region, "us-east-1"),
		AccessKey: b.get(ctx, settingS3AccessKey, ""),
		PathStyle: b.get(ctx, settingS3PathStyle, "1") == "1",
	}
	if sec := b.get(ctx, settingS3SecretKey, ""); sec != "" {
		cfg.HasSecret = true
		cfg.SecretKey = "" // 不回传
	}
	return cfg
}

// SaveS3Config 保存配置。SecretKey 留空表示「沿用已存的密钥」。
func (b *Backup) SaveS3Config(ctx context.Context, in S3Config) error {
	in.Endpoint = strings.TrimSpace(in.Endpoint)
	if in.Enabled && in.Endpoint == "" {
		return fmt.Errorf("启用对象存储需要填写 Endpoint")
	}
	if in.Endpoint != "" {
		u, err := url.Parse(in.Endpoint)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
			return fmt.Errorf("Endpoint 需形如 http://127.0.0.1:9100")
		}
	}
	if in.Enabled && (in.Bucket == "" || in.AccessKey == "") {
		return fmt.Errorf("启用对象存储需要填写 Bucket 与 Access Key")
	}
	if in.Enabled && in.SecretKey == "" && b.get(ctx, settingS3SecretKey, "") == "" {
		return fmt.Errorf("首次启用需要填写 Secret Key")
	}
	if in.Prefix == "" {
		in.Prefix = "medcare/"
	}
	if in.Prefix != "" && !strings.HasSuffix(in.Prefix, "/") {
		in.Prefix += "/"
	}
	if in.Region == "" {
		in.Region = "us-east-1"
	}

	pairs := map[string]string{
		settingS3Enabled:   boolStr(in.Enabled),
		settingS3Endpoint:  in.Endpoint,
		settingS3Bucket:    in.Bucket,
		settingS3Prefix:    in.Prefix,
		settingS3Region:    in.Region,
		settingS3AccessKey: in.AccessKey,
		settingS3PathStyle: boolStr(in.PathStyle),
	}
	// 密钥只在带了新值时才写，避免前端拿掩码值把真密钥覆盖掉
	if in.SecretKey != "" {
		pairs[settingS3SecretKey] = in.SecretKey
	}
	for k, v := range pairs {
		if err := b.set(ctx, k, v); err != nil {
			return err
		}
	}
	return nil
}

// s3Client 按当前配置构造客户端。
//
// Endpoint 允许带 http:// 或 https://，解析出主机与是否 TLS ——
// 因为大多数 S3 客户端只接受裸 host:port，用户却习惯填完整 URL。
func (b *Backup) s3Client(ctx context.Context) (*minio.Client, S3Config, error) {
	cfg := b.S3Config(ctx)
	if cfg.Endpoint == "" {
		return nil, cfg, fmt.Errorf("尚未配置对象存储 Endpoint")
	}
	secret := b.get(ctx, settingS3SecretKey, "")
	if secret == "" {
		return nil, cfg, fmt.Errorf("尚未配置 Secret Key")
	}

	u, err := url.Parse(cfg.Endpoint)
	if err != nil || u.Host == "" {
		return nil, cfg, fmt.Errorf("Endpoint 格式不对: %s", cfg.Endpoint)
	}
	secure := u.Scheme == "https"

	mc, err := minio.New(u.Host, &minio.Options{
		Creds:  credentials.NewStaticV4(cfg.AccessKey, secret, ""),
		Secure: secure,
		Region: cfg.Region,
		// Path-Style：MinIO / oneoss 这类自建服务必须开；
		// AWS 官方端点用虚拟主机风格，关掉即可。
		BucketLookup: bucketLookup(cfg.PathStyle),
	})
	if err != nil {
		return nil, cfg, fmt.Errorf("初始化对象存储客户端失败: %w", err)
	}
	return mc, cfg, nil
}

func bucketLookup(pathStyle bool) minio.BucketLookupType {
	if pathStyle {
		return minio.BucketLookupPath
	}
	return minio.BucketLookupAuto
}

// S3Test 测试连通性：确认桶存在（不存在则创建），并读写一个探针对象。
func (b *Backup) S3Test(ctx context.Context) (string, error) {
	mc, cfg, err := b.s3Client(ctx)
	if err != nil {
		return "", err
	}
	tctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	exists, err := mc.BucketExists(tctx, cfg.Bucket)
	if err != nil {
		return "", fmt.Errorf("连接失败: %w", err)
	}
	created := false
	if !exists {
		if err := mc.MakeBucket(tctx, cfg.Bucket, minio.MakeBucketOptions{Region: cfg.Region}); err != nil {
			return "", fmt.Errorf("桶 %s 不存在且创建失败: %w", cfg.Bucket, err)
		}
		created = true
	}

	// 写一个探针对象再删掉，确认有写权限
	probe := cfg.Prefix + ".probe"
	body := strings.NewReader("medcare-probe")
	if _, err := mc.PutObject(tctx, cfg.Bucket, probe, body, int64(body.Len()), minio.PutObjectOptions{
		ContentType: "text/plain",
		// 关掉 AWS 分块签名（STREAMING-AWS4-HMAC-SHA256-PAYLOAD）。
		// minio-go 默认对已知长度的 PutObject 走分块签名，而部分自建 S3
		// 实现（如 oneoss）不支持，会报 "chunk signature mismatch"。
		// 关掉后走普通 PUT + UNSIGNED-PAYLOAD，兼容性更好。
		DisableContentSha256: true,
	}); err != nil {
		return "", fmt.Errorf("写入测试失败: %w", err)
	}
	_ = mc.RemoveObject(tctx, cfg.Bucket, probe, minio.RemoveObjectOptions{})

	msg := fmt.Sprintf("连接正常，桶 %s 可用", cfg.Bucket)
	if created {
		msg = fmt.Sprintf("连接正常，已创建桶 %s", cfg.Bucket)
	}
	return msg, nil
}

// UploadToS3 把本地备份文件上传到对象存储，返回远端 key。
func (b *Backup) UploadToS3(ctx context.Context, name string) (string, error) {
	local, err := b.Path(name)
	if err != nil {
		return "", err
	}
	mc, cfg, err := b.s3Client(ctx)
	if err != nil {
		return "", err
	}
	st, err := os.Stat(local)
	if err != nil {
		return "", fmt.Errorf("读取备份文件失败: %w", err)
	}
	if st.Size() == 0 {
		return "", fmt.Errorf("备份文件是空的，未上传")
	}

	uctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()

	key := cfg.Prefix + name
	_, err = mc.FPutObject(uctx, cfg.Bucket, key, local, minio.PutObjectOptions{
		ContentType: "application/octet-stream",
		// 与 S3Test 同理：避免分块签名，兼容 oneoss 这类自建实现。
		DisableContentSha256: true,
	})
	if err != nil {
		return "", fmt.Errorf("上传失败: %w", err)
	}
	return key, nil
}

// ListRemote 列出对象存储上的备份。
func (b *Backup) ListRemote(ctx context.Context) ([]RemoteBackup, error) {
	mc, cfg, err := b.s3Client(ctx)
	if err != nil {
		return nil, err
	}
	lctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()

	out := make([]RemoteBackup, 0, 16)
	for obj := range mc.ListObjects(lctx, cfg.Bucket, minio.ListObjectsOptions{
		Prefix:    cfg.Prefix,
		Recursive: true,
	}) {
		if obj.Err != nil {
			return nil, fmt.Errorf("列出远端备份失败: %w", obj.Err)
		}
		name := strings.TrimPrefix(obj.Key, cfg.Prefix)
		if name == "" || strings.HasPrefix(name, ".") {
			continue
		}
		out = append(out, RemoteBackup{
			Key:          obj.Key,
			Name:         name,
			Size:         obj.Size,
			LastModified: obj.LastModified.UTC().Format(time.RFC3339),
		})
	}
	return out, nil
}

// RestoreFromS3 从对象存储下载备份并恢复。
func (b *Backup) RestoreFromS3(ctx context.Context, key string) (string, error) {
	mc, cfg, err := b.s3Client(ctx)
	if err != nil {
		return "", err
	}
	name := filepath.Base(key)
	if name == "" || name == "." || name == "/" {
		return "", fmt.Errorf("远端对象名无效: %s", key)
	}
	// 落到 backups 目录，复用已有的校验与恢复流程
	local := filepath.Join(b.Dir, name)
	if err := os.MkdirAll(b.Dir, 0o700); err != nil {
		return "", fmt.Errorf("创建备份目录失败: %w", err)
	}

	dctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	if err := mc.FGetObject(dctx, cfg.Bucket, key, local, minio.GetObjectOptions{}); err != nil {
		_ = os.Remove(local)
		return "", fmt.Errorf("下载失败: %w", err)
	}

	// 校验通过才真正覆盖数据库（Restore 内部会先验一次）
	if err := b.Restore(ctx, name); err != nil {
		return "", err
	}
	return name, nil
}

// ScheduleConfig 读取定时备份配置。
func (b *Backup) ScheduleConfig(ctx context.Context) ScheduleConfig {
	keep, _ := strconv.Atoi(b.get(ctx, settingSchedKeep, "7"))
	if keep <= 0 || keep > 90 {
		keep = 7
	}
	return ScheduleConfig{
		Enabled:  b.get(ctx, settingSchedEnabled, "0") == "1",
		Time:     b.get(ctx, settingSchedTime, "03:00"),
		Keep:     keep,
		LastRun:  b.get(ctx, settingLastRunDate, ""),
		UploadS3: b.S3Config(ctx).Enabled,
	}
}

// SaveScheduleConfig 保存定时备份配置。
func (b *Backup) SaveScheduleConfig(ctx context.Context, in ScheduleConfig) error {
	if in.Enabled {
		if _, _, err := parseHHMM(in.Time); err != nil {
			return err
		}
	}
	if in.Keep <= 0 {
		in.Keep = 7
	}
	if in.Keep > 90 {
		in.Keep = 90
	}
	for k, v := range map[string]string{
		settingSchedEnabled: boolStr(in.Enabled),
		settingSchedTime:    in.Time,
		settingSchedKeep:    strconv.Itoa(in.Keep),
	} {
		if err := b.set(ctx, k, v); err != nil {
			return err
		}
	}
	return nil
}

// RunScheduled 执行一次定时备份：本地快照 → 可选上传 → 清理旧备份。
func (b *Backup) RunScheduled(ctx context.Context) (*BackupFile, error) {
	f, err := b.Create(ctx)
	if err != nil {
		return nil, err
	}
	cfg := b.ScheduleConfig(ctx)
	if cfg.UploadS3 {
		if _, err := b.UploadToS3(ctx, f.Name); err != nil {
			// 上传失败不回滚本地备份：本地已经存下来了，下次还能补传
			return f, fmt.Errorf("备份已创建，但上传对象存储失败: %w", err)
		}
	}
	b.pruneOld(ctx, cfg.Keep)
	_ = b.set(ctx, settingLastRunDate, clock.Today())
	return f, nil
}

// pruneOld 只保留最近 keep 份本地备份。
func (b *Backup) pruneOld(ctx context.Context, keep int) {
	if keep <= 0 {
		return
	}
	list, err := b.List()
	if err != nil || len(list) <= keep {
		return
	}
	// List 已按时间倒序，保留前 keep 个
	for _, f := range list[keep:] {
		_ = b.Delete(f.Name)
	}
}

// ShouldRunNow 判断此刻是否该跑定时备份。
//
// 调度器每分钟调用一次：比对配置的时间与当前 HH:MM，
// 并用「今天是否已经跑过」防止同一分钟内重复触发。
func (b *Backup) ShouldRunNow(ctx context.Context, now time.Time) bool {
	cfg := b.ScheduleConfig(ctx)
	if !cfg.Enabled {
		return false
	}
	wantH, wantM, err := parseHHMM(cfg.Time)
	if err != nil {
		return false
	}
	if now.Hour() != wantH || now.Minute() != wantM {
		return false
	}
	return cfg.LastRun != now.Format(clock.DateLayout)
}

func parseHHMM(s string) (int, int, error) {
	parts := strings.Split(strings.TrimSpace(s), ":")
	if len(parts) != 2 {
		return 0, 0, fmt.Errorf("时间格式应为 HH:MM")
	}
	h, err1 := strconv.Atoi(parts[0])
	m, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil || h < 0 || h > 23 || m < 0 || m > 59 {
		return 0, 0, fmt.Errorf("时间格式应为 HH:MM（00:00–23:59）")
	}
	return h, m, nil
}

func boolStr(v bool) string {
	if v {
		return "1"
	}
	return "0"
}
