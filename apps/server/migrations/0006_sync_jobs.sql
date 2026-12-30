-- 변경 순번, 멱등 처리, 예약 작업, 알림함, 휴지통
CREATE EXTENSION IF NOT EXISTS pg_trgm;

-- UUIDv7. 이관과 초기 자료에만 사용하고 평소에는 앱이 만든다.
CREATE FUNCTION journey_uuidv7() RETURNS uuid LANGUAGE sql VOLATILE AS $$
  SELECT encode(
    set_bit(set_bit(
      overlay(uuid_send(gen_random_uuid())
              PLACING substring(int8send(floor(extract(epoch FROM clock_timestamp()) * 1000)::bigint) FROM 3)
              FROM 1 FOR 6),
      52, 1), 53, 1), 'hex')::uuid
$$;

CREATE TABLE sync_head (
  id         smallint PRIMARY KEY DEFAULT 1 CHECK (id = 1),
  last_seq   bigint   NOT NULL DEFAULT 0,
  first_seq  bigint   NOT NULL DEFAULT 1                    -- 보관 중인 가장 오래된 순번
);
INSERT INTO sync_head DEFAULT VALUES;

CREATE TABLE sync_changes (
  seq         bigint      PRIMARY KEY,
  entity      text        NOT NULL,
  entity_id   text        NOT NULL,
  op          text        NOT NULL CHECK (op IN ('upsert', 'delete')),
  version     integer,
  visible_to  text        REFERENCES users(sub) ON DELETE CASCADE,   -- NULL이면 두 사람 모두
  changed_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX sync_changes_entity_idx ON sync_changes (entity, entity_id, seq DESC);
CREATE INDEX sync_changes_changed_idx ON sync_changes (changed_at);

-- 인자: 이름, 키 열, visible_to 사용 여부, deleted_at 사용 여부
-- 커밋 직전에 실행되므로 순번과 커밋 순서가 같고, 잠금 순서가 엇갈리지 않는다.
CREATE FUNCTION journey_track_change() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
  key_col  text    := TG_ARGV[1];
  scoped   boolean := TG_ARGV[2]::boolean;
  soft     boolean := TG_ARGV[3]::boolean;
  gone     boolean := TG_OP = 'DELETE';
  row_id   text;
  row_ver  integer;
  vis_new  text;
  vis_old  text;
  head     bigint;
BEGIN
  IF gone THEN
    EXECUTE format('SELECT ($1).%I::text', key_col) INTO row_id USING OLD;
  ELSE
    EXECUTE format('SELECT ($1).%I::text, ($1).version', key_col) INTO row_id, row_ver USING NEW;
    IF soft THEN
      EXECUTE 'SELECT ($1).deleted_at IS NOT NULL' INTO gone USING NEW;
    END IF;
  END IF;
  IF scoped THEN
    IF TG_OP <> 'INSERT' THEN EXECUTE 'SELECT ($1).visible_to' INTO vis_old USING OLD; END IF;
    IF TG_OP = 'DELETE' THEN vis_new := vis_old;
    ELSE EXECUTE 'SELECT ($1).visible_to' INTO vis_new USING NEW; END IF;
  END IF;

  UPDATE sync_head SET last_seq = last_seq + 1 RETURNING last_seq INTO head;
  INSERT INTO sync_changes (seq, entity, entity_id, op, version, visible_to)
  VALUES (head, TG_ARGV[0], row_id, CASE WHEN gone THEN 'delete' ELSE 'upsert' END, row_ver, vis_new);

  -- 공개에서 비공개로 바뀌면 상대 기기의 사본을 지운다.
  IF scoped AND TG_OP = 'UPDATE' AND vis_new IS NOT NULL AND vis_old IS DISTINCT FROM vis_new THEN
    INSERT INTO sync_changes (seq, entity, entity_id, op, version, visible_to)
    SELECT head + row_number() OVER (ORDER BY u.sub), TG_ARGV[0], row_id, 'delete', row_ver, u.sub
    FROM users u WHERE u.sub <> vis_new;
    UPDATE sync_head SET last_seq = (SELECT max(seq) FROM sync_changes);
  END IF;

  PERFORM pg_notify('journey_sync', '');
  RETURN NULL;
END $$;

CREATE PROCEDURE journey_track(tbl regclass, entity text, key_col text DEFAULT 'id',
                               scoped boolean DEFAULT false, soft boolean DEFAULT false)
LANGUAGE plpgsql AS $$
BEGIN
  EXECUTE format(
    'CREATE CONSTRAINT TRIGGER track_change AFTER INSERT OR UPDATE OR DELETE ON %s
     DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION journey_track_change(%L, %L, %L, %L)',
    tbl, entity, key_col, scoped, soft);
END $$;

CREATE TABLE idempotency_keys (
  user_sub      text        NOT NULL REFERENCES users(sub) ON DELETE CASCADE,
  key           uuid        NOT NULL,
  method        text        NOT NULL,
  path          text        NOT NULL,
  request_hash  bytea       NOT NULL,
  status_code   smallint,
  response      jsonb,
  created_at    timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (user_sub, key)
);
CREATE INDEX idempotency_keys_created_idx ON idempotency_keys (created_at);

CREATE TABLE schedules (
  name         text        PRIMARY KEY,
  cron         text        NOT NULL,                        -- 분 시 일 월 요일
  timezone     text        NOT NULL DEFAULT 'Asia/Tokyo',
  next_run_at  timestamptz NOT NULL,
  last_run_at  timestamptz,
  enabled      boolean     NOT NULL DEFAULT true
);

CREATE TABLE user_settings (
  user_sub    text        PRIMARY KEY REFERENCES users(sub) ON DELETE CASCADE,
  settings    jsonb       NOT NULL DEFAULT '{}',
  version     integer     NOT NULL DEFAULT 1,
  updated_at  timestamptz NOT NULL DEFAULT now(),
  visible_to  text        GENERATED ALWAYS AS (user_sub) STORED
);

CREATE TABLE notifications (
  id          uuid        PRIMARY KEY,
  user_sub    text        NOT NULL REFERENCES users(sub) ON DELETE CASCADE,
  kind        text        NOT NULL,
  dedup_key   text        NOT NULL,
  params      jsonb       NOT NULL DEFAULT '{}',            -- 문장은 기기 언어로 화면에서 조립
  link        text,
  created_at  timestamptz NOT NULL DEFAULT now(),
  sent_at     timestamptz,
  read_at     timestamptz,
  version     integer     NOT NULL DEFAULT 1,
  visible_to  text        GENERATED ALWAYS AS (user_sub) STORED,
  UNIQUE (user_sub, dedup_key)
);
CREATE INDEX notifications_unread_idx ON notifications (user_sub, created_at DESC) WHERE read_at IS NULL;

ALTER TABLE outbox_jobs
  ADD COLUMN lease_until timestamptz,
  ADD COLUMN owner_sub   text,
  ADD COLUMN progress    real;
CREATE INDEX outbox_jobs_done_idx ON outbox_jobs (updated_at) WHERE status = 'done';

ALTER TABLE trips
  ADD COLUMN copied_from uuid REFERENCES trips(id) ON DELETE SET NULL,
  ADD COLUMN deleted_at  timestamptz;
ALTER TABLE trip_days
  ADD COLUMN story       text,                              -- 하루 이야기
  ADD COLUMN story_state text NOT NULL DEFAULT 'none' CHECK (story_state IN ('none', 'draft', 'edited')),
  ADD COLUMN updated_at  timestamptz NOT NULL DEFAULT now();
ALTER TABLE plan_cards
  ADD COLUMN is_fixed    boolean NOT NULL DEFAULT false,    -- 예약 시각이 정해진 카드
  ADD COLUMN cost_state  text    NOT NULL DEFAULT 'estimated' CHECK (cost_state IN ('estimated', 'reserved', 'paid')),
  ADD COLUMN deleted_at  timestamptz;
ALTER TABLE checklists
  ADD COLUMN assignee_sub text REFERENCES users(sub),
  ADD COLUMN due_on       date,
  ADD COLUMN deleted_at   timestamptz;
CREATE TABLE checklist_templates (
  id          uuid        PRIMARY KEY,
  name        text        NOT NULL,
  items       jsonb       NOT NULL,                         -- [{"group":"packing","title":"…"}]
  season      text        CHECK (season IN ('spring', 'summer', 'autumn', 'winter')),
  version     integer     NOT NULL DEFAULT 1,
  updated_at  timestamptz NOT NULL DEFAULT now()
);

CALL journey_track('trips', 'trip', soft => true);
CALL journey_track('trip_days', 'trip_day');
CALL journey_track('plan_cards', 'plan_card', soft => true);
CALL journey_track('checklists', 'checklist', soft => true);
CALL journey_track('checklist_templates', 'checklist_template');
CALL journey_track('user_settings', 'user_settings', 'user_sub', scoped => true);
CALL journey_track('notifications', 'notification', scoped => true);
