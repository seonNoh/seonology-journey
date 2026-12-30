-- 영수증 스캔, 인식 결과, 품목, 방문 메뉴
CREATE TABLE receipt_scans (                                 -- 한 번에 올린 파일 묶음
  id              uuid        PRIMARY KEY,
  source          text        NOT NULL CHECK (source IN ('camera', 'gallery', 'share', 'email', 'web')),
  owner_sub       text        NOT NULL REFERENCES users(sub),
  visibility      text        NOT NULL DEFAULT 'shared' CHECK (visibility IN ('shared', 'private')),
  trip_id         uuid        REFERENCES trips(id) ON DELETE SET NULL,
  captured_at     timestamptz,
  captured_tz     text,
  geom            geography(Point, 4326),
  state           text        NOT NULL DEFAULT 'uploading' CHECK (state IN ('uploading', 'queued', 'reading', 'done', 'failed')),
  doc_type        text        CHECK (doc_type IN ('receipt', 'card_slip', 'invoice', 'order_confirmation', 'booking', 'statement', 'not_receipt')),
  device_draft    jsonb,                                     -- 기기에서 먼저 읽은 합계·날짜·전화번호
  model           text,
  prompt_version  text,
  attempts        smallint    NOT NULL DEFAULT 0,
  usage           jsonb,                                     -- 토큰 수와 비용
  raw_result      jsonb,
  failure_code    text,
  message_id      text        UNIQUE,                        -- 전달받은 메일
  version         integer     NOT NULL DEFAULT 1,
  created_at      timestamptz NOT NULL DEFAULT now(),
  updated_at      timestamptz NOT NULL DEFAULT now(),
  deleted_at      timestamptz,
  visible_to      text        GENERATED ALWAYS AS (CASE WHEN visibility = 'private' THEN owner_sub END) STORED
);
CREATE INDEX receipt_scans_open_idx ON receipt_scans (created_at) WHERE state IN ('uploading', 'queued', 'reading', 'failed') AND deleted_at IS NULL;

CREATE TABLE receipt_files (
  id          uuid     PRIMARY KEY,
  scan_id     uuid     NOT NULL REFERENCES receipt_scans(id) ON DELETE CASCADE,
  page        smallint NOT NULL CHECK (page BETWEEN 1 AND 20),
  r2_key      text     NOT NULL UNIQUE,
  mime_type   text     NOT NULL,
  byte_size   bigint   NOT NULL,
  sha256_hex  char(64) NOT NULL,
  dhash       bit(64),
  width_px    integer,
  height_px   integer,
  UNIQUE (scan_id, page)
);
CREATE INDEX receipt_files_sha_idx ON receipt_files (sha256_hex);

CREATE TABLE receipts (                                      -- 실제 영수증 한 장
  id                 uuid        PRIMARY KEY,
  scan_id            uuid        NOT NULL REFERENCES receipt_scans(id) ON DELETE CASCADE,
  seq                smallint    NOT NULL,
  pages              smallint[]  NOT NULL DEFAULT '{1}',
  transaction_id     uuid        REFERENCES ledger_transactions(id) ON DELETE SET NULL,
  merchant_id        uuid        REFERENCES merchants(id),
  kind               text        NOT NULL DEFAULT 'sale' CHECK (kind IN ('sale', 'refund', 'void', 'deposit')),
  lang               text,
  merchant_name      text,
  branch             text,
  merchant_ko        text,
  phone_norm         text,
  address            text,
  reg_no             text,
  issued_at          timestamptz,
  issued_tz          text,
  issued_on          date,
  time_known         boolean     NOT NULL DEFAULT false,
  currency           text        REFERENCES currencies(code),
  subtotal_minor     bigint,
  tax_minor          bigint,
  total_minor        bigint,
  tax_mode           text        CHECK (tax_mode IN ('included', 'excluded', 'mixed', 'none', 'unknown')),
  taxes              jsonb       NOT NULL DEFAULT '[]',
  discounts          jsonb       NOT NULL DEFAULT '[]',
  payments           jsonb       NOT NULL DEFAULT '[]',
  points_used_minor  bigint,
  points_earned      numeric(12, 2),
  receipt_no         text,
  approval_no        text,
  people             smallint,
  handwritten        boolean     NOT NULL DEFAULT false,
  cut_off            boolean     NOT NULL DEFAULT false,
  unsure             text[]      NOT NULL DEFAULT '{}',
  checks             jsonb       NOT NULL DEFAULT '{}',      -- C1~C8 결과와 차이
  review_state       text        NOT NULL DEFAULT 'needs_review' CHECK (review_state IN (
                       'needs_review', 'auto_confirmed', 'total_only', 'confirmed', 'duplicate', 'rejected')),
  duplicate_of       uuid        REFERENCES receipts(id) ON DELETE SET NULL,
  confirmed_by       text        REFERENCES users(sub),
  confirmed_at       timestamptz,
  visibility         text        NOT NULL DEFAULT 'shared' CHECK (visibility IN ('shared', 'private')),
  owner_sub          text        NOT NULL REFERENCES users(sub),
  version            integer     NOT NULL DEFAULT 1,
  created_at         timestamptz NOT NULL DEFAULT now(),
  updated_at         timestamptz NOT NULL DEFAULT now(),
  deleted_at         timestamptz,
  visible_to         text        GENERATED ALWAYS AS (CASE WHEN visibility = 'private' THEN owner_sub END) STORED,
  UNIQUE (scan_id, seq)
);
CREATE INDEX receipts_review_idx ON receipts (created_at) WHERE review_state IN ('needs_review', 'total_only') AND deleted_at IS NULL;
CREATE INDEX receipts_tx_idx ON receipts (transaction_id) WHERE transaction_id IS NOT NULL;
CREATE INDEX receipts_approval_idx ON receipts (approval_no, total_minor) WHERE approval_no IS NOT NULL;
CREATE INDEX receipts_same_idx ON receipts (issued_on, total_minor, currency);

CREATE TABLE receipt_items (
  id                uuid     PRIMARY KEY,
  receipt_id        uuid     NOT NULL REFERENCES receipts(id) ON DELETE CASCADE,
  line              smallint NOT NULL,
  name_raw          text     NOT NULL,                       -- 인쇄된 그대로
  name_norm         text     NOT NULL,
  name_ko           text,
  quantity          numeric(12, 3),
  unit_price_minor  bigint,
  amount_minor      bigint   NOT NULL,
  discount_minor    bigint   NOT NULL DEFAULT 0,
  tax_rate          numeric(5, 2),
  size_value        numeric(12, 3),                          -- 품목명에 적힌 용량
  size_unit         text     CHECK (size_unit IN ('g', 'ml', 'ea')),
  category_id       uuid     REFERENCES ledger_categories(id),
  category_source   text     CHECK (category_source IN ('user', 'rule', 'merchant', 'model')),
  UNIQUE (receipt_id, line)
);
CREATE INDEX receipt_items_name_trgm ON receipt_items USING gin ((name_norm || ' ' || coalesce(name_ko, '')) gin_trgm_ops);
ALTER TABLE ledger_splits ADD CONSTRAINT ledger_splits_item_fk
  FOREIGN KEY (receipt_item_id) REFERENCES receipt_items(id) ON DELETE SET NULL;

CREATE TABLE receipt_corrections (                           -- 사람이 고친 칸. 규칙 학습과 정확도 계산에 사용
  id          uuid        PRIMARY KEY,
  receipt_id  uuid        NOT NULL REFERENCES receipts(id) ON DELETE CASCADE,
  field       text        NOT NULL,
  before      text,
  after       text,
  user_sub    text        NOT NULL REFERENCES users(sub),
  created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX receipt_corrections_created_idx ON receipt_corrections (created_at);

CREATE TABLE ledger_attachments (                            -- 거래에 붙인 사진과 문서
  transaction_id  uuid NOT NULL REFERENCES ledger_transactions(id) ON DELETE CASCADE,
  media_id        uuid NOT NULL REFERENCES media_items(id) ON DELETE CASCADE,
  PRIMARY KEY (transaction_id, media_id)
);

CREATE TABLE visit_dishes (                                  -- 먹은 메뉴와 평가
  id               uuid        PRIMARY KEY,
  visit_id         uuid        NOT NULL REFERENCES place_visits(id) ON DELETE CASCADE,
  receipt_item_id  uuid        REFERENCES receipt_items(id) ON DELETE SET NULL,
  name             text        NOT NULL,
  name_ko          text,
  price_minor      bigint,
  currency         text        REFERENCES currencies(code),
  liked_by         text[]      NOT NULL DEFAULT '{}',
  disliked_by      text[]      NOT NULL DEFAULT '{}',
  comment          text,
  media_id         uuid        REFERENCES media_items(id) ON DELETE SET NULL,
  version          integer     NOT NULL DEFAULT 1,
  updated_at       timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX visit_dishes_visit_idx ON visit_dishes (visit_id);

CALL journey_track('receipt_scans', 'receipt_scan', scoped => true, soft => true);
CALL journey_track('receipts', 'receipt', scoped => true, soft => true);
CALL journey_track('visit_dishes', 'visit_dish');
