"""PostgreSQL 적재 시험. 마이그레이션과 시·군·구 경계를 넣은 시험용 DB 주소를 JOURNEY_IMPORTER_TEST_DATABASE_URL로 준다.

places와 place_imports를 비우므로 운영 DB에는 실행하지 않는다. 주소가 없으면 건너뛴다.
"""
import contextlib
import io
import os
import pathlib
import sys
import unittest
from unittest import mock

sys.path.insert(0, str(pathlib.Path(__file__).resolve().parent.parent))

import psycopg

import import_places
from sources import common, overture, road_station, tourapi

URL = os.environ.get("JOURNEY_IMPORTER_TEST_DATABASE_URL")
LOCAL = bool(URL) and psycopg.conninfo.conninfo_to_dict(URL).get("host") in ("127.0.0.1", "localhost")
SEOUL = common.REGIONS["seoul"]


def place(number, lng, lat, *, name=None, category="cafe", taxonomy="cafe", confidence=.9, phone=None, hours=None):
    return (str(number), name or f"곳 {number}", None, None, category, taxonomy, confidence, "KR", "주소", phone, phone, None, hours, None, lng, lat)


@unittest.skipUnless(LOCAL, "JOURNEY_IMPORTER_TEST_DATABASE_URL이 로컬 DB가 아님")
class DatabaseTest(unittest.TestCase):
    def setUp(self):
        self.db = psycopg.connect(URL, autocommit=True)
        self.addCleanup(self.db.close)
        self.db.execute("TRUNCATE places, place_imports, provider_quota CASCADE")

    def one(self, sql, *args):
        return self.db.execute(sql, args).fetchone()

    def load(self, rows, source="overture", region="seoul", release="r1", box=SEOUL, **options):
        return common.load(self.db, source, region, release, box, rows, **options)

    def test_neighbor_cells(self):
        """B1: 0.1도씩 겹치는 두 칸을 모두 넣는다."""
        cells = [(127.5, 36.0), (128.0, 36.0)]
        asked = []

        def fetch(release, box, target, path=None):
            asked.append(box)
            inside = [p for p in (place("a", 127.7, 36.2), place("both", 128.05, 36.2), place("b", 128.4, 36.2)) if box[0] <= p[-2] <= box[2]]
            with open(target, "w") as f:
                f.writelines(",".join("" if v is None else str(v) for v in row) + "\n" for row in inside)

        for region in common.REGIONS:
            common.record(self.db, "overture", region, "r1")
        found = {f"cell_{x}_{y}": (x - .1, y - .1, x + .6, y + .6) for x, y in cells}
        with mock.patch.object(overture, "latest_release", return_value="r1"), mock.patch.object(overture, "trip_regions", return_value=found), \
                mock.patch.object(overture, "fetch", fetch), mock.patch.object(import_places, "SOURCES", (overture,)), contextlib.redirect_stdout(io.StringIO()):
            self.assertEqual(import_places.run(self.db, set()), 0)
            self.assertEqual(import_places.run(self.db, set()), 0)
        self.assertEqual(len(asked), 2)                              # 두 번째 실행은 아무것도 받지 않는다
        self.assertEqual(self.one("SELECT count(*), count(missing_since) FROM places"), (3, 0))

    def test_outside_point_is_not_missing(self):
        """B2: 경계에서 0.05도 밖의 장소는 사라짐으로 표시하지 않는다."""
        self.load([place("out", 127.24, 37.56)], region="cell", box=(127.2, 37.5, 127.3, 37.6))
        self.load([place("in", 127.0, 37.5), place("gone", 127.01, 37.5)])
        geography = self.one("SELECT geom && ST_MakeEnvelope(%s, %s, %s, %s, 4326)::geography FROM places WHERE source_id = 'out'", *SEOUL)[0]
        self.assertTrue(geography)                                   # geography 조건만으로는 범위 밖의 점도 걸린다
        self.assertEqual(self.load([place("in", 127.0, 37.5)], release="r2"), (2, 0, 1))
        self.assertEqual(dict(self.db.execute("SELECT source_id, missing_since IS NOT NULL FROM places").fetchall()), {"out": False, "in": False, "gone": True})

    def test_reload(self):
        self.load([place("a", 127.0, 37.5), place("b", 127.05, 37.5)])
        self.load([place("a", 127.0, 37.5), place("b", 127.05, 37.5, hours="24/7")], release="r2")
        self.assertEqual(dict(self.db.execute("SELECT source_id, version FROM places").fetchall()), {"a": 1, "b": 2})
        self.assertEqual(common.imported(self.db, "overture", "seoul")[0], "r2")
        self.assertEqual({r[0].version for r in self.db.execute("SELECT id FROM places")}, {7})
        self.assertTrue(self.one("SELECT bool_and(area_code LIKE 'KR-11%%') FROM places")[0])

    def test_empty_region_is_recorded(self):
        self.assertEqual(self.load([], region="sea", box=(150, 20, 150.7, 20.7)), (0, 0, 0))
        self.assertEqual(common.imported(self.db, "overture", "sea")[0], "r1")

    def test_truncated_source_is_rejected(self):
        self.load([place(i, 127 + i / 1000, 37.5) for i in range(10)])
        with self.assertRaises(common.SourceError):
            self.load([place(1, 127.001, 37.5)], release="r2")
        self.assertEqual(self.one("SELECT count(*) FROM places WHERE missing_since IS NULL")[0], 10)
        self.assertEqual(common.imported(self.db, "overture", "seoul")[0], "r1")

    def test_merge_follows_chain_within_source(self):
        self.load([place("x", 127.0001, 37.5, phone="8221")], source="osm")
        counts = self.load([place("m0", 127.0, 37.5, name="카페 가", phone="8221"), place("m1", 127.0001, 37.5, name="전혀 다른 이름", confidence=.8, phone="8221"),
                            place("m2", 127.0002, 37.5, name="셋째", confidence=.7, phone="8221")], merge=True)
        self.assertEqual(counts, (3, 2, 0))
        keep = self.one("SELECT id FROM places WHERE source_id = 'm0'")[0]
        self.assertEqual({r[0] for r in self.db.execute("SELECT merged_into FROM places WHERE source_id IN ('m1', 'm2')")}, {keep})
        self.assertIsNone(self.one("SELECT merged_into FROM places WHERE source = 'osm'")[0])

    def test_tour_cycle(self):
        client = mock.Mock()
        item = lambda n, kind="12", code="NA010100": {"contentid": str(n), "contenttypeid": kind, "title": f"곳{n}", "mapx": "126.5", "mapy": "33.4",
                                                       "lclsSystm3": code, "cpyrhtDivCd": "Type1", "eventenddate": "20270105"}
        client.get.return_value = ([item(1), item(2), item(3), item(9, "39", "FD010100")], 4)
        tourapi.region(self.db, client, "50", "2027-01")
        client.get.return_value = ([item(7, "15", "EV010100")], 1)
        tourapi.festival(self.db, client, "2027-01-01")
        tourapi.close(self.db, "2027-01")
        client.get.return_value = ([item(1), item(2)], 2)
        tourapi.region(self.db, client, "50", "2027-02")
        tourapi.close(self.db, "2027-02")
        gone = lambda: {r[0] for r in self.db.execute("SELECT source_id FROM places WHERE missing_since IS NOT NULL")}
        self.assertEqual(gone(), {"3"})                              # 축제는 시도별 자료로 판단하지 않는다
        client.get.return_value = ([], 0)
        with self.assertRaises(common.SourceError):                  # 축제가 하나도 없으면 원본 이상으로 보고 그대로 둔다
            tourapi.festival(self.db, client, "2027-01-06")
        client.get.return_value = ([{**item(8, "15", "EV010100"), "eventenddate": "20270110"}, item(7, "15", "EV010100")], 2)
        tourapi.festival(self.db, client, "2027-01-06")
        self.assertEqual(gone(), {"3", "7"})
        self.assertEqual(self.one("SELECT release FROM place_imports WHERE region = 'all'")[0], "2027-02")
        self.assertEqual(self.one("SELECT taxonomy FROM places WHERE source_id = '1'")[0], "12:NA010100:Type1")

    def test_tour_limit_is_shared_between_runs(self):
        self.db.execute("INSERT INTO provider_quota VALUES (%s, (now() AT TIME ZONE 'Asia/Seoul')::date, 799)", (tourapi.QUOTA,))
        client = tourapi.Client(self.db, "k")
        client.take()
        with self.assertRaises(tourapi.LimitReached):
            tourapi.Client(self.db, "k").take()
        self.assertEqual(self.one("SELECT count FROM provider_quota")[0], 800)

    def test_road_station_prefecture(self):
        body = {"elements": [{"type": "way", "id": 1, "center": {"lon": 141.3544, "lat": 43.0621}, "tags": {"name": "道の駅 시험", "highway": "services"}},
                             {"type": "node", "id": 2, "lon": 150.0, "lat": 30.0, "tags": {"name": "道の駅 바다"}}]}
        found = road_station.osm_candidates(self.db, body)
        self.assertEqual(list(found), ["北海道"])
        self.assertEqual(found["北海道"][0][::2], ("시험", 0))

    def test_lock_and_empty_boundaries(self):
        with mock.patch.dict(os.environ, {"DATABASE_URL": URL}), mock.patch.object(import_places, "SOURCES", ()), contextlib.redirect_stderr(io.StringIO()) as err:
            self.assertEqual(import_places.main([]), 0)
            self.db.execute("SELECT pg_advisory_lock(hashtext('journey.places'))")
            self.assertEqual(import_places.main([]), 2)
            self.db.execute("SELECT pg_advisory_unlock_all()")
            with self.db.transaction(force_rollback=True):
                self.db.execute("DELETE FROM area_parts")
                self.assertIn("area_parts", import_places.ready(self.db))
        self.assertIn("다른 적재", err.getvalue())


if __name__ == "__main__":
    unittest.main()
