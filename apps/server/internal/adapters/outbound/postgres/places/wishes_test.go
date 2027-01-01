package places

import (
	"errors"
	"strings"
	"testing"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/kit"
	app "git.seonology.com/seonology/seonology-journey/apps/server/internal/application/places"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

func TestWishesListSQL(t *testing.T) {
	id := placesSQLID()
	cursor := kit.NewTimeCursor(time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC), id)
	sql, args := wishesListSQL(app.WishQuery{}, 50, &cursor)
	if !strings.Contains(sql, "w.archived_at IS NULL AND (w.created_at,w.id)<($2::timestamptz,$3::uuid) ORDER BY w.created_at DESC,w.id DESC LIMIT $1") || args[0] != 51 || args[2] != id {
		t.Fatalf("%s %v", sql, args)
	}
	if archived, _ := wishesListSQL(app.WishQuery{Archived: true}, 50, nil); !strings.Contains(archived, "w.archived_at IS NOT NULL") || strings.Contains(archived, "w.archived_at IS NULL") {
		t.Fatal(archived)
	}
}

func TestWishesLockAndUse(t *testing.T) {
	db := &placesRecorder{}
	s := Store{db}
	if _, err := s.LockActiveWish(t.Context(), "me", placesSQLID()); err != nil || !strings.Contains(db.sent[0].sql, "FROM places WHERE id=$1 FOR NO KEY UPDATE") {
		t.Fatalf("장소를 먼저 잠그지 않음: %v", err)
	}
	db.sent = nil
	if _, err := s.SaveWish(t.Context(), "me", app.Wish{}, 0); err != nil || len(db.sent) != 2 || db.sent[1].sql != placesUse {
		t.Fatalf("in_use를 켜지 않음: %v", err)
	}
	missing := Store{&placesRecorder{tag: "UPDATE 0"}}
	if err := missing.DeleteWish(t.Context(), "me", placesSQLID()); !errors.Is(err, domain.ErrNotFound) {
		t.Fatal(err)
	}
}
