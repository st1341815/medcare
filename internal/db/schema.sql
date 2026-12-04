-- MedCare Lite schema v1
-- 约定：时间戳 TEXT (RFC3339 UTC)；日期 TEXT (YYYY-MM-DD 北京时间)；剂量 REAL。

PRAGMA foreign_keys = ON;

CREATE TABLE IF NOT EXISTS schema_version (
  version    INTEGER NOT NULL,
  applied_at TEXT    NOT NULL
);

-- 单账号：id 恒为 1
CREATE TABLE IF NOT EXISTS account (
  id                   INTEGER PRIMARY KEY CHECK (id = 1),
  username             TEXT    NOT NULL UNIQUE,
  password_hash        TEXT    NOT NULL,
  must_change_password INTEGER NOT NULL DEFAULT 0,
  created_at           TEXT    NOT NULL,
  updated_at           TEXT    NOT NULL
);

CREATE TABLE IF NOT EXISTS setting (
  key        TEXT PRIMARY KEY,
  value      TEXT NOT NULL,
  updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS medicine (
  id                  INTEGER PRIMARY KEY AUTOINCREMENT,
  name                TEXT    NOT NULL,
  generic_name        TEXT    NOT NULL DEFAULT '',
  spec                TEXT    NOT NULL DEFAULT '',
  form                TEXT    NOT NULL DEFAULT '',
  route               TEXT    NOT NULL DEFAULT '',
  category            TEXT    NOT NULL DEFAULT '',
  manufacturer        TEXT    NOT NULL DEFAULT '',
  image_path          TEXT    NOT NULL DEFAULT '',
  unit                TEXT    NOT NULL DEFAULT '',
  per_pack_qty        REAL    NOT NULL DEFAULT 0,
  stock_quantity      REAL    NOT NULL DEFAULT 0,
  low_stock_threshold REAL    NOT NULL DEFAULT 0,
  expiry_warn_days    INTEGER NOT NULL DEFAULT 0,
  note                TEXT    NOT NULL DEFAULT '',
  archived_at         TEXT,
  created_at          TEXT    NOT NULL,
  updated_at          TEXT    NOT NULL
);

CREATE TABLE IF NOT EXISTS batch (
  id                INTEGER PRIMARY KEY AUTOINCREMENT,
  medicine_id       INTEGER NOT NULL REFERENCES medicine(id) ON DELETE CASCADE,
  batch_no          TEXT    NOT NULL DEFAULT '',
  quantity_remaining REAL   NOT NULL DEFAULT 0,
  expiry_date       TEXT    NOT NULL DEFAULT '',
  supplier          TEXT    NOT NULL DEFAULT '',
  source            TEXT    NOT NULL DEFAULT 'manual',
  created_at        TEXT    NOT NULL,
  updated_at        TEXT    NOT NULL
);

CREATE TABLE IF NOT EXISTS stock_movement (
  id             INTEGER PRIMARY KEY AUTOINCREMENT,
  medicine_id    INTEGER NOT NULL REFERENCES medicine(id) ON DELETE CASCADE,
  batch_id       INTEGER REFERENCES batch(id) ON DELETE SET NULL,
  event_id       INTEGER,
  type           TEXT    NOT NULL,
  quantity_delta REAL    NOT NULL,
  quantity_after REAL    NOT NULL,
  reason         TEXT    NOT NULL DEFAULT '',
  entry_source   TEXT    NOT NULL DEFAULT 'manual',
  created_at     TEXT    NOT NULL
);

CREATE TABLE IF NOT EXISTS stock_allocation (
  id          INTEGER PRIMARY KEY AUTOINCREMENT,
  event_id    INTEGER NOT NULL,
  batch_id    INTEGER NOT NULL REFERENCES batch(id) ON DELETE CASCADE,
  movement_id INTEGER NOT NULL,
  quantity    REAL    NOT NULL,
  created_at  TEXT    NOT NULL
);

CREATE TABLE IF NOT EXISTS location (
  id          INTEGER PRIMARY KEY AUTOINCREMENT,
  name        TEXT    NOT NULL,
  kind        TEXT    NOT NULL DEFAULT 'other',
  address     TEXT    NOT NULL DEFAULT '',
  archived_at TEXT,
  created_at  TEXT    NOT NULL,
  updated_at  TEXT    NOT NULL
);

CREATE TABLE IF NOT EXISTS plan (
  id                    INTEGER PRIMARY KEY AUTOINCREMENT,
  medicine_id           INTEGER NOT NULL REFERENCES medicine(id) ON DELETE CASCADE,
  prescription_id       INTEGER,
  title                 TEXT    NOT NULL DEFAULT '',
  dose_amount           REAL    NOT NULL DEFAULT 0,
  dose_unit             TEXT    NOT NULL DEFAULT '',
  type                  TEXT    NOT NULL DEFAULT 'oral',
  frequency_type        TEXT    NOT NULL DEFAULT 'daily',
  interval_days         INTEGER NOT NULL DEFAULT 0,
  interval_hours        INTEGER NOT NULL DEFAULT 0,
  weekdays              TEXT    NOT NULL DEFAULT '',
  times                 TEXT    NOT NULL DEFAULT '',
  custom_schedule       TEXT    NOT NULL DEFAULT '',
  anchor_date           TEXT    NOT NULL DEFAULT '',
  start_date            TEXT    NOT NULL DEFAULT '',
  end_date              TEXT    NOT NULL DEFAULT '',
  start_at              TEXT,
  location_id           INTEGER REFERENCES location(id) ON DELETE SET NULL,
  status                TEXT    NOT NULL DEFAULT 'active',
  notifications_enabled INTEGER NOT NULL DEFAULT 1,
  note                  TEXT    NOT NULL DEFAULT '',
  created_at            TEXT    NOT NULL,
  updated_at            TEXT    NOT NULL
);

CREATE TABLE IF NOT EXISTS dose_event (
  id            INTEGER PRIMARY KEY AUTOINCREMENT,
  plan_id       INTEGER NOT NULL REFERENCES plan(id) ON DELETE CASCADE,
  medicine_id   INTEGER NOT NULL,
  dose_amount   REAL    NOT NULL DEFAULT 0,
  local_date    TEXT    NOT NULL,
  scheduled_at  TEXT    NOT NULL,
  status        TEXT    NOT NULL DEFAULT 'pending',
  was_missed    INTEGER NOT NULL DEFAULT 0,
  completed_at  TEXT,
  actual_amount REAL,
  actual_unit   TEXT    NOT NULL DEFAULT '',
  location_id   INTEGER,
  note          TEXT    NOT NULL DEFAULT '',
  version       INTEGER NOT NULL DEFAULT 1,
  created_at    TEXT    NOT NULL,
  updated_at    TEXT    NOT NULL,
  UNIQUE (plan_id, scheduled_at)
);

CREATE TABLE IF NOT EXISTS plan_adjustment (
  id          INTEGER PRIMARY KEY AUTOINCREMENT,
  plan_id     INTEGER NOT NULL,
  event_id    INTEGER,
  scope       TEXT    NOT NULL DEFAULT 'plan',
  before_json TEXT    NOT NULL DEFAULT '{}',
  after_json  TEXT    NOT NULL DEFAULT '{}',
  reason      TEXT    NOT NULL DEFAULT '',
  created_at  TEXT    NOT NULL
);

CREATE TABLE IF NOT EXISTS channel (
  id               INTEGER PRIMARY KEY AUTOINCREMENT,
  type             TEXT    NOT NULL,
  name             TEXT    NOT NULL DEFAULT '',
  config_encrypted TEXT    NOT NULL DEFAULT '',
  enabled          INTEGER NOT NULL DEFAULT 1,
  created_at       TEXT    NOT NULL,
  updated_at       TEXT    NOT NULL
);

CREATE TABLE IF NOT EXISTS notification_job (
  id           INTEGER PRIMARY KEY AUTOINCREMENT,
  kind         TEXT    NOT NULL,
  event_id     INTEGER,
  channel_id   INTEGER NOT NULL REFERENCES channel(id) ON DELETE CASCADE,
  scheduled_at TEXT    NOT NULL,
  run_at       TEXT    NOT NULL,
  status       TEXT    NOT NULL DEFAULT 'pending',
  attempts     INTEGER NOT NULL DEFAULT 0,
  next_retry_at TEXT,
  dedupe_key   TEXT    NOT NULL UNIQUE,
  payload_json TEXT    NOT NULL DEFAULT '{}',
  last_error   TEXT    NOT NULL DEFAULT '',
  created_at   TEXT    NOT NULL,
  updated_at   TEXT    NOT NULL
);

CREATE TABLE IF NOT EXISTS notification_attempt (
  id         INTEGER PRIMARY KEY AUTOINCREMENT,
  job_id     INTEGER NOT NULL,
  channel_id INTEGER NOT NULL,
  ok         INTEGER NOT NULL DEFAULT 0,
  error      TEXT    NOT NULL DEFAULT '',
  created_at TEXT    NOT NULL
);

CREATE TABLE IF NOT EXISTS inbox (
  id         INTEGER PRIMARY KEY AUTOINCREMENT,
  kind       TEXT    NOT NULL DEFAULT 'info',
  title      TEXT    NOT NULL DEFAULT '',
  body       TEXT    NOT NULL DEFAULT '',
  event_id   INTEGER,
  read_at    TEXT,
  created_at TEXT    NOT NULL
);

CREATE TABLE IF NOT EXISTS operation_log (
  id          INTEGER PRIMARY KEY AUTOINCREMENT,
  entity      TEXT    NOT NULL,
  entity_id   INTEGER NOT NULL DEFAULT 0,
  action      TEXT    NOT NULL,
  detail_json TEXT    NOT NULL DEFAULT '{}',
  created_at  TEXT    NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_event_date     ON dose_event(local_date, status);
CREATE INDEX IF NOT EXISTS idx_event_plan     ON dose_event(plan_id, scheduled_at);
CREATE INDEX IF NOT EXISTS idx_event_pending  ON dose_event(status, scheduled_at);
CREATE INDEX IF NOT EXISTS idx_batch_medicine ON batch(medicine_id, expiry_date);
CREATE INDEX IF NOT EXISTS idx_movement_med   ON stock_movement(medicine_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_job_due        ON notification_job(status, run_at);
CREATE INDEX IF NOT EXISTS idx_alloc_event    ON stock_allocation(event_id);
CREATE INDEX IF NOT EXISTS idx_med_archived   ON medicine(archived_at, name);
CREATE INDEX IF NOT EXISTS idx_log_created    ON operation_log(created_at DESC);

-- 处方：一次开药的整体记录。只有「新增」和「作废」两种操作，不提供编辑与删除。
CREATE TABLE IF NOT EXISTS prescription (
  id          INTEGER PRIMARY KEY AUTOINCREMENT,
  title       TEXT    NOT NULL,
  hospital    TEXT    NOT NULL DEFAULT '',
  department  TEXT    NOT NULL DEFAULT '',
  doctor      TEXT    NOT NULL DEFAULT '',
  diagnosis   TEXT    NOT NULL DEFAULT '',
  start_date  TEXT    NOT NULL DEFAULT '',
  end_date    TEXT    NOT NULL DEFAULT '',
  -- active=进行中 / voided=已作废 / expired=疗程结束（系统自动）
  status      TEXT    NOT NULL DEFAULT 'active',
  voided_at   TEXT,
  notified_at TEXT,
  note        TEXT    NOT NULL DEFAULT '',
  created_at  TEXT    NOT NULL,
  updated_at  TEXT    NOT NULL
);

-- 处方项：一条 = 一种药的用法，生成时会变成一条用药计划
CREATE TABLE IF NOT EXISTS prescription_item (
  id              INTEGER PRIMARY KEY AUTOINCREMENT,
  prescription_id INTEGER NOT NULL REFERENCES prescription(id) ON DELETE CASCADE,
  medicine_id     INTEGER NOT NULL,
  dose_amount     REAL    NOT NULL DEFAULT 0,
  dose_unit       TEXT    NOT NULL DEFAULT '',
  type            TEXT    NOT NULL DEFAULT 'oral',
  frequency_type  TEXT    NOT NULL DEFAULT 'daily',
  interval_days   INTEGER NOT NULL DEFAULT 0,
  interval_hours  INTEGER NOT NULL DEFAULT 0,
  weekdays        TEXT    NOT NULL DEFAULT '',
  times           TEXT    NOT NULL DEFAULT '',
  note            TEXT    NOT NULL DEFAULT '',
  created_at      TEXT    NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_presc_status  ON prescription(status, end_date);
CREATE INDEX IF NOT EXISTS idx_presc_item    ON prescription_item(prescription_id);
CREATE INDEX IF NOT EXISTS idx_plan_presc    ON plan(prescription_id);

-- App 接入密钥：安卓客户端用它换短期 token。
-- 只存 sha256 哈希；明文只在创建接口返回一次，之后无法再读出。
CREATE TABLE IF NOT EXISTS app_key (
  id             INTEGER PRIMARY KEY AUTOINCREMENT,
  name           TEXT NOT NULL DEFAULT '',
  key_hash       TEXT NOT NULL UNIQUE,
  -- 明文用 AES-GCM 加密后存这里，供设置页「查看密钥」；
  -- 校验仍走 key_hash，永不对比明文。
  key_enc        TEXT NOT NULL DEFAULT '',
  prefix         TEXT NOT NULL DEFAULT '',
  created_at     TEXT NOT NULL,
  first_used_at  TEXT,
  last_used_at   TEXT,
  access_count   INTEGER NOT NULL DEFAULT 0,
  last_ip        TEXT NOT NULL DEFAULT '',
  last_ua        TEXT NOT NULL DEFAULT '',
  last_client    TEXT NOT NULL DEFAULT '',
  revoked_at     TEXT
);

CREATE INDEX IF NOT EXISTS idx_appkey_hash ON app_key(key_hash);
