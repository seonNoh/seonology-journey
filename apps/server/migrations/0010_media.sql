-- 이어 올리기, 재생본, 묶음, 앨범, 휴지통
ALTER TABLE media_items
  ADD COLUMN taken_on           date,                        -- 촬영지 날짜
  ADD COLUMN place_id           uuid    REFERENCES places(id),
  ADD COLUMN visit_id           uuid    REFERENCES place_visits(id) ON DELETE SET NULL,
  ADD COLUMN area_code          text,
  ADD COLUMN original_name      text,
  ADD COLUMN source             text    NOT NULL DEFAULT 'web' CHECK (source IN ('web', 'android')),
  ADD COLUMN duration_ms        integer,
  ADD COLUMN is_motion_photo    boolean NOT NULL DEFAULT false,
  ADD COLUMN dhash              bit(64),
  ADD COLUMN sharpness          real,
  ADD COLUMN primary_locked     boolean NOT NULL DEFAULT false,   -- 사용자가 고른 대표
  ADD COLUMN processing_status  text    NOT NULL DEFAULT 'ready' CHECK (processing_status IN ('pending', 'ready', 'failed')),
  ADD COLUMN original_state     text    NOT NULL DEFAULT 'stored' CHECK (original_state IN ('pending', 'stored', 'skipped')),  -- 동영상은 재생본이 먼저 올라온다
  ADD COLUMN updated_at         timestamptz NOT NULL DEFAULT now(),
  ADD COLUMN deleted_at         timestamptz;
CREATE INDEX media_items_taken_idx ON media_items (taken_at DESC, id DESC) WHERE deleted_at IS NULL;
CREATE INDEX media_items_visit_idx ON media_items (visit_id) WHERE visit_id IS NOT NULL;
CREATE INDEX media_items_place_idx ON media_items (place_id) WHERE place_id IS NOT NULL;
CREATE INDEX media_items_burst_idx ON media_items (burst_group_id) WHERE burst_group_id IS NOT NULL;
CREATE INDEX media_items_trash_idx ON media_items (deleted_at) WHERE deleted_at IS NOT NULL;
CREATE UNIQUE INDEX media_items_daily_sha_uidx ON media_items (sha256_hex) WHERE trip_id IS NULL AND deleted_at IS NULL;

CREATE TABLE media_variants (
  media_id    uuid        NOT NULL REFERENCES media_items(id) ON DELETE CASCADE,
  kind        text        NOT NULL CHECK (kind IN ('sm', 'lg', 'poster', 'playback', 'preview', 'motion')),
  r2_key      text        NOT NULL UNIQUE,
  mime_type   text        NOT NULL,
  byte_size   bigint      NOT NULL,
  width_px    integer,
  height_px   integer,
  created_at  timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (media_id, kind)
);

CREATE TABLE media_uploads (
  id            uuid        PRIMARY KEY,
  media_id      uuid        NOT NULL,                        -- 완료되면 media_items.id
  role          text        NOT NULL CHECK (role IN ('original', 'playback', 'poster', 'preview', 'motion')),
  trip_id       uuid        REFERENCES trips(id) ON DELETE CASCADE,
  r2_key        text        NOT NULL UNIQUE,
  r2_upload_id  text,                                        -- 여러 조각으로 올릴 때만
  mime_type     text        NOT NULL,
  byte_size     bigint      NOT NULL CHECK (byte_size > 0),
  part_size     integer,
  sha256_hex    char(64)    NOT NULL,
  metadata      jsonb       NOT NULL DEFAULT '{}',           -- 촬영 시각, 시간대, 위치, 크기, 기기
  status        text        NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'completing', 'done', 'aborted')),
  created_by    text        NOT NULL REFERENCES users(sub),
  created_at    timestamptz NOT NULL DEFAULT now(),
  expires_at    timestamptz NOT NULL,
  UNIQUE (media_id, role)
);
CREATE INDEX media_uploads_expiry_idx ON media_uploads (expires_at) WHERE status IN ('open', 'completing');

CREATE TABLE media_embeddings (                              -- 동영상 장면 검색
  media_id   uuid         NOT NULL REFERENCES media_items(id) ON DELETE CASCADE,
  frame_ms   integer      NOT NULL,
  embedding  vector(1024) NOT NULL,
  PRIMARY KEY (media_id, frame_ms)
);
CREATE INDEX media_embeddings_hnsw ON media_embeddings USING hnsw (embedding vector_cosine_ops);

CREATE TABLE albums (
  id              uuid        PRIMARY KEY,
  title           text        NOT NULL,
  trip_id         uuid        REFERENCES trips(id) ON DELETE CASCADE,
  cover_media_id  uuid        REFERENCES media_items(id) ON DELETE SET NULL,
  created_by      text        NOT NULL REFERENCES users(sub),
  version         integer     NOT NULL DEFAULT 1,
  updated_at      timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE album_items (
  album_id  uuid             NOT NULL REFERENCES albums(id) ON DELETE CASCADE,
  media_id  uuid             NOT NULL REFERENCES media_items(id) ON DELETE CASCADE,
  position  double precision NOT NULL,
  PRIMARY KEY (album_id, media_id)
);

INSERT INTO media_variants (media_id, kind, r2_key, mime_type, byte_size)
SELECT id, 'sm', r2_thumb_sm_key, 'image/webp', 0 FROM media_items WHERE r2_thumb_sm_key IS NOT NULL
UNION ALL
SELECT id, 'lg', r2_thumb_lg_key, 'image/webp', 0 FROM media_items WHERE r2_thumb_lg_key IS NOT NULL;

CALL journey_track('media_items', 'media', soft => true);
CALL journey_track('albums', 'album');
