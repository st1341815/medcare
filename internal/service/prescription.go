package service

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"medcare/internal/clock"
	"medcare/internal/domain"
	"medcare/internal/model"
	"medcare/internal/notify"
	"medcare/internal/store"
)

// Prescription 处方服务。
//
// 处方只有「新增」和「作废」两种用户操作：不提供编辑（改内容请作废后重开），
// 也不提供删除（历史要留）。疗程到期由 CheckExpired 每天自动收尾。
type Prescription struct {
	DB           *sql.DB
	Prescriptions *store.PrescriptionStore
	Plans        *store.PlanStore
	Events       *store.EventStore
	Jobs         *store.JobStore
	Medicines    *store.MedicineStore
	Channels     *store.ChannelStore
	Dispatcher   *notify.Dispatcher
}

func NewPrescription(db *sql.DB, dispatcher *notify.Dispatcher) *Prescription {
	return &Prescription{
		DB:            db,
		Prescriptions: store.NewPrescriptionStore(db),
		Plans:         store.NewPlanStore(db),
		Events:        store.NewEventStore(db),
		Jobs:          store.NewJobStore(db),
		Medicines:     store.NewMedicineStore(db),
		Channels:      store.NewChannelStore(db),
		Dispatcher:    dispatcher,
	}
}

// PrescriptionItemInput 处方里的一种药。
type PrescriptionItemInput struct {
	MedicineID    int64
	DoseAmount    float64
	DoseUnit      string
	Type          string
	FrequencyType string
	IntervalDays  int
	IntervalHours int
	Weekdays      []int
	Times         []string
	Note          string
}

// PrescriptionInput 新建处方的输入。
type PrescriptionInput struct {
	Title      string
	Hospital   string
	Department string
	Doctor     string
	Diagnosis  string
	StartDate  string
	EndDate    string
	Note       string
	Items      []PrescriptionItemInput
}

// Create 开处方：写处方 + 处方项，并为每种药生成一条用药计划与未来 30 天的待办。
func (s *Prescription) Create(ctx context.Context, in PrescriptionInput) (*model.Prescription, int, error) {
	if len(in.Items) == 0 {
		return nil, 0, fmt.Errorf("处方里至少要有一种药")
	}

	today := clock.Today()
	startDate := strings.TrimSpace(in.StartDate)
	if startDate == "" {
		startDate = today
	}
	if _, err := clock.ParseDate(startDate); err != nil {
		return nil, 0, fmt.Errorf("开始日期格式应为 YYYY-MM-DD")
	}
	endDate := strings.TrimSpace(in.EndDate)
	if endDate != "" {
		if _, err := clock.ParseDate(endDate); err != nil {
			return nil, 0, fmt.Errorf("结束日期格式应为 YYYY-MM-DD")
		}
		if endDate < startDate {
			return nil, 0, fmt.Errorf("结束日期不能早于开始日期")
		}
	}
	title := strings.TrimSpace(in.Title)
	if title == "" {
		title = startDate + " 处方"
	}

	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, 0, fmt.Errorf("开启事务失败: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	p := &model.Prescription{
		Title:      title,
		Hospital:   strings.TrimSpace(in.Hospital),
		Department: strings.TrimSpace(in.Department),
		Doctor:     strings.TrimSpace(in.Doctor),
		Diagnosis:  strings.TrimSpace(in.Diagnosis),
		StartDate:  startDate,
		EndDate:    endDate,
		Status:     model.PrescriptionActive,
		Note:       strings.TrimSpace(in.Note),
	}
	if err := s.Prescriptions.Create(ctx, tx, p); err != nil {
		return nil, 0, err
	}

	createdEvents := 0
	for _, it := range in.Items {
		med, err := s.Medicines.Get(ctx, tx, it.MedicineID)
		if err != nil {
			return nil, 0, fmt.Errorf("处方里的药品不存在: %w", err)
		}
		if it.DoseAmount <= 0 {
			return nil, 0, fmt.Errorf("%s 的剂量必须大于 0", med.Name)
		}
		freq := it.FrequencyType
		if freq == "" {
			freq = model.FreqDaily
		}
		unit := it.DoseUnit
		if unit == "" {
			unit = med.Unit
		}

		pi := &model.PrescriptionItem{
			PrescriptionID: p.ID,
			MedicineID:     med.ID,
			DoseAmount:     it.DoseAmount,
			DoseUnit:       unit,
			Type:           orDefaultService(it.Type, "oral"),
			FrequencyType:  freq,
			IntervalDays:   it.IntervalDays,
			IntervalHours:  it.IntervalHours,
			Weekdays:       it.Weekdays,
			Times:          it.Times,
			Note:           strings.TrimSpace(it.Note),
		}
		if err := s.Prescriptions.CreateItem(ctx, tx, pi); err != nil {
			return nil, 0, err
		}
		p.Items = append(p.Items, *pi)

		plan := &model.Plan{
			MedicineID:           med.ID,
			PrescriptionID:       &p.ID,
			Title:                title + " · " + med.Name,
			DoseAmount:           it.DoseAmount,
			DoseUnit:             unit,
			Type:                 pi.Type,
			FrequencyType:        freq,
			IntervalDays:         it.IntervalDays,
			IntervalHours:        it.IntervalHours,
			Weekdays:             it.Weekdays,
			Times:                it.Times,
			StartDate:            startDate,
			EndDate:              endDate,
			Status:               model.PlanActive,
			NotificationsEnabled: true,
			Note:                 pi.Note,
		}
		// 每 N 小时的处方没有「时间点」，用开始日 08:00 作为锚点
		if freq == model.FreqIntervalHours && plan.StartAt == nil {
			if t, err := clock.AtLocal(startDate, "08:00"); err == nil {
				plan.StartAt = &t
			}
		}
		if err := s.Plans.Create(ctx, tx, plan); err != nil {
			return nil, 0, err
		}

		n, err := s.ensureEventsForPlan(ctx, tx, *plan, startDate, addDaysOr(today, 30))
		if err != nil {
			return nil, 0, err
		}
		createdEvents += n
	}

	if err := store.Log(ctx, tx, "prescription", p.ID, "create",
		fmt.Sprintf(`{"title":%q,"items":%d}`, p.Title, len(p.Items))); err != nil {
		return nil, 0, err
	}
	if err := tx.Commit(); err != nil {
		return nil, 0, fmt.Errorf("提交事务失败: %w", err)
	}
	return p, createdEvents, nil
}

// Void 作废处方：结束关联计划、清掉未来待办、取消未发通知。
//
// 作废后处方不再运行，也不能再作废第二次。
func (s *Prescription) Void(ctx context.Context, id int64) (*model.Prescription, int, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, 0, fmt.Errorf("开启事务失败: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	p, err := s.Prescriptions.Get(ctx, tx, id)
	if err != nil {
		return nil, 0, err
	}
	if p.Status != model.PrescriptionActive {
		return nil, 0, fmt.Errorf("该处方当前状态是「%s」，只有进行中的处方可以作废", statusText(p.Status))
	}

	ended, err := s.closePlans(ctx, tx, id)
	if err != nil {
		return nil, 0, err
	}
	if err := s.Prescriptions.SetStatus(ctx, tx, id, model.PrescriptionVoided, true); err != nil {
		return nil, 0, err
	}
	if err := store.Log(ctx, tx, "prescription", id, "void",
		fmt.Sprintf(`{"title":%q,"plans":%d}`, p.Title, ended)); err != nil {
		return nil, 0, err
	}
	if err := tx.Commit(); err != nil {
		return nil, 0, fmt.Errorf("提交事务失败: %w", err)
	}

	// 重新读一次：作废时间由数据库写入，内存对象要刷新后才准确
	if updated, err := s.Prescriptions.Get(ctx, nil, id); err == nil {
		return updated, ended, nil
	}
	p.Status = model.PrescriptionVoided
	return p, ended, nil
}

// CheckExpired 每天跑一次：把疗程已结束的处方收尾，并推送一次通知。
//
// 「过期」的判定是 end_date 早于今天（北京时间）。今天到期的处方要等到明天
// 0 点之后才算结束 —— 否则最后一天的药还没吃就被停掉了。
func (s *Prescription) CheckExpired(ctx context.Context) (int, int, error) {
	today := clock.Today()
	due, err := s.Prescriptions.ListExpiredDue(ctx, nil, today)
	if err != nil {
		return 0, 0, err
	}

	handled, notified := 0, 0
	for _, p := range due {
		tx, err := s.DB.BeginTx(ctx, nil)
		if err != nil {
			return handled, notified, err
		}
		if _, err := s.closePlans(ctx, tx, p.ID); err != nil {
			_ = tx.Rollback()
			return handled, notified, err
		}
		if err := s.Prescriptions.SetStatus(ctx, tx, p.ID, model.PrescriptionExpired, false); err != nil {
			_ = tx.Rollback()
			return handled, notified, err
		}
		if err := store.Log(ctx, tx, "prescription", p.ID, "expire",
			fmt.Sprintf(`{"title":%q,"end_date":%q}`, p.Title, p.EndDate)); err != nil {
			_ = tx.Rollback()
			return handled, notified, err
		}
		if err := tx.Commit(); err != nil {
			return handled, notified, fmt.Errorf("提交事务失败: %w", err)
		}
		handled++

		// 通知在事务外发：网络 IO 不能占着数据库连接
		if p.NotifiedAt == nil {
			if err := s.notifyExpired(ctx, p); err == nil {
				_ = s.Prescriptions.MarkNotified(ctx, nil, p.ID)
				notified++
			}
		}
	}
	return handled, notified, nil
}

// closePlans 结束某处方生成的全部计划，并清理它们今天及以后的待办与通知。
func (s *Prescription) closePlans(ctx context.Context, tx *sql.Tx, prescriptionID int64) (int, error) {
	plans, err := s.Plans.ListByPrescription(ctx, tx, prescriptionID)
	if err != nil {
		return 0, err
	}
	today := clock.Today()
	for _, p := range plans {
		if _, err := s.Jobs.CancelFutureJobsByPlan(ctx, tx, p.ID, today); err != nil {
			return 0, err
		}
		if _, err := s.Events.DeleteFuturePending(ctx, tx, p.ID, today); err != nil {
			return 0, err
		}
		if err := s.Plans.SetStatus(ctx, tx, p.ID, model.PlanEnded); err != nil {
			return 0, err
		}
	}
	return len(plans), nil
}

// notifyExpired 给所有启用的渠道推一次「处方疗程结束」。
func (s *Prescription) notifyExpired(ctx context.Context, p model.Prescription) error {
	if s.Dispatcher == nil {
		return nil
	}
	channels, err := s.Channels.List(ctx, nil, true)
	if err != nil || len(channels) == 0 {
		return err
	}
	detailMsg := notify.Message{
		Title: "处方疗程结束",
		Body: fmt.Sprintf(
			"处方「%s」已于 %s 结束疗程（共 %d 种药）。\n如需继续用药，请重新开具处方。",
			p.Title, p.EndDate, len(p.Items)),
		Kind: "prescription_expired",
	}
	// 外发渠道不能出现处方名与药品数量：处方名常常直接包含病名或药名。
	externalMsg := notify.Message{
		Title: "一项安排已结束",
		Body: fmt.Sprintf(
			"有一项长期安排已于 %s 到期。详情请在应用内查看。", p.EndDate),
		Kind: "prescription_expired",
	}

	var firstErr error
	for _, ch := range channels {
		msg := externalMsg
		if notify.RevealDetail(ch.Type) {
			msg = detailMsg
		}
		if err := s.Dispatcher.Send(ctx, ch, msg); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

// ensureEventsForPlan 为单条计划展开待办事件。
func (s *Prescription) ensureEventsForPlan(ctx context.Context, tx *sql.Tx, p model.Plan, from, to string) (int, error) {
	times, err := domain.ExpandPlan(ExpandInputOf(p), from, to)
	if err != nil {
		return 0, fmt.Errorf("处方计划无法排出用药时间: %w", err)
	}
	created := 0
	for _, t := range times {
		ev := &model.DoseEvent{
			PlanID:      p.ID,
			MedicineID:  p.MedicineID,
			DoseAmount:  p.DoseAmount,
			LocalDate:   clock.LocalDate(t),
			ScheduledAt: t,
		}
		ok, err := s.Events.CreatePending(ctx, tx, ev)
		if err != nil {
			return created, err
		}
		if ok {
			created++
		}
	}
	return created, nil
}

func (s *Prescription) List(ctx context.Context, status string) ([]model.Prescription, error) {
	return s.Prescriptions.List(ctx, nil, status, 0)
}

func (s *Prescription) Get(ctx context.Context, id int64) (*model.Prescription, error) {
	return s.Prescriptions.Get(ctx, nil, id)
}

func statusText(s string) string {
	switch s {
	case model.PrescriptionActive:
		return "进行中"
	case model.PrescriptionVoided:
		return "已作废"
	case model.PrescriptionExpired:
		return "疗程结束"
	default:
		return s
	}
}

func orDefaultService(v, def string) string {
	if strings.TrimSpace(v) == "" {
		return def
	}
	return v
}

func addDaysOr(date string, n int) string {
	out, err := clock.AddDays(date, n)
	if err != nil {
		return date
	}
	return out
}
