package places

import (
	"errors"
	"strings"
	"testing"

	app "git.seonology.com/seonology/seonology-journey/apps/server/internal/application/places"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

// visit_ratings에는 변경 순번이 없으므로 평가를 쓰거나 지울 때 방문의 version도 올려야 상대의 기기에 전달된다.
func TestVisitsRatingTouchesVisit(t *testing.T) {
	for want, rating := range map[string]app.Rating{"INSERT INTO visit_ratings": {UserSub: "you", Again: placesAt(0)}, "DELETE FROM visit_ratings": {UserSub: "you"}} {
		db := &placesRecorder{}
		if _, err := (Store{db}).SaveRating(t.Context(), "me", placesSQLID(), rating); err != nil || len(db.sent) != 2 {
			t.Fatal(err, len(db.sent))
		}
		if !strings.HasPrefix(db.sent[0].sql, want) || db.sent[0].args[1] != "me" || !strings.HasPrefix(db.sent[1].sql, "UPDATE place_visits v SET version=version+1,updated_at=now()") {
			t.Errorf("%s: %s %v", want, db.sent[0].sql, db.sent[0].args)
		}
	}
}

func TestVisitsSaveChecksPeople(t *testing.T) {
	db := &placesRecorder{rows: [][]any{{false}}}
	if _, err := (Store{db}).SaveVisit(t.Context(), "me", app.Visit{Visitors: []string{"me", "stranger"}}, 0); !errors.Is(err, domain.ErrValidation) || len(db.sent) != 1 {
		t.Fatalf("%v, 문장 %d개", err, len(db.sent))
	}
}

func TestVisitsDishReceiptItem(t *testing.T) {
	id := placesSQLID()
	db := &placesRecorder{rows: [][]any{{false}}}
	if _, err := (Store{db}).SaveDish(t.Context(), "me", app.Dish{ID: id, VisitID: id, ReceiptItemID: &id}, 0); !errors.Is(err, domain.ErrValidation) || len(db.sent) != 1 {
		t.Fatalf("비공개 영수증의 항목: %v, 문장 %d개", err, len(db.sent))
	}
	for _, clause := range []string{"r.visible_to IS NULL\n", "t.id=r.transaction_id AND t.visible_to IS NOT NULL", "r.deleted_at IS NULL"} {
		if !strings.Contains(visitsSharedItem, clause) {
			t.Errorf("%q 조건이 없음", clause)
		}
	}
}

func TestVisitsDelete(t *testing.T) {
	db := &placesRecorder{tag: "UPDATE 0"}
	if err := (Store{db}).DeleteVisit(t.Context(), "me", placesSQLID()); !errors.Is(err, domain.ErrNotFound) || len(db.sent) != 1 {
		t.Fatalf("없는 방문: %v, 문장 %d개", err, len(db.sent))
	}
}

// 비공개로 바꾼 영수증의 방문은 출처를 바꾸어 저장한다. 저장하지 않으면 상대가 영수증이 있었다는 사실을 안다.
func TestVisitsSaveKeepsSource(t *testing.T) {
	db := &placesRecorder{}
	if _, err := (Store{db}).SaveVisit(t.Context(), "me", app.Visit{Source: app.VisitPhoto}, 2); err != nil {
		t.Fatal(err)
	}
	if sent := db.sent[0]; !strings.Contains(sent.sql, "source=$21") || sent.args[20] != app.VisitPhoto || !strings.Contains(sent.sql, "v.version=$22") || sent.args[21] != 2 {
		t.Fatalf("%s %v", sent.sql, sent.args)
	}
}
