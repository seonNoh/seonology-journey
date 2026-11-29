CREATE EXTENSION IF NOT EXISTS postgis;
CREATE EXTENSION IF NOT EXISTS vector;
CREATE EXTENSION IF NOT EXISTS pgcrypto;

CREATE TABLE users (
  sub               text        PRIMARY KEY,
  username          text        NOT NULL UNIQUE CHECK (username IN ('seon', 'kkogu')),
  display_name      text        NOT NULL,
  role              text        NOT NULL DEFAULT 'journey-admin' CHECK (role = 'journey-admin'),
  home_tz           text        NOT NULL DEFAULT 'Asia/Seoul',
  created_at        timestamptz NOT NULL DEFAULT now(),
  last_login_at     timestamptz
);

CREATE TABLE trips (
  id                uuid        PRIMARY KEY,
  title             text        NOT NULL,
  summary           text,
  countries         text[]      NOT NULL DEFAULT '{JP}',
  regions           text[]      NOT NULL DEFAULT '{}',
  start_date        date        NOT NULL,
  end_date          date        NOT NULL,
  timezone          text        NOT NULL DEFAULT 'Asia/Tokyo',
  status            text        NOT NULL CHECK (status IN ('planning', 'ongoing', 'completed')),
  cover_media_id    uuid,
  budget_krw        bigint,
  budget_jpy        bigint,
  live_share_on     boolean     NOT NULL DEFAULT false,
  tags              text[]      NOT NULL DEFAULT '{}',
  created_by        text        NOT NULL REFERENCES users(sub),
  updated_by        text        NOT NULL REFERENCES users(sub),
  version           integer     NOT NULL DEFAULT 1,
  created_at        timestamptz NOT NULL DEFAULT now(),
  updated_at        timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE trip_days (
  id                uuid        PRIMARY KEY,
  trip_id           uuid        NOT NULL REFERENCES trips(id) ON DELETE CASCADE,
  day_number        integer     NOT NULL,
  travel_date       date        NOT NULL,
  region_label      text,
  daily_note        text,
  UNIQUE (trip_id, day_number),
  UNIQUE (trip_id, travel_date)
);

CREATE TABLE plan_cards (
  id                uuid        PRIMARY KEY,
  trip_id           uuid        NOT NULL REFERENCES trips(id) ON DELETE CASCADE,
  day_id            uuid        REFERENCES trip_days(id) ON DELETE SET NULL,
  category          text        NOT NULL CHECK (category IN (
                      'schedule', 'transit', 'lodging', 'dining', 'visit_candidate', 'etc'
                    )),
  status            text        NOT NULL DEFAULT 'planned' CHECK (status IN (
                      'candidate', 'planned', 'confirmed', 'completed', 'skipped'
                    )),
  title             text        NOT NULL,
  subtitle          text,
  start_at          timestamptz,
  end_at            timestamptz,
  timezone          text        NOT NULL DEFAULT 'Asia/Tokyo',
  all_day           boolean     NOT NULL DEFAULT false,
  sort_order        double precision NOT NULL DEFAULT 1000,
  country_code      text        CHECK (country_code IN ('KR', 'JP', 'OTHER')),
  place_name        text,
  place_name_local  text,
  address           text,
  geom              geography(Point, 4326),
  geofence_radius_m integer     NOT NULL DEFAULT 350,
  external_provider text,
  external_place_id text,
  cost_amount       numeric(12,2),
  cost_currency     text        DEFAULT 'JPY',
  booking_ref       text,
  notes             text,
  calendar_sync_on  boolean     NOT NULL DEFAULT true,
  alarm_minutes     integer[]   NOT NULL DEFAULT '{60}',
  details           jsonb       NOT NULL DEFAULT '{}'::jsonb,
  created_by        text        NOT NULL REFERENCES users(sub),
  updated_by        text        NOT NULL REFERENCES users(sub),
  version           integer     NOT NULL DEFAULT 1,
  created_at        timestamptz NOT NULL DEFAULT now(),
  updated_at        timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX plan_cards_trip_cat_idx ON plan_cards (trip_id, category, sort_order);
CREATE INDEX plan_cards_trip_day_idx ON plan_cards (trip_id, day_id, sort_order);
CREATE INDEX plan_cards_geom_gix ON plan_cards USING GIST (geom);

CREATE TABLE media_items (
  id                uuid        PRIMARY KEY,
  trip_id           uuid        REFERENCES trips(id) ON DELETE SET NULL,
  day_id            uuid        REFERENCES trip_days(id) ON DELETE SET NULL,
  card_id           uuid        REFERENCES plan_cards(id) ON DELETE SET NULL,
  uploader_sub      text        NOT NULL REFERENCES users(sub),
  media_type        text        NOT NULL CHECK (media_type IN ('photo', 'video', 'voucher')),
  r2_original_key   text        NOT NULL UNIQUE,
  r2_thumb_sm_key   text,
  r2_thumb_lg_key   text,
  sha256_hex        char(64)    NOT NULL,
  mime_type         text        NOT NULL,
  byte_size         bigint      NOT NULL,
  width_px          integer,
  height_px         integer,
  taken_at          timestamptz,
  taken_tz          text,
  geom              geography(Point, 4326),
  place_label       text,
  camera_make_model text,
  exif_raw          jsonb       NOT NULL DEFAULT '{}'::jsonb,
  ai_status         text        NOT NULL DEFAULT 'pending' CHECK (ai_status IN ('pending', 'done', 'failed')),
  ai_tags           text[]      NOT NULL DEFAULT '{}',
  ai_scene          text,
  ai_caption        text,
  ai_score          real,
  burst_group_id    uuid,
  is_group_primary  boolean     NOT NULL DEFAULT true,
  is_favorite       boolean     NOT NULL DEFAULT false,
  embedding         vector(1024),
  created_at        timestamptz NOT NULL DEFAULT now()
);

CREATE UNIQUE INDEX media_items_trip_sha256_uidx ON media_items (trip_id, sha256_hex);
CREATE INDEX media_items_trip_taken_idx ON media_items (trip_id, taken_at DESC);
CREATE INDEX media_items_geom_gix ON media_items USING GIST (geom);
CREATE INDEX media_items_embedding_hnsw ON media_items USING hnsw (embedding vector_cosine_ops);

CREATE TABLE expenses (
  id                uuid        PRIMARY KEY,
  trip_id           uuid        NOT NULL REFERENCES trips(id) ON DELETE CASCADE,
  day_id            uuid        REFERENCES trip_days(id) ON DELETE SET NULL,
  card_id           uuid        REFERENCES plan_cards(id) ON DELETE SET NULL,
  receipt_media_id  uuid        REFERENCES media_items(id) ON DELETE SET NULL,
  category          text        NOT NULL,
  merchant_name     text        NOT NULL,
  amount            numeric(12,2) NOT NULL,
  currency          text        NOT NULL DEFAULT 'JPY',
  payment_method    text        NOT NULL DEFAULT 'card',
  spent_at          timestamptz NOT NULL DEFAULT now(),
  notes             text,
  created_by        text        NOT NULL REFERENCES users(sub)
);

CREATE TABLE checklists (
  id                uuid        PRIMARY KEY,
  trip_id           uuid        NOT NULL REFERENCES trips(id) ON DELETE CASCADE,
  group_name        text        NOT NULL CHECK (group_name IN ('packing', 'booking', 'todo', 'shopping')),
  title             text        NOT NULL,
  is_checked        boolean     NOT NULL DEFAULT false,
  sort_order        double precision NOT NULL DEFAULT 1000,
  updated_by        text        REFERENCES users(sub),
  updated_at        timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE calendar_connections (
  user_sub          text        PRIMARY KEY REFERENCES users(sub) ON DELETE CASCADE,
  google_email      text        NOT NULL,
  target_calendar_id text       NOT NULL DEFAULT 'primary',
  encrypted_token   bytea       NOT NULL,
  sync_enabled      boolean     NOT NULL DEFAULT true,
  updated_at        timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE calendar_event_mappings (
  card_id           uuid         NOT NULL REFERENCES plan_cards(id) ON DELETE CASCADE,
  calendar_id       text        NOT NULL,
  google_event_id   text        NOT NULL,
  etag              text,
  last_synced_ver   integer     NOT NULL,
  last_synced_at    timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (card_id, calendar_id)
);

CREATE TABLE provider_cache (
  cache_key         text        PRIMARY KEY,
  provider          text        NOT NULL,
  payload           jsonb       NOT NULL,
  expires_at        timestamptz NOT NULL
);

CREATE TABLE outbox_jobs (
  id                uuid        PRIMARY KEY,
  job_type          text        NOT NULL,
  dedup_key         text        UNIQUE,
  payload           jsonb       NOT NULL,
  status            text        NOT NULL DEFAULT 'queued' CHECK (status IN ('queued', 'running', 'done', 'dead')),
  attempts          integer     NOT NULL DEFAULT 0,
  max_attempts      integer     NOT NULL DEFAULT 5,
  next_run_at       timestamptz NOT NULL DEFAULT now(),
  last_error        text,
  created_at        timestamptz NOT NULL DEFAULT now(),
  updated_at        timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX outbox_jobs_poll_idx ON outbox_jobs (status, next_run_at) WHERE status = 'queued';
