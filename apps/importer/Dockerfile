FROM python:3.13-slim-trixie
ENV HOME=/app PYTHONUNBUFFERED=1 PYTHONDONTWRITEBYTECODE=1 JOURNEY_DUCKDB_EXTENSIONS=/opt/duckdb/extensions
WORKDIR /app
COPY requirements.txt ./
RUN pip install --no-cache-dir -r requirements.txt
# DuckDB 확장은 빌드할 때 받아 둔다. 실행할 때는 루트 파일시스템이 읽기 전용이라 LOAD만 한다.
RUN python -c "import duckdb, os; d = duckdb.connect(); d.execute('SET extension_directories = [\'' + os.environ['JOURNEY_DUCKDB_EXTENSIONS'] + '\']'); d.execute('INSTALL httpfs'); d.execute('INSTALL spatial')"
COPY import_places.py load_places.sql category_map.csv road_station_coords.csv ./
COPY sources ./sources
USER 10001:10001
ENTRYPOINT ["python", "/app/import_places.py"]
