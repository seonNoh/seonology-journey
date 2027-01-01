"""DB와 외부 요청 없이 실행하는 시험."""
import contextlib
import email.message
import io
import json
import os
import pathlib
import sys
import tempfile
import unittest
import urllib.error
import urllib.parse
import zipfile
from unittest import mock

sys.path.insert(0, str(pathlib.Path(__file__).resolve().parent.parent))

import duckdb
from defusedxml.common import DefusedXmlException

import import_places
from sources import common, osm, overture, road_station, tourapi

KEY = "k+/=="


class Response(io.BytesIO):
    def __init__(self, body=b"", status=200, headers=None, url="https://example.test/"):
        super().__init__(body)
        self.status, self.headers, self.url = status, headers or {}, url


def http_error(code):
    return urllib.error.HTTPError("https://example.test/?serviceKey=secret", code, "x", email.message.Message(), io.BytesIO())


class FakeDB:
    """place_imports와 provider_quota만 흉내 낸다."""
    def __init__(self, imports=None, used=0, cells=()):
        self.imports, self.used, self.cells = dict(imports or {}), used, cells

    def execute(self, sql, args=()):
        result = mock.Mock()
        if "provider_quota" in sql:
            allowed = self.used < args[1]
            self.used += allowed
            result.fetchone.return_value = (self.used,) if allowed else None
        elif "FROM place_imports" in sql:
            result.fetchone.return_value = self.imports.get(tuple(args))
        elif "plan_cards" in sql:
            self.sql = sql
            result.fetchall.return_value = list(self.cells)
        else:
            raise AssertionError(sql)
        return result


def never(_):
    return False


class SqlTest(unittest.TestCase):
    def test_statements(self):
        sql = common.statements()
        self.assertEqual(list(sql), ["upsert", "missing", "area", "analyze", "merge", "follow", "count"])
        for name, body in sql.items():
            with self.subTest(name):
                code = "\n".join(line.split("--")[0] for line in body.splitlines()).strip()
                self.assertTrue(code.endswith(";"))
                self.assertEqual(code.count(";"), 4 if name == "follow" else 1)   # follow는 DO 블록 안의 문장을 포함

    def test_ids_are_uuidv7(self):
        self.assertIn("SELECT journey_uuidv7(), ", common.statements()["upsert"])   # 서버의 domain.ID는 UUIDv7만 읽는다

    def test_missing_filters_by_geometry(self):
        for name in ("missing", "count"):
            self.assertIn("p.geom::geometry && ST_MakeEnvelope", common.statements()[name])

    def test_category_map_values_are_known(self):
        rows = common.category_rows()
        self.assertEqual(len(rows), 178)
        allowed = {"restaurant", "cafe", "bakery", "bar", "grocery", "shopping", "onsen", "park", "viewpoint", "museum", "attraction", "shrine_temple",
                   "aquarium_zoo", "ski", "camp", "waterside", "activity", "lodging", "station", "road_station", "clinic", "other"}
        used = {r[2] for r in rows} | set(osm.TOURISM.values()) | {v for v in tourapi.CATEGORY.values() if v}
        self.assertLessEqual(used, allowed)


class RequestTest(unittest.TestCase):
    def test_retries_then_succeeds(self):
        waits = []
        with mock.patch("urllib.request.urlopen", side_effect=[http_error(504), TimeoutError(), Response(b"ok")]) as opened:
            self.assertEqual(common.read("https://example.test/a", sleep=waits.append), b"ok")
        self.assertEqual(waits, [5, 15])
        self.assertEqual(opened.call_args[0][0].get_header("User-agent"), "journey-importer/1.0")

    def test_error_hides_query(self):
        for code, calls in ((401, 1), (503, 4)):
            with self.subTest(code), mock.patch("urllib.request.urlopen", side_effect=lambda *a, **k: (_ for _ in ()).throw(http_error(code))) as opened:
                with self.assertRaises(common.SourceError) as caught:
                    common.request("https://example.test/a?serviceKey=secret", sleep=lambda _: None)
                self.assertNotIn("secret", str(caught.exception))
                self.assertTrue(caught.exception.__suppress_context__)
                self.assertEqual(opened.call_count, calls)

    def test_download_resumes(self):
        first = Response(b"abc", headers={"Content-Length": "6"})
        rest = Response(b"def", status=206, headers={"Content-Length": "3"})
        with tempfile.TemporaryDirectory() as tmp, mock.patch("urllib.request.urlopen", side_effect=[first, rest]) as opened:
            target = pathlib.Path(tmp) / "f"
            common.download("https://example.test/f", target, sleep=lambda _: None)
            self.assertEqual(target.read_bytes(), b"abcdef")
            self.assertEqual(opened.call_args[0][0].get_header("Range"), "bytes=3-")

    def test_phone(self):
        for value, country, want in (("+81 11-222-3333", "JP", "81112223333"), ("011-222-3333", "JP", "81112223333"), ("+82 064-123-4567", "KR", "82641234567"),
                                     ("02-123-4567, 02-999-9999", "KR", "8221234567"), ("1588-1234", "KR", "15881234"), ("없음", "KR", None), (None, "JP", None)):
            self.assertEqual(common.phone_norm(value, country), want, value)


BAD_SITES = ("javascript:alert(1)", "JavaScript:alert(1)//https://a.test", "data:text/html,<script>alert(1)</script>", "vbscript:x", "file:///etc/passwd",
             "ftp://a.test", "//a.test", "a.test", "https://", "https:///x", "https://a.test/ javascript:x", "https://a.test/\x01", "x\nhttps://a.test", "")
GOOD_SITES = ("https://a.test", "http://a.test/가?b=1#c", "HTTPS://A.test/", " https://a.test/b ")


class WebTest(unittest.TestCase):
    def test_python(self):
        for site in BAD_SITES:
            self.assertIsNone(common.web(site), site)
        for site in GOOD_SITES:
            self.assertEqual(common.web(site), site.strip())

    def test_each_source(self):
        for site in BAD_SITES:
            self.assertIsNone(osm.row("node", 1, {"name": "a", "tourism": "museum", "website": site}, 127, 37, "KR")[11], site)
        loaded = []
        listing = workbook([HEAD] + [("北海道", f"역{n}", "", "", "A市", site) for n, site in enumerate(("javascript:alert(1)", "http://a.test"))])
        with mock.patch.object(common, "read", return_value=listing), mock.patch.object(common, "load", side_effect=lambda *a, **k: loaded.extend(a[5]) or (2, 0, 0)), \
                mock.patch.object(road_station, "coordinates", lambda db, stations, manual: ({road_station.key(s): (141.0, 43.0) for s in stations}, {}, [])):
            road_station.run(None, "r", {})
        self.assertEqual([r[11] for r in loaded], [None, "http://a.test"])


class OvertureTest(unittest.TestCase):
    def test_latest_release(self):
        body = "".join(f"<Prefix>release/{r}/</Prefix>" for r in ("2026-11-18.0", "2026-12-16.0", "2026-12-16.10", "2026-12-16.2")).encode()
        with mock.patch.object(common, "read", return_value=body):
            self.assertEqual(overture.latest_release(), "2026-12-16.10")

    def jobs(self, db, forced=never):
        with mock.patch.object(overture, "latest_release", return_value="r2"):
            return [j.region for j in overture.jobs(db, forced)]

    def test_neighbor_cell_is_still_due(self):
        """B1: 이웃 칸을 먼저 넣어도 기록은 지역마다 따로 본다."""
        done = {("overture", r): ("r2", "2027-01") for r in (*common.REGIONS, "cell_127.5_36.0")}
        db = FakeDB(done, cells=[(127.5, 36.0), (128.0, 36.0)])
        self.assertEqual(self.jobs(db), ["cell_128.0_36.0"])
        db.imports["overture", "cell_128.0_36.0"] = ("r2", "2027-01")
        self.assertEqual(self.jobs(db), [])                         # 0건인 지역도 기록이 있으면 다시 받지 않는다
        self.assertEqual(self.jobs(db, lambda r: r == "seoul"), ["seoul"])

    def test_trip_regions_skip_google(self):
        db = FakeDB(cells=[(141.0, 43.0), (127.5, 26.0)])
        self.assertEqual(overture.trip_regions(db), {"cell_127.5_26.0": (127.4, 25.9, 128.1, 26.6)})
        self.assertIn("c.coord_source NOT IN ('google', 'provider')", db.sql)
        self.assertIn("c.coord_source IS NOT NULL", db.sql)

    def test_fetch_keeps_only_web_addresses(self):
        """DuckDB에서도 common.web과 같은 주소만 남는다."""
        sites = BAD_SITES + GOOD_SITES
        with tempfile.TemporaryDirectory() as tmp, mock.patch.object(common, "connect_duck", lambda *_, **__: duckdb.connect()):
            source, target = pathlib.Path(tmp) / "p.parquet", pathlib.Path(tmp) / "o.csv"
            duck = duckdb.connect()
            duck.execute("CREATE TABLE site (id text, url text)")
            duck.executemany("INSERT INTO site VALUES (?, ?)", [(str(n), site) for n, site in enumerate(sites)])
            duck.execute(f"""COPY (SELECT id, {{'primary': '이름', 'common': MAP {{'ko': '가'}}}} AS names, {{'primary': 'onsen'}} AS taxonomy, '' AS basic_category, .9 AS confidence,
                'open' AS operating_status, [{{'country': 'JP', 'freeform': 'a'}}] AS addresses, ['1'] AS phones, [url] AS websites, {{'xmin': 141, 'ymin': 43}} AS bbox
                FROM site) TO '{source}'""")
            overture.fetch("r", common.REGIONS["hokkaido"], target, path=source)
            got = {int(r[0]): r[11] for r in duckdb.execute(f"SELECT * FROM read_csv('{target}', header = false, all_varchar = true)").fetchall()}
        self.assertEqual(got, {n: common.web(site) for n, site in enumerate(sites)})

    def test_fetch_maps_and_filters(self):
        place = """{'id': '%s', 'names': {'primary': '%s', 'common': MAP {'ko': '가', 'ja': 'あ'}}, 'taxonomy': {'primary': '%s'}, 'basic_category': '%s',
            'confidence': %s, 'operating_status': '%s', 'addresses': [{'country': 'JP', 'freeform': 'a, "b"'}], 'phones': ['+81 11-2'], 'websites': ['https://a.test'],
            'bbox': {'xmin': %s, 'ymin': 43.0}}"""
        rows = [("tax", "이름", "onsen", "museum", .9, "open", 141), ("basic", "이름", "zzz", "museum", .9, "open", 141),
                ("closed", "이름", "onsen", "", .9, "permanently_closed", 141), ("low", "이름", "onsen", "", .5, "open", 141),
                ("none", "이름", "zzz", "zzz", .9, "open", 141), ("out", "이름", "onsen", "", .9, "open", 150)]
        with tempfile.TemporaryDirectory() as tmp, mock.patch.object(common, "connect_duck", lambda *_, **__: duckdb.connect()):
            source, target = pathlib.Path(tmp) / "p.parquet", pathlib.Path(tmp) / "o.csv"
            duckdb.execute("COPY (SELECT unnest([" + ",".join(place % r for r in rows) + f"], recursive := false) AS p) TO '{tmp}/raw.parquet'")
            duckdb.execute(f"COPY (SELECT p.* FROM '{tmp}/raw.parquet') TO '{source}'")
            overture.fetch("r", common.REGIONS["hokkaido"], target, path=source)
            got = {r[0]: r for r in duckdb.execute(f"SELECT * FROM read_csv('{target}', header = false, all_varchar = true)").fetchall()}
        self.assertEqual(set(got), {"tax", "basic"})
        self.assertEqual(len(got["tax"]), len(common.COLUMNS))
        self.assertEqual((got["tax"][4], got["basic"][4], got["tax"][8], got["tax"][10]), ("onsen", "museum", 'a, "b"', "81112"))


class OsmTest(unittest.TestCase):
    def test_classify(self):
        for tags, want in (({"name": "a", "amenity": "public_bath"}, "onsen"), ({"name": "a", "natural": "hot_spring"}, "onsen"), ({"natural": "hot_spring"}, None),
                           ({"name": "a", "tourism": "viewpoint"}, "viewpoint"), ({"name": "道の駅 三笠", "highway": "services"}, "road_station"),
                           ({"name": "有珠山SA", "highway": "services"}, None), ({"name": "a", "tourism": "hotel"}, None),
                           ({"name": "a", "tourism": "museum", "access": "private"}, None)):
            found = osm.classify(tags)
            self.assertEqual(found and found[0], want, tags)

    def test_korea_requests_each_region(self):
        sent = []

        def read(url, data=None, timeout=None):
            sent.append(urllib.parse.parse_qs(data.decode())["data"][0])
            return json.dumps({"osm3s": {"timestamp_osm_base": "2027-01-01T00:00:00Z"}, "elements": [
                {"type": "way", "id": 1, "center": {"lon": 127.0, "lat": 37.5}, "tags": {"name": "탑", "tourism": "attraction", "opening_hours": "24/7"}},
                {"type": "node", "id": 2, "lon": 120.0, "lat": 37.5, "tags": {"name": "밖", "tourism": "attraction"}}]}).encode()

        loaded = {}
        with mock.patch.object(common, "read", read), mock.patch.object(common, "load", side_effect=lambda db, s, r, rel, box, rows, **k: loaded.update({r: (rel, rows)}) or (1, 0, 0)):
            for job in osm.jobs(FakeDB({("osm", "hokkaido"): ("h", common.month())}), never):
                job.run()
        self.assertEqual(list(loaded), ["seoul", "busan", "jeju"])
        self.assertIn("(37.42,126.76,37.7,127.19)", sent[0])
        self.assertEqual(len(set(sent)), 3)
        release, rows = loaded["seoul"]
        self.assertEqual(release, "overpass-2027-01-01")
        self.assertEqual([(r[0], r[12]) for r in rows], [("way/1", "24/7")])

    def test_overpass_remark_is_error(self):
        with mock.patch.object(common, "read", return_value=b'{"remark": "runtime error: Query timed out", "elements": []}'), self.assertRaises(common.SourceError):
            osm.overpass("x")


def workbook(rows):
    """rows의 글자마다 후리가나를 붙인 list.xlsx."""
    strings, cells = [], []
    for n, values in enumerate(rows, 1):
        line = ""
        for column, value in zip("ABCDEF", values):
            strings.append(f"<si><t>{value}</t><rPh sb='0' eb='1'><t>ふりがな</t></rPh></si>" if n % 2 else
                           f"<si><r><t>{value[:1]}</t></r><r><t>{value[1:]}</t></r><rPh sb='0' eb='1'><t>ふりがな</t></rPh></si>")
            line += f"<c r='{column}{n}' t='s'><v>{len(strings) - 1}</v></c>"
        cells.append(f"<row r='{n}'>{line}</row>")
    cells += [f"<row r='{len(rows) + i}'><c r='A{len(rows) + i}' s='4'/></row>" for i in range(1, 500)]
    main = "xmlns='http://schemas.openxmlformats.org/spreadsheetml/2006/main'"
    out = io.BytesIO()
    with zipfile.ZipFile(out, "w") as z:
        z.writestr("xl/workbook.xml", f"<workbook {main} xmlns:r='http://schemas.openxmlformats.org/officeDocument/2006/relationships'><sheets><sheet name='List' sheetId='9' r:id='rId1'/></sheets></workbook>")
        z.writestr("xl/_rels/workbook.xml.rels", "<Relationships><Relationship Id='rId1' Target='worksheets/sheet1.xml'/></Relationships>")
        z.writestr("xl/sharedStrings.xml", f"<sst {main}>{''.join(strings)}</sst>")
        z.writestr("xl/worksheets/sheet1.xml", f"<worksheet {main}><sheetData>{''.join(cells)}</sheetData></worksheet>")
    return out.getvalue()


def replace_part(data, name, change):
    """압축 파일의 한 항목만 바꾼다."""
    out = io.BytesIO()
    with zipfile.ZipFile(io.BytesIO(data)) as old, zipfile.ZipFile(out, "w", zipfile.ZIP_DEFLATED) as new:
        for item in old.namelist():
            text = old.read(item).decode()
            new.writestr(item, change(text) if item == name else text)
    return out.getvalue()


HEAD = ("県名", "駅 名", "登録回", "登録年月", "所在地", "ホームページアドレス")


class RoadStationTest(unittest.TestCase):
    def test_list_drops_furigana_and_blank_rows(self):
        names = ("なんごう", "おおの", "さかい", "はが", "みかわ")      # 실제 목록에서 도도부현만 다른 이름 5건
        rows = [HEAD] + [(p, n, "第1回", "H5.4", f"{p}市", "http://a.test") for n in names for p in ("青森県", "宮崎県")]
        stations = road_station.parse_list(workbook(rows))
        self.assertEqual(len(stations), 10)
        self.assertEqual(stations[0], {"prefecture": "青森県", "name": "なんごう", "city": "青森県市", "website": "http://a.test"})
        self.assertEqual(len({road_station.key(s) for s in stations}), 10)

    def test_entity_expansion_is_rejected(self):
        bomb = "<!DOCTYPE x [<!ENTITY a 'aaaaaaaaaa'><!ENTITY b '&a;&a;&a;&a;'>]>"
        outside = "<!DOCTYPE x [<!ENTITY b SYSTEM 'file:///etc/passwd'>]>"
        for name in ("xl/workbook.xml", "xl/_rels/workbook.xml.rels", "xl/sharedStrings.xml", "xl/worksheets/sheet1.xml"):
            for head in (bomb, outside):
                with self.subTest(name=name, head=head[:30]), self.assertRaises(DefusedXmlException):
                    road_station.parse_list(replace_part(workbook([HEAD, ("北海道", "甲", "", "", "A市", "")]), name, lambda s: head + s.replace("><", ">&b;<", 1)))

    def test_oversized_archive_is_rejected(self):
        bomb = replace_part(workbook([HEAD]), "xl/sharedStrings.xml", lambda s: " " * (road_station.UNZIPPED + 1))
        self.assertLess(len(bomb), 1 << 20)
        for parse in (road_station.parse_list, road_station.p35_points):
            with self.assertRaisesRegex(common.SourceError, "상한"):
                parse(bomb)

    def test_changed_header_is_error(self):
        with self.assertRaises(common.SourceError):
            road_station.parse_list(workbook([("x",) * 6, ("a",) * 6]))

    def test_squash(self):
        for a, b in (("スタープラザ　芦別", "スタープラザ 芦別"), ("伊豆月ケ瀬", "道の駅 伊豆月ヶ瀬"), ("まきのさんの道の駅・佐川", "まきのさんの佐川")):
            self.assertEqual(road_station.squash(a), road_station.squash(b))

    def test_coordinate_order(self):
        stations = [{"prefecture": "北海道", "name": n, "city": c, "website": None} for n, c in
                    (("甲", "A市"), ("乙", "A市"), ("丙丁", "A市"), ("戊己", "A市"), ("庚", "A市"))]
        db = mock.Mock()
        db.execute.return_value = [("北海道|庚", 5.0, 5.0), ("北海道|甲", 9.0, 9.0)]
        table = {"北海道": [("乙", "A市", 0, (3.0, 3.0)), ("丙丁", "A市", 2, (4.0, 4.0)), ("丙丁", "A市", 0, (4.5, 4.5)), ("戊己物産館", "B市", 0, (7.0, 7.0))]}
        with mock.patch.object(common, "read"), mock.patch.object(osm, "overpass"), \
                mock.patch.object(road_station, "p35_points", return_value={("北海道", "甲"): (2.0, 2.0), ("北海道", "乙"): (2.5, 2.5)}), \
                mock.patch.object(road_station, "osm_candidates", return_value=table):
            points, counts, failed = road_station.coordinates(db, stations, {("北海道", "甲"): (1.0, 1.0)})
        self.assertEqual({k[1]: v[0] for k, v in points.items()}, {"甲": 1.0, "乙": 2.5, "丙丁": 4.5, "庚": 5.0})
        self.assertEqual(dict(counts), {"직접 입력": 1, "P35": 1, "OSM": 1, "지난 좌표": 1})
        self.assertEqual(failed, [])

    def test_partial_name_needs_same_city(self):
        table = {"山梨県": [("みのぶ富士川観光センター", "身延町", 1, (1.0, 2.0))]}
        station = {"prefecture": "山梨県", "name": "みのぶ", "city": "南巨摩郡身延町"}
        self.assertEqual(road_station.osm_point(station, table), (1.0, 2.0))
        self.assertIsNone(road_station.osm_point({**station, "city": "甲府市"}, table))

    def test_p35_failure_loads_but_is_not_recorded(self):
        db, calls = mock.Mock(), []
        db.execute.return_value = []
        with mock.patch.object(common, "read", side_effect=[workbook([HEAD, ("北海道", "甲", "", "", "A市", "")]), common.SourceError("P35 503")]), \
                mock.patch.object(osm, "overpass"), mock.patch.object(road_station, "osm_candidates", return_value={"北海道": [("甲", "A市", 0, (141.0, 43.0))]}), \
                mock.patch.object(common, "load", side_effect=lambda *a, **k: calls.append((a, k)) or (1, 0, 0)):
            with self.assertRaises(common.SourceError) as caught:
                road_station.run(db, "r", {})
        self.assertIn("P35", str(caught.exception))
        self.assertEqual(calls[0][1]["mark"], "")
        self.assertEqual(calls[0][0][5][0][:2], ("北海道|甲", "道の駅 甲"))


def tour_item(number, **extra):
    return {"contentid": str(number), "contenttypeid": "12", "title": f"곳{number}", "addr1": "제주", "addr2": "", "mapx": "126.5", "mapy": "33.4", "tel": "",
            "lclsSystm3": "NA010100", "cpyrhtDivCd": "Type3", **extra}


def tour_body(items, total):
    return json.dumps({"response": {"header": {"resultCode": "0000"}, "body": {"items": {"item": items} if items else "", "totalCount": total}}}).encode()


class TourTest(unittest.TestCase):
    def client(self, db):
        return tourapi.Client(db, urllib.parse.quote(KEY, safe=""), sleep=lambda _: None)

    def test_row(self):
        self.assertEqual(tourapi.row(tour_item(1))[3:8], (None, "viewpoint", "12:NA010100:Type3", None, "KR"))
        self.assertEqual(tourapi.row(tour_item(1, cpyrhtDivCd=""))[5], "12:NA010100:-")
        self.assertIsNone(tourapi.row(tour_item(1, mapx="0", mapy="0")))
        self.assertIsNone(tourapi.row(tour_item(1, lclsSystm3="VE110500")))
        self.assertEqual(tourapi.category("VE020300"), "aquarium_zoo")

    def test_daily_limit_counts_every_attempt(self):
        db = FakeDB(used=797)
        with mock.patch("urllib.request.urlopen", side_effect=[http_error(503), http_error(503), Response(tour_body([], 0))]) as opened:
            self.client(db).get("areaBasedList2")
            with self.assertRaises(tourapi.LimitReached):
                self.client(db).get("areaBasedList2")
        self.assertEqual((db.used, opened.call_count), (800, 3))
        self.assertEqual(tourapi.DAILY, 800)
        sent = urllib.parse.parse_qs(urllib.parse.urlsplit(opened.call_args[0][0].full_url).query)
        self.assertEqual(sent["serviceKey"], [KEY])                 # 두 번 인코딩하지 않는다

    def test_gateway_codes(self):
        xml = "<OpenAPI_ServiceResponse><cmmMsgHeader><returnReasonCode>{}</returnReasonCode></cmmMsgHeader></OpenAPI_ServiceResponse>"
        for code, error in (("22", tourapi.LimitReached), ("30", common.SourceError)):
            with mock.patch.object(common, "read", return_value=xml.format(code).encode()), self.assertRaises(error):
                self.client(FakeDB()).get("areaBasedList2")

    def test_resumes_from_saved_page(self):
        db = FakeDB({("tourapi", "50"): ("2027-01#2", "2027-01")})
        marks, pages = [], []
        client = self.client(db)
        client.get = lambda op, **q: pages.append(q["pageNo"]) or ([tour_item(q["pageNo"])], 3500)
        with mock.patch.object(common, "load", side_effect=lambda *a, **k: marks.append(k["mark"])):
            tourapi.region(db, client, "50", "2027-01")
        self.assertEqual((pages, marks), ([3, 4], ["2027-01#3", "2027-01"]))

    def test_limit_stops_without_failure(self):
        db = FakeDB({("tourapi", "festival"): (common.today(), common.month())}, used=799)
        with mock.patch.dict(os.environ, {tourapi.KEY: KEY}), \
                mock.patch.object(common, "read", side_effect=lambda url, before, **k: before() or tour_body([{"code": "11"}, {"code": "26"}], 2)), \
                mock.patch.object(import_places, "SOURCES", (tourapi,)), contextlib.redirect_stdout(io.StringIO()) as out:
            self.assertEqual(import_places.run(db, set()), 0)
        self.assertEqual(out.getvalue().count("이어받음"), 2)
        self.assertEqual(db.used, 800)

    def test_without_key_is_skipped(self):
        with mock.patch.dict(os.environ), contextlib.redirect_stdout(io.StringIO()) as out:
            os.environ.pop(tourapi.KEY, None)
            self.assertEqual(list(tourapi.jobs(FakeDB(), never)), [])
        self.assertIn("건너뜀", out.getvalue())


class MainTest(unittest.TestCase):
    def source(self, name, *regions, error=None):
        def jobs(db, forced):
            if error:
                raise error
            for region, run in regions:
                yield common.Job(region, run)
        return mock.Mock(NAME=name, jobs=jobs)

    def test_partial_failure_continues(self):
        done = []

        def broken():
            raise common.SourceError("끊김")
        sources = (self.source("a", error=common.SourceError("목록 실패")), self.source("b", ("x", broken), ("y", lambda: done.append("b:y"))),
                   self.source("c", ("z", lambda: done.append("c:z"))))
        connection = mock.MagicMock()
        connection.__enter__.return_value.execute.return_value.fetchone.return_value = (True,)
        with mock.patch.object(import_places, "SOURCES", sources), mock.patch.dict(os.environ, {"DATABASE_URL": "postgresql://u:p@h/d"}), \
                mock.patch("psycopg.connect", return_value=connection), contextlib.redirect_stdout(io.StringIO()), contextlib.redirect_stderr(io.StringIO()) as err:
            self.assertEqual(import_places.main([]), 1)
        self.assertEqual(done, ["b:y", "c:z"])
        self.assertEqual(err.getvalue().count("실패:"), 2)

    def test_secrets_are_redacted(self):
        url = "postgresql://v-user:p%40ss@db:5432/journey"
        with mock.patch.dict(os.environ, {"DATABASE_URL": url, tourapi.KEY: KEY}), contextlib.redirect_stderr(io.StringIO()) as err:
            import_places.report("x", ValueError(f"{url} p@ss p%40ss {KEY} {urllib.parse.quote(KEY, safe='')}"))
        self.assertEqual(err.getvalue().split("ValueError: ")[1], "*** *** *** *** ***\n")

    def test_boundaries_and_migration_come_first(self):
        for table, areas, want in ((None, None, "0016"), ("place_imports", False, "area_parts"), ("place_imports", True, None)):
            db = mock.Mock()
            db.execute.return_value.fetchone.side_effect = [(table,), (areas,)]
            problem = import_places.ready(db)
            self.assertTrue(problem is None if want is None else want in problem)


if __name__ == "__main__":
    unittest.main()
