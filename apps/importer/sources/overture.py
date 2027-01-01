"""Overture Maps Places. 배포본은 매월 나오고 60일 뒤 없어지므로 최신 이름을 조회해서 쓴다."""
import pathlib
import re
import tempfile

from . import common

NAME = "overture"
HOST = "overturemaps-us-west-2"


def latest_release():
    body = common.read(f"https://{HOST}.s3.us-west-2.amazonaws.com/?list-type=2&prefix=release/&delimiter=/", timeout=30).decode()
    found = re.findall(r"<Prefix>release/(\d{4}-\d{2}-\d{2}\.\d+)/</Prefix>", body)
    if not found:
        raise common.SourceError("Overture 배포본 목록이 비어 있음")
    return max(found, key=lambda r: (r.split(".")[0], int(r.split(".")[1])))


def trip_regions(db):
    """기본 지역 밖에 좌표가 있는 여행을 0.5도 칸으로 묶어 새 지역으로 만든다. Google과 출처를 모르는 좌표는 쓰지 않는다."""
    cells = db.execute("""
        SELECT DISTINCT floor(ST_X(c.geom::geometry) * 2) / 2, floor(ST_Y(c.geom::geometry) * 2) / 2
        FROM plan_cards c JOIN trips t ON t.id = c.trip_id
        WHERE c.geom IS NOT NULL AND t.deleted_at IS NULL
          AND c.coord_source IS NOT NULL AND c.coord_source NOT IN ('google', 'provider')
        ORDER BY 1, 2""").fetchall()
    inside = lambda x, y: any(w <= x + .25 <= e and s <= y + .25 <= n for w, s, e, n in common.REGIONS.values())
    return {f"cell_{x}_{y}": (x - .1, y - .1, x + .6, y + .6) for x, y in cells if not inside(x, y)}


def fetch(release, box, target, path=None):
    w, s, e, n = map(float, box)
    duck = common.connect_duck(target.parent, "httpfs")
    if path is None:
        duck.execute("SET s3_region = 'us-west-2'; SET s3_url_style = 'path'; SET http_timeout = 120; SET http_retries = 6")
        path = f"s3://{HOST}/release/{release}/theme=places/type=place/*"
    duck.execute("CREATE TABLE category_map (field text, value text, category text, indoor boolean)")
    duck.executemany("INSERT INTO category_map VALUES (?, ?, ?, ?)", common.category_rows())
    # 분류는 taxonomy가 basic보다 먼저다.
    duck.execute(f"""
        COPY (
          SELECT p.id, p.names.primary, p.names.common['ko'], p.names.common['ja'], coalesce(t.category, b.category), p.taxonomy.primary, p.confidence,
                 CASE WHEN p.addresses[1].country IN ('JP', 'KR') THEN p.addresses[1].country ELSE 'OTHER' END, p.addresses[1].freeform, p.phones[1],
                 nullif(regexp_replace(p.phones[1], '\\D', '', 'g'), ''), 
                 CASE WHEN regexp_full_match(trim(p.websites[1]), '{common.WEB}') THEN trim(p.websites[1]) END, NULL,
                 CASE WHEN t.category IS NULL THEN b.indoor ELSE t.indoor END, p.bbox.xmin, p.bbox.ymin
          FROM read_parquet('{path}') p
          LEFT JOIN category_map t ON t.field = 'taxonomy' AND t.value = p.taxonomy.primary
          LEFT JOIN category_map b ON b.field = 'basic' AND b.value = p.basic_category
          WHERE p.bbox.xmin BETWEEN {w} AND {e} AND p.bbox.ymin BETWEEN {s} AND {n} AND p.confidence >= 0.7 AND p.names.primary IS NOT NULL
            AND coalesce(p.operating_status, 'open') <> 'permanently_closed' AND coalesce(t.category, b.category) IS NOT NULL
        ) TO '{target}' (FORMAT csv, HEADER false)""")


def jobs(db, forced):
    release = latest_release()

    def run(region, box):
        with tempfile.TemporaryDirectory() as tmp:
            target = pathlib.Path(tmp) / "places.csv"
            fetch(release, box, target)
            return f"{release} {common.summary(common.load(db, NAME, region, release, box, target, merge=True))}"

    for region, box in {**common.REGIONS, **trip_regions(db)}.items():
        if forced(region) or common.imported(db, NAME, region)[0] != release:
            yield common.Job(region, lambda region=region, box=box: run(region, box))
