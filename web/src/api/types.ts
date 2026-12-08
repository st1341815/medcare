// 与后端 DTO 一一对应。后端改字段名，这里必须同步。

export type EventStatus = 'pending' | 'done' | 'skipped' | 'missed'

export interface Medicine {
  id: number
  name: string
  generic_name: string
  spec: string
  form: string
  route: string
  category: string
  manufacturer: string
  image_path: string
  has_image: boolean
  unit: string
  per_pack_qty: number
  stock_quantity: number
  low_stock_threshold: number
  expiry_warn_days: number
  note: string
  archived: boolean
  low_stock: boolean
  created_at: string
  updated_at: string
}

export interface Batch {
  id: number
  medicine_id: number
  batch_no: string
  quantity_remaining: number
  expiry_date: string
  supplier: string
  source: string
  expired: boolean
  expiring_soon: boolean
  created_at: string
}

export interface StockMovement {
  id: number
  medicine_id: number
  batch_id: number | null
  event_id: number | null
  type: 'in' | 'out' | 'adjust' | 'stocktake' | 'discard'
  quantity_delta: number
  quantity_after: number
  reason: string
  entry_source: string
  created_at: string
}

export interface DoseEvent {
  id: number
  plan_id: number
  medicine_id: number
  dose_amount: number
  local_date: string
  scheduled_at: string
  status: EventStatus
  was_missed: boolean
  completed_at: string
  actual_amount: number | null
  actual_unit: string
  note: string
  version: number
  slot: string
}

export interface DashboardItem extends DoseEvent {
  medicine_name: string
  medicine_spec: string
  medicine_unit: string
  stock_quantity: number
  low_stock: boolean
  overdue: boolean
  overdue_minutes: number
}

export interface DashboardGroup {
  slot: string
  label: string
  items: DashboardItem[]
}

export interface Dashboard {
  date: string
  now: string
  counts: Record<string, number>
  items: DashboardItem[]
  groups: DashboardGroup[]
}

export interface CalendarDay {
  date: string
  total: number
  done: number
  missed: number
  pending: number
  skipped: number
  /** 完成但剂量不足的次数 */
  partial: number
  completion_rate: number
}

export interface Location {
  id: number
  name: string
  kind: string
  address: string
  archived: boolean
}

export interface Plan {
  id: number
  medicine_id: number
  title: string
  dose_amount: number
  dose_unit: string
  type: string
  frequency_type: string
  interval_days: number
  interval_hours: number
  weekdays: number[]
  times: string[]
  anchor_date: string
  start_date: string
  end_date: string
  status: string
  notifications_enabled: boolean
  note: string
  created_at: string
}

export interface PrescriptionItem {
  id: number
  medicine_id: number
  medicine_name: string
  dose_amount: number
  dose_unit: string
  type: string
  frequency_type: string
  interval_days: number
  interval_hours: number
  weekdays: number[]
  times: string[]
  note: string
}

export interface Prescription {
  id: number
  title: string
  hospital: string
  department: string
  doctor: string
  diagnosis: string
  start_date: string
  end_date: string
  /** active | voided | expired */
  status: string
  voided_at: string
  note: string
  created_at: string
  items: PrescriptionItem[]
}

export interface Channel {
  id: number
  type: 'inapp' | 'smtp' | 'dingtalk' | 'feishu' | 'webhook'
  name: string
  enabled: boolean
  has_config: boolean
  builtin: boolean
}

export interface InboxMessage {
  id: number
  kind: string
  title: string
  body: string
  read: boolean
  created_at: string
}

export interface StatsOverview {
  from: string
  to: string
  total: number
  done: number
  missed: number
  skipped: number
  pending: number
  missed_ever: number
  on_time: number
  completion_rate: number
  on_time_rate: number
  missed_days: number
  clean_streak_days: number
  definitions: Record<string, string>
}

export interface BackupFile {
  name: string
  size: number
  created_at: string
}

export interface DeliveryRecord {
  id: number
  kind: string
  event_id: number | null
  channel_id: number
  status: string
  attempts: number
  run_at: string
  last_error: string
  created_at: string
}

export interface ListResponse<T> {
  items: T[]
  total: number
}

/** App 接入密钥（安卓客户端用）。明文加密存在服务端，可再次查看。 */
export interface AppKeyItem {
  id: number
  name: string
  prefix: string
  created_at: string
  /** 首次接入时间；从未使用为空 */
  first_used_at: string
  /** 最近接入时间 */
  last_used_at: string
  /** 累计接入次数 */
  access_count: number
  last_ip: string
  last_ua: string
  /** 客户端自报的设备名，如「Pixel 7 · Android 14」 */
  last_client: string
  /** false 表示旧版密钥，没存可查看的副本 */
  has_plain: boolean
  revoked: boolean
  revoked_at: string
}

/** 操作日志。summary 由后端把 entity_id 翻译成中文描述后回传。 */
export interface OpLogItem {
  id: number
  entity: string
  entity_label: string
  entity_id: number
  action: string
  action_label: string
  summary: string
  detail: string
  created_at: string
}

/** 偏好开关。后端只接受白名单键，未知键返回 400。 */
export interface Prefs {
  /** 允许补录历史漏记（默认关闭，避免误操作改到已结算的日期） */
  backfill_enabled: boolean
}
