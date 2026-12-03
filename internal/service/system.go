package service

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"

	"medcare/internal/store"
)

// System 系统级维护操作。
type System struct {
	DB       *sql.DB
	DataDir  string
	Channels *store.ChannelStore
}

func NewSystem(db *sql.DB, dataDir string) *System {
	return &System{
		DB:       db,
		DataDir:  dataDir,
		Channels: store.NewChannelStore(db),
	}
}

// 清空顺序：子表在前、父表在后，保证外键始终满足。
//
// 刻意不动的表：
//   - account   账号（非网关模式还要靠它登录，重置密码是另一回事）
//   - setting   会话密钥等系统配置（清了会把所有人踢下线）
//   - schema_version  数据库结构版本
var resetTables = []string{
	"notification_attempt",
	"notification_job",
	"stock_allocation",
	"stock_movement",
	"dose_event",
	"plan_adjustment",
	"prescription_item",
	"prescription",
	"plan",
	"batch",
	"medicine",
	"inbox",
	"operation_log",
	"location",
	"channel",
}

// ResetResult 是重置后的回执。
type ResetResult struct {
	Deleted       map[string]int64 `json:"deleted"`
	Total         int64            `json:"total"`
	ImagesRemoved int              `json:"images_removed"`
	BackupsKept   int              `json:"backups_kept"`
}

// Reset 清空全部业务数据，回到「刚装好、还没录任何东西」的状态。
//
// 保留账号与系统配置：网关模式下账号由飞牛提供，非网关模式下清了账号
// 用户就再也登不进来（初始密码只在首次启动生成一次）。
//
// 备份文件保留 —— 重置是「重新开始」，不是「销毁证据」，
// 万一点错了还能从备份恢复。
func (s *System) Reset(ctx context.Context) (*ResetResult, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("开启事务失败: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	res := &ResetResult{Deleted: make(map[string]int64, len(resetTables))}
	for _, t := range resetTables {
		r, err := tx.ExecContext(ctx, `DELETE FROM `+t)
		if err != nil {
			return nil, fmt.Errorf("清空表 %s 失败: %w", t, err)
		}
		n, _ := r.RowsAffected()
		res.Deleted[t] = n
		res.Total += n
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("提交事务失败: %w", err)
	}

	// 图片另存于文件系统，SQL 删不掉，单独清
	imgDir := filepath.Join(s.DataDir, "images", "medicines")
	if entries, err := os.ReadDir(imgDir); err == nil {
		for _, e := range entries {
			if !e.IsDir() {
				if os.Remove(filepath.Join(imgDir, e.Name())) == nil {
					res.ImagesRemoved++
				}
			}
		}
	}

	// 站内渠道是兜底通道，重置后要补回来，否则提醒全哑
	if _, err := s.Channels.EnsureInApp(ctx); err != nil {
		return res, fmt.Errorf("重建站内渠道失败: %w", err)
	}

	// 备份目录保留，只数一下方便回执里说明
	if entries, err := os.ReadDir(filepath.Join(s.DataDir, "backups")); err == nil {
		for _, e := range entries {
			if !e.IsDir() {
				res.BackupsKept++
			}
		}
	}

	return res, nil
}
