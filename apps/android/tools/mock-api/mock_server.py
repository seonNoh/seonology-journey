#!/usr/bin/env python3
"""에뮬레이터 검증용 목 서버(표준 라이브러리만 사용).

packages/api-schema/openapi.yaml 의 응답 형식을 흉내 내고, Keycloak OIDC(발견·인가·토큰)와
WebSocket 방(/ws/v1/trips/{id})의 최소 동작을 함께 제공한다. 운영 코드가 아니다.

실행: python3 tools/mock-api/mock_server.py --port 8787 --public http://10.0.2.2:8787
앱 빌드: ./gradlew assembleDebug -Pjourney.apiBase=http://10.0.2.2:8787 \
           -Pjourney.issuer=http://10.0.2.2:8787/realms/seonology-journey
"""
import argparse
import base64
import hashlib
import json
import math
import os
import secrets
import socket
import struct
import threading
import time
import urllib.parse
import zlib
from datetime import datetime, timedelta, timezone
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

PUBLIC = "http://10.0.2.2:8787"
REALM = "/realms/seonology-journey"
TOKENS = set()
EXPIRED = set()        # /mock/ws-expire·/mock/revoke-access 로 무효로 만든 Access Token
REFRESH_LIVE = set()   # 아직 쓸 수 있는 Refresh Token(회전: 쓰면 바로 폐기)
REFRESH_USED = set()   # 이미 쓴 Refresh Token. 다시 오면 invalid_grant
DEVICES = {}           # deviceId -> {"provider", "token"}
STRICT = False         # /mock/revoke-access 뒤에는 이 서버가 새로 낸 토큰만 받는다
CODES = {}
LAST_AUTHORIZE = {}
LOG = []
UPLOADED = {}
MEDIA = []
LOCK = threading.Lock()
WS_CLIENTS = []
JST = timezone(timedelta(hours=9))


def uid(n):
    return f"0193a2f0-0000-7000-8000-{n:012d}"


def iso(dt):
    return dt.isoformat()


def png(width, height, rgb):
    """단색 PNG(사진 자리 표시)."""
    raw = b"".join(b"\x00" + bytes(rgb) * width for _ in range(height))

    def chunk(tag, data):
        body = tag + data
        return struct.pack(">I", len(data)) + body + struct.pack(">I", zlib.crc32(body) & 0xFFFFFFFF)

    return (b"\x89PNG\r\n\x1a\n" + chunk(b"IHDR", struct.pack(">IIBBBBB", width, height, 8, 2, 0, 0, 0))
            + chunk(b"IDAT", zlib.compress(raw, 9)) + chunk(b"IEND", b""))


# ---------- 고정 데이터 ----------
TODAY = datetime.now(JST).date()
TRIP_ID = uid(1)
ARCHIVE_ID = uid(2)
PLAN_ID = uid(3)


def make_trip(tid, title, start, end, status, regions):
    return {
        "id": tid, "title": title, "summary": None, "countries": ["JP"], "regions": regions,
        "start_date": start.isoformat(), "end_date": end.isoformat(), "timezone": "Asia/Tokyo",
        "status": status, "cover_media_id": None, "budget_krw": None, "budget_jpy": 300000,
        "live_share_on": True, "tags": [], "created_by": "sub-seon", "updated_by": "sub-seon", "version": 2,
        "created_at": "2026-10-01T00:00:00Z", "updated_at": "2026-11-20T00:00:00Z",
    }


TRIPS = [
    make_trip(TRIP_ID, "도쿄·교토 겨울", TODAY - timedelta(days=1), TODAY + timedelta(days=2), "ongoing", ["도쿄", "교토"]),
    make_trip(ARCHIVE_ID, "후쿠오카 봄", datetime(2026, 4, 3).date(), datetime(2026, 4, 6).date(), "completed", ["후쿠오카"]),
    make_trip(PLAN_ID, "삿포로 설경", datetime(2027, 2, 6).date(), datetime(2027, 2, 9).date(), "planning", ["삿포로"]),
]


def make_days(trip):
    start = datetime.fromisoformat(trip["start_date"]).date()
    end = datetime.fromisoformat(trip["end_date"]).date()
    days, d, n = [], start, 1
    base = int(trip["id"][-3:]) * 100
    regions = trip["regions"]
    while d <= end:
        days.append({
            "id": uid(base + n), "trip_id": trip["id"], "day_number": n, "travel_date": d.isoformat(),
            "region_label": regions[min(n - 1, len(regions) - 1)] if regions else None,
            "daily_note": None, "version": 1,
        })
        d += timedelta(days=1)
        n += 1
    return days


DAYS = {t["id"]: make_days(t) for t in TRIPS}
D = DAYS[TRIP_ID]  # 0: 어제, 1: 오늘, 2: 내일, 3: 모레


def at(day_index, hh, mm):
    d = datetime.fromisoformat(D[day_index]["travel_date"])
    return iso(datetime(d.year, d.month, d.day, hh, mm, tzinfo=JST))


def card(n, category, title, day, details, **kw):
    c = {
        "id": uid(1000 + n), "trip_id": TRIP_ID, "day_id": D[day]["id"] if day is not None else None,
        "category": category, "status": kw.pop("status", "planned"), "title": title,
        "subtitle": kw.pop("subtitle", None), "start_at": kw.pop("start_at", None), "end_at": kw.pop("end_at", None),
        "timezone": "Asia/Tokyo", "all_day": False, "sort_order": 1000.0 + n, "country_code": "JP",
        "place_name": kw.pop("place_name", None), "place_name_local": kw.pop("place_name_local", None),
        "address": kw.pop("address", None), "geom": kw.pop("geom", None),
        "geofence_radius_m": kw.pop("radius", 350), "external_provider": None, "external_place_id": None,
        "cost_amount": None, "cost_currency": "JPY", "booking_ref": kw.pop("booking_ref", None),
        "notes": kw.pop("notes", None), "calendar_sync_on": True, "alarm_minutes": [60],
        "details": details, "created_by": "sub-seon", "updated_by": "sub-kkogu", "version": 1,
        "created_at": "2026-11-01T00:00:00Z", "updated_at": "2026-11-20T00:00:00Z",
    }
    assert not kw, kw
    return c


now = datetime.now(JST)
soon = now + timedelta(minutes=55)
CARDS = [
    card(1, "transit", "나리타 익스프레스 18호", 0, {"category": "transit", "mode": "rail", "operator": "JR 동일본",
         "line_name": "나리타 익스프레스", "train_or_flight_no": "N'EX 18", "dep_station": "나리타공항",
         "arr_station": "도쿄", "dep_platform": "1", "seat_info": "6호차 8A"},
         start_at=at(0, 10, 15), end_at=at(0, 11, 13), status="confirmed", booking_ref="JR-55102"),
    card(2, "lodging", "호텔 마루노우치", 0, {"category": "lodging", "hotel_type": "hotel", "check_in_time": "15:00",
         "check_out_time": "11:00", "room_type": "트윈", "meal_plan": "breakfast", "nights": 2, "phone": "03-0000-0000"},
         start_at=at(0, 15, 0), place_name="호텔 마루노우치", place_name_local="ホテル丸の内",
         address="東京都千代田区丸の内1-6-3", geom={"lat": 35.6825, "lng": 139.7660}, status="confirmed",
         booking_ref="AGD-889201"),
    card(3, "dining", "츠키지 스시 점심", 1, {"category": "dining", "meal_slot": "lunch", "cuisine": "스시",
         "business_hours": "11:00-15:00"}, start_at=at(1, 12, 0), place_name="스시 다이",
         place_name_local="寿司大", address="東京都中央区築地5-2-1", geom={"lat": 35.6655, "lng": 139.7707},
         booking_ref="TBL-3301"),
    card(4, "transit", "노조미 241호 교토행", 1, {"category": "transit", "mode": "shinkansen", "operator": "JR 도카이",
         "line_name": "도카이도 신칸센", "train_or_flight_no": "のぞみ241", "dep_station": "도쿄", "arr_station": "교토",
         "dep_platform": "14", "arr_platform": "12", "seat_info": "7호차 3D·3E", "delay_status": None},
         start_at=iso(soon), end_at=iso(soon + timedelta(hours=2, minutes=15)), status="confirmed",
         booking_ref="EX-778120"),
    card(5, "schedule", "후시미 이나리", 2, {"category": "schedule", "activity_type": "산책",
         "opening_hours": "상시"}, start_at=at(2, 9, 0), place_name="후시미 이나리 신사",
         place_name_local="伏見稲荷大社", address="京都府京都市伏見区深草藪之内町68",
         geom={"lat": 34.9671, "lng": 135.7727}),
    card(6, "schedule", "기요미즈데라", 2, {"category": "schedule", "opening_hours": "06:00-18:00",
         "admission_fee": 500}, start_at=at(2, 14, 0), place_name="기요미즈데라", place_name_local="清水寺",
         geom={"lat": 34.9949, "lng": 135.7850}),
    card(7, "visit_candidate", "도쿄역 마루노우치 역사", None, {"category": "visit_candidate", "priority": "want",
         "recommended_time_of_day": "야간 조명", "reason_memo": "붉은 벽돌 역사 야경"}, status="candidate",
         place_name="도쿄역 마루노우치 역사", place_name_local="東京駅丸の内駅舎", address="東京都千代田区丸の内1-9-1",
         geom={"lat": 35.6812, "lng": 139.7671}, notes="북쪽 돔 안쪽 천장"),
    card(8, "visit_candidate", "킷테 옥상 정원", None, {"category": "visit_candidate", "priority": "optional",
         "estimated_stay_min": 30}, status="candidate", place_name="KITTE 옥상 정원",
         place_name_local="KITTEガーデン", geom={"lat": 35.6797, "lng": 139.7648}),
    card(9, "etc", "포켓 와이파이 반납", 3, {"category": "etc", "sub_type": "sim_wifi",
         "kv_items": [{"key": "반납 장소", "value": "나리타 제2터미널 우체국"}]}, start_at=at(3, 9, 30)),
    card(10, "dining", "니시키 시장", 2, {"category": "dining", "meal_slot": "cafe", "cuisine": "시장 간식"},
         start_at=at(2, 11, 30), place_name="니시키 시장", place_name_local="錦市場",
         geom={"lat": 35.0050, "lng": 135.7649}),
]

PHOTO_SPECS = [  # (n, day, w, h, rgb, scene, place, caption, trip)
    (1, 0, 1600, 1200, (52, 86, 120), "transit", "도쿄", "나리타 익스프레스 차창", TRIP_ID),
    (2, 0, 1200, 1600, (180, 150, 120), "lodging", "도쿄", "호텔 객실", TRIP_ID),
    (3, 1, 1600, 1067, (200, 120, 90), "food", "도쿄", "츠키지 스시 모둠", TRIP_ID),
    (4, 1, 1600, 1200, (90, 120, 160), "scenery", "도쿄", "도쿄역 야경", TRIP_ID),
    (5, 1, 1200, 1500, (120, 110, 100), "portrait", "도쿄", "역 앞에서", TRIP_ID),
    (6, None, 1600, 1200, (110, 140, 90), "scenery", "후쿠오카", "오호리 공원", ARCHIVE_ID),
    (7, None, 1200, 1200, (170, 90, 70), "food", "후쿠오카", "하카타 라멘", ARCHIVE_ID),
]


def media_item(n, day, w, h, scene, place, caption, trip, mtype="photo", mime="image/png", card_id=None):
    mid = uid(5000 + n)
    item = {
        "id": mid, "trip_id": trip, "day_id": (D[day]["id"] if (day is not None and trip == TRIP_ID) else None),
        "card_id": card_id, "is_favorite": n % 3 == 0, "uploader_sub": "sub-seon", "media_type": mtype,
        "original_url": f"{PUBLIC}/files/{mid}.png", "thumb_sm_url": f"{PUBLIC}/files/{mid}.png",
        "thumb_lg_url": f"{PUBLIC}/files/{mid}.png", "sha256_hex": hashlib.sha256(mid.encode()).hexdigest(),
        "mime_type": mime, "byte_size": 1000, "width_px": w, "height_px": h,
        "taken_at": at(day if day is not None else 0, 10 + n % 8, 5 * n % 60), "taken_tz": "Asia/Tokyo",
        "place_label": place, "ai_status": "done", "ai_tags": [scene], "ai_scene": scene if mtype == "photo" else None,
        "ai_caption": caption, "is_group_primary": True, "created_at": "2026-11-28T03:00:00Z", "version": 1,
    }
    return item


FILES = {}
for (n, day, w, h, rgb, scene, place, caption, trip) in PHOTO_SPECS:
    m = media_item(n, day, w, h, scene, place, caption, trip)
    MEDIA.append(m)
    FILES[f"{m['id']}.png"] = png(w // 20, h // 20, rgb)

VOUCHER = media_item(90, 0, 800, 1100, None, "도쿄", "호텔 바우처", TRIP_ID, mtype="voucher",
                     card_id=CARDS[1]["id"])
VOUCHER["ai_tags"] = []
MEDIA.append(VOUCHER)
FILES[f"{VOUCHER['id']}.png"] = png(80, 110, (240, 240, 240))

EXPENSES = [
    {"id": uid(7001), "trip_id": TRIP_ID, "day_id": D[0]["id"], "card_id": None, "receipt_media_id": None,
     "category": "교통", "merchant_name": "JR 동일본", "amount": 3070, "currency": "JPY", "payment_method": "card",
     "spent_at": at(0, 10, 0), "notes": None, "created_by": "sub-seon", "version": 1},
    {"id": uid(7002), "trip_id": TRIP_ID, "day_id": D[1]["id"], "card_id": CARDS[2]["id"], "receipt_media_id": None,
     "category": "식사", "merchant_name": "스시 다이", "amount": 9800, "currency": "JPY", "payment_method": "card",
     "spent_at": at(1, 12, 40), "notes": None, "created_by": "sub-kkogu", "version": 1},
    {"id": uid(7003), "trip_id": TRIP_ID, "day_id": None, "card_id": None, "receipt_media_id": None,
     "category": "통신", "merchant_name": "포켓 와이파이", "amount": 32000, "currency": "KRW",
     "payment_method": "card", "spent_at": "2026-11-20T03:00:00Z", "notes": None, "created_by": "sub-seon",
     "version": 1},
]
CHECKLISTS = [
    {"id": uid(8001 + i), "trip_id": TRIP_ID, "group_name": g, "title": t, "is_checked": c, "sort_order": 1000.0 + i,
     "updated_by": "sub-seon", "updated_at": "2026-11-25T00:00:00Z", "version": 1}
    for i, (g, t, c) in enumerate([("packing", "여권", True), ("packing", "보조 배터리", False),
                                   ("booking", "신칸센 좌석 지정", True), ("todo", "IC 카드 충전", False)])
]
ME = {
    "sub": "sub-seon", "username": "seon", "display_name": "선", "role": "journey-admin", "home_tz": "Asia/Seoul",
    "calendar_connection": {"google_email": "seon@example.com", "target_calendar_id": "shared-trip",
                            "sync_enabled": True, "updated_at": "2026-11-20T00:00:00Z"},
    "partner": {"username": "kkogu", "online": True, "location": None, "updated_at": iso(now)},
}
CALENDARS = [
    {"id": "primary", "summary": "seon@example.com", "primary": True, "timezone": "Asia/Seoul", "access_role": "owner"},
    {"id": "shared-trip", "summary": "2인 여행", "primary": False, "timezone": "Asia/Tokyo", "access_role": "writer"},
    {"id": "holidays", "summary": "일본 공휴일", "primary": False, "timezone": "Asia/Tokyo", "access_role": "reader"},
]
FAILED_JOBS = [
    {"id": uid(9101), "jobType": "media.analyze", "reason": "PROVIDER_UNAVAILABLE", "attempts": 6,
     "updatedAt": "2026-11-29T03:10:00Z"},
    {"id": uid(9102), "jobType": "calendar.sync_card", "reason": "RATE_LIMITED", "attempts": 6,
     "updatedAt": "2026-11-29T04:20:00Z"},
]


def dist(a, b):
    r = 6371000
    p1, p2 = math.radians(a[0]), math.radians(b[0])
    dp, dl = math.radians(b[0] - a[0]), math.radians(b[1] - a[1])
    h = math.sin(dp / 2) ** 2 + math.cos(p1) * math.cos(p2) * math.sin(dl / 2) ** 2
    return 2 * r * math.asin(math.sqrt(h))


MEDIA_TTL = [900]  # /r2/ 주소 서명 유효 시간(초). 서버 signedURLTTL(15분)과 같다. /mock/media-ttl 로 바꾼다.
R2_TYPES = {"mp4": "video/mp4", "webp": "image/webp", "jpg": "image/jpeg", "png": "image/png"}


def sign_url(url):
    """/r2/ 주소에 R2 서명 URL 과 같은 X-Amz-Date·X-Amz-Expires 쿼리를 붙인다(응답할 때마다 새로 서명)."""
    if not url or "/r2/" not in url:
        return url
    now = datetime.now(timezone.utc).strftime("%Y%m%dT%H%M%SZ")
    return (f"{url.split('?')[0]}?X-Amz-Algorithm=AWS4-HMAC-SHA256&X-Amz-Date={now}"
            f"&X-Amz-Expires={int(MEDIA_TTL[0])}&X-Amz-SignedHeaders=host&X-Amz-Signature=mock")


def signed_media(m):
    out = dict(m)
    for k in ("original_url", "thumb_sm_url", "thumb_lg_url"):
        out[k] = sign_url(m.get(k))
    return out


def r2_expired(q):
    """서명 쿼리가 있고 만료됐으면 True. 실제 R2 처럼 만료 주소는 403 으로 막는다."""
    if "X-Amz-Date" not in q or "X-Amz-Expires" not in q:
        return False
    signed_at = datetime.strptime(q["X-Amz-Date"][0], "%Y%m%dT%H%M%SZ").replace(tzinfo=timezone.utc)
    return datetime.now(timezone.utc) > signed_at + timedelta(seconds=int(q["X-Amz-Expires"][0]))


HERE_DELAY = {}  # 여정 ID → 현장 브리핑 응답 지연(초). /mock/here-delay 로 바꾼다.


def here_context(lat, lng, trip_id=TRIP_ID):
    if trip_id != TRIP_ID:
        # 다른 여정에는 카드 좌표가 없어 주변 카드·다음 출발이 없다(여정 전환 확인용).
        return {"nearby_cards": []}
    nearby = []
    for c in CARDS:
        if c["geom"] and c["category"] in ("visit_candidate", "schedule", "dining"):
            d = dist((lat, lng), (c["geom"]["lat"], c["geom"]["lng"]))
            if d <= 500:
                nearby.append({"card": c, "distance_m": round(d, 1)})
    nearby.sort(key=lambda x: x["distance_m"])
    nxt = CARDS[3]
    leave = datetime.fromisoformat(nxt["start_at"]) - timedelta(minutes=25)
    out = {"nearby_cards": nearby, "next_departure": {
        "card": nxt, "leave_at": iso(leave),
        "route": {"provider": "mock", "segments": [{"mode": "walk", "duration_min": 12}], "duration_min": 12}}}
    lodging = CARDS[1]
    if dist((lat, lng), (lodging["geom"]["lat"], lodging["geom"]["lng"])) <= 200:
        out["reservation_briefing"] = {"card": lodging, "voucher_media_ids": [VOUCHER["id"]]}
    return out


def valid_token(token):
    """목 서버를 다시 띄워도 앱이 다시 로그인하지 않도록, 이 서버가 낸 형식이면 받는다."""
    if token in EXPIRED:
        return False
    if STRICT:
        return token in TOKENS
    return token in TOKENS or token.startswith("mock-")


def log(line):
    with LOCK:
        LOG.append(f"{datetime.now().strftime('%H:%M:%S')} {line}")
    print(line, flush=True)


class Handler(BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"

    def log_message(self, fmt, *args):
        pass

    # ---------- 공통 ----------
    def send_json(self, status, body):
        data = json.dumps(body, ensure_ascii=False).encode()
        self.send_response(status)
        self.send_header("Content-Type", "application/json; charset=utf-8")
        self.send_header("Content-Length", str(len(data)))
        self.end_headers()
        self.wfile.write(data)

    def send_bytes(self, status, data, ctype):
        self.send_response(status)
        self.send_header("Content-Type", ctype)
        self.send_header("Content-Length", str(len(data)))
        self.end_headers()
        self.wfile.write(data)

    def body(self):
        n = int(self.headers.get("Content-Length") or 0)
        return self.rfile.read(n) if n else b""

    def error(self, status, code, message):
        self.send_json(status, {"error": {"code": code, "message": message, "traceId": secrets.token_hex(8)}})

    def authed(self):
        auth = self.headers.get("Authorization", "")
        if auth.startswith("Bearer ") and valid_token(auth[7:]):
            return True
        self.error(401, "UNAUTHORIZED", "인증 필요")
        return False

    def route(self):
        u = urllib.parse.urlsplit(self.path)
        return u.path, urllib.parse.parse_qs(u.query)

    # ---------- GET ----------
    def do_GET(self):
        path, q = self.route()
        log(f"GET {self.path} auth={'Authorization' in self.headers}")
        if path == f"{REALM}/.well-known/openid-configuration":
            base = PUBLIC + REALM
            return self.send_json(200, {
                "issuer": base, "authorization_endpoint": base + "/protocol/openid-connect/auth",
                "token_endpoint": base + "/protocol/openid-connect/token",
                "jwks_uri": base + "/protocol/openid-connect/certs",
                "end_session_endpoint": base + "/protocol/openid-connect/logout",
                "response_types_supported": ["code"], "subject_types_supported": ["public"],
                "id_token_signing_alg_values_supported": ["RS256"],
                "code_challenge_methods_supported": ["S256"],
            })
        if path == f"{REALM}/protocol/openid-connect/auth":
            params = {k: v[0] for k, v in q.items()}
            LAST_AUTHORIZE.clear()
            LAST_AUTHORIZE.update(params)
            code = secrets.token_urlsafe(16)
            CODES[code] = params
            LAST_AUTHORIZE["mock_code"] = code
            rows = "".join(f"<tr><td>{k}</td><td>{v}</td></tr>" for k, v in params.items() if k != "mock_code")
            page = (f"<html><head><meta name='viewport' content='width=device-width'></head><body>"
                    f"<h3>mock Keycloak authorize</h3><table border=1>{rows}</table></body></html>").encode()
            return self.send_bytes(200, page, "text/html; charset=utf-8")
        if path == "/mock/last-authorize":
            return self.send_json(200, LAST_AUTHORIZE)
        if path == "/mock/log":
            return self.send_json(200, LOG[-200:])
        if path == "/mock/media-ttl":  # ?sec=<n>: /r2/ 주소 서명 유효 시간
            MEDIA_TTL[0] = float(q.get("sec", ["900"])[0])
            return self.send_json(200, {"ttl": MEDIA_TTL[0]})
        if path == "/mock/here-delay":  # ?trip=<id>&sec=<n>: 그 여정의 현장 브리핑 응답을 늦춘다
            HERE_DELAY[q["trip"][0]] = float(q.get("sec", ["0"])[0])
            return self.send_json(200, HERE_DELAY)
        if path == "/mock/alert":  # 열린 WebSocket 에 context.alert 를 보낸다(type=nearby|departure)
            kind = q.get("type", ["nearby"])[0]
            if kind == "departure":
                nxt = CARDS[3]
                data = {"departure": {"card": nxt, "leave_at": iso(datetime.fromisoformat(nxt["start_at"]) - timedelta(minutes=25))}}
            else:
                data = {"nearby_card": {"card": CARDS[6], "distance_m": 142.0}}
            text = json.dumps({"type": "context.alert", "sentAt": iso(datetime.now(timezone.utc)), "data": data}, ensure_ascii=False)
            sent = 0
            for c in list(WS_CLIENTS):
                try:
                    Handler.ws_send(c["sock"], text)
                    sent += 1
                except OSError:
                    WS_CLIENTS.remove(c)
            log(f"ALERT {kind} sent_to={sent}")
            return self.send_json(200, {"sent": sent})
        if path == "/mock/uploads":
            return self.send_json(200, {k: len(v) for k, v in UPLOADED.items()})
        if path == "/mock/devices":
            return self.send_json(200, DEVICES)
        if path == "/mock/ws":  # 열린 WebSocket 목록(방·deviceId)
            return self.send_json(200, [{"path": c["path"], "query": c["query"]} for c in list(WS_CLIENTS)])
        if path == "/mock/ws-expire":  # 접속 토큰 만료를 흉내: 그 토큰을 무효로 하고 4401 로 닫는다
            closed = 0
            for c in list(WS_CLIENTS):
                EXPIRED.add(c["token"])
                try:
                    Handler.ws_send(c["sock"], struct.pack(">H", 4401).decode("latin-1") + "token expired", opcode=8)
                    closed += 1
                except OSError:
                    pass
            log(f"WS expire 4401 sent_to={closed}")
            return self.send_json(200, {"closed": closed})
        if path == "/mock/revoke-refresh":  # 세션 종료를 흉내: 살아 있는 Refresh Token 을 모두 폐기
            n = len(REFRESH_LIVE)
            REFRESH_USED.update(REFRESH_LIVE)
            REFRESH_LIVE.clear()
            log(f"REVOKE refresh tokens={n}")
            return self.send_json(200, {"revoked": n})
        if path == "/mock/revoke-access":  # 지금까지 낸 Access Token 을 모두 무효로(다음 API 401)
            global STRICT
            STRICT = True
            EXPIRED.update(TOKENS)
            log(f"REVOKE access tokens={len(TOKENS)}")
            return self.send_json(200, {"revoked": len(TOKENS)})
        if path == "/mock/partner":  # 상대 위치를 다시 보낸다. battery=none 이면 battery_pct 를 뺀다
            loc = {"lat": 35.6815, "lng": 139.7660, "accuracy_m": 18.0, "recorded_at": iso(datetime.now(timezone.utc))}
            if q.get("battery", [""])[0] != "none":
                loc["battery_pct"] = 64
            text = json.dumps({"type": "presence.partner", "sentAt": iso(datetime.now(timezone.utc)), "data": {
                "username": "kkogu", "online": True, "updated_at": iso(datetime.now(timezone.utc)), "location": loc}})
            sent = 0
            for c in list(WS_CLIENTS):
                try:
                    Handler.ws_send(c["sock"], text)
                    sent += 1
                except OSError:
                    pass
            return self.send_json(200, {"sent": sent, "battery": "battery_pct" in loc})
        if path.startswith("/r2/"):  # 올라온 객체를 내려받는다(포스터·외부 플레이어 재생)
            key = path[len("/r2/"):]
            data = UPLOADED.get(key)
            if data is None:
                return self.send_bytes(404, b"", "text/plain")
            if r2_expired(q):
                log(f"R2 GET expired key={key}")
                return self.send_bytes(403, b"expired", "text/plain")
            ctype = R2_TYPES.get(key.rsplit(".", 1)[-1], "application/octet-stream")
            rng = self.headers.get("Range", "")
            if rng.startswith("bytes="):
                a, _, b = rng[len("bytes="):].partition("-")
                start = int(a or 0)
                end = min(int(b) if b else len(data) - 1, len(data) - 1)
                chunk = data[start:end + 1]
                log(f"R2 GET key={key} range={start}-{end} ua={self.headers.get('User-Agent', '')[:40]}")
                self.send_response(206)
                self.send_header("Content-Type", ctype)
                self.send_header("Accept-Ranges", "bytes")
                self.send_header("Content-Range", f"bytes {start}-{end}/{len(data)}")
                self.send_header("Content-Length", str(len(chunk)))
                self.end_headers()
                self.wfile.write(chunk)
                return
            log(f"R2 GET key={key} bytes={len(data)} ua={self.headers.get('User-Agent', '')[:40]}")
            # R2 처럼 범위 요청을 받는다고 알린다. 이 헤더가 없으면 Photos 가 첫 응답 뒤 재생을 멈춘다.
            self.send_response(200)
            self.send_header("Content-Type", ctype)
            self.send_header("Accept-Ranges", "bytes")
            self.send_header("Content-Length", str(len(data)))
            self.end_headers()
            self.wfile.write(data)
            return
        if path.startswith("/files/"):
            name = path.rsplit("/", 1)[-1]
            if name in FILES:
                return self.send_bytes(200, FILES[name], "image/png")
            return self.send_bytes(404, b"", "text/plain")
        if path.startswith("/ws/v1/trips/"):
            return self.websocket(path, {k: v[0] for k, v in q.items()})
        if not path.startswith("/api/"):
            return self.send_bytes(404, b"not found", "text/plain")
        if not self.authed():
            return
        parts = path.strip("/").split("/")
        if path == "/api/v1/me":
            return self.send_json(200, ME)
        if path == "/api/v1/trips":
            return self.send_json(200, {"items": TRIPS, "nextCursor": None})
        if len(parts) == 4 and parts[2] == "trips":
            trip = next((t for t in TRIPS if t["id"] == parts[3]), None)
            if not trip:
                return self.error(404, "NOT_FOUND", "여정 없음")
            return self.send_json(200, {"trip": trip, "days": DAYS[trip["id"]]})
        if len(parts) == 5 and parts[4] == "cards":
            items = [c for c in CARDS if c["trip_id"] == parts[3]]
            return self.send_json(200, {"items": items, "nextCursor": None})
        if len(parts) == 6 and parts[4] == "jobs" and parts[5] == "failed":
            return self.send_json(200, {"items": FAILED_JOBS, "nextCursor": None})
        if len(parts) == 6 and parts[4] == "media" and parts[5] == "highlights":
            items = [m for m in MEDIA if m["trip_id"] == parts[3] and m["media_type"] == "photo" and m["is_favorite"]]
            items = list(reversed(items))  # 선별 순서가 촬영 순서와 다름을 보이려고 뒤집는다
            log(f"HIGHLIGHTS trip={parts[3]} n={len(items)}")
            return self.send_json(200, items)
        if len(parts) == 6 and parts[4] == "context" and parts[5] == "here":
            delay = HERE_DELAY.get(parts[3], 0)
            log(f"HERE trip={parts[3]} delay={delay}s start")
            if delay:
                time.sleep(delay)
            log(f"HERE trip={parts[3]} done")
            return self.send_json(200, here_context(float(q["lat"][0]), float(q["lng"][0]), parts[3]))
        if path == "/api/v1/media":
            items = MEDIA
            if "tripId" in q:
                items = [m for m in items if m["trip_id"] == q["tripId"][0]]
            if "dayId" in q:
                items = [m for m in items if m["day_id"] == q["dayId"][0]]
            if "mediaType" in q:
                items = [m for m in items if m["media_type"] == q["mediaType"][0]]
                log(f"LIST media type={q['mediaType'][0]} dayId={q.get('dayId', ['-'])[0]} n={len(items)}")
            else:
                items = [m for m in items if m["media_type"] != "voucher"]
            if "scene" in q:
                items = [m for m in items if m.get("ai_scene") == q["scene"][0]]
            if "q" in q:  # 벡터 검색 흉내: 캡션·장소·태그에 단어가 들어 있으면 일치
                words = q["q"][0].split()
                items = [m for m in items if any(w in " ".join([m.get("ai_caption") or "", m.get("place_label") or ""] + m["ai_tags"]) for w in words)]
            if q.get("favorite", [""])[0] == "true":
                items = [m for m in items if m["is_favorite"]]
            return self.send_json(200, {"items": [signed_media(m) for m in items], "nextCursor": None})
        if len(parts) == 5 and parts[4] == "expenses":
            totals = {"JPY": sum(e["amount"] for e in EXPENSES if e["currency"] == "JPY"),
                      "KRW": sum(e["amount"] for e in EXPENSES if e["currency"] == "KRW")}
            return self.send_json(200, {"items": EXPENSES, "nextCursor": None, "totals": totals})
        if len(parts) == 5 and parts[4] == "checklists":
            return self.send_json(200, {"items": CHECKLISTS, "nextCursor": None})
        if path == "/api/v1/integrations/google-calendar/calendars":
            return self.send_json(200, {"items": CALENDARS, "nextCursor": None})
        if path == "/api/v1/push/vapid-public-key":
            return self.error(503, "PROVIDER_UNAVAILABLE", "web push 없음")
        return self.error(404, "NOT_FOUND", path)

    # ---------- POST·PATCH·PUT ----------
    def do_POST(self):
        path, _ = self.route()
        raw = self.body()
        log(f"POST {path}")
        if path == f"{REALM}/protocol/openid-connect/token":
            form = {k: v[0] for k, v in urllib.parse.parse_qs(raw.decode()).items()}
            grant = form.get("grant_type")
            if grant == "authorization_code":
                req = CODES.pop(form.get("code", ""), None)
                if not req:
                    return self.send_json(400, {"error": "invalid_grant"})
                verifier = form.get("code_verifier", "")
                challenge = base64.urlsafe_b64encode(hashlib.sha256(verifier.encode()).digest()).rstrip(b"=").decode()
                ok = (req.get("code_challenge_method") == "S256" and challenge == req.get("code_challenge")
                      and form.get("redirect_uri") == req.get("redirect_uri")
                      and form.get("client_id") == req.get("client_id") == "journey-android")
                log(f"TOKEN pkce_s256_ok={ok} client_id={form.get('client_id')} redirect_uri={form.get('redirect_uri')}")
                if not ok:
                    return self.send_json(400, {"error": "invalid_grant", "error_description": "PKCE 불일치"})
            elif grant == "refresh_token":
                rt = form.get("refresh_token", "")
                # 렐름 설정 revokeRefreshToken=true, refreshTokenMaxReuse=0 흉내: 한 번 쓴 Refresh Token 은 거부한다.
                if rt in REFRESH_USED or not rt.startswith("mock-refresh-"):
                    log(f"TOKEN refresh rejected reuse={rt in REFRESH_USED}")
                    return self.send_json(400, {"error": "invalid_grant", "error_description": "Stale token"})
                REFRESH_LIVE.discard(rt)
                REFRESH_USED.add(rt)
                log(f"TOKEN refresh rotated old={rt[-6:]}")
            else:
                return self.send_json(400, {"error": "unsupported_grant_type"})
            access = "mock-" + secrets.token_hex(12)
            refresh = "mock-refresh-" + secrets.token_hex(8)
            TOKENS.add(access)
            REFRESH_LIVE.add(refresh)
            return self.send_json(200, {"access_token": access, "refresh_token": refresh,
                                        "token_type": "Bearer", "expires_in": 3600, "scope": "openid"})
        if not path.startswith("/api/") or not self.authed():
            if not path.startswith("/api/"):
                self.send_bytes(404, b"", "text/plain")
            return
        body = json.loads(raw or b"{}")
        if path.endswith("/media:presign"):
            trip_id = path.split("/")[4]
            existing = next((m for m in MEDIA if m["trip_id"] == trip_id and m["sha256_hex"] == body["sha256_hex"]), None)
            log(f"PRESIGN sha={body['sha256_hex'][:12]} duplicate={existing is not None}")
            if existing:
                return self.send_json(200, {"media": existing})
            mid = uid(6000 + len(MEDIA))
            video = body["media_type"] == "video"
            poster = body.get("poster")
            if poster and not video:
                return self.error(400, "VALIDATION_FAILED", "poster 는 동영상에서만 보낸다")
            if poster and (poster["mime_type"] not in ("image/webp", "image/jpeg") or not 1 <= poster["byte_size"] <= 2097152):
                return self.error(400, "VALIDATION_FAILED", "poster 형식")
            ext = "mp4" if video else "jpg"
            key = f"trips/{trip_id}/{mid}.{ext}"
            upload = {"media_id": mid, "object_key": key, "upload_url": f"{PUBLIC}/r2/{key}",
                      "headers": {"Content-Type": body["mime_type"]}, "expires_at": iso(datetime.now(JST) + timedelta(minutes=10))}
            if video and not poster:
                # 포스터는 선택 값: 기기가 프레임을 얻지 못하면 poster 없이 presign 한다.
                log("PRESIGN video poster=none")
            if video and poster:
                pkey = f"trips/{trip_id}/{mid}.poster.webp"
                upload["poster_upload"] = {"object_key": pkey, "upload_url": f"{PUBLIC}/r2/{pkey}",
                                           "headers": {"Content-Type": poster["mime_type"]},
                                           "expires_at": upload["expires_at"]}
                log(f"PRESIGN video poster={poster}")
            return self.send_json(200, {"upload": upload})
        if path.endswith("/media:confirm"):
            trip_id = path.split("/")[4]
            if body["object_key"] not in UPLOADED:
                return self.error(400, "VALIDATION_FAILED", "업로드되지 않은 객체")
            data = UPLOADED[body["object_key"]]
            ok = hashlib.sha256(data).hexdigest() == body["sha256_hex"]
            pkey = body.get("poster_object_key")
            if body["media_type"] != "video" and pkey:
                return self.error(400, "VALIDATION_FAILED", "poster_object_key 는 동영상에서만 보낸다")
            if body["media_type"] == "video" and pkey:
                if pkey not in UPLOADED:
                    log(f"CONFIRM video rejected poster_object_key={pkey}")
                    return self.error(400, "VALIDATION_FAILED", "poster_object_key 미업로드")
                poster = UPLOADED[pkey]
                log(f"CONFIRM poster key={pkey} bytes={len(poster)} riff_webp={poster[:4] == b'RIFF' and poster[8:12] == b'WEBP'}")
            elif body["media_type"] == "video":
                log("CONFIRM video poster=none")
            log(f"CONFIRM key={body['object_key']} sha_match={ok} bytes={len(data)}")
            item = media_item(len(MEDIA) + 100, 1, 1600, 1200, "scenery", "도쿄", "방금 올린 사진", trip_id)
            item.update({"id": body["media_id"], "sha256_hex": body["sha256_hex"], "mime_type": body["mime_type"],
                         "byte_size": body["byte_size"], "ai_status": "pending", "ai_caption": None,
                         "media_type": body["media_type"]})
            if body["media_type"] == "video":
                # 포스터가 있으면 그 WebP 를 썸네일로, 없으면 썸네일 없이 돌려준다(앱은 동영상 기호 타일로 보인다).
                thumb = f"{PUBLIC}/r2/{pkey}" if pkey else None
                item.update({"original_url": f"{PUBLIC}/r2/{body['object_key']}", "thumb_sm_url": thumb,
                             "thumb_lg_url": thumb, "ai_scene": None})
            MEDIA.append(item)
            return self.send_json(200, signed_media(item))
        if path == "/api/v1/trips":
            countries = body.get("countries") or []
            if any(c not in ("KR", "JP", "OTHER") for c in countries):
                return self.error(400, "VALIDATION_FAILED", "countries")
            tid = uid(9500 + len(TRIPS))
            start = datetime.fromisoformat(body["start_date"]).date()
            end = datetime.fromisoformat(body["end_date"]).date()
            trip = make_trip(tid, body["title"], start, end, "planning", body.get("regions") or [])
            trip.update({"countries": countries, "timezone": body.get("timezone") or "Asia/Tokyo", "live_share_on": False})
            TRIPS.append(trip)
            DAYS[tid] = make_days(trip)
            log(f"CREATE trip countries={countries} tz={trip['timezone']} days={len(DAYS[tid])}")
            return self.send_json(201, {"trip": trip, "days": DAYS[tid]})
        if path == "/api/v1/push/devices":
            if body.get("provider") != "fcm" or not body.get("token"):
                return self.error(400, "VALIDATION_FAILED", "provider·token")
            did = uid(9900 + len(DEVICES))
            DEVICES[did] = {"provider": "fcm", "token": body["token"]}
            log(f"PUSH register device={did}")
            return self.send_json(201, {"deviceId": did})
        if "/jobs/" in path and path.endswith("/retry"):
            jid = path.split("/")[-2]
            job = next((j for j in FAILED_JOBS if j["id"] == jid), None)
            if not job:
                return self.error(404, "NOT_FOUND", jid)
            FAILED_JOBS.remove(job)
            log(f"RETRY job={jid} type={job['jobType']}")
            self.send_response(202)
            self.send_header("Content-Length", "0")
            self.end_headers()
            return
        if path.endswith("/calendar:sync"):
            self.send_response(202)
            self.send_header("Content-Length", "0")
            self.end_headers()
            return
        return self.error(404, "NOT_FOUND", path)

    def do_PUT(self):
        path, _ = self.route()
        data = self.body()
        if path.startswith("/r2/"):
            key = path[len("/r2/"):]
            UPLOADED[key] = data
            log(f"PUT {key} bytes={len(data)} auth_header={'Authorization' in self.headers}")
            return self.send_bytes(200, b"", "text/plain")
        return self.send_bytes(404, b"", "text/plain")

    def do_PATCH(self):
        path, _ = self.route()
        raw = self.body()
        log(f"PATCH {path}")
        if not self.authed():
            return
        body = json.loads(raw or b"{}")
        if path == "/api/v1/integrations/google-calendar":
            conn = ME["calendar_connection"]
            if "targetCalendarId" in body:
                cal = next((c for c in CALENDARS if c["id"] == body["targetCalendarId"]), None)
                if not cal or cal["access_role"] not in ("owner", "writer"):
                    return self.error(400, "VALIDATION_FAILED", "쓰기 권한이 없는 캘린더")
                conn["target_calendar_id"] = cal["id"]
            if "syncEnabled" in body:
                conn["sync_enabled"] = bool(body["syncEnabled"])
            conn["updated_at"] = iso(datetime.now(timezone.utc))
            log(f"CALENDAR patch body={json.dumps(body)} -> target={conn['target_calendar_id']} sync={conn['sync_enabled']}")
            return self.send_json(200, conn)
        if path.startswith("/api/v1/checklists/"):
            cid = path.rsplit("/", 1)[-1]
            item = next((c for c in CHECKLISTS if c["id"] == cid), None)
            if not item:
                return self.error(404, "NOT_FOUND", cid)
            if body.get("version") != item["version"]:
                return self.send_json(409, {"error": {"code": "VERSION_CONFLICT",
                                                      "message": "다른 기기에서 먼저 수정된 카드입니다.",
                                                      "currentVersion": item["version"], "traceId": "t"}})
            item.update({k: v for k, v in body.items() if k != "version"})
            item["version"] += 1
            return self.send_json(200, item)
        return self.error(404, "NOT_FOUND", path)

    def do_DELETE(self):
        path, _ = self.route()
        self.body()
        log(f"DELETE {path}")
        if not self.authed():
            return
        if path.startswith("/api/v1/push/devices/"):
            did = path.rsplit("/", 1)[-1]
            if DEVICES.pop(did, None) is None:
                return self.error(404, "NOT_FOUND", did)
            log(f"PUSH delete device={did}")
            self.send_response(204)
            self.send_header("Content-Length", "0")
            self.end_headers()
            return
        return self.error(404, "NOT_FOUND", path)

    # ---------- WebSocket(RFC 6455 최소 구현) ----------
    def websocket(self, path, query):
        proto = self.headers.get("Sec-WebSocket-Protocol", "")
        parts = [p.strip() for p in proto.split(",")]
        if len(parts) != 2 or parts[0] != "bearer" or not valid_token(parts[1]):
            log(f"WS rejected protocol={parts[:1]}")
            return self.send_bytes(401, b"", "text/plain")
        accept = base64.b64encode(hashlib.sha1(
            (self.headers["Sec-WebSocket-Key"] + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11").encode()).digest()).decode()
        self.send_response(101)
        self.send_header("Upgrade", "websocket")
        self.send_header("Connection", "Upgrade")
        self.send_header("Sec-WebSocket-Accept", accept)
        self.send_header("Sec-WebSocket-Protocol", "bearer")
        self.end_headers()
        log(f"WS open {path} deviceId={query.get('deviceId')}")
        sock = self.connection
        partner = {"type": "presence.partner", "sentAt": iso(datetime.now(timezone.utc)), "data": {
            "username": "kkogu", "online": True, "updated_at": iso(datetime.now(timezone.utc)),
            "location": {"lat": 35.6815, "lng": 139.7660, "accuracy_m": 18.0, "battery_pct": 64,
                         "recorded_at": iso(datetime.now(timezone.utc))}}}
        self.ws_send(sock, json.dumps(partner, ensure_ascii=False))
        client = {"sock": sock, "path": path, "query": query, "token": parts[1]}
        WS_CLIENTS.append(client)
        sock.settimeout(1.0)
        while True:
            try:
                header = sock.recv(2)
                if len(header) < 2:
                    break
                opcode = header[0] & 0x0F
                length = header[1] & 0x7F
                if length == 126:
                    length = struct.unpack(">H", sock.recv(2))[0]
                elif length == 127:
                    length = struct.unpack(">Q", sock.recv(8))[0]
                mask = sock.recv(4)
                payload = bytearray()
                while len(payload) < length:
                    payload += sock.recv(length - len(payload))
                data = bytes(b ^ mask[i % 4] for i, b in enumerate(payload))
                if opcode == 8:
                    break
                if opcode == 9:
                    self.ws_send(sock, data.decode(errors="ignore"), opcode=10)
                    continue
                log(f"WS recv {path} {data.decode(errors='ignore')}")
            except socket.timeout:
                continue
            except OSError:
                break
        if client in WS_CLIENTS:
            WS_CLIENTS.remove(client)
        log(f"WS closed {path}")
        self.close_connection = True

    @staticmethod
    def ws_send(sock, text, opcode=1):
        data = text.encode()
        head = bytes([0x80 | opcode])
        if len(data) < 126:
            head += bytes([len(data)])
        elif len(data) < 65536:
            head += bytes([126]) + struct.pack(">H", len(data))
        else:
            head += bytes([127]) + struct.pack(">Q", len(data))
        sock.sendall(head + data)


def main():
    global PUBLIC
    ap = argparse.ArgumentParser()
    ap.add_argument("--port", type=int, default=8787)
    ap.add_argument("--public", default="http://10.0.2.2:8787")
    args = ap.parse_args()
    PUBLIC = args.public
    for m in MEDIA:  # 공개 주소 반영
        for k in ("original_url", "thumb_sm_url", "thumb_lg_url"):
            m[k] = m[k].replace("http://10.0.2.2:8787", PUBLIC)
    server = ThreadingHTTPServer(("127.0.0.1", args.port), Handler)
    print(f"mock api on 127.0.0.1:{args.port} public={PUBLIC} today={TODAY}", flush=True)
    server.serve_forever()


if __name__ == "__main__":
    main()
