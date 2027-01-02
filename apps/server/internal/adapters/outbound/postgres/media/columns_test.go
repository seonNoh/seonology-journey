package media_test

import (
	"context"
	"errors"
	"maps"
	"net"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/docker/docker/api/types/container"
	"github.com/docker/go-connections/nat"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres"
	pgmedia "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/media"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/migrations"
)

const (
	alice = "sub-a"
	bob   = "sub-b"

	postgisImage = "ghcr.io/cloudnative-pg/postgis:17.11-3.7.0-202611091010-standard-trixie"
)

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func newID(t *testing.T) domain.ID {
	t.Helper()
	id, err := uuid.NewV7()
	must(t, err)
	return domain.ID(id)
}

// fixture는 마이그레이션을 마친 빈 데이터베이스이다. 이 패키지의 시험이 함께 쓴다.
type fixture struct {
	db   *postgres.Store
	conn *pgx.Conn
}

func open(t *testing.T) *fixture {
	t.Helper()
	if os.Getenv("JOURNEY_INTEGRATION") != "1" {
		t.Skip("set JOURNEY_INTEGRATION=1 to start local containers")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Minute)
	t.Cleanup(cancel)
	c, err := testcontainers.GenericContainer(ctx, testcontainers.GenericContainerRequest{
		ContainerRequest: testcontainers.ContainerRequest{
			Image: postgisImage, ExposedPorts: []string{"5432/tcp"}, Entrypoint: []string{"sh", "-ec"},
			Cmd: []string{`bin="$(pg_config --bindir)"
			"$bin/initdb" -D /tmp/journey-pgdata -A trust -U postgres --encoding=UTF8
			printf 'host all all all trust\n' >> /tmp/journey-pgdata/pg_hba.conf
			exec "$bin/postgres" -D /tmp/journey-pgdata -h 0.0.0.0 -c fsync=off`},
			HostConfigModifier: func(config *container.HostConfig) {
				config.PortBindings = nat.PortMap{"5432/tcp": {{HostIP: "127.0.0.1"}}}
				config.Tmpfs = map[string]string{"/tmp": "rw,mode=1777,size=512m"}
			},
			WaitingFor: wait.ForSQL("5432/tcp", "pgx", func(host string, port nat.Port) string {
				return "postgres://postgres@" + net.JoinHostPort(host, port.Port()) + "/postgres?sslmode=disable"
			}).WithStartupTimeout(10 * time.Minute),
		}, Started: true,
	})
	testcontainers.CleanupContainer(t, c)
	must(t, err)
	endpoint, err := c.PortEndpoint(ctx, "5432/tcp", "")
	must(t, err)
	dsn := "postgres://postgres@" + endpoint + "/postgres?sslmode=disable"
	f := new(fixture)
	f.conn, err = pgx.Connect(ctx, dsn)
	must(t, err)
	t.Cleanup(func() { _ = f.conn.Close(context.Background()) })
	f.exec(t, "CREATE EXTENSION postgis; CREATE EXTENSION vector; CREATE EXTENSION pgcrypto")
	f.db, err = postgres.Open(ctx, dsn, migrations.Files)
	must(t, err)
	t.Cleanup(f.db.Close)
	for sub, name := range map[string]domain.Username{alice: domain.UserSeon, bob: domain.UserKkogu} {
		must(t, postgres.Users{Store: f.db}.Upsert(ctx, domain.User{Sub: sub, Username: name, DisplayName: string(name),
			Role: domain.RoleJourneyAdmin, HomeTZ: "Asia/Tokyo", CreatedAt: time.Now()}))
	}
	return f
}

func (f *fixture) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	_, err := f.conn.Exec(t.Context(), sql, args...)
	must(t, err)
}

func (f *fixture) trip(t *testing.T) domain.ID {
	t.Helper()
	id := newID(t)
	f.exec(t, `INSERT INTO trips (id,title,countries,start_date,end_date,timezone,status,created_by,updated_by,created_at,updated_at)
		VALUES ($1,'여행','{JP}','2026-12-31','2027-01-03','Asia/Tokyo','ongoing',$2,$2,now(),now())`, id, alice)
	return id
}

func (f *fixture) photo(t *testing.T, tripID *domain.ID) domain.ID {
	t.Helper()
	id := newID(t)
	f.exec(t, `INSERT INTO media_items (id,trip_id,uploader_sub,media_type,r2_original_key,sha256_hex,mime_type,byte_size,created_at)
		VALUES ($1::uuid,$2,$3,'photo','media/'||$1||'/original.jpg',encode(sha256($1::text::bytea),'hex'),'image/jpeg',10,'2026-12-31T15:30:00Z')`,
		id, tripID, alice)
	return id
}

func TestColumns(t *testing.T) {
	f := open(t)
	ctx := t.Context()
	trip := f.trip(t)
	first, second, trashed := f.photo(t, &trip), f.photo(t, nil), f.photo(t, &trip)
	f.exec(t, `INSERT INTO media_variants (media_id,kind,r2_key,mime_type,byte_size,width_px,height_px) VALUES
		($1,'sm','first-sm','image/webp',1,2,3),($1,'share','first-share','image/jpeg',4,5,6),($2,'sm','second-sm','image/webp',7,NULL,NULL)`, first, second)
	f.exec(t, "UPDATE media_items SET deleted_at=now() WHERE id=$1", trashed)

	t.Run("사진", func(t *testing.T) {
		hash := uint64(1)<<63 | 5
		f.exec(t, `UPDATE media_items SET taken_on='2027-01-01',original_name='IMG_1.HEIC',duration_ms=1500,is_motion_photo=true,dhash=$2::text::bit(64),
			sharpness=1.5,face_score=0.25,primary_locked=true,original_state='pending',processing_status='pending',
			geom=ST_SetSRID(ST_MakePoint(139.7454,35.6586),4326)::geography,exif_raw='{"a":1}' WHERE id=$1`, first, pgmedia.HashBits(&hash))
		var exif string
		item, err := pgmedia.ScanItem(f.conn.QueryRow(ctx, "SELECT "+pgmedia.Columns("m")+",m.exif_raw::text FROM media_items m WHERE m.id=$1", first), &exif)
		must(t, err)
		if item.ID != first || *item.TripID != trip || *item.TakenOn != "2027-01-01" || *item.OriginalName != "IMG_1.HEIC" || *item.DurationMs != 1500 ||
			!item.IsMotionPhoto || item.DHash == nil || *item.DHash != hash || *item.Sharpness != 1.5 || *item.FaceScore != 0.25 || !item.PrimaryLocked ||
			item.OriginalState != domain.OriginalPending || item.ProcessingStatus != domain.ProcessingPending || item.DeletedAt != nil ||
			*item.Geom != (domain.Point{Lat: 35.6586, Lng: 139.7454}) || exif != `{"a": 1}` {
			t.Errorf("읽은 값이 다르다: %+v", item)
		}
		item, err = pgmedia.ScanItem(f.conn.QueryRow(ctx, "SELECT "+pgmedia.Columns("")+" FROM media_items WHERE id=$1", second))
		must(t, err)
		if item.TripID != nil || item.Geom != nil || item.DHash != nil || item.TakenOn != nil || item.OriginalState != domain.OriginalStored ||
			item.ProcessingStatus != domain.ProcessingReady {
			t.Errorf("빈 값이 다르다: %+v", item)
		}
		_, err = pgmedia.ScanItem(f.conn.QueryRow(ctx, "SELECT "+pgmedia.Columns("")+" FROM media_items WHERE id=$1", newID(t)))
		if !errors.Is(err, domain.ErrNotFound) {
			t.Errorf("없는 사진의 오류 %v", err)
		}
	})

	t.Run("휴지통", func(t *testing.T) {
		live := func() []domain.ID {
			rows, err := f.conn.Query(ctx, "SELECT m.id FROM media_items m WHERE "+pgmedia.Live("m")+" ORDER BY m.id")
			must(t, err)
			ids, err := pgx.CollectRows(rows, pgx.RowTo[domain.ID])
			must(t, err)
			return ids
		}
		if got := live(); !slices.Equal(got, []domain.ID{first, second}) {
			t.Errorf("남은 사진 %v", got)
		}
		f.exec(t, "UPDATE trips SET deleted_at=now() WHERE id=$1", trip)
		if got := live(); !slices.Equal(got, []domain.ID{second}) {
			t.Errorf("휴지통에 있는 여행의 사진이 보인다: %v", got)
		}
		f.exec(t, "UPDATE trips SET deleted_at=NULL WHERE id=$1", trip)
	})

	t.Run("날짜", func(t *testing.T) {
		for id, want := range map[domain.ID]string{first: "2027-01-01", second: "2027-01-01"} {
			var got string
			must(t, f.conn.QueryRow(ctx, "SELECT "+pgmedia.DayOf("m")+"::text FROM media_items m WHERE m.id=$1", id).Scan(&got))
			if got != want {
				t.Errorf("날짜 %s, want %s", got, want)
			}
		}
	})

	t.Run("파생 파일", func(t *testing.T) {
		found, err := pgmedia.Variants(ctx, f.db.DB(ctx), []domain.ID{first, second, trashed})
		must(t, err)
		if len(slices.Collect(maps.Keys(found))) != 2 || len(found[first]) != 2 || len(found[second]) != 1 || found[second][0].R2Key != "second-sm" ||
			found[second][0].WidthPx != nil || found[first][0].Kind != domain.VariantShare || *found[first][1].HeightPx != 3 {
			t.Errorf("파생 파일이 다르다: %+v", found)
		}
		if found, err := pgmedia.Variants(ctx, nil, nil); err != nil || len(found) != 0 {
			t.Errorf("빈 목록 %v %v", found, err)
		}
	})

	t.Run("앨범", func(t *testing.T) {
		album := newID(t)
		f.exec(t, "INSERT INTO albums (id,title,created_by) VALUES ($1,'앨범',$2)", album, bob)
		read := func() (domain.ID, []domain.ID, string) {
			value, err := pgmedia.ScanAlbum(f.conn.QueryRow(ctx, "SELECT "+pgmedia.AlbumColumns+" FROM albums a WHERE a.id=$1", album))
			must(t, err)
			cover := ""
			if value.CoverKey != nil {
				cover = *value.CoverKey
			}
			return value.ID, value.MediaIDs, cover
		}
		if id, ids, cover := read(); id != album || ids == nil || len(ids) != 0 || cover != "" {
			t.Errorf("빈 앨범 %v %q", ids, cover)
		}
		f.exec(t, "INSERT INTO album_items (album_id,media_id,position) VALUES ($1,$2,2),($1,$3,1),($1,$4,0)", album, first, second, trashed)
		if _, ids, cover := read(); !slices.Equal(ids, []domain.ID{second, first}) || cover != "second-sm" {
			t.Errorf("순서 %v, 표지 %q", ids, cover)
		}
		f.exec(t, "UPDATE albums SET cover_media_id=$2 WHERE id=$1", album, first)
		if _, _, cover := read(); cover != "first-sm" {
			t.Errorf("정한 표지 %q", cover)
		}
		f.exec(t, "UPDATE albums SET cover_media_id=$2 WHERE id=$1", album, trashed)
		if _, _, cover := read(); cover != "second-sm" {
			t.Errorf("휴지통의 표지 대신 %q", cover)
		}
	})

	t.Run("이동 경로", func(t *testing.T) {
		id := newID(t)
		// Google 문서의 예시이다.
		const polyline = "_p~iF~ps|U_ulLnnqC_mqNvxq`@"
		f.exec(t, `INSERT INTO trip_tracks (id,trip_id,user_sub,mode,started_at,ended_at,geom,distance_m)
			VALUES ($1,$2,$3,'walk','2027-01-01T00:00:00Z','2027-01-01T01:00:00Z',ST_SetSRID(ST_LineFromEncodedPolyline($4,5),4326)::geography,7)`, id, trip, bob, polyline)
		track, err := pgmedia.ScanTrack(f.conn.QueryRow(ctx, "SELECT "+pgmedia.TrackColumns+" FROM trip_tracks t WHERE t.id=$1", id))
		must(t, err)
		if track.ID != id || track.TripID != trip || track.UserSub != bob || track.Polyline != polyline || track.DistanceM != 7 || track.Version != 1 ||
			track.EndedAt.Sub(track.StartedAt) != time.Hour {
			t.Errorf("이동 경로가 다르다: %+v", track)
		}
	})
}
