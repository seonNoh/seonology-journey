"""출처 모듈이 함께 쓰는 요청, DuckDB, 적재 코드."""
import csv
import datetime
import os
import pathlib
import re
import time
import unicodedata
import urllib.error
import urllib.parse
import urllib.request
from dataclasses import dataclass
from typing import Callable

import duckdb

HERE = pathlib.Path(__file__).resolve().parent.parent
USER_AGENT = "journey-importer/1.0"
RETRY_STATUS = {408, 425, 429, 500, 502, 503, 504}
REGIONS = {  # 이름: (서쪽 경도, 남쪽 위도, 동쪽 경도, 북쪽 위도)
    "hokkaido": (139.3, 41.35, 145.9, 45.6),
    "seoul": (126.76, 37.42, 127.19, 37.70),
    "busan": (128.75, 35.0, 129.32, 35.40),
    "jeju": (126.1, 33.1, 127.0, 33.6),
}
JAPAN = (122.0, 20.0, 154.0, 46.0)
KOREA = (124.0, 32.5, 132.0, 39.0)
INDOOR = {"onsen": True, "museum": True, "viewpoint": False, "park": False, "waterside": False,
          "shrine_temple": False, "ski": False, "camp": False}
# 저장할 웹 주소. Python의 re와 DuckDB의 RE2에서 뜻이 같은 문법만 쓴다. http와 https가 아닌 주소와 공백·제어 문자가 든 주소는 버린다.
WEB = "(?i)https?://[^/?#\\x00-\\x20\\x7f\u00a0\u3000][^\\x00-\\x20\\x7f\u00a0\u3000]*"
COLUMNS = ("source_id", "name", "name_ko", "name_ja", "category", "taxonomy", "confidence", "country_code", "address",
           "phone", "phone_norm", "website", "opening_hours", "indoor", "lng", "lat")


class SourceError(Exception):
    """메시지에 비밀값을 넣지 않는 출처 오류."""


@dataclass
class Job:
    region: str
    run: Callable[[], str]


def request(url, *, data=None, method=None, headers=None, timeout=60, attempts=4, before=None, sleep=time.sleep):
    """응답 객체를 돌려준다. 일시적인 오류는 간격을 늘려 다시 요청한다. 쿼리에 키가 있을 수 있어 오류에는 호스트와 경로만 적는다."""
    parts = urllib.parse.urlsplit(url)
    label = f"{parts.hostname}{parts.path}"
    for attempt in range(1, attempts + 1):
        if before:
            before()
        wait = 5 * 3 ** (attempt - 1)
        try:
            return urllib.request.urlopen(
                urllib.request.Request(url, data=data, method=method, headers={"User-Agent": USER_AGENT, **(headers or {})}), timeout=timeout)
        except urllib.error.HTTPError as err:
            reason = f"HTTP {err.code}"
            if err.code not in RETRY_STATUS:
                raise SourceError(f"{label} {reason}") from None
            retry_after = err.headers.get("Retry-After", "")
            if retry_after.isdigit():
                wait = min(int(retry_after), 120)
        except (urllib.error.URLError, TimeoutError, ConnectionError) as err:
            reason = type(getattr(err, "reason", err)).__name__
        if attempt == attempts:
            raise SourceError(f"{label} {reason}, {attempts}회 실패") from None
        sleep(wait)


def read(url, *, attempts=4, sleep=time.sleep, **kwargs):
    """본문을 끝까지 읽는다. 읽는 도중 끊겨도 다시 요청한다."""
    for attempt in range(1, attempts + 1):
        try:
            with request(url, attempts=attempts, sleep=sleep, **kwargs) as r:
                return r.read()
        except (OSError, EOFError) as err:
            reason = type(err).__name__
        except Exception as err:
            if type(err).__name__ != "IncompleteRead":
                raise
            reason = "IncompleteRead"
        if attempt == attempts:
            raise SourceError(f"{urllib.parse.urlsplit(url).hostname} 본문 수신 실패: {reason}")
        sleep(5 * attempt)


def download(url, target, *, attempts=5, sleep=time.sleep):
    """큰 파일을 받는다. 중간에 끊기면 받은 뒤부터 이어받는다."""
    target.unlink(missing_ok=True)
    size = None
    for attempt in range(1, attempts + 1):
        have = target.stat().st_size if target.exists() else 0
        try:
            with request(url, headers={"Range": f"bytes={have}-"} if have else None, timeout=120, sleep=sleep) as r:
                resumed = r.status == 206
                length = r.headers.get("Content-Length")
                if length:
                    size = int(length) + (have if resumed else 0)
                with open(target, "ab" if resumed else "wb") as f:
                    while chunk := r.read(1 << 20):
                        f.write(chunk)
        except OSError:
            pass
        except Exception as err:
            if type(err).__name__ != "IncompleteRead":
                raise
        if size and target.exists() and target.stat().st_size == size:
            return
        sleep(5 * attempt)
    raise SourceError(f"{urllib.parse.urlsplit(url).hostname} 내려받기 {attempts}회 실패")


def connect_duck(tmp, *extensions, memory="512MB", threads=2):
    """이미지에 넣어 둔 확장을 LOAD만 한다. 이미지 밖에서는 기본 폴더의 확장을 쓰고 없으면 설치한다."""
    duck = duckdb.connect()
    duck.execute(f"SET temp_directory = '{tmp}'")
    duck.execute(f"SET memory_limit = '{memory}'")
    duck.execute(f"SET threads = {threads}")
    duck.execute("SET preserve_insertion_order = false")
    bundled = os.environ.get("JOURNEY_DUCKDB_EXTENSIONS")
    if bundled:
        duck.execute(f"SET extension_directories = ['{bundled}']")
        duck.execute("SET autoinstall_known_extensions = false")
    for name in extensions:
        if not bundled:
            duck.execute(f"INSTALL {name}")
        duck.execute(f"LOAD {name}")
    return duck


def statements():
    """load_places.sql을 {구역 이름: 문장}으로 나눈다."""
    parts = re.split(r"^-- @(\w+)[ \t]*$", (HERE / "load_places.sql").read_text(), flags=re.M)
    return dict(zip(parts[1::2], (p.strip() for p in parts[2::2])))


def category_rows():
    with open(HERE / "category_map.csv", newline="") as f:
        return [(r["field"], r["value"], r["category"], {"1": True, "0": False}.get(r["indoor"])) for r in csv.DictReader(f)]


def text(value):
    value = re.sub(r"\s+", " ", unicodedata.normalize("NFC", str(value or "")).replace("\x00", "")).strip()
    return value or None


def web(value):
    value = text(value)
    return value if value and re.fullmatch(WEB, value) else None


def phone_norm(value, country):
    """첫 번호만 숫자로 바꾸고 국가 번호를 붙인다. 1588처럼 지역 번호가 없는 번호는 그대로 둔다."""
    found = re.search(r"\+?\(?\d[\d\-\s().]{5,}\d", unicodedata.normalize("NFKC", value or ""))
    if not found:
        return None
    digits = re.sub(r"\D", "", found[0])
    code = {"JP": "81", "KR": "82"}.get(country)
    if found[0].startswith("+"):
        return re.sub(rf"^{code}0", code, digits) if code else digits
    return code + digits[1:] if code and digits.startswith("0") else digits


def month():
    return datetime.datetime.now(datetime.timezone(datetime.timedelta(hours=9))).strftime("%Y-%m")


def today():
    return datetime.datetime.now(datetime.timezone(datetime.timedelta(hours=9))).strftime("%Y-%m-%d")


def imported(db, source, region):
    """(배포본, 적재한 달). 기록이 없으면 (None, None)."""
    return db.execute("SELECT release, to_char(loaded_at AT TIME ZONE 'Asia/Tokyo', 'YYYY-MM') FROM place_imports WHERE source = %s AND region = %s",
                      (source, region)).fetchone() or (None, None)


def record(db, source, region, release):
    db.execute("""INSERT INTO place_imports (source, region, release, loaded_at) VALUES (%s, %s, %s, now())
                  ON CONFLICT (source, region) DO UPDATE SET release = excluded.release, loaded_at = excluded.loaded_at""", (source, region, release))


def load(db, source, region, release, box, rows, *, missing=True, merge=False, touch=False, kind=None, keep=0.5, mark=None):
    """한 지역을 한 트랜잭션으로 넣고 (전체, 합침, 사라짐)을 돌려준다.

    rows  COLUMNS 순서의 튜플 목록 또는 같은 순서의 CSV 파일 경로
    kind  같은 출처를 taxonomy 앞부분으로 나눌 때 쓴다
    keep  이미 있는 장소에 대한 새 자료의 최소 비율. 원본이 잘려 온 경우 대량으로 사라짐이 표시되는 일을 막는다
    mark  place_imports에 적을 값. None이면 release, 빈 문자열이면 적지 않는다
    """
    sql = statements()
    args = dict(zip("wsen", map(float, box)), source=source, release=release, touch=touch, kind=kind)
    with db.transaction(), db.cursor() as cur:
        cur.execute("SET LOCAL synchronous_commit = off")
        cur.execute("""CREATE TEMP TABLE place_import (source_id text PRIMARY KEY, name text NOT NULL, name_ko text, name_ja text, category text NOT NULL,
            taxonomy text, confidence real, country_code text NOT NULL, address text, phone text, phone_norm text, website text, opening_hours text,
            indoor boolean, lng double precision NOT NULL, lat double precision NOT NULL) ON COMMIT DROP""")
        if isinstance(rows, pathlib.Path):
            with cur.copy(f"COPY place_import ({', '.join(COLUMNS)}) FROM STDIN (FORMAT csv)") as copy, open(rows, "rb") as f:
                while chunk := f.read(1 << 20):
                    copy.write(chunk)
        else:
            with cur.copy(f"COPY place_import ({', '.join(COLUMNS)}) FROM STDIN") as copy:
                for row in {r[0]: r for r in rows}.values():
                    copy.write_row(row)
        cur.execute("ANALYZE place_import")
        if missing:
            total, _, gone = cur.execute(sql["count"], args).fetchone()
            new = cur.execute("SELECT count(*) FROM place_import").fetchone()[0]
            if total - gone and (not new or new < (total - gone) * keep):
                raise SourceError(f"새 자료 {new}곳이 기존 {total - gone}곳보다 너무 적어 적재하지 않음")
        cur.execute(sql["upsert"], args)
        if missing:
            cur.execute(sql["missing"], args)
        cur.execute(sql["area"], args)
        if merge:
            for name in ("analyze", "merge", "follow"):
                cur.execute(sql[name], args if name == "merge" else None)
        if mark != "":
            record(db, source, region, mark or release)
        return cur.execute(sql["count"], args).fetchone()


def summary(counts):
    return "전체 {} 합침 {} 사라짐 {}".format(*counts)
