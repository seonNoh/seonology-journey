-- 계정, 분류, 거래, 예산, 정기 지출, 수집함, 정산
CREATE TABLE currencies (
  code      text     PRIMARY KEY CHECK (code ~ '^[A-Z]{3}$'),
  exponent  smallint NOT NULL CHECK (exponent BETWEEN 0 AND 3)
);
INSERT INTO currencies (code, exponent) VALUES
  ('JPY', 0), ('KRW', 0), ('USD', 2), ('EUR', 2), ('TWD', 2), ('THB', 2), ('VND', 0), ('HKD', 2), ('SGD', 2), ('GBP', 2), ('AUD', 2);

CREATE TABLE household_settings (
  id               smallint    PRIMARY KEY DEFAULT 1 CHECK (id = 1),
  base_currency    text        NOT NULL DEFAULT 'JPY' REFERENCES currencies(code),
  month_start_day  smallint    NOT NULL DEFAULT 1 CHECK (month_start_day BETWEEN 1 AND 28),
  share_mode       text        NOT NULL DEFAULT 'equal' CHECK (share_mode IN ('equal', 'income', 'custom')),
  share_bps        jsonb       NOT NULL DEFAULT '{}',        -- {"<sub>": 5000}
  income_gross     boolean     NOT NULL DEFAULT false,       -- true면 세금·보험료를 따로 기록
  home_geom        geography(Point, 4326),
  updated_by       text        REFERENCES users(sub),
  version          integer     NOT NULL DEFAULT 1,
  updated_at       timestamptz NOT NULL DEFAULT now()
);
INSERT INTO household_settings DEFAULT VALUES;

CREATE TABLE ledger_accounts (
  id                    uuid        PRIMARY KEY,
  name                  text        NOT NULL,
  kind                  text        NOT NULL CHECK (kind IN (
                          'cash', 'bank', 'credit_card', 'debit_card', 'transit_card', 'e_money', 'points', 'investment', 'loan', 'receivable')),
  currency              text        NOT NULL REFERENCES currencies(code),
  owner_sub             text        REFERENCES users(sub),   -- NULL이면 공동
  visibility            text        NOT NULL DEFAULT 'shared' CHECK (visibility IN ('shared', 'balance_only', 'private')),
  in_net_worth          boolean     NOT NULL DEFAULT true,
  issuer                text,
  mask                  text        CHECK (mask ~ '^[0-9]{2,4}$'),
  closing_day           smallint    CHECK (closing_day BETWEEN 1 AND 31),
  payment_day           smallint    CHECK (payment_day BETWEEN 1 AND 31),
  payment_month_offset  smallint    NOT NULL DEFAULT 1,
  settle_account_id     uuid        REFERENCES ledger_accounts(id),
  fx_fee_bps            integer     NOT NULL DEFAULT 0,      -- 3.63% = 363
  point_rate            numeric(12, 6),                      -- 포인트 1개의 엔 가치
  sort_order            integer     NOT NULL DEFAULT 1000,
  closed_at             date,
  version               integer     NOT NULL DEFAULT 1,
  created_at            timestamptz NOT NULL DEFAULT now(),
  updated_at            timestamptz NOT NULL DEFAULT now(),
  visible_to            text        GENERATED ALWAYS AS (CASE WHEN visibility = 'private' THEN owner_sub END) STORED,
  CHECK (visibility = 'shared' OR owner_sub IS NOT NULL)
);

CREATE TABLE ledger_categories (
  id           uuid        PRIMARY KEY,
  parent_id    uuid        REFERENCES ledger_categories(id),
  code         text        NOT NULL UNIQUE,
  name_ko      text        NOT NULL,
  name_ja      text        NOT NULL,
  flow         text        NOT NULL CHECK (flow IN ('expense', 'income', 'non_consumption')),
  cost_type    text        NOT NULL DEFAULT 'variable' CHECK (cost_type IN ('fixed', 'variable')),
  icon         text        NOT NULL,
  jp_code      text,                                         -- e-Stat 용도분류
  kr_code      text,                                         -- KOSIS 비목
  sort_order   integer     NOT NULL,
  archived_at  timestamptz,
  version      integer     NOT NULL DEFAULT 1
);

CREATE TABLE merchants (
  id                   uuid        PRIMARY KEY,
  name                 text        NOT NULL,
  name_norm            text        NOT NULL,
  name_ko              text,
  reg_no               text,
  phone_norm           text,
  country_code         text        NOT NULL DEFAULT 'JP' CHECK (country_code IN ('JP', 'KR', 'OTHER')),
  place_id             uuid        REFERENCES places(id),    -- 지점 하나로 정해진 가게만
  default_category_id  uuid        REFERENCES ledger_categories(id),
  default_scope        text        CHECK (default_scope IN ('shared', 'personal')),
  version              integer     NOT NULL DEFAULT 1,
  created_at           timestamptz NOT NULL DEFAULT now(),
  updated_at           timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX merchants_norm_idx ON merchants (name_norm);
CREATE INDEX merchants_reg_idx ON merchants (reg_no) WHERE reg_no IS NOT NULL;
CREATE INDEX merchants_phone_idx ON merchants (phone_norm) WHERE phone_norm IS NOT NULL;
CREATE TABLE merchant_aliases (
  alias_norm   text        PRIMARY KEY,
  merchant_id  uuid        NOT NULL REFERENCES merchants(id) ON DELETE CASCADE,
  source       text        NOT NULL CHECK (source IN ('receipt', 'notice', 'statement', 'user')),
  hits         integer     NOT NULL DEFAULT 1
);
CREATE TABLE merchant_registry (                             -- 국세청 번호 조회 결과
  reg_no        text        PRIMARY KEY,
  country_code  text        NOT NULL CHECK (country_code IN ('JP', 'KR')),
  name          text,
  address       text,
  status        text,
  fetched_at    timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE recurring_rules (
  id             uuid        PRIMARY KEY,
  name           text        NOT NULL,
  type           text        NOT NULL DEFAULT 'expense' CHECK (type IN ('expense', 'income', 'transfer')),
  rrule          text        NOT NULL,                       -- RFC 5545
  timezone       text        NOT NULL DEFAULT 'Asia/Tokyo',
  account_id     uuid        NOT NULL REFERENCES ledger_accounts(id),
  to_account_id  uuid        REFERENCES ledger_accounts(id),
  category_id    uuid        REFERENCES ledger_categories(id),
  merchant_id    uuid        REFERENCES merchants(id),
  amount_minor   bigint      NOT NULL CHECK (amount_minor >= 0),
  currency       text        NOT NULL REFERENCES currencies(code),
  tolerance_bps  integer     NOT NULL DEFAULT 1000,
  holiday_shift  text        NOT NULL DEFAULT 'none' CHECK (holiday_shift IN ('none', 'next', 'previous')),
  scope          text        NOT NULL DEFAULT 'shared' CHECK (scope IN ('shared', 'personal')),
  auto_post      boolean     NOT NULL DEFAULT false,
  next_on        date,
  ended_on       date,
  created_by     text        NOT NULL REFERENCES users(sub),
  version        integer     NOT NULL DEFAULT 1,
  created_at     timestamptz NOT NULL DEFAULT now(),
  updated_at     timestamptz NOT NULL DEFAULT now(),
  visible_to     text        REFERENCES users(sub)            -- 계정이 비공개면 소유자. 트리거가 채운다
);

CREATE TABLE card_statements (
  id                      uuid   PRIMARY KEY,
  account_id              uuid   NOT NULL REFERENCES ledger_accounts(id),
  period_end              date   NOT NULL,
  due_on                  date   NOT NULL,
  billed_minor            bigint,
  state                   text   NOT NULL DEFAULT 'open' CHECK (state IN ('open', 'billed', 'paid')),
  payment_transaction_id  uuid,
  version                 integer NOT NULL DEFAULT 1,
  visible_to              text   REFERENCES users(sub),
  UNIQUE (account_id, period_end)
);
-- 비공개 계정의 카드 대금과 정기 지출은 계정 소유자에게만 보낸다.
CREATE FUNCTION journey_follow_account() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  SELECT CASE WHEN a.visibility = 'private' THEN a.owner_sub END INTO NEW.visible_to
  FROM ledger_accounts a WHERE a.id = NEW.account_id;
  RETURN NEW;
END $$;
CREATE TRIGGER follow_account BEFORE INSERT OR UPDATE ON recurring_rules FOR EACH ROW EXECUTE FUNCTION journey_follow_account();
CREATE TRIGGER follow_account BEFORE INSERT OR UPDATE ON card_statements FOR EACH ROW EXECUTE FUNCTION journey_follow_account();
CREATE FUNCTION journey_account_visibility() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  UPDATE recurring_rules SET version = version + 1, updated_at = now() WHERE account_id = NEW.id;
  UPDATE card_statements SET version = version + 1 WHERE account_id = NEW.id;
  RETURN NULL;
END $$;
CREATE TRIGGER push_visibility AFTER UPDATE ON ledger_accounts FOR EACH ROW
  WHEN (OLD.visibility IS DISTINCT FROM NEW.visibility OR OLD.owner_sub IS DISTINCT FROM NEW.owner_sub)
  EXECUTE FUNCTION journey_account_visibility();

CREATE TABLE ledger_transactions (
  id                   uuid        PRIMARY KEY,
  type                 text        NOT NULL CHECK (type IN ('expense', 'income', 'transfer', 'refund', 'adjustment', 'opening')),
  status               text        NOT NULL DEFAULT 'posted' CHECK (status IN ('pending', 'posted', 'voided')),
  review_state         text        NOT NULL DEFAULT 'confirmed' CHECK (review_state IN ('auto', 'needs_review', 'confirmed')),
  reviewer_sub         text        REFERENCES users(sub),
  occurred_at          timestamptz NOT NULL,
  occurred_tz          text        NOT NULL,
  booked_on            date        NOT NULL,                 -- 현지 날짜, 월 집계 기준
  total_minor          bigint      NOT NULL CHECK (total_minor >= 0),
  currency             text        NOT NULL REFERENCES currencies(code),
  base_minor_jpy       bigint      NOT NULL CHECK (base_minor_jpy >= 0),
  merchant_id          uuid        REFERENCES merchants(id),
  merchant_text        text,
  trip_id              uuid        REFERENCES trips(id) ON DELETE SET NULL,
  day_id               uuid        REFERENCES trip_days(id) ON DELETE SET NULL,
  card_id              uuid        REFERENCES plan_cards(id) ON DELETE SET NULL,
  place_id             uuid        REFERENCES places(id),
  visit_id             uuid        REFERENCES place_visits(id) ON DELETE SET NULL,
  scope                text        NOT NULL DEFAULT 'shared' CHECK (scope IN ('shared', 'personal')),
  beneficiary_sub      text        REFERENCES users(sub),
  visibility           text        NOT NULL DEFAULT 'shared' CHECK (visibility IN ('shared', 'private')),
  one_off              boolean     NOT NULL DEFAULT false,   -- 일회성 큰 지출, 속도 계산에서 제외
  refund_of            uuid        REFERENCES ledger_transactions(id),
  recurring_id         uuid        REFERENCES recurring_rules(id) ON DELETE SET NULL,
  statement_id         uuid        REFERENCES card_statements(id) ON DELETE SET NULL,
  tags                 text[]      NOT NULL DEFAULT '{}',
  note                 text,
  warranty_until       date,
  legacy_expense_id    uuid        UNIQUE,
  created_by           text        NOT NULL REFERENCES users(sub),
  version              integer     NOT NULL DEFAULT 1,
  created_at           timestamptz NOT NULL DEFAULT now(),
  updated_at           timestamptz NOT NULL DEFAULT now(),
  deleted_at           timestamptz,
  visible_to           text        GENERATED ALWAYS AS (CASE WHEN visibility = 'private' THEN created_by END) STORED,
  CHECK (refund_of IS NULL OR type = 'refund')
);
ALTER TABLE card_statements ADD CONSTRAINT card_statements_payment_fk
  FOREIGN KEY (payment_transaction_id) REFERENCES ledger_transactions(id) ON DELETE SET NULL;
CREATE INDEX ledger_tx_booked_idx ON ledger_transactions (booked_on DESC, id DESC) WHERE deleted_at IS NULL;
CREATE INDEX ledger_tx_trip_idx ON ledger_transactions (trip_id, booked_on) WHERE deleted_at IS NULL;
CREATE INDEX ledger_tx_place_idx ON ledger_transactions (place_id, booked_on DESC) WHERE deleted_at IS NULL;
CREATE INDEX ledger_tx_merchant_idx ON ledger_transactions (merchant_id, booked_on DESC) WHERE deleted_at IS NULL;
CREATE INDEX ledger_tx_review_idx ON ledger_transactions (created_at) WHERE review_state = 'needs_review' AND deleted_at IS NULL;
CREATE INDEX ledger_tx_recurring_idx ON ledger_transactions (recurring_id, booked_on) WHERE recurring_id IS NOT NULL;

CREATE TABLE ledger_entries (                                -- 계정 쪽. 나가면 음수
  id                 uuid           PRIMARY KEY,
  transaction_id     uuid           NOT NULL REFERENCES ledger_transactions(id) ON DELETE CASCADE,
  account_id         uuid           NOT NULL REFERENCES ledger_accounts(id),
  amount_minor       bigint         NOT NULL,                -- 계정 통화
  original_minor     bigint,
  original_currency  text           REFERENCES currencies(code),
  base_minor_jpy     bigint         NOT NULL,
  fx_rate            numeric(20, 10),
  fx_date            date,
  fx_source          text,
  amount_state       text           NOT NULL DEFAULT 'final' CHECK (amount_state IN ('estimated', 'final')),
  statement_id       uuid           REFERENCES card_statements(id) ON DELETE SET NULL,
  reconciled_at      timestamptz
);
CREATE INDEX ledger_entries_tx_idx ON ledger_entries (transaction_id);
CREATE INDEX ledger_entries_account_idx ON ledger_entries (account_id, transaction_id);

CREATE TABLE ledger_splits (                                 -- 분류 쪽. 지출 양수, 환불·수입 음수
  id               uuid     PRIMARY KEY,
  transaction_id   uuid     NOT NULL REFERENCES ledger_transactions(id) ON DELETE CASCADE,
  category_id      uuid     NOT NULL REFERENCES ledger_categories(id),
  amount_minor     bigint   NOT NULL,
  currency         text     NOT NULL REFERENCES currencies(code),
  base_minor_jpy   bigint   NOT NULL,
  receipt_item_id  uuid,
  memo             text,
  sort_order       smallint NOT NULL DEFAULT 0
);
CREATE INDEX ledger_splits_tx_idx ON ledger_splits (transaction_id);
CREATE INDEX ledger_splits_category_idx ON ledger_splits (category_id, transaction_id);

CREATE TABLE settlements (
  id               uuid        PRIMARY KEY,
  period_from      date        NOT NULL,
  period_to        date        NOT NULL,
  from_sub         text        NOT NULL REFERENCES users(sub),
  to_sub           text        NOT NULL REFERENCES users(sub),
  amount_minor_jpy bigint      NOT NULL CHECK (amount_minor_jpy >= 0),
  transaction_id   uuid        REFERENCES ledger_transactions(id) ON DELETE SET NULL,
  created_by       text        NOT NULL REFERENCES users(sub),
  created_at       timestamptz NOT NULL DEFAULT now(),
  CHECK (from_sub <> to_sub)
);
CREATE TABLE ledger_shares (
  transaction_id     uuid    NOT NULL REFERENCES ledger_transactions(id) ON DELETE CASCADE,
  user_sub           text    NOT NULL REFERENCES users(sub),
  share_bps          integer NOT NULL CHECK (share_bps BETWEEN 0 AND 10000),
  owed_minor_jpy     bigint  NOT NULL,
  settled_minor_jpy  bigint  NOT NULL DEFAULT 0,             -- 지난 정산에 반영된 금액
  settlement_id      uuid    REFERENCES settlements(id) ON DELETE SET NULL,
  PRIMARY KEY (transaction_id, user_sub)
);

CREATE TABLE ledger_captures (                               -- 알림·명세서·메일·NFC에서 들어온 원본
  id              uuid        PRIMARY KEY,
  source          text        NOT NULL CHECK (source IN ('notification', 'email', 'csv', 'nfc')),
  dedup_key       bytea       NOT NULL UNIQUE,
  owner_sub       text        NOT NULL REFERENCES users(sub),
  account_id      uuid        REFERENCES ledger_accounts(id),
  occurred_at     timestamptz,
  amount_minor    bigint,
  currency        text        REFERENCES currencies(code),
  merchant_text   text,
  parsed          jsonb       NOT NULL DEFAULT '{}',
  raw_enc         bytea,
  raw_key_id      text,
  raw_expires_at  timestamptz,
  statement_id    uuid        REFERENCES card_statements(id) ON DELETE SET NULL,
  state           text        NOT NULL DEFAULT 'new' CHECK (state IN ('new', 'waiting', 'matched', 'accepted', 'dismissed')),
  transaction_id  uuid        REFERENCES ledger_transactions(id) ON DELETE SET NULL,
  match_score     smallint,
  version         integer     NOT NULL DEFAULT 1,
  created_at      timestamptz NOT NULL DEFAULT now(),
  updated_at      timestamptz NOT NULL DEFAULT now(),
  visible_to      text        GENERATED ALWAYS AS (owner_sub) STORED
);
CREATE INDEX ledger_captures_open_idx ON ledger_captures (owner_sub, created_at) WHERE state IN ('new', 'waiting');
CREATE INDEX ledger_captures_match_idx ON ledger_captures (currency, amount_minor, occurred_at);
CREATE INDEX ledger_captures_raw_idx ON ledger_captures (raw_expires_at) WHERE raw_enc IS NOT NULL;

CREATE TABLE capture_rules (                                 -- 알림 문구 규칙. 앱을 다시 배포하지 않고 수정
  id            uuid        PRIMARY KEY,
  package_name  text        NOT NULL,
  issuer        text        NOT NULL,
  spec          jsonb       NOT NULL,
  enabled       boolean     NOT NULL DEFAULT true,
  version       integer     NOT NULL DEFAULT 1,
  updated_at    timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE import_profiles (
  id          uuid        PRIMARY KEY,
  name        text        NOT NULL UNIQUE,
  builtin     boolean     NOT NULL DEFAULT false,
  spec        jsonb       NOT NULL,                          -- 인코딩, 열 역할, 건너뛸 줄, 부호, 날짜 형식
  updated_at  timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE transit_station_codes (
  region      smallint NOT NULL,
  line        smallint NOT NULL,
  station     smallint NOT NULL,
  name        text     NOT NULL,
  PRIMARY KEY (region, line, station)
);

CREATE TABLE category_rules (
  id           uuid        PRIMARY KEY,
  field        text        NOT NULL CHECK (field IN ('merchant', 'item', 'reg_no')),
  operator     text        NOT NULL CHECK (operator IN ('equals', 'prefix', 'contains')),
  value_norm   text        NOT NULL,
  category_id  uuid        NOT NULL REFERENCES ledger_categories(id),
  scope        text        CHECK (scope IN ('shared', 'personal')),
  priority     integer     NOT NULL DEFAULT 100,
  source       text        NOT NULL CHECK (source IN ('user', 'learned')),
  hits         integer     NOT NULL DEFAULT 0,
  enabled      boolean     NOT NULL DEFAULT true,
  version      integer     NOT NULL DEFAULT 1,
  updated_at   timestamptz NOT NULL DEFAULT now(),
  UNIQUE (field, operator, value_norm)
);

CREATE TABLE budgets (
  id            uuid        PRIMARY KEY,
  kind          text        NOT NULL CHECK (kind IN ('monthly', 'trip')),
  month         date,
  trip_id       uuid        REFERENCES trips(id) ON DELETE CASCADE,
  category_id   uuid        REFERENCES ledger_categories(id),   -- NULL이면 전체
  owner_sub     text        REFERENCES users(sub),              -- NULL이면 공동
  amount_minor  bigint      NOT NULL CHECK (amount_minor >= 0),
  currency      text        NOT NULL REFERENCES currencies(code),
  rollover      text        NOT NULL DEFAULT 'none' CHECK (rollover IN ('none', 'surplus', 'both')),
  version       integer     NOT NULL DEFAULT 1,
  updated_at    timestamptz NOT NULL DEFAULT now(),
  visible_to    text        GENERATED ALWAYS AS (owner_sub) STORED,
  UNIQUE NULLS NOT DISTINCT (kind, month, trip_id, category_id, owner_sub, currency),
  CHECK ((kind = 'monthly' AND month IS NOT NULL AND trip_id IS NULL) OR (kind = 'trip' AND trip_id IS NOT NULL AND month IS NULL)),
  CHECK (month IS NULL OR extract(day FROM month) = 1)
);

CREATE TABLE installment_plans (
  id                       uuid     PRIMARY KEY,
  purchase_transaction_id  uuid     NOT NULL UNIQUE REFERENCES ledger_transactions(id) ON DELETE CASCADE,
  account_id               uuid     NOT NULL REFERENCES ledger_accounts(id),
  total_minor              bigint   NOT NULL,
  fee_minor                bigint   NOT NULL DEFAULT 0,
  count                    smallint NOT NULL CHECK (count BETWEEN 2 AND 60),
  first_due                date     NOT NULL
);

CREATE TABLE savings_goals (
  id             uuid        PRIMARY KEY,
  name           text        NOT NULL,
  target_minor   bigint      NOT NULL CHECK (target_minor > 0),
  currency       text        NOT NULL REFERENCES currencies(code),
  due_on         date,
  trip_id        uuid        REFERENCES trips(id) ON DELETE SET NULL,
  account_id     uuid        REFERENCES ledger_accounts(id),
  monthly_minor  bigint,
  closed_at      timestamptz,
  version        integer     NOT NULL DEFAULT 1,
  created_at     timestamptz NOT NULL DEFAULT now(),
  updated_at     timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE goal_entries (
  id              uuid        PRIMARY KEY,
  goal_id         uuid        NOT NULL REFERENCES savings_goals(id) ON DELETE CASCADE,
  amount_minor    bigint      NOT NULL,
  added_on        date        NOT NULL,
  transaction_id  uuid        REFERENCES ledger_transactions(id) ON DELETE SET NULL,
  added_by        text        NOT NULL REFERENCES users(sub)
);

CREATE TABLE fx_rates (
  rate_date   date           NOT NULL,
  base        text           NOT NULL REFERENCES currencies(code),
  quote       text           NOT NULL REFERENCES currencies(code),
  source      text           NOT NULL,
  rate        numeric(20, 10) NOT NULL,
  fetched_at  timestamptz    NOT NULL DEFAULT now(),
  PRIMARY KEY (base, quote, source, rate_date)
);
CREATE TABLE balance_snapshots (
  account_id          uuid    NOT NULL REFERENCES ledger_accounts(id) ON DELETE CASCADE,
  on_date             date    NOT NULL,
  balance_minor       bigint  NOT NULL,
  market_value_minor  bigint,
  base_minor_jpy      bigint  NOT NULL,
  source              text    NOT NULL DEFAULT 'computed' CHECK (source IN ('computed', 'user')),
  PRIMARY KEY (account_id, on_date)
);
CREATE TABLE benchmark_values (                              -- 공공 통계 평균
  source        text   NOT NULL,
  table_id      text   NOT NULL,
  period        text   NOT NULL,
  household     text   NOT NULL,
  item_code     text   NOT NULL,
  amount_minor  bigint NOT NULL,
  currency      text   NOT NULL REFERENCES currencies(code),
  PRIMARY KEY (source, table_id, period, household, item_code)
);

CREATE INDEX merchants_norm_trgm ON merchants USING gin (name_norm gin_trgm_ops);
CREATE INDEX ledger_tx_text_trgm ON ledger_transactions USING gin ((coalesce(merchant_text, '') || ' ' || coalesce(note, '')) gin_trgm_ops);

-- 계정 쪽과 분류 쪽의 합이 0인지, 분담 합이 맞는지 커밋 직전에 검사한다.
CREATE FUNCTION journey_check_ledger() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
  tx_id    uuid;
  tx       ledger_transactions;
  entries  bigint;
  splits   bigint;
  bps      bigint;
  owed     bigint;
BEGIN
  IF TG_TABLE_NAME = 'ledger_transactions' THEN tx_id := NEW.id;
  ELSIF TG_OP = 'DELETE' THEN tx_id := OLD.transaction_id;
  ELSE tx_id := NEW.transaction_id; END IF;
  SELECT * INTO tx FROM ledger_transactions WHERE id = tx_id;
  IF NOT FOUND OR tx.type = 'opening' THEN RETURN NULL; END IF;
  SELECT coalesce(sum(base_minor_jpy), 0) INTO entries FROM ledger_entries WHERE transaction_id = tx_id;
  SELECT coalesce(sum(base_minor_jpy), 0) INTO splits FROM ledger_splits WHERE transaction_id = tx_id;
  IF entries + splits <> 0 THEN
    RAISE EXCEPTION 'ledger transaction % is not balanced: entries %, splits %', tx_id, entries, splits
      USING ERRCODE = 'check_violation', CONSTRAINT = 'ledger_balanced';
  END IF;
  SELECT sum(share_bps), sum(owed_minor_jpy) INTO bps, owed FROM ledger_shares WHERE transaction_id = tx_id;
  IF bps IS NOT NULL AND (bps <> 10000 OR owed <> splits) THEN
    RAISE EXCEPTION 'ledger transaction % has wrong shares: % bps, owed % of %', tx_id, bps, owed, splits
      USING ERRCODE = 'check_violation', CONSTRAINT = 'ledger_shares_total';
  END IF;
  RETURN NULL;
END $$;
CREATE CONSTRAINT TRIGGER check_ledger AFTER INSERT OR UPDATE ON ledger_transactions
  DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION journey_check_ledger();
CREATE CONSTRAINT TRIGGER check_ledger AFTER INSERT OR UPDATE OR DELETE ON ledger_entries
  DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION journey_check_ledger();
CREATE CONSTRAINT TRIGGER check_ledger AFTER INSERT OR UPDATE OR DELETE ON ledger_splits
  DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION journey_check_ledger();
CREATE CONSTRAINT TRIGGER check_ledger AFTER INSERT OR UPDATE OR DELETE ON ledger_shares
  DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION journey_check_ledger();

CALL journey_track('household_settings', 'household_settings');
CALL journey_track('ledger_accounts', 'account', scoped => true);
CALL journey_track('ledger_categories', 'category');
CALL journey_track('merchants', 'merchant');
CALL journey_track('recurring_rules', 'recurring_rule', scoped => true);
CALL journey_track('card_statements', 'card_statement', scoped => true);
CALL journey_track('ledger_transactions', 'transaction', scoped => true, soft => true);
CALL journey_track('ledger_captures', 'capture', scoped => true);
CALL journey_track('capture_rules', 'capture_rule');
CALL journey_track('category_rules', 'category_rule');
CALL journey_track('budgets', 'budget', scoped => true);
CALL journey_track('savings_goals', 'savings_goal');
