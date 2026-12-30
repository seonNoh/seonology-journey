-- 장소, 방문, 평가, 찜, 행정구역
CREATE EXTENSION IF NOT EXISTS btree_gist;
CREATE TABLE places (
  id                 uuid        PRIMARY KEY,
  source             text        NOT NULL CHECK (source IN ('user', 'overture', 'osm', 'tourapi', 'road_station')),
  source_id          text        NOT NULL,
  source_release     text,
  name               text        NOT NULL,
  name_ko            text,
  name_ja            text,
  category           text        NOT NULL CHECK (category IN (
                       'restaurant', 'cafe', 'bakery', 'bar', 'grocery', 'shopping', 'onsen', 'park', 'viewpoint',
                       'museum', 'attraction', 'shrine_temple', 'aquarium_zoo', 'ski', 'camp', 'waterside',
                       'activity', 'lodging', 'station', 'road_station', 'clinic', 'other')),
  taxonomy           text,                                  -- 원본 분류
  confidence         real,
  country_code       text        NOT NULL CHECK (country_code IN ('JP', 'KR', 'OTHER')),
  area_code          text,
  address            text,
  phone              text,
  phone_norm         text,                                  -- 숫자만, 국가 번호 포함
  website            text,
  opening_hours      text,                                  -- OSM opening_hours 문법
  indoor             boolean,
  spend_per_person_jpy bigint,                              -- 방문 기록에서 계산한 1인 금액 중앙값
  geom               geography(Point, 4326) NOT NULL,
  google_place_id    text,
  google_checked_at  timestamptz,
  in_use             boolean     NOT NULL DEFAULT false,    -- 방문·찜·일정·직접 등록. 휴대폰에 동기화하는 대상
  merged_into        uuid        REFERENCES places(id),
  missing_since      date,
  created_by         text        REFERENCES users(sub),
  version            integer     NOT NULL DEFAULT 1,
  created_at         timestamptz NOT NULL DEFAULT now(),
  updated_at         timestamptz NOT NULL DEFAULT now(),
  UNIQUE (source, source_id)
);
CREATE INDEX places_geom_gix ON places USING GIST (geom);
CREATE INDEX places_category_geom_gix ON places USING GIST (category, geom) WHERE missing_since IS NULL AND merged_into IS NULL;
CREATE INDEX places_area_idx ON places (area_code, category) WHERE missing_since IS NULL AND merged_into IS NULL;
CREATE INDEX places_phone_idx ON places (phone_norm) WHERE phone_norm IS NOT NULL;
CREATE INDEX places_google_idx ON places (google_place_id) WHERE google_place_id IS NOT NULL;
CREATE INDEX places_name_trgm ON places USING gin ((name || ' ' || coalesce(name_ko, '') || ' ' || coalesce(name_ja, '')) gin_trgm_ops);

-- 두 사람이 적은 내용. 장소 자료를 새로 받아도 덮어쓰지 않는다.
CREATE TABLE place_profiles (
  place_id        uuid        PRIMARY KEY REFERENCES places(id),
  alias           text,
  memo            text,
  tags            text[]      NOT NULL DEFAULT '{}',
  cuisine         text,
  cover_media_id  uuid        REFERENCES media_items(id) ON DELETE SET NULL,
  hidden          boolean     NOT NULL DEFAULT false,
  updated_by      text        REFERENCES users(sub),
  version         integer     NOT NULL DEFAULT 1,
  updated_at      timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE place_visits (
  id           uuid        PRIMARY KEY,
  place_id     uuid        REFERENCES places(id),
  trip_id      uuid        REFERENCES trips(id) ON DELETE SET NULL,
  day_id       uuid        REFERENCES trip_days(id) ON DELETE SET NULL,
  card_id      uuid        REFERENCES plan_cards(id) ON DELETE SET NULL,
  state        text        NOT NULL CHECK (state IN ('suggested', 'confirmed', 'rejected')),
  source       text        NOT NULL CHECK (source IN ('manual', 'photo', 'geofence', 'timeline', 'receipt', 'card')),
  arrived_at   timestamptz NOT NULL,
  left_at      timestamptz,
  timezone     text        NOT NULL,
  visited_on   date        NOT NULL,                        -- 현지 날짜
  place_name   text        NOT NULL,
  area_code    text,
  geom         geography(Point, 4326),
  confidence   real,
  visitors     text[]      NOT NULL DEFAULT '{}',
  candidates   jsonb       NOT NULL DEFAULT '[]',           -- 확인 전 장소 후보
  note         text,
  dedup_key    text        UNIQUE,
  created_by   text        REFERENCES users(sub),
  version      integer     NOT NULL DEFAULT 1,
  created_at   timestamptz NOT NULL DEFAULT now(),
  updated_at   timestamptz NOT NULL DEFAULT now(),
  deleted_at   timestamptz
);
CREATE INDEX place_visits_place_idx ON place_visits (place_id, arrived_at DESC) WHERE deleted_at IS NULL;
CREATE INDEX place_visits_date_idx ON place_visits (visited_on DESC) WHERE deleted_at IS NULL;
CREATE INDEX place_visits_trip_idx ON place_visits (trip_id, arrived_at) WHERE deleted_at IS NULL;
CREATE INDEX place_visits_review_idx ON place_visits (created_at) WHERE state = 'suggested' AND deleted_at IS NULL;
CREATE INDEX place_visits_geom_gix ON place_visits USING GIST (geom);

CREATE TABLE visit_ratings (
  visit_id    uuid        NOT NULL REFERENCES place_visits(id) ON DELETE CASCADE,
  user_sub    text        NOT NULL REFERENCES users(sub),
  stars       smallint    CHECK (stars BETWEEN 1 AND 5),
  again       smallint    CHECK (again IN (-1, 0, 1)),      -- 1 또 가고 싶음, 0 보통, -1 그만
  comment     text,
  updated_at  timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (visit_id, user_sub)
);

CREATE TABLE wish_places (
  id            uuid        PRIMARY KEY,
  place_id      uuid        NOT NULL REFERENCES places(id),
  trip_id       uuid        REFERENCES trips(id) ON DELETE SET NULL,
  added_by      text        NOT NULL REFERENCES users(sub),
  liked_by      text[]      NOT NULL DEFAULT '{}',
  reason        text,
  source_url    text,
  tags          text[]      NOT NULL DEFAULT '{}',
  notify_nearby boolean     NOT NULL DEFAULT true,
  archived_at   timestamptz,
  version       integer     NOT NULL DEFAULT 1,
  created_at    timestamptz NOT NULL DEFAULT now(),
  updated_at    timestamptz NOT NULL DEFAULT now(),
  deleted_at    timestamptz
);
CREATE UNIQUE INDEX wish_places_active_uq ON wish_places (place_id) WHERE archived_at IS NULL AND deleted_at IS NULL;

CREATE TABLE private_zones (                                 -- 집·직장 등 방문을 기록하지 않는 구역
  id          uuid        PRIMARY KEY,
  user_sub    text        NOT NULL REFERENCES users(sub) ON DELETE CASCADE,
  label       text        NOT NULL,
  geom        geography(Point, 4326) NOT NULL,
  radius_m    integer     NOT NULL DEFAULT 200 CHECK (radius_m BETWEEN 50 AND 2000),
  version     integer     NOT NULL DEFAULT 1,
  updated_at  timestamptz NOT NULL DEFAULT now(),
  visible_to  text        GENERATED ALWAYS AS (user_sub) STORED
);
CREATE TABLE place_dismissals (
  user_sub   text NOT NULL REFERENCES users(sub) ON DELETE CASCADE,
  place_id   uuid NOT NULL REFERENCES places(id) ON DELETE CASCADE,
  until_on   date NOT NULL,
  PRIMARY KEY (user_sub, place_id)
);

CREATE TABLE areas (
  code          text        PRIMARY KEY,                    -- JP 5자리, KR 5자리 앞에 'KR-'
  country_code  text        NOT NULL CHECK (country_code IN ('JP', 'KR')),
  name          text        NOT NULL,
  name_ko       text,
  prefecture    text        NOT NULL,
  subregion     text,                                       -- 홋카이도 진흥국 등
  centroid      geography(Point, 4326) NOT NULL,
  revision      text        NOT NULL
);
CREATE TABLE area_parts (
  code  text NOT NULL REFERENCES areas(code) ON DELETE CASCADE,
  part  integer NOT NULL,
  geom  geometry(Polygon, 4326) NOT NULL,
  PRIMARY KEY (code, part)
);
CREATE INDEX area_parts_geom_gix ON area_parts USING GIST (geom);
CREATE TABLE area_travel_times (
  origin       text        NOT NULL,                        -- home
  area_code    text        NOT NULL REFERENCES areas(code) ON DELETE CASCADE,
  mode         text        NOT NULL CHECK (mode IN ('car')),
  minutes      integer     NOT NULL,
  distance_m   integer     NOT NULL,
  computed_at  timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (origin, area_code, mode)
);

ALTER TABLE plan_cards
  ADD COLUMN place_id          uuid REFERENCES places(id),
  ADD COLUMN coord_source      text CHECK (coord_source IN ('user', 'google', 'provider', 'overture', 'osm')),
  ADD COLUMN coord_fetched_at  timestamptz;                  -- google 좌표는 30일 안에 갱신하거나 교체
CREATE INDEX plan_cards_place_idx ON plan_cards (place_id) WHERE place_id IS NOT NULL;

CREATE TABLE card_legs (                                     -- 카드 사이 이동
  from_card_id   uuid        NOT NULL REFERENCES plan_cards(id) ON DELETE CASCADE,
  to_card_id     uuid        NOT NULL REFERENCES plan_cards(id) ON DELETE CASCADE,
  mode           text        NOT NULL CHECK (mode IN ('walk', 'transit', 'car')),
  minutes        integer     NOT NULL,
  distance_m     integer,
  fare_minor     bigint,
  fare_currency  text,
  source         text        NOT NULL CHECK (source IN ('estimate', 'osrm', 'user')),  -- 지도 서비스에서 받은 소요 시간은 저장하지 않는다
  link_url       text,
  computed_at    timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (from_card_id, to_card_id, mode)
);

CREATE CONSTRAINT TRIGGER track_change AFTER INSERT OR UPDATE ON places
  DEFERRABLE INITIALLY DEFERRED FOR EACH ROW WHEN (NEW.in_use)
  EXECUTE FUNCTION journey_track_change('place', 'id', 'false', 'false');
CALL journey_track('place_profiles', 'place_profile', 'place_id');
CALL journey_track('place_visits', 'visit', soft => true);
CALL journey_track('wish_places', 'wish_place', soft => true);
CALL journey_track('private_zones', 'private_zone', scoped => true);
