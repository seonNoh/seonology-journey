-- 위치 신호, 이동 경로, 추천, 통합 검색, 의견, 공유, 내보내기
CREATE TABLE location_points (                               -- 30일 뒤 삭제
  user_sub     text        NOT NULL REFERENCES users(sub) ON DELETE CASCADE,
  recorded_at  timestamptz NOT NULL,
  geom         geography(Point, 4326) NOT NULL,
  accuracy_m   real,
  source       text        NOT NULL CHECK (source IN ('fused', 'geofence', 'photo', 'timeline')),
  PRIMARY KEY (user_sub, recorded_at)
);
CREATE TABLE trip_tracks (
  id           uuid        PRIMARY KEY,
  trip_id      uuid        NOT NULL REFERENCES trips(id) ON DELETE CASCADE,
  day_id       uuid        REFERENCES trip_days(id) ON DELETE SET NULL,
  user_sub     text        NOT NULL REFERENCES users(sub),
  mode         text        NOT NULL CHECK (mode IN ('walk', 'transit', 'car', 'unknown')),
  started_at   timestamptz NOT NULL,
  ended_at     timestamptz NOT NULL,
  geom         geography(LineString, 4326) NOT NULL,         -- 단순화한 선
  distance_m   integer     NOT NULL,
  version      integer     NOT NULL DEFAULT 1,
  UNIQUE (user_sub, started_at)
);
CREATE INDEX trip_tracks_trip_idx ON trip_tracks (trip_id, started_at);

CREATE TABLE area_weather (
  area_code   text        NOT NULL REFERENCES areas(code) ON DELETE CASCADE,
  on_date     date        NOT NULL,
  code        smallint,                                      -- WMO 날씨 코드
  temp_max    real,
  temp_min    real,
  rain_mm     real,
  rain_prob   smallint,
  snow_cm     real,
  fetched_at  timestamptz NOT NULL,
  PRIMARY KEY (area_code, on_date)
);
CREATE TABLE recommendations (
  id           uuid        PRIMARY KEY,
  kind         text        NOT NULL CHECK (kind IN ('nearby', 'weekend', 'revisit')),
  for_on       date        NOT NULL,
  user_sub     text        REFERENCES users(sub) ON DELETE CASCADE,  -- NULL이면 두 사람 공동
  rank         smallint    NOT NULL,
  place_id     uuid        REFERENCES places(id) ON DELETE CASCADE,
  area_code    text        REFERENCES areas(code) ON DELETE CASCADE,
  score        real        NOT NULL,
  reasons      jsonb       NOT NULL,                         -- [{"code":"near","minutes":6}]
  computed_at  timestamptz NOT NULL DEFAULT now(),
  dismissed_at timestamptz,
  UNIQUE NULLS NOT DISTINCT (kind, for_on, user_sub, rank),
  CHECK (place_id IS NOT NULL OR area_code IS NOT NULL)
);

CREATE TABLE search_documents (
  entity       text        NOT NULL,
  entity_id    text        NOT NULL,
  visible_to   text        REFERENCES users(sub) ON DELETE CASCADE,
  title        text        NOT NULL,
  body         text        NOT NULL DEFAULT '',
  occurred_on  date,
  trip_id      uuid        REFERENCES trips(id) ON DELETE CASCADE,
  place_id     uuid        REFERENCES places(id) ON DELETE CASCADE,
  embedding    vector(1024),
  updated_at   timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (entity, entity_id)
);
CREATE INDEX search_documents_trgm ON search_documents USING gin ((title || ' ' || body) gin_trgm_ops);
CREATE INDEX search_documents_hnsw ON search_documents USING hnsw (embedding vector_cosine_ops);
CREATE INDEX search_documents_date_idx ON search_documents (occurred_on DESC);

CREATE TABLE comments (
  id          uuid        PRIMARY KEY,
  entity      text        NOT NULL CHECK (entity IN ('plan_card', 'transaction', 'media', 'visit', 'wish_place')),
  entity_id   uuid        NOT NULL,
  author_sub  text        NOT NULL REFERENCES users(sub),
  body        text        NOT NULL CHECK (char_length(body) <= 500),
  version     integer     NOT NULL DEFAULT 1,
  created_at  timestamptz NOT NULL DEFAULT now(),
  updated_at  timestamptz NOT NULL DEFAULT now(),
  deleted_at  timestamptz
);
CREATE INDEX comments_entity_idx ON comments (entity, entity_id, created_at) WHERE deleted_at IS NULL;

CREATE TABLE share_links (
  id              uuid        PRIMARY KEY,
  token_sha256    bytea       NOT NULL UNIQUE,
  kind            text        NOT NULL CHECK (kind IN ('trip', 'album')),
  trip_id         uuid        REFERENCES trips(id) ON DELETE CASCADE,
  album_id        uuid        REFERENCES albums(id) ON DELETE CASCADE,
  title           text        NOT NULL,
  include_plan    boolean     NOT NULL DEFAULT false,
  allow_original  boolean     NOT NULL DEFAULT false,
  created_by      text        NOT NULL REFERENCES users(sub),
  created_at      timestamptz NOT NULL DEFAULT now(),
  expires_at      timestamptz NOT NULL,
  revoked_at      timestamptz,
  view_count      integer     NOT NULL DEFAULT 0,
  CHECK ((kind = 'trip') = (trip_id IS NOT NULL) AND (kind = 'album') = (album_id IS NOT NULL)),
  CHECK (expires_at <= created_at + interval '90 days')
);

CREATE TABLE exports (
  id            uuid        PRIMARY KEY,
  requested_by  text        NOT NULL REFERENCES users(sub),
  kind          text        NOT NULL CHECK (kind IN ('ledger_csv', 'all_json', 'trip_zip')),
  params        jsonb       NOT NULL DEFAULT '{}',
  state         text        NOT NULL DEFAULT 'queued' CHECK (state IN ('queued', 'running', 'done', 'failed')),
  r2_key        text,
  byte_size     bigint,
  created_at    timestamptz NOT NULL DEFAULT now(),
  expires_at    timestamptz
);

CALL journey_track('trip_tracks', 'track');
CALL journey_track('comments', 'comment', soft => true);
