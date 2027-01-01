"""OpenStreetMap의 온천, 전망대, 관광지, 도로 휴게소. 홋카이도는 Geofabrik 파일, 한국은 Overpass API를 쓴다. 한 달에 한 번 받는다."""
import json
import pathlib
import re
import tempfile
import urllib.parse

from . import common

NAME = "osm"
GEOFABRIK = "https://download.geofabrik.de/asia/japan/hokkaido-latest.osm.pbf"
OVERPASS = "https://overpass-api.de/api/interpreter"
MICHI = "道の駅"
TOURISM = {"viewpoint": "viewpoint", "attraction": "attraction", "theme_park": "attraction", "museum": "museum", "gallery": "museum",
           "zoo": "aquarium_zoo", "aquarium": "aquarium_zoo"}


def classify(tags):
    """(분류, 원본 태그). 대상이 아니면 None."""
    if not tags.get("name") or tags.get("access") in ("private", "no") or "yes" in (tags.get("disused"), tags.get("abandoned")):
        return None
    if tags.get("highway") in ("services", "rest_area"):          # 고속도로 휴게소는 도로 휴게소가 아니다
        return ("road_station", f"highway={tags['highway']}") if MICHI in tags["name"] else None
    if tags.get("amenity") == "public_bath":
        return "onsen", "amenity=public_bath"
    if tags.get("natural") == "hot_spring":
        return "onsen", "natural=hot_spring"
    if tags.get("tourism") in TOURISM:
        return TOURISM[tags["tourism"]], f"tourism={tags['tourism']}"
    return None


def address(tags):
    if tags.get("addr:full"):
        return common.text(tags["addr:full"])
    keys = ("province", "city", "county", "suburb", "quarter", "neighbourhood", "street", "block_number", "housenumber")
    return common.text(" ".join(tags[f"addr:{k}"] for k in keys if tags.get(f"addr:{k}")))


def row(kind, number, tags, lng, lat, country):
    found = classify(tags)
    if not found or lng is None or lat is None:
        return None
    phone = common.text(tags.get("phone") or tags.get("contact:phone"))
    return (f"{kind}/{number}", common.text(tags["name"]), common.text(tags.get("name:ko")), common.text(tags.get("name:ja")), *found, None, country,
            address(tags), phone, common.phone_norm(phone, country), common.web(tags.get("website") or tags.get("contact:website")),
            common.text(tags.get("opening_hours")), common.INDOOR.get(found[0]), lng, lat)


def read_pbf(path, tmp):
    """(종류, 번호, 태그, 경도, 위도) 목록. 웨이와 릴레이션의 좌표는 Overpass의 center처럼 범위의 가운데로 한다."""
    duck = common.connect_duck(tmp, "spatial", memory="256MB", threads=1)
    # ST_ReadOSM의 건수를 몰라 DuckDB가 전체 노드로 해시 표를 만들면 임시 파일이 600MB를 넘는다. 오른쪽의 작은 목록으로 만들게 한다.
    duck.execute("SET disabled_optimizers = 'join_order,build_side_probe_side'")
    tourism = ", ".join(f"'{t}'" for t in TOURISM)
    duck.execute(f"""CREATE TABLE hit AS SELECT kind::text AS kind, id, tags, refs, ref_types::text[] AS ref_types, lat, lon FROM ST_ReadOSM('{path}')
        WHERE tags['name'] IS NOT NULL AND (tags['natural'] = 'hot_spring' OR tags['amenity'] = 'public_bath'
          OR tags['highway'] IN ('services', 'rest_area') OR tags['tourism'] IN ({tourism}))""")
    duck.execute("""CREATE TABLE member AS SELECT id AS hit, unnest(refs) AS ref, unnest(ref_types) AS type FROM hit WHERE kind = 'relation'""")
    duck.execute(f"""CREATE TABLE way AS SELECT id, refs FROM ST_ReadOSM('{path}')
        WHERE kind = 'way' AND id IN (SELECT ref FROM member WHERE type = 'way')""")
    duck.execute("""CREATE TABLE corner AS
        SELECT 'way' AS kind, id, unnest(refs) AS node FROM hit WHERE kind = 'way'
        UNION ALL SELECT 'relation', hit, ref FROM member WHERE type = 'node'
        UNION ALL SELECT 'relation', m.hit, unnest(w.refs) FROM member m JOIN way w ON w.id = m.ref AND m.type = 'way'""")
    duck.execute(f"""CREATE TABLE node AS SELECT id, lat, lon FROM ST_ReadOSM('{path}')
        WHERE kind = 'node' AND id IN (SELECT node FROM corner)""")
    found = duck.execute("""
        WITH center AS (SELECT c.kind, c.id, (min(n.lon) + max(n.lon)) / 2 AS lon, (min(n.lat) + max(n.lat)) / 2 AS lat
                        FROM corner c JOIN node n ON n.id = c.node GROUP BY 1, 2)
        SELECT h.kind, h.id, h.tags::json::text, coalesce(h.lon, c.lon), coalesce(h.lat, c.lat)
        FROM hit h LEFT JOIN center c ON c.kind = h.kind AND c.id = h.id ORDER BY h.kind, h.id""").fetchall()
    return [(kind, number, json.loads(tags), lng, lat) for kind, number, tags, lng, lat in found]


def overpass(query):
    """응답 전체. 시간이나 메모리가 모자라면 200과 함께 remark로 알리므로 그때도 오류로 처리한다."""
    body = json.loads(common.read(OVERPASS, data=urllib.parse.urlencode({"data": query}).encode(), timeout=240))
    if body.get("remark"):
        raise common.SourceError(f"Overpass: {body['remark'][:200]}")
    return body


def center(element):
    at = element.get("center") or element
    return at.get("lon"), at.get("lat")


def korea_query(box):
    w, s, e, n = box
    area = f"({s},{w},{n},{e})"
    return f"""[out:json][timeout:180];(
nwr["natural"="hot_spring"]["name"]{area};
nwr["amenity"="public_bath"]["name"]{area};
nwr["tourism"~"^({'|'.join(TOURISM)})$"]["name"]{area};
);out center tags qt;"""


def within(rows, box):
    w, s, e, n = box
    return [r for r in rows if r and w <= r[-2] <= e and s <= r[-1] <= n]


def hokkaido(db):
    with common.request(GEOFABRIK, method="HEAD") as r:
        url = r.url
    release = re.sub(r"\.osm\.pbf$", "", pathlib.PurePosixPath(urllib.parse.urlsplit(url).path).name)
    with tempfile.TemporaryDirectory() as tmp:
        target = pathlib.Path(tmp) / "hokkaido.osm.pbf"
        common.download(url, target)
        rows = [row(*item, "JP") for item in read_pbf(target, tmp)]
    box = common.REGIONS["hokkaido"]
    return f"{release} {common.summary(common.load(db, NAME, 'hokkaido', release, box, within(rows, box), merge=True))}"


def korea(db, region):
    box = common.REGIONS[region]
    body = overpass(korea_query(box))
    release = f"overpass-{body['osm3s']['timestamp_osm_base'][:10]}"
    rows = [row(e["type"], e["id"], e.get("tags", {}), *center(e), "KR") for e in body["elements"]]
    return f"{release} {common.summary(common.load(db, NAME, region, release, box, within(rows, box), merge=True))}"


def jobs(db, forced):
    for region in common.REGIONS:
        if forced(region) or common.imported(db, NAME, region)[1] != common.month():
            yield common.Job(region, lambda region=region: hokkaido(db) if region == "hokkaido" else korea(db, region))
