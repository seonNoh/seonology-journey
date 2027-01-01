"""장소 자료를 places 테이블에 넣는다. 매일 실행해도 새 배포본이나 새 여행지가 없으면 바로 끝난다.

출처: Overture Maps, OpenStreetMap, 국토교통성 도로 휴게소, 한국관광공사 TourAPI. 출처마다 별도 행으로 저장하고 값을 섞지 않는다.
출처나 지역 하나가 실패해도 나머지를 계속 처리하고 마지막에 종료 코드 1로 끝낸다.
"""
import argparse
import os
import sys
import tempfile
import urllib.parse

import psycopg

from sources import common, osm, overture, road_station, tourapi

SOURCES = (overture, osm, tourapi, road_station)


def redact(message):
    """접속 주소와 키를 기록에 남기지 않는다."""
    secrets = set()
    if url := os.environ.get("DATABASE_URL"):
        secrets.add(url)
        try:
            parts = urllib.parse.urlsplit(url)
            secrets |= {parts.password, parts.username}
        except ValueError:
            pass
    secrets.add(os.environ.get(tourapi.KEY))
    for secret in sorted({v for s in secrets if s for v in (s, urllib.parse.unquote(s), urllib.parse.quote(s, safe=""))}, key=len, reverse=True):
        message = message.replace(secret, "***")
    return message


def report(where, err):
    print(f"{where} 실패: {type(err).__name__}: {redact(str(err).strip())}", file=sys.stderr, flush=True)


def check():
    """외부 요청과 DB 접속 없이 실행 환경을 점검한다."""
    with tempfile.TemporaryDirectory() as tmp:
        duck = common.connect_duck(tmp, "httpfs", "spatial")
        loaded = duck.execute("SELECT extension_name, extension_version FROM duckdb_extensions() WHERE loaded AND extension_name IN ('httpfs', 'spatial') ORDER BY 1").fetchall()
        point = duck.execute("SELECT ST_AsText(ST_Point(1, 2))").fetchone()[0]
    print(f"확장 {', '.join(' '.join(r) for r in loaded)} {point}")
    print(f"분류표 {len(common.category_rows())}행, SQL {len(common.statements())}문장, 출처 {', '.join(s.NAME for s in SOURCES)}")


def ready(db):
    """마이그레이션과 시·군·구 경계가 먼저다. 경계 없이 넣으면 시·군·구가 빈 채로 남는다."""
    if db.execute("SELECT to_regclass('place_imports')").fetchone()[0] is None:
        return "place_imports 테이블이 없음. 마이그레이션 0016을 먼저 적용해야 함"
    if not db.execute("SELECT EXISTS (SELECT 1 FROM area_parts)").fetchone()[0]:
        return "area_parts가 비어 있음. 시·군·구 경계를 먼저 적재해야 함"
    return None


def run(db, names):
    """실패한 작업 수."""
    failures = 0
    for source in SOURCES:
        forced = lambda region, name=source.NAME: bool({region, name, f"{name}:{region}"} & names)
        try:
            for job in source.jobs(db, forced):
                if names and not forced(job.region):
                    continue
                try:
                    print(f"{source.NAME}:{job.region} {job.run()}", flush=True)
                except Exception as err:
                    failures += 1
                    report(f"{source.NAME}:{job.region}", err)
        except Exception as err:
            failures += 1
            report(source.NAME, err)
    return failures


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("names", nargs="*", help="이미 넣었어도 다시 넣을 대상. 지역(hokkaido), 출처(osm), 출처:지역(osm:hokkaido)")
    parser.add_argument("--dry-run", action="store_true", help="외부 요청과 DB 접속 없이 DuckDB 확장, 분류표, SQL만 점검")
    args = parser.parse_args(argv)
    if args.dry_run:
        check()
        return 0
    url = os.environ.get("DATABASE_URL")
    if not url:
        print("DATABASE_URL이 없음", file=sys.stderr)
        return 2
    try:
        with psycopg.connect(url, autocommit=True) as db:
            if not db.execute("SELECT pg_try_advisory_lock(hashtext('journey.places'))").fetchone()[0]:
                print("다른 적재가 실행 중", file=sys.stderr)
                return 2
            if problem := ready(db):
                print(problem, file=sys.stderr)
                return 2
            return 1 if run(db, set(args.names)) else 0
    except psycopg.Error as err:
        report("DB", err)
        return 1


if __name__ == "__main__":
    sys.exit(main())
