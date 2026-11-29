#!/bin/sh
set -eu

image=ghcr.io/cloudnative-pg/postgis:17-3.6-standard-trixie
sql="$(dirname "$0")/../apps/server/migrations/0001_init.sql"

container="$(docker run --rm --detach --network none --entrypoint sleep "$image" infinity)"
trap 'docker stop "$container" >/dev/null' EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

docker exec "$container" sh -ec '
  bin="$(pg_config --bindir)"
  "$bin/initdb" -D /tmp/journey-pgdata -A trust -U postgres --encoding=UTF8
  "$bin/pg_ctl" -D /tmp/journey-pgdata -l /tmp/journey-postgres.log -o "-h \"\" -k /tmp" -w start
'

psql() {
  docker exec -i "$container" psql -X -v ON_ERROR_STOP=1 -h /tmp -U postgres -d postgres "$@"
}

has_vector="$(psql -Atc "SELECT EXISTS (SELECT 1 FROM pg_available_extensions WHERE name = 'vector')")"
if [ "$has_vector" = t ]; then
  psql -f - < "$sql"
  psql -c '\dx'
else
  printf '%s\n' "결정 필요: $image 이미지에 vector 확장이 없습니다." >&2
  sed -e '/^CREATE EXTENSION IF NOT EXISTS vector;$/d' \
      -e '/^[[:space:]]*embedding[[:space:]]*vector(768),$/d' \
      -e '/^CREATE INDEX media_items_embedding_hnsw /d' "$sql" | psql -f -
  printf '%s\n' 'vector 문장을 제외한 SQL 적용을 완료했습니다.' >&2
  exit 2
fi
