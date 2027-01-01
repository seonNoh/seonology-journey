package syncer

import (
	"strings"
	"testing"

	app "git.seonology.com/seonology/seonology-journey/apps/server/internal/application/syncer"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
)

// 두 사람에게 같이 가는 본문은 거래와 영수증의 금액을 읽지 않는다.
func TestPlaceSourcesDoNotReadSpending(t *testing.T) {
	for _, entity := range []app.Entity{app.Place, app.PlaceProfile, app.Visit, app.VisitDish, app.WishPlace} {
		sql, _ := sources[entity].items("sub-seon", []string{"a"})
		for _, table := range []string{"ledger_", "receipts", "receipt_items", "receipt_scans", "private_zones", "dedup_key"} {
			if strings.Contains(sql, table) {
				t.Errorf("%s reads %s: %s", entity, table, sql)
			}
		}
	}
	if !sources[app.PrivateZone].scoped {
		t.Error("private_zone is read without the visibility condition")
	}
	keys, _ := sources[app.PlaceProfile].keys("sub-seon", "last", 10)
	if !strings.HasPrefix(keys, "SELECT r.place_id::text FROM place_profiles r") || !strings.Contains(keys, "r.place_id > $2::text::uuid") {
		t.Errorf("place_profile keys: %s", keys)
	}
}

func TestVisitSubqueryValues(t *testing.T) {
	id, err := domain.ParseID("01890000-0000-7000-8000-000000000001")
	if err != nil {
		t.Fatal(err)
	}
	ratings, err := visitRatings([]byte(`[{"user_sub":"a","stars":5,"again":-1,"comment":"맛"},{"user_sub":"b","stars":null,"again":null,"comment":null}]`))
	if err != nil || len(ratings) != 2 || *ratings[0].Stars != 5 || *ratings[0].Again != -1 || *ratings[0].Comment != "맛" || ratings[1].Stars != nil || ratings[1].UserSub != "b" {
		t.Fatalf("ratings %+v %v", ratings, err)
	}
	dishes, err := visitDishes([]byte(`[{"id":"` + id.String() + `","visit_id":"` + id.String() + `","receipt_item_id":null,"name":"라멘","name_ko":null,"price_minor":9007199254740993,
		"currency":"JPY","liked_by":["a"],"disliked_by":[],"comment":null,"media_id":"` + id.String() + `","version":2},
		{"id":"` + id.String() + `","visit_id":"` + id.String() + `","name":"물","price_minor":null,"currency":"JPY","version":1}]`))
	if err != nil || len(dishes) != 2 || dishes[0].ID != id || dishes[0].VisitID != id || *dishes[0].MediaID != id || dishes[0].ReceiptItemID != nil ||
		dishes[0].Price.Minor != 9007199254740993 || dishes[0].Price.Currency != "JPY" || dishes[0].Version != 2 || dishes[1].Price != nil {
		t.Fatalf("dishes %+v %v", dishes, err)
	}
	// 평가와 메뉴가 없으면 하위 조회는 NULL이다.
	if ratings, err := visitRatings(nil); err != nil || ratings != nil {
		t.Fatalf("no ratings %v %v", ratings, err)
	}
	if dishes, err := visitDishes(nil); err != nil || dishes != nil {
		t.Fatalf("no dishes %v %v", dishes, err)
	}
	if _, err := visitRatings([]byte(`{}`)); err == nil {
		t.Error("object ratings were accepted")
	}
	if _, err := visitDishes([]byte(`{}`)); err == nil {
		t.Error("object dishes were accepted")
	}
}
