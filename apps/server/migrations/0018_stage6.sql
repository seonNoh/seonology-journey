-- 6단계. 정기 지출과 할부의 중복 방지, 결제 수집과 명세서와 메일의 원문, 예약 초안, 초기 규칙
-- 잔액만 공개한 계정의 카드 대금과 정기 지출도 소유자에게만 보낸다. 상대에게는 이름과 잔액만 보인다.
CREATE OR REPLACE FUNCTION journey_follow_account() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  SELECT CASE WHEN a.visibility <> 'shared' THEN a.owner_sub END INTO NEW.visible_to
  FROM ledger_accounts a WHERE a.id = NEW.account_id;
  RETURN NEW;
END $$;

-- 정기 지출의 예정일. 사람이 거래 날짜를 고쳐도 같은 회차를 다시 만들지 않는다.
ALTER TABLE ledger_transactions
  ADD COLUMN recurring_on date,
  ADD CONSTRAINT ledger_transactions_recurring_once UNIQUE (recurring_id, recurring_on);
CREATE INDEX ledger_tx_warranty_idx ON ledger_transactions (warranty_until) WHERE warranty_until IS NOT NULL AND deleted_at IS NULL;
CREATE INDEX ledger_entries_statement_idx ON ledger_entries (statement_id) WHERE statement_id IS NOT NULL;
CREATE INDEX card_statements_due_idx ON card_statements (due_on);

CREATE TABLE recurring_dismissals (                          -- 정기 지출 후보에서 뺀 가게
  merchant_id   uuid        PRIMARY KEY REFERENCES merchants(id) ON DELETE CASCADE,
  dismissed_by  text        NOT NULL REFERENCES users(sub) ON DELETE CASCADE,
  created_at    timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE installment_charges (                           -- 할부 회차. 원금의 합은 결제 금액과 같다
  plan_id             uuid     NOT NULL REFERENCES installment_plans(id) ON DELETE CASCADE,
  seq                 smallint NOT NULL CHECK (seq >= 1),
  due_on              date     NOT NULL,
  principal_minor     bigint   NOT NULL CHECK (principal_minor >= 0),
  fee_minor           bigint   NOT NULL DEFAULT 0 CHECK (fee_minor >= 0),
  statement_id        uuid     REFERENCES card_statements(id) ON DELETE SET NULL,
  fee_transaction_id  uuid     REFERENCES ledger_transactions(id) ON DELETE SET NULL,
  fee_state           text     NOT NULL DEFAULT 'open' CHECK (fee_state IN ('open', 'voided', 'dropped')),  -- voided는 구매와 함께 취소, dropped는 사람이 지움
  PRIMARY KEY (plan_id, seq)
);
CREATE INDEX installment_charges_due_idx ON installment_charges (due_on);

CREATE TABLE ledger_imports (                                -- 올린 명세서. 확정하지 않으면 하루 뒤 지우고, 확정하면 원본을 30일 뒤 비운다
  id              uuid        PRIMARY KEY,
  owner_sub       text        NOT NULL REFERENCES users(sub) ON DELETE CASCADE,
  account_id      uuid        NOT NULL REFERENCES ledger_accounts(id),
  profile_id      uuid        REFERENCES import_profiles(id) ON DELETE SET NULL,
  spec            jsonb,                                     -- 미리 보기에 쓴 열 지정
  encoding        text        NOT NULL,
  sha256          bytea       NOT NULL,
  raw_enc         bytea,
  raw_key_id      text,
  raw_expires_at  timestamptz NOT NULL,
  state           text        NOT NULL DEFAULT 'previewed' CHECK (state IN ('previewed', 'committed', 'done', 'failed')),
  excluded_lines  integer[]   NOT NULL DEFAULT '{}',         -- 확정할 때 뺀 줄. 다른 내용으로 다시 확정하면 거절한다
  committed_at    timestamptz,
  created_at      timestamptz NOT NULL DEFAULT now(),
  updated_at      timestamptz NOT NULL DEFAULT now(),
  CHECK ((raw_enc IS NULL) = (raw_key_id IS NULL))
);
CREATE INDEX ledger_imports_raw_idx ON ledger_imports (raw_expires_at);

CREATE TABLE mail_messages (                                 -- 처리한 메일. 같은 메일은 한 번만 처리한다
  id              uuid        PRIMARY KEY,
  message_key     bytea       NOT NULL,                      -- Message-ID의 HMAC-SHA256. 보낸 사람이 정하는 값이므로 사람마다 따로 확인한다
  owner_sub       text        NOT NULL REFERENCES users(sub) ON DELETE CASCADE,
  kind            text        CHECK (kind IN ('payment', 'booking', 'receipt', 'other')),
  state           text        NOT NULL DEFAULT 'queued' CHECK (state IN ('queued', 'done', 'failed')),
  failure_code    text,
  subject_enc     bytea,                                     -- 메일 목록에 보여 줄 제목. 원문과 같은 키로 암호화하고 함께 비운다
  raw_enc         bytea,
  raw_key_id      text,
  raw_expires_at  timestamptz NOT NULL,
  received_at     timestamptz NOT NULL,
  created_at      timestamptz NOT NULL DEFAULT now(),
  updated_at      timestamptz NOT NULL DEFAULT now(),
  CHECK ((raw_enc IS NULL) = (raw_key_id IS NULL)),
  CHECK (subject_enc IS NULL OR raw_key_id IS NOT NULL),
  UNIQUE (owner_sub, message_key)
);
CREATE INDEX mail_messages_raw_idx ON mail_messages (raw_expires_at);
CREATE INDEX mail_messages_list_idx ON mail_messages (owner_sub, received_at DESC, id DESC);

ALTER TABLE ledger_captures
  ADD COLUMN kind         text NOT NULL DEFAULT 'payment' CHECK (kind IN ('payment', 'refund', 'charge', 'transfer', 'cancel', 'correction')),
  ADD COLUMN occurred_on  date,                              -- 명세서처럼 시각을 모르는 결제
  ADD COLUMN occurred_tz  text NOT NULL DEFAULT 'Asia/Tokyo',
  ADD COLUMN card_last4   text CHECK (card_last4 ~ '^[0-9]{4}$'),
  ADD COLUMN import_id    uuid REFERENCES ledger_imports(id) ON DELETE SET NULL,
  ADD COLUMN mail_id      uuid REFERENCES mail_messages(id) ON DELETE SET NULL,
  ADD COLUMN review_at    timestamptz,                       -- 확인함에 올린 시각. 비어 있으면 서버가 아직 연결을 기다린다
  ADD CONSTRAINT ledger_captures_raw_key CHECK ((raw_enc IS NULL) = (raw_key_id IS NULL));
CREATE INDEX ledger_captures_tx_idx ON ledger_captures (transaction_id) WHERE transaction_id IS NOT NULL;
CREATE INDEX ledger_captures_account_idx ON ledger_captures (account_id, occurred_on);
CREATE INDEX ledger_captures_import_idx ON ledger_captures (import_id) WHERE import_id IS NOT NULL;
CREATE INDEX ledger_captures_mail_idx ON ledger_captures (mail_id) WHERE mail_id IS NOT NULL;
CREATE INDEX ledger_captures_review_idx ON ledger_captures (owner_sub, created_at) WHERE state = 'waiting' AND review_at IS NOT NULL;

ALTER TABLE receipt_scans                                    -- 예약 초안의 처리 방법과 결과
  ADD COLUMN mail_id         uuid REFERENCES mail_messages(id) ON DELETE SET NULL,
  ADD COLUMN booking_action  text CHECK (booking_action IN ('create', 'update', 'cancel')),
  ADD COLUMN booking_card_id uuid REFERENCES plan_cards(id) ON DELETE SET NULL,
  ADD COLUMN booking_state   text CHECK (booking_state IN ('open', 'accepted', 'dismissed'));
CREATE INDEX receipt_scans_booking_idx ON receipt_scans (created_at) WHERE booking_state = 'open' AND deleted_at IS NULL;
CREATE INDEX receipt_scans_mail_idx ON receipt_scans (mail_id) WHERE mail_id IS NOT NULL;
-- 5단계까지 만든 예약 초안. 원본 사진이 일정 카드에 붙어 있으면 이미 처리한 초안이다.
UPDATE receipt_scans s SET booking_action = 'create', booking_state = CASE WHEN EXISTS (
    SELECT 1 FROM media_items m WHERE m.id::text = s.raw_result->'booking'->>'media_id' AND m.card_id IS NOT NULL) THEN 'accepted' ELSE 'open' END
WHERE s.raw_result->>'booking' IS NOT NULL;

CREATE TABLE budget_forecasts (                              -- 이틀 연속 초과를 확인할 하루 한 번의 예상
  user_sub             text   NOT NULL REFERENCES users(sub) ON DELETE CASCADE,
  on_date              date   NOT NULL,
  month                date   NOT NULL,
  forecast_minor_jpy   bigint NOT NULL,
  budget_minor_jpy     bigint NOT NULL,
  PRIMARY KEY (user_sub, on_date)
);

-- 패키지 이름을 휴대폰에서 확인할 때까지 끈다.
INSERT INTO capture_rules (id, package_name, issuer, spec, enabled) VALUES
  (journey_uuidv7(), 'unconfirmed.smbc.vpass', '三井住友カード', $j${"title":"ご利用のお知らせ","body":"◇利用日：(?<at>\\d{4}/\\d{2}/\\d{2} \\d{2}:\\d{2})[\\s\\S]*?◇ご利用先店名：(?<merchant>.+?)\\n[\\s\\S]*?◇利用金額：(?<amount>[\\d,]+)円","at_format":"yyyy/MM/dd HH:mm","timezone":"Asia/Tokyo","currency":"JPY","kind":"payment"}$j$, false);

INSERT INTO import_profiles (id, name, builtin, spec) VALUES
  (journey_uuidv7(), 'PayPay', true, $j${"encodings":["utf-8"],"header":true,"date_formats":["2006/01/02 15:04:05","2006/01/02 15:04","2006/01/02"],"columns":{"date":"取引日","out":"出金金額（円）","in":"入金金額（円）","foreign_out":"海外出金金額","foreign_currency":"通貨","rate":"変換レート（円）","country":"利用国","kind":"取引内容","merchant":"取引先","method":"取引方法","installment":"支払い区分","user":"利用者","external_id":"取引番号"},"dedup":["external_id"]}$j$),
  (journey_uuidv7(), '楽天カード', true, $j${"encodings":["utf-8-bom"],"header":true,"date_formats":["2006/01/02"],"columns":{"date":"利用日","merchant":"利用店名・商品名","user":"利用者","installment":"支払方法","out":"利用金額","fee":"支払手数料"},"skip_rows_without_date":true,"dedup":["account","date","merchant","out","ordinal"]}$j$),
  (journey_uuidv7(), '三井住友カード', true, $j${"encodings":["cp932"],"header":false,"date_formats":["2006/01/02"],"columns":{"date":0,"merchant":1,"out":2,"installment":3,"installment_no":4,"billed":5,"note":6},"skip_rows_without_date":true,"dedup":["account","date","merchant","out","ordinal"]}$j$),
  (journey_uuidv7(), '三菱UFJ銀行', true, $j${"encodings":["cp932"],"header":true,"date_formats":["2006/1/2","2006/01/02"],"columns":{"date":"日付","kind":"摘要","merchant":"摘要内容","out":"支払い金額","in":"預かり金額","balance":"差引残高","note":"メモ"},"dedup":["account","date","merchant","out","in","balance"]}$j$),
  (journey_uuidv7(), 'Money Forward ME', true, $j${"encodings":["cp932","utf-8"],"header":true,"date_formats":["2006/01/02"],"columns":{"include":"計算対象","date":"日付","merchant":"内容","signed":"金額（円）","account":"保有金融機関","category":"大項目","subcategory":"中項目","note":"メモ","transfer":"振替","external_id":"ID"},"exclude_when":{"計算対象":"0"},"transfer_when":{"振替":"1"},"dedup":["external_id"]}$j$),
  (journey_uuidv7(), 'Zaim', true, $j${"encodings":["utf-8","cp932"],"header":true,"date_formats":["2006-01-02","2006/01/02"],"columns":{"date":"日付","kind":"方法","category":"カテゴリ","subcategory":"カテゴリの内訳","from":"支払元","to":"入金先","item":"品目","note":"メモ","merchant":"お店","currency":"通貨","in":"収入","out":"支出","transfer_amount":"振替","original":"通貨変換前の金額","include":"集計の設定"},"dedup":["date","merchant","item","in","out","ordinal"]}$j$);

-- 여행 중 지출 알림은 여행지의 21시에 보내므로 매시 확인한다.
INSERT INTO schedules (name, cron, timezone, next_run_at) VALUES ('ledger.trip_spend', '0 * * * *', 'Asia/Tokyo', now());
