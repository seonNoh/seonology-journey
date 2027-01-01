-- 4단계. 장소 자료의 출처와 적재 기록
-- 0015는 5단계에서 쓴다. 적용하지 않은 파일을 이름순으로 실행하므로 이 파일을 먼저 적용해도 된다.
ALTER TABLE plan_cards
  DROP CONSTRAINT plan_cards_coord_source_check,
  ADD CONSTRAINT plan_cards_coord_source_check
    CHECK (coord_source IN ('user', 'google', 'provider', 'overture', 'osm', 'tourapi', 'road_station'));

-- 장소 검색은 external_provider에 google_places를 저장한다. 0013은 google만 확인해 이 카드를 user로 표시했다.
-- 받은 시각이 없는 카드는 마지막 수정 시각부터 30일을 센다. 좌표가 없는 카드에는 출처를 적지 않는다.
UPDATE plan_cards SET coord_source = 'google', coord_fetched_at = coalesce(coord_fetched_at, updated_at)
WHERE geom IS NOT NULL AND external_provider IN ('google', 'google_places') AND coord_source IS DISTINCT FROM 'google';

-- importer가 지역마다 마지막으로 넣은 배포본. 자료가 0건인 지역도 기록해 다시 받지 않는다.
CREATE TABLE place_imports (
  source     text        NOT NULL,
  region     text        NOT NULL,
  release    text        NOT NULL,
  loaded_at  timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (source, region)
);
