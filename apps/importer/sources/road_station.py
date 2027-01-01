"""국토교통성의 도로 휴게소 목록. 좌표가 없어 직접 입력, 국토수치정보 P35, OpenStreetMap, 지난번 좌표 순서로 연결한다."""
import collections
import csv
import email.utils
import hashlib
import io
import json
import os
import pathlib
import re
import sys
import unicodedata
import zipfile

from defusedxml import ElementTree as ET

from . import common, osm

NAME = "road_station"
REGION = "japan"
LIST = "https://www.mlit.go.jp/road/Michi-no-Eki/file/list.xlsx"
P35 = "https://nlftp.mlit.go.jp/ksj/gml/data/P35/P35-18/P35-18_GML.zip"
MAIN = "{http://schemas.openxmlformats.org/spreadsheetml/2006/main}"
REL = "{http://schemas.openxmlformats.org/officeDocument/2006/relationships}"
HEADERS = {"県名": "prefecture", "駅名": "name", "所在地": "city", "ホームページアドレス": "website"}
UNZIPPED = 64 << 20                                               # 푼 크기의 상한. 현재 list.xlsx와 P35는 각각 8MB 이하
OSM_QUERY = """[out:json][timeout:180];(
nwr["highway"~"^(services|rest_area)$"]["name"~"道の駅"](24,122.9,45.6,146.0);
nwr["name"~"^道の駅"](24,122.9,45.6,146.0);
);out center tags qt;"""


def squash(value):
    """이름을 비교할 때 쓰는 값. 띄어쓰기, 가운뎃점, 괄호와 작은 글자의 차이를 없앤다."""
    value = unicodedata.normalize("NFKC", value or "").replace("道の駅", "").translate(str.maketrans("ヶヵ", "ケカ"))
    return re.sub(r"[\s・･\-‐－~〜～「」『』()、,.]", "", value).casefold()


def unzip(data):
    """압축을 풀기 전에 크기를 확인한다. zipfile은 목록에 적힌 크기까지만 풀므로 적힌 크기를 속여도 상한을 넘지 않는다."""
    book = zipfile.ZipFile(io.BytesIO(data))
    size = sum(i.file_size for i in book.infolist())
    if size > UNZIPPED:
        raise common.SourceError(f"압축을 푼 크기 {size >> 20}MB가 상한 {UNZIPPED >> 20}MB를 넘음")
    return book


def parse_xml(data):
    return ET.fromstring(data, forbid_dtd=True)


def shared_strings(data):
    """후리가나(rPh)를 뺀 문자열 목록."""
    return ["".join(t.text or "" for part in item if part.tag in (MAIN + "t", MAIN + "r")
                    for t in ([part] if part.tag == MAIN + "t" else part.iter(MAIN + "t"))) for item in parse_xml(data)]


def parse_list(data):
    """[{prefecture, name, city, website}]. 도도부현과 이름이 모두 있는 행만 쓴다."""
    book = unzip(data)
    sheet = next((s for s in parse_xml(book.read("xl/workbook.xml")).iter(MAIN + "sheet") if s.get("name") == "List"), None)
    if sheet is None:
        raise common.SourceError("list.xlsx에 List 시트가 없음")
    target = next(r.get("Target") for r in parse_xml(book.read("xl/_rels/workbook.xml.rels")) if r.get("Id") == sheet.get(REL + "id"))
    strings = shared_strings(book.read("xl/sharedStrings.xml"))
    columns, stations = None, []
    for _, element in ET.iterparse(book.open(target.lstrip("/") if target.startswith("/") else f"xl/{target}"), forbid_dtd=True):
        if element.tag != MAIN + "row":
            continue
        values = {}
        for cell in element:
            value = cell.find(MAIN + "v")
            if value is not None and value.text:
                values[re.match("[A-Z]+", cell.get("r"))[0]] = strings[int(value.text)] if cell.get("t") == "s" else value.text
        element.clear()
        if columns is None:
            columns = {HEADERS[h]: c for c, v in values.items() if (h := re.sub(r"\s", "", v)) in HEADERS}
            if len(columns) != len(HEADERS):
                raise common.SourceError("list.xlsx의 머리글이 예상과 다름")
            continue
        station = {field: common.text(values.get(column)) for field, column in columns.items()}
        if station["prefecture"] and station["name"]:
            stations.append(station)
    if not stations:
        raise common.SourceError("list.xlsx에서 읽은 휴게소가 없음")
    return stations


def key(station):
    return station["prefecture"], squash(station["name"])


def manual_points(path):
    with open(path, newline="") as f:
        return {(r["prefecture"], squash(r["name"])): (float(r["lng"]), float(r["lat"])) for r in csv.DictReader(f)}


def p35_points(data):
    book = unzip(data)
    name = next((n for n in book.namelist() if n.endswith(".geojson")), None)
    if name is None:
        raise common.SourceError("P35에 GeoJSON이 없음")
    return {(f["properties"]["P35_003"], squash(f["properties"]["P35_006"])): tuple(f["geometry"]["coordinates"][:2])
            for f in json.loads(book.read(name))["features"]}


def osm_candidates(db, body):
    """도도부현별 후보 [(이름, 시정촌, 순위, 좌표)]. 도도부현은 좌표로 판정한다."""
    items = []
    for element in body["elements"]:
        tags, at = element.get("tags", {}), osm.center(element)
        if tags.get("name") and None not in at:
            highway = tags.get("highway")
            rank = 0 if highway in ("services", "rest_area") else 1 if highway is None else 2   # 버스 정류장과 교차로는 마지막
            items.append((squash(tags["name"]), rank, at))
    places = db.execute("""
        SELECT i.n, a.prefecture, a.name FROM unnest(%s::float8[], %s::float8[]) WITH ORDINALITY AS i(x, y, n)
        CROSS JOIN LATERAL (
          SELECT code FROM area_parts WHERE ST_DWithin(geom, ST_SetSRID(ST_MakePoint(i.x, i.y), 4326), 0.006)
          ORDER BY geom <-> ST_SetSRID(ST_MakePoint(i.x, i.y), 4326) LIMIT 1) p
        JOIN areas a USING (code)""", ([i[2][0] for i in items], [i[2][1] for i in items])).fetchall()
    found = collections.defaultdict(list)
    for n, prefecture, city in places:
        name, rank, at = items[n - 1]
        found[prefecture].append((name, city, rank, at))
    return found


def osm_point(station, candidates):
    """같은 도도부현에서 이름이 같은 곳. 없으면 같은 시정촌에서 한쪽 이름이 다른 쪽을 포함하는 곳."""
    name, city = squash(station["name"]), station["city"] or ""
    nearby = candidates.get(station["prefecture"], [])
    same = [c for c in nearby if c[0] == name]
    if not same and len(name) > 1:
        same = [c for c in nearby if len(c[0]) > 1 and (name in c[0] or c[0] in name) and (c[1] in city or city in c[1]) and city]
    return min(same, key=lambda c: c[2])[3] if same else None


def coordinates(db, stations, manual):
    """({열쇠: 좌표}, 출처별 건수, 조회에 실패한 출처)."""
    points, counts, failed = {}, collections.Counter(), []

    def fill(name, lookup):
        for station in stations:
            if key(station) not in points and (at := lookup(station)):
                points[key(station)] = at
                counts[name] += 1

    fill("직접 입력", lambda s: manual.get(key(s)))
    for name, fetch in (("P35", lambda: p35_points(common.read(P35)).get), ("OSM", lambda: osm_candidates(db, osm.overpass(OSM_QUERY)))):
        try:
            table = fetch()
        except Exception as err:                                  # 한쪽이 실패해도 다른 출처로 계속한다
            failed.append(f"{name}({err if isinstance(err, common.SourceError) else type(err).__name__})")
            continue
        fill(name, (lambda s: table(key(s))) if name == "P35" else (lambda s: osm_point(s, table)))
    saved = {r[0]: (r[1], r[2]) for r in db.execute(
        "SELECT source_id, ST_X(geom::geometry), ST_Y(geom::geometry) FROM places WHERE source = %s", (NAME,))}
    fill("지난 좌표", lambda s: saved.get("|".join(key(s))))
    return points, counts, failed


def run(db, release, manual):
    stations = parse_list(common.read(LIST))
    points, counts, failed = coordinates(db, stations, manual)
    left = [s for s in stations if key(s) not in points]
    rows = [("|".join(key(s)), f"道の駅 {s['name']}", None, f"道の駅 {s['name']}", "road_station", "michi_no_eki", None, "JP",
             common.text(s["prefecture"] + (s["city"] or "").removeprefix(s["prefecture"])), None, None, common.web(s["website"]), None, None, *points[key(s)])
            for s in stations if key(s) in points]
    result = common.load(db, NAME, REGION, release, common.JAPAN, rows, mark="" if failed else None)
    if left:
        print(f"{NAME} 좌표 없음 {len(left)}곳: " + ", ".join(f"{s['prefecture']} {s['name']}" for s in left), file=sys.stderr, flush=True)
    message = f"{release} 목록 {len(stations)} {common.summary(result)} 좌표 없음 {len(left)} (" + ", ".join(f"{k} {v}" for k, v in counts.items()) + ")"
    if failed:                                                    # 적재는 하되 기록하지 않아 다음 실행에서 다시 연결한다
        raise common.SourceError(f"좌표 출처 실패: {', '.join(failed)}. {message}")
    return message


def jobs(db, forced):
    path = pathlib.Path(os.environ.get("JOURNEY_ROAD_STATION_COORDS") or common.HERE / "road_station_coords.csv")
    manual = manual_points(path)
    with common.request(LIST, method="HEAD") as r:
        stamp = r.headers.get("Last-Modified")
        version = email.utils.parsedate_to_datetime(stamp).strftime("%Y%m%d%H%M%S") if stamp else (r.headers.get("ETag") or "").strip('W/"')
    if not version:
        raise common.SourceError("list.xlsx의 수정 시각을 알 수 없음")
    release = f"list-{version}" + (f"+{hashlib.sha256(path.read_bytes()).hexdigest()[:8]}" if manual else "")
    # 목록이 같아도 한 달에 한 번은 다시 연결해 OpenStreetMap에 새로 생긴 휴게소를 반영한다.
    if forced(REGION) or common.imported(db, NAME, REGION) != (release, common.month()):
        yield common.Job(REGION, lambda: run(db, release, manual))
