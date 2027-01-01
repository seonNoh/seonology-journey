-- sources/common.py가 임시 테이블 place_import를 채운 뒤 같은 트랜잭션에서 구역 이름으로 골라 실행한다.
-- "-- @이름" 아래에는 문장을 하나만 둔다. 값은 psycopg 매개변수로 넘긴다.

-- @upsert
INSERT INTO places AS p (id, source, source_id, source_release, name, name_ko, name_ja, category, taxonomy, confidence, country_code,
                         address, phone, phone_norm, website, opening_hours, indoor, geom)
SELECT journey_uuidv7(), %(source)s, i.source_id, %(release)s, i.name, i.name_ko, i.name_ja, i.category, i.taxonomy, i.confidence, i.country_code,
       i.address, i.phone, i.phone_norm, i.website, i.opening_hours, i.indoor, ST_SetSRID(ST_MakePoint(i.lng, i.lat), 4326)::geography
FROM place_import i
ON CONFLICT (source, source_id) DO UPDATE
SET source_release = excluded.source_release, name = excluded.name,
    name_ko = coalesce(p.name_ko, excluded.name_ko), name_ja = coalesce(p.name_ja, excluded.name_ja),
    category = CASE WHEN p.in_use THEN p.category ELSE excluded.category END,
    taxonomy = excluded.taxonomy, confidence = excluded.confidence, address = excluded.address, phone = excluded.phone,
    phone_norm = excluded.phone_norm, website = excluded.website, opening_hours = excluded.opening_hours, geom = excluded.geom,
    missing_since = NULL,
    area_code = CASE WHEN ST_Equals(p.geom::geometry, excluded.geom::geometry) THEN p.area_code END,
    version = p.version + 1, updated_at = now()
WHERE (p.name, p.address, p.phone, p.phone_norm, p.website, p.opening_hours, p.confidence, p.taxonomy, p.missing_since)
      IS DISTINCT FROM (excluded.name, excluded.address, excluded.phone, excluded.phone_norm, excluded.website, excluded.opening_hours,
                        excluded.confidence, excluded.taxonomy, NULL::date)
   OR NOT ST_Equals(p.geom::geometry, excluded.geom::geometry)
   OR (%(touch)s::boolean AND p.source_release IS DISTINCT FROM excluded.source_release);

-- 이번 자료에서 사라진 장소는 지우지 않고 날짜만 남긴다.
-- geography의 &&는 범위 밖의 점도 포함하므로 색인용으로만 쓰고 geometry로 다시 거른다.
-- @missing
UPDATE places p SET missing_since = current_date, version = version + 1, updated_at = now()
WHERE p.source = %(source)s AND p.missing_since IS NULL
  AND p.geom && ST_MakeEnvelope(%(w)s, %(s)s, %(e)s, %(n)s, 4326)::geography
  AND p.geom::geometry && ST_MakeEnvelope(%(w)s, %(s)s, %(e)s, %(n)s, 4326)
  AND (%(kind)s::text IS NULL OR starts_with(p.taxonomy, %(kind)s::text))
  AND NOT EXISTS (SELECT 1 FROM place_import i WHERE i.source_id = p.source_id);

-- 새 장소의 시·군·구. 바다 위의 점은 약 500m 안에서 가장 가까운 곳으로 정한다.
-- @area
UPDATE places p SET area_code = a.code
FROM place_import i JOIN places q ON q.source = %(source)s AND q.source_id = i.source_id
CROSS JOIN LATERAL (
  SELECT code FROM area_parts WHERE ST_DWithin(geom, q.geom::geometry, 0.006) ORDER BY geom <-> q.geom::geometry LIMIT 1
) a
WHERE p.id = q.id AND q.area_code IS NULL;

-- @analyze
ANALYZE places;

-- 같은 출처에서 80m 안의 같은 분류 가운데 이름이 비슷하거나 전화번호가 같으면 신뢰도가 높은 장소로 합친다.
-- @merge
WITH pair AS (
  SELECT DISTINCT ON (a.id) a.id, b.id AS keep
  FROM places a JOIN places b
    ON a.category = b.category AND ST_DWithin(a.geom, b.geom, 80)
   AND (coalesce(b.confidence, 0), b.id) > (coalesce(a.confidence, 0), a.id)
  WHERE a.source = %(source)s AND b.source = %(source)s AND NOT a.in_use AND a.merged_into IS NULL AND b.merged_into IS NULL
    AND a.missing_since IS NULL AND b.missing_since IS NULL
    AND a.geom && ST_MakeEnvelope(%(w)s, %(s)s, %(e)s, %(n)s, 4326)::geography
    AND (similarity(a.name, b.name) >= 0.6 OR a.phone_norm = b.phone_norm)
  ORDER BY a.id, b.confidence DESC NULLS LAST, b.id DESC
)
UPDATE places p SET merged_into = pair.keep, version = version + 1 FROM pair WHERE p.id = pair.id;

-- @follow
DO $$
BEGIN
  LOOP                                                       -- 합친 대상이 다시 합쳐졌으면 끝까지 따라간다
    UPDATE places p SET merged_into = q.merged_into FROM places q WHERE p.merged_into = q.id AND q.merged_into IS NOT NULL;
    EXIT WHEN NOT FOUND;
  END LOOP;
END $$;

-- @count
SELECT count(*) AS total, count(*) FILTER (WHERE merged_into IS NOT NULL) AS merged, count(*) FILTER (WHERE missing_since IS NOT NULL) AS missing
FROM places p
WHERE p.source = %(source)s AND p.geom && ST_MakeEnvelope(%(w)s, %(s)s, %(e)s, %(n)s, 4326)::geography
  AND p.geom::geometry && ST_MakeEnvelope(%(w)s, %(s)s, %(e)s, %(n)s, 4326)
  AND (%(kind)s::text IS NULL OR starts_with(p.taxonomy, %(kind)s::text));
