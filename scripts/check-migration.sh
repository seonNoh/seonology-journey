#!/bin/sh
# 새 DB와 이미 쓰던 DB에서 마이그레이션이 모두 적용되는지 확인한다. 사용: sh scripts/check-migration.sh
set -eu

image=ghcr.io/cloudnative-pg/postgis:17.11-3.7.0-202611091010-standard-trixie
dir="$(cd "$(dirname "$0")/../apps/server/migrations" && pwd)"

container="$(docker run --rm --detach --network none --volume "$dir:/migrations:ro" --entrypoint sleep "$image" infinity)"
trap 'docker stop --time 1 "$container" >/dev/null' EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

docker exec "$container" sh -ec '
  bin="$(pg_config --bindir)"
  "$bin/initdb" -D /tmp/data -A trust -U postgres --encoding=UTF8 >/dev/null
  "$bin/pg_ctl" -D /tmp/data -l /tmp/log -o "-h \"\" -k /tmp" -w start >/dev/null
  psql() { "$bin/psql" -X -q -v ON_ERROR_STOP=1 -h /tmp "$@"; }
  psql -U postgres -c "CREATE ROLE journey_app LOGIN" -c "CREATE DATABASE journey OWNER journey_app"
  psql -U postgres -d journey -c "CREATE EXTENSION postgis" -c "CREATE EXTENSION vector" -c "CREATE EXTENSION pgcrypto"
  for file in /migrations/*.sql; do
    psql -U journey_app -d journey -1 -f "$file" >/dev/null
    echo "ok ${file##*/}"
  done
  psql -U journey_app -d journey -At -c "SELECT count(*) FROM pg_tables WHERE schemaname = current_schema()"
'
