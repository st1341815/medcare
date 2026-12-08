import { api, upload, withBase } from './request'
import type {
  AppKeyItem,
  BackupFile,
  CalendarDay,
  Channel,
  Dashboard,
  DeliveryRecord,
  DoseEvent,
  InboxMessage,
  ListResponse,
  Location,
  Medicine,
  OpLogItem,
  Plan,
  Prefs,
  Prescription,
  StatsOverview,
  StockMovement,
  Batch,
} from './types'

// ── 认证 ─────────────────────────────────────────────
export interface MeResponse {
  username: string
  must_change_password: boolean
  /** true 表示身份来自飞牛网关，应用不需要自己的密码 */
  fnos?: boolean
}

export const authApi = {
  me: () => api.get<MeResponse>('/api/auth/me'),
  login: (username: string, password: string) =>
    api.post<MeResponse>('/api/auth/login', { username, password }),
  logout: () => api.post<{ ok: boolean }>('/api/auth/logout'),
  changePassword: (oldPassword: string, newPassword: string) =>
    api.post<{ ok: boolean }>('/api/auth/password', {
      old_password: oldPassword,
      new_password: newPassword,
    }),
}

// ── 看板 / 日历 ──────────────────────────────────────
export const dashboardApi = {
  get: (date?: string) =>
    api.get<Dashboard>(`/api/dashboard${date ? `?date=${encodeURIComponent(date)}` : ''}`),
  calendar: (from: string, to: string) =>
    api.get<{ from: string; to: string; days: CalendarDay[] }>(
      `/api/calendar?from=${from}&to=${to}`,
    ),
}

// ── 事件 ─────────────────────────────────────────────
export interface CompleteBody {
  version?: number
  deduct_stock?: boolean
  allow_shortage?: boolean
  note?: string
  amount?: number
  unit?: string
}

export const eventApi = {
  list: (date?: string) =>
    api.get<{ items: DoseEvent[]; total: number; date: string }>(
      `/api/events${date ? `?date=${encodeURIComponent(date)}` : ''}`,
    ),
  complete: (id: number, body: CompleteBody = {}) =>
    api.post<{ event: DoseEvent; changed: boolean }>(`/api/events/${id}/complete`, body),
  undo: (id: number) => api.post<DoseEvent>(`/api/events/${id}/undo`),
  skip: (id: number, reason = '') => api.post<DoseEvent>(`/api/events/${id}/skip`, { reason }),
  miss: (id: number) => api.post<DoseEvent>(`/api/events/${id}/miss`),
  snooze: (id: number, minutes: number) =>
    api.post<DoseEvent>(`/api/events/${id}/snooze`, { minutes }),
}

// ── 药品与库存 ───────────────────────────────────────
export interface MedicineInput {
  name: string
  generic_name?: string
  spec?: string
  form?: string
  route?: string
  category?: string
  manufacturer?: string
  unit?: string
  per_pack_qty?: number
  low_stock_threshold?: number
  expiry_warn_days?: number
  note?: string
}

export interface StockInInput {
  packs?: number
  per_pack?: number
  quantity?: number
  batch_no?: string
  expiry_date?: string
  supplier?: string
  source?: string
  reason?: string
}

export const medicineApi = {
  list: (params: { keyword?: string; category?: string; include_archived?: boolean; low_stock?: boolean } = {}) => {
    const q = new URLSearchParams()
    if (params.keyword) q.set('keyword', params.keyword)
    if (params.category) q.set('category', params.category)
    if (params.include_archived) q.set('include_archived', '1')
    if (params.low_stock) q.set('low_stock', '1')
    const qs = q.toString()
    return api.get<ListResponse<Medicine>>(`/api/medicines${qs ? `?${qs}` : ''}`)
  },
  get: (id: number) => api.get<{ medicine: Medicine; batches: Batch[] }>(`/api/medicines/${id}`),
  create: (input: MedicineInput) => api.post<Medicine>('/api/medicines', input),
  update: (id: number, input: MedicineInput) => api.put<Medicine>(`/api/medicines/${id}`, input),
  archive: (id: number) => api.del<{ ok: boolean }>(`/api/medicines/${id}`),
  restore: (id: number) => api.post<{ ok: boolean }>(`/api/medicines/${id}/restore`),
  batches: (id: number) => api.get<ListResponse<Batch>>(`/api/medicines/${id}/batches`),
  movements: (id: number, limit = 100) =>
    api.get<ListResponse<StockMovement>>(`/api/medicines/${id}/movements?limit=${limit}`),
  stockIn: (id: number, input: StockInInput) =>
    api.post<{ batch: Batch; stock_quantity: number }>(`/api/medicines/${id}/stock-in`, input),
  stockOut: (id: number, quantity: number, reason = '', allowShortage = false) =>
    api.post<{ stock_quantity: number }>(`/api/medicines/${id}/stock-out`, {
      quantity,
      reason,
      allow_shortage: allowShortage,
    }),
  adjust: (id: number, quantity: number, reason = '') =>
    api.post<{ stock_quantity: number }>(`/api/medicines/${id}/adjust`, { quantity, reason }),
  stocktake: (id: number, items: { batch_id: number; actual_qty: number }[], reason = '') =>
    api.post<{ stock_quantity: number }>(`/api/medicines/${id}/stocktake`, { items, reason }),
  updateBatch: (medicineId: number, batchId: number, input: { batch_no: string; expiry_date: string; supplier: string; quantity?: number }) =>
    api.put<{ batch: Batch; stock_quantity: number }>(`/api/medicines/${medicineId}/batches/${batchId}`, input),
  deleteBatch: (medicineId: number, batchId: number) =>
    api.del<{ ok: boolean; stock_quantity: number }>(`/api/medicines/${medicineId}/batches/${batchId}`),
  deleteMovement: (medicineId: number, movementId: number) =>
    api.del<{ ok: boolean }>(`/api/medicines/${medicineId}/movements/${movementId}`),
  /** 拍照识别：返回提取到的字段（不落库，由用户核对后再保存） */
  ocr: (file: File) =>
    upload<{
      extracted: {
        name: string
        spec: string
        manufacturer: string
        expiry_date: string
        per_pack_qty: number
        unit: string
        raw: string[]
      }
      engine: string
      line_count: number
    }>('/api/medicines/ocr', file),
  uploadImage: (id: number, file: File) => upload<Medicine>(`/api/medicines/${id}/image`, file),
  deleteImage: (id: number) => api.del<{ ok: boolean }>(`/api/medicines/${id}/image`),
}

/**
 * 药品图片地址。
 *
 * 必须走 withBase：飞牛网关下应用挂在 /app/medcare-lite/ 前缀里，
 * 直接写 /api/... 会打到网关根路径 → 404 → 图片显示成破图。
 * 带 v=updated_at 破缓存：换图后 updated_at 会变。
 */
export function medicineImageUrl(id: number, updatedAt: string) {
  const v = encodeURIComponent(updatedAt || '')
  return withBase(`/api/medicines/${id}/image${v ? `?v=${v}` : ''}`)
}

// ── 地点 ─────────────────────────────────────────────
export interface LocationInput {
  name: string
  kind: string
  address: string
}

export const locationApi = {
  list: (includeArchived = false) =>
    api.get<ListResponse<Location>>(`/api/locations${includeArchived ? '?include_archived=1' : ''}`),
  create: (input: LocationInput) => api.post<Location>('/api/locations', input),
  update: (id: number, input: LocationInput) => api.put<Location>(`/api/locations/${id}`, input),
  archive: (id: number) => api.del<{ ok: boolean }>(`/api/locations/${id}`),
  restore: (id: number) => api.post<{ ok: boolean }>(`/api/locations/${id}/restore`),
}

// ── 计划 ─────────────────────────────────────────────
export interface PlanInput {
  medicine_id: number
  title?: string
  dose_amount?: number
  dose_unit?: string
  type?: string
  frequency_type?: string
  interval_days?: number
  interval_hours?: number
  weekdays?: number[]
  times?: string[]
  anchor_date?: string
  start_date?: string
  end_date?: string
  notifications_enabled?: boolean
  note?: string
}

export const planApi = {
  list: () => api.get<ListResponse<Plan>>('/api/plans'),
  get: (id: number) => api.get<Plan>(`/api/plans/${id}`),
  create: (input: PlanInput) => api.post<Plan>('/api/plans', input),
  update: (id: number, input: PlanInput & { reason?: string }) =>
    api.put<{ plan: Plan; removed_events: number; created_events: number }>(
      `/api/plans/${id}`,
      input,
    ),
  preview: (id: number, days = 7) =>
    api.get<{ days: number; count: number; times: { at: string; date: string; time: string }[] }>(
      `/api/plans/${id}/preview?days=${days}`,
    ),
  pause: (id: number) => api.post<Plan>(`/api/plans/${id}/pause`),
  resume: (id: number) => api.post<Plan>(`/api/plans/${id}/resume`),
  end: (id: number) => api.post<Plan>(`/api/plans/${id}/end`),
}

// ── 处方 ─────────────────────────────────────────────
export interface PrescriptionItemInput {
  medicine_id: number
  dose_amount: number
  dose_unit?: string
  type?: string
  frequency_type?: string
  interval_days?: number
  interval_hours?: number
  weekdays?: number[]
  times: string[]
  note?: string
}

export interface PrescriptionInput {
  title?: string
  hospital?: string
  department?: string
  doctor?: string
  diagnosis?: string
  start_date?: string
  end_date?: string
  note?: string
  items: PrescriptionItemInput[]
}

export const prescriptionApi = {
  list: (status?: string) =>
    api.get<ListResponse<Prescription>>(`/api/prescriptions${status ? `?status=${status}` : ''}`),
  get: (id: number) => api.get<Prescription>(`/api/prescriptions/${id}`),
  create: (input: PrescriptionInput) =>
    api.post<{ prescription: Prescription; created_events: number }>('/api/prescriptions', input),
  /** 处方笺拍照识别：返回抬头 + 药品行（含匹配到的药品档案 id） */
  ocr: (file: File) =>
    upload<{
      prescription: { hospital: string; department: string; doctor: string; diagnosis: string; date: string }
      items: {
        name: string
        spec: string
        dose_amount: number
        dose_unit: string
        frequency_text: string
        times: string[]
        days: number
        route: string
        matched_medicine_id: number
        matched_medicine_name: string
      }[]
      engine: string
      line_count: number
    }>('/api/prescriptions/ocr', file),
  // 处方只有「作废」，没有编辑与删除
  void: (id: number) =>
    api.post<{ prescription: Prescription; ended_plans: number }>(`/api/prescriptions/${id}/void`),
}

// ── 通知 ─────────────────────────────────────────────
export interface ChannelInput {
  type: string
  name: string
  enabled: boolean
  config: Record<string, unknown>
}

export const channelApi = {
  list: () => api.get<ListResponse<Channel>>('/api/channels'),
  create: (input: ChannelInput) => api.post<Channel>('/api/channels', input),
  update: (id: number, input: ChannelInput) => api.put<Channel>(`/api/channels/${id}`, input),
  remove: (id: number) => api.del<{ ok: boolean }>(`/api/channels/${id}`),
  test: (id: number) => api.post<{ ok: boolean; message: string }>(`/api/channels/${id}/test`),
  deliveries: (limit = 50) =>
    api.get<ListResponse<DeliveryRecord>>(`/api/deliveries?limit=${limit}`),
}

export const inboxApi = {
  list: (unreadOnly = false, limit = 50) =>
    api.get<{ items: InboxMessage[]; total: number; unread: number }>(
      `/api/inbox?limit=${limit}${unreadOnly ? '&unread=1' : ''}`,
    ),
  unreadCount: () => api.get<{ unread: number }>('/api/inbox/unread-count'),
  read: (id: number) => api.post<{ ok: boolean }>(`/api/inbox/${id}/read`),
  readAll: () => api.post<{ ok: boolean; updated: number }>('/api/inbox/read-all'),
}

// ── 统计 ─────────────────────────────────────────────
export const statsApi = {
  overview: (from?: string, to?: string) => {
    const q = new URLSearchParams()
    if (from) q.set('from', from)
    if (to) q.set('to', to)
    const qs = q.toString()
    return api.get<StatsOverview>(`/api/stats/overview${qs ? `?${qs}` : ''}`)
  },
  trend: (from?: string, to?: string) => {
    const q = new URLSearchParams()
    if (from) q.set('from', from)
    if (to) q.set('to', to)
    const qs = q.toString()
    return api.get<{ from: string; to: string; points: { date: string; total: number; done: number; missed: number; rate: number }[] }>(
      `/api/stats/trend${qs ? `?${qs}` : ''}`,
    )
  },
  breakdown: (from?: string, to?: string) => {
    const q = new URLSearchParams()
    if (from) q.set('from', from)
    if (to) q.set('to', to)
    const qs = q.toString()
    return api.get<{
      by_medicine: { key: string; label: string; total: number; done: number; missed: number; skipped: number; rate: number }[]
      by_slot: { key: string; label: string; total: number; done: number; missed: number; skipped: number; rate: number }[]
      by_weekday: { key: string; label: string; total: number; done: number; missed: number; skipped: number; rate: number }[]
    }>(`/api/stats/breakdown${qs ? `?${qs}` : ''}`)
  },
  stock: () =>
    api.get<{
      total_medicines: number
      total_batches: number
      low_stock: { medicine_id: number; name: string; stock: number; threshold: number }[]
      expiring: {
        medicine_id: number
        medicine_name: string
        batch_id: number
        batch_no: string
        expiry_date: string
        quantity: number
        days_left: number
        expired: boolean
      }[]
      expired_batches: number
    }>('/api/stats/stock'),
}

// ── 备份与日志 ───────────────────────────────────────
export const backupApi = {
  list: () => api.get<ListResponse<BackupFile>>('/api/backups'),
  create: () => api.post<BackupFile>('/api/backups'),
  remove: (name: string) => api.del<{ ok: boolean }>(`/api/backups/${encodeURIComponent(name)}`),
  restore: (name: string) =>
    api.post<{ ok: boolean; message: string; relogin: boolean }>(
      `/api/backups/${encodeURIComponent(name)}/restore`,
    ),
}

// ── 备份（对象存储 / 定时）────────────────────────────
export interface S3Config {
  enabled: boolean
  endpoint: string
  bucket: string
  prefix: string
  region: string
  access_key: string
  /** 读出来永远是空串；留空保存表示「沿用已存的密钥」 */
  secret_key: string
  path_style: boolean
  has_secret: boolean
}

export interface RemoteBackup {
  key: string
  name: string
  size: number
  last_modified: string
}

export interface BackupSchedule {
  enabled: boolean
  time: string
  keep: number
  last_run: string
  upload_s3: boolean
}

export const backupS3Api = {
  getConfig: () => api.get<S3Config>('/api/backups/s3/config'),
  saveConfig: (cfg: S3Config) => api.put<{ ok: boolean; config: S3Config }>('/api/backups/s3/config', cfg),
  test: () => api.post<{ ok: boolean; message: string }>('/api/backups/s3/test'),
  listRemote: () => api.get<{ items: RemoteBackup[]; total: number }>('/api/backups/s3/list'),
  upload: (name: string) => api.post<{ ok: boolean; key: string }>('/api/backups/s3/upload', { name }),
  restoreFromS3: (key: string) =>
    api.post<{ ok: boolean; name: string; message: string }>('/api/backups/s3/restore', { key }),
  getSchedule: () => api.get<BackupSchedule>('/api/backups/schedule'),
  saveSchedule: (cfg: BackupSchedule) =>
    api.put<{ ok: boolean; config: BackupSchedule }>('/api/backups/schedule', cfg),
  runNow: () => api.post<{ ok: boolean; file: { name: string; size: number } }>('/api/backups/run'),
}

export const systemApi = {
  /** 重置所有业务数据；confirm 必须与后端固定文字一致 */
  reset: (confirm: string) =>
    api.post<{
      ok: boolean
      total: number
      images_removed: number
      backups_kept: number
      message: string
    }>('/api/system/reset', { confirm }),
}

// ── App 接入密钥 ─────────────────────────────────────
// 安卓客户端拿这里的 key 去服务端换短期 token；明文只在生成时返回一次。
export const appKeyApi = {
  list: (includeRevoked = false) =>
    api.get<{ ok: boolean; items: AppKeyItem[] }>(
      `/api/app-keys${includeRevoked ? '?include_revoked=1' : ''}`,
    ),
  create: (name: string) =>
    api.post<{
      ok: boolean
      id: number
      name: string
      prefix: string
      /** 明文，只此一次 */
      key: string
      created_at: string
      warning: string
    }>('/api/app-keys', { name }),
  /** 查看完整密钥（服务端解密后返回，会记一条操作日志） */
  reveal: (id: number) => api.get<{ ok: boolean; key: string }>(`/api/app-keys/${id}/reveal`),
  /** 重命名，用于区分不同设备 */
  rename: (id: number, name: string) =>
    api.put<{ ok: boolean; name: string }>(`/api/app-keys/${id}`, { name }),
  revoke: (id: number) => api.del<{ ok: boolean; message: string }>(`/api/app-keys/${id}`),
}

export const logApi = {
  /** 分页查询操作日志；from/to 用 RFC3339（UTC） */
  list: (
    params: {
      entity?: string
      action?: string
      from?: string
      to?: string
      keyword?: string
      limit?: number
      offset?: number
    } = {},
  ) => {
    const q = new URLSearchParams()
    if (params.entity) q.set('entity', params.entity)
    if (params.action) q.set('action', params.action)
    if (params.from) q.set('from', params.from)
    if (params.to) q.set('to', params.to)
    if (params.keyword) q.set('keyword', params.keyword)
    if (params.limit) q.set('limit', String(params.limit))
    if (params.offset) q.set('offset', String(params.offset))
    const qs = q.toString()
    return api.get<{ items: OpLogItem[]; total: number; limit: number; offset: number }>(
      `/api/logs${qs ? `?${qs}` : ''}`,
    )
  },
  /** 筛选下拉的候选项（出现过的实体类型 + 全部动作的中文名） */
  facets: () =>
    api.get<{
      ok: boolean
      entities: { value: string; label: string; count: number }[]
      actions: { value: string; label: string }[]
    }>('/api/logs/facets'),
  /** 清空日志，confirm 必须与后端固定文字一致 */
  clear: (confirm: string) =>
    api.post<{ ok: boolean; deleted: number; message: string }>('/api/logs/clear', { confirm }),
}

// ── 偏好开关 ─────────────────────────────────────────
export const prefsApi = {
  get: () => api.get<{ ok: boolean; prefs: Prefs }>('/api/settings/prefs'),
  save: (patch: Partial<Prefs>) =>
    api.put<{ ok: boolean; prefs: Prefs }>('/api/settings/prefs', patch),
}
