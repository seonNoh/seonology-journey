"""한국관광공사 TourAPI의 관광지, 문화시설, 레포츠, 축제. 시도와 쪽을 기록해 이어받고 하루 800회까지만 쓴다.

places에 사진 저작권 열이 없어 taxonomy에 "콘텐츠 유형:분류 코드:저작권 구분"을 적는다. 예: 12:NA010100:Type3
"""
import json
import os
import re
import sys
import time
import urllib.parse

from . import common

NAME = "tourapi"
BASE = "https://apis.data.go.kr/B551011/KorService2/"
KEY = "JOURNEY_TOURAPI_SERVICE_KEY"
DAILY = 800                                                       # 숙소 검색과 하루 1,000회를 나눠 쓴다
QUOTA = "tourapi.importer"
PAGE = 1000
FESTIVAL = "15"
TYPES = ("12", "14", "28")                                        # 관광지, 문화시설, 레포츠. 음식점, 숙박, 쇼핑은 Overture를 쓴다
CATEGORY = {                                                      # lclsSystm3의 앞부분. 긴 쪽이 먼저
    "NA0101": "viewpoint", "NA0102": "park", "NA01": "waterside", "NA0205": "attraction", "NA0206": "attraction", "NA0208": "viewpoint",
    "NA02": "waterside", "NA0304": "park", "NA03": "attraction", "NA04": "park", "NA05": "attraction", "HS0301": "shrine_temple", "HS": "attraction",
    "EX04": "shrine_temple", "EX0501": "onsen", "EX0502": "onsen", "EX06": "attraction", "EX": "activity", "LS0108": "ski", "LS": "activity",
    "AC05": "camp", "VE0102": "viewpoint", "VE01": "attraction", "VE0203": "aquarium_zoo", "VE0204": "aquarium_zoo", "VE0205": "viewpoint",
    "VE02": "attraction", "VE03": "park", "VE04": "attraction", "VE05": "attraction", "VE06": "attraction", "VE0704": None, "VE07": "museum",
    "VE0903": "museum", "VE10": "activity", "VE1203": "attraction", "EV": "activity",
}


class LimitReached(Exception):
    pass


def category(code):
    return next((CATEGORY[code[:n]] for n in range(len(code), 1, -1) if code[:n] in CATEGORY), None)


def row(item):
    found = category(item.get("lclsSystm3") or "")
    try:
        lng, lat = float(item["mapx"]), float(item["mapy"])
    except (KeyError, TypeError, ValueError):
        return None
    w, s, e, n = common.KOREA
    name = common.text(item.get("title"))
    if not found or not name or not (w <= lng <= e and s <= lat <= n):
        return None
    phone = common.text(re.sub(r"<[^>]*>", " ", item.get("tel") or ""))
    taxonomy = ":".join((item["contenttypeid"], item["lclsSystm3"], item.get("cpyrhtDivCd") or "-"))
    return (item["contentid"], name, name, None, found, taxonomy, None, "KR", common.text(f"{item.get('addr1') or ''} {item.get('addr2') or ''}"),
            phone, common.phone_norm(phone, "KR"), None, None, common.INDOOR.get(found), lng, lat)


class Client:
    def __init__(self, db, key, *, sleep=time.sleep):
        self.db, self.key, self.sleep = db, urllib.parse.unquote(key), sleep   # 공공데이터포털은 인코딩한 키도 발급한다

    def take(self):
        """호출 1회를 먼저 차감한다. 같은 날 다시 실행해도 합쳐서 센다."""
        if not self.db.execute("""
            INSERT INTO provider_quota AS q (provider, kst_date, count) VALUES (%s, (now() AT TIME ZONE 'Asia/Seoul')::date, 1)
            ON CONFLICT (provider, kst_date) DO UPDATE SET count = q.count + 1 WHERE q.count < %s RETURNING count""", (QUOTA, DAILY)).fetchone():
            raise LimitReached

    def get(self, operation, **query):
        """(항목 목록, 전체 건수)."""
        query |= {"serviceKey": self.key, "MobileOS": "ETC", "MobileApp": "Journey", "_type": "json", "numOfRows": PAGE}
        data = common.read(f"{BASE}{operation}?{urllib.parse.urlencode(query)}", before=self.take, sleep=self.sleep)
        try:
            response = json.loads(data)["response"]
            code, body = response["header"]["resultCode"], response.get("body") or {}
        except (ValueError, KeyError, TypeError):                 # 게이트웨이 오류는 XML로 온다
            found = re.search(rb"<returnReasonCode>(\d+)</returnReasonCode>", data)
            code, body = (found[1].decode() if found else "해석 불가"), {}
        if code.lstrip("0") == "22":
            raise LimitReached
        if code.lstrip("0") == "3":
            return [], 0
        if code.strip("0"):
            raise common.SourceError(f"TourAPI {operation} 결과 코드 {code}")
        return (body.get("items") or {}).get("item", []), int(body.get("totalCount") or 0)


def page_rows(items, types):
    return [r for item in items if item.get("contenttypeid") in types and (r := row(item))]


def region(db, client, code, cycle):
    """한 시도를 남은 쪽부터 받는다. 쪽마다 적재와 진행 기록을 함께 커밋한다."""
    done = re.fullmatch(re.escape(cycle) + r"#(\d+)", common.imported(db, NAME, code)[0] or "")
    page, rows = int(done[1]) if done else 0, 0
    while True:
        page += 1
        items, total = client.get("areaBasedList2", pageNo=page, arrange="D", lDongRegnCd=code)
        if not items and page * PAGE <= total or (page == 1 and not items):
            raise common.SourceError(f"TourAPI {code} {page}쪽이 비어 있음")
        last = page * PAGE >= total
        found = page_rows(items, TYPES)
        common.load(db, NAME, code, cycle, common.KOREA, found, missing=False, touch=True, mark=cycle if last else f"{cycle}#{page}")
        rows += len(found)
        if last:
            return f"{cycle} {page}쪽까지 {rows}곳"


def close(db, cycle):
    """모든 시도를 받은 뒤 이번 달에 나오지 않은 장소에 날짜를 남긴다."""
    where = "source = %s AND missing_since IS NULL AND NOT starts_with(taxonomy, %s)"
    args = (NAME, f"{FESTIVAL}:")
    with db.transaction():
        total, old = db.execute(f"SELECT count(*), count(*) FILTER (WHERE source_release <> %s) FROM places WHERE {where}", (cycle, *args)).fetchone()
        if old > total / 2:
            raise common.SourceError(f"{total}곳 가운데 {old}곳이 사라져 표시하지 않음")
        db.execute(f"UPDATE places SET missing_since = current_date, version = version + 1, updated_at = now() WHERE {where} AND source_release <> %s",
                   (*args, cycle))
        common.record(db, NAME, "all", cycle)
    return f"{cycle} 전체 {total - old} 사라짐 {old}"


def festival(db, client, day):
    """오늘 이후에 끝나는 축제. 끝난 축제는 다음 날 사라짐으로 표시된다."""
    rows, page = [], 0
    while True:
        page += 1
        items, total = client.get("searchFestival2", pageNo=page, eventStartDate=day.replace("-", ""))
        rows += page_rows([i for i in items if (i.get("eventenddate") or "") >= day.replace("-", "")], (FESTIVAL,))
        if not items or page * PAGE >= total:
            break
    return f"{day} {common.summary(common.load(db, NAME, 'festival', day, common.KOREA, rows, kind=f'{FESTIVAL}:', keep=0))}"


def jobs(db, forced):
    secret = os.environ.get(KEY)
    if not secret:
        print(f"{NAME} 건너뜀: {KEY} 없음", flush=True)
        return
    client, cycle, day = Client(db, secret), common.month(), common.today()
    stopped = False

    def guard(work):
        """하루 한도에 닿으면 실패가 아니라 다음 날 이어받을 일로 남긴다."""
        nonlocal stopped
        if stopped:
            return "하루 한도로 다음 실행에서 이어받음"
        try:
            return work()
        except LimitReached:
            stopped = True
            return "하루 한도에 닿아 다음 실행에서 이어받음"

    if forced("festival") or common.imported(db, NAME, "festival")[0] != day:
        yield common.Job("festival", lambda: guard(lambda: festival(db, client, day)))
    again = forced("")                                          # 출처 이름을 적었을 때만 전부 다시 받는다
    if not again and common.imported(db, NAME, "all")[0] == cycle:
        return
    try:
        codes = [i["code"] for i in client.get("ldongCode2", pageNo=1, lDongListYn="N")[0]]
    except LimitReached:
        print(f"{NAME} 하루 한도에 닿아 다음 실행에서 이어받음", file=sys.stderr, flush=True)
        return
    if not codes:
        raise common.SourceError("TourAPI 시도 목록이 비어 있음")
    for code in codes:
        if again or common.imported(db, NAME, code)[0] != cycle:
            yield common.Job(code, lambda code=code: guard(lambda: region(db, client, code, cycle)))

    def finish():
        left = [c for c in codes if common.imported(db, NAME, c)[0] != cycle]
        return f"{cycle} 남은 시도 {len(left)}곳" if left else close(db, cycle)
    yield common.Job("all", finish)
