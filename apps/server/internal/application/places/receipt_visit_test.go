package places

import (
	"testing"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/place"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/receipt"
)

// visitAddReceipt는 확정한 영수증과 거래를 만든다. 거래의 번호는 영수증에 1000을 더한 값이다.
func visitAddReceipt(w *visitWorld, n int, at time.Time, name *string) {
	id := visitID(n + 1000)
	w.ledger[id] = ledger.Transaction{ID: id, Visibility: ledger.VisibilityShared, Status: ledger.StatusPosted, Version: 1}
	w.receipts[visitID(n)] = ReceiptSource{ReceiptID: visitID(n), Kind: receipt.KindSale, ReviewState: "confirmed", Visibility: ledger.VisibilityShared,
		TransactionID: &id, MerchantName: name, IssuedAt: &at, IssuedTZ: visitText("Asia/Tokyo"), TimeKnown: true}
}

func visitRunReceipt(t *testing.T, w *visitWorld, n int) {
	t.Helper()
	visitRun(t, w.recorder(t, nil), VisitReceiptJob, ReceiptVisitPayload{ReceiptID: visitID(n)})
}

func (w *visitWorld) change(n int, change func(*ReceiptSource)) {
	source := w.receipts[visitID(n)]
	change(&source)
	w.receipts[visitID(n)] = source
}

func TestReceiptConfidence(t *testing.T) {
	for name, test := range map[string]struct {
		change     func(*visitWorld, *ReceiptSource)
		confidence float64
		state      VisitState
	}{
		"phone": {func(_ *visitWorld, s *ReceiptSource) { s.Phone = visitText("0112345678") }, .95, VisitConfirmed},
		"registration number": {func(w *visitWorld, s *ReceiptSource) {
			s.RegNo, s.MerchantPlaceID = visitText("T1234567890123"), &w.catalog[0].ID
		}, .95, VisitConfirmed},
		"name in area": {func(_ *visitWorld, s *ReceiptSource) {
			s.At, s.MerchantName = &visitSusukin, visitText("すすきのラーメン 本店")
		}, .7, VisitSuggested},
		"two branches": {func(w *visitWorld, s *ReceiptSource) {
			w.add(2, "すすきのラーメン", place.Restaurant, visitSusukin)
			s.At, s.MerchantName = &visitSusukin, visitText("すすきのラーメン")
		}, .7, VisitSuggested},
	} {
		t.Run(name, func(t *testing.T) {
			w := newVisitWorld()
			w.add(1, "すすきのラーメン", place.Restaurant, visitOdori)
			w.catalog[0].Phone = visitText("+81 11-234-5678")
			visitAddReceipt(w, 400, visitNoon, nil)
			w.change(400, func(s *ReceiptSource) { test.change(w, s) })
			visitRunReceipt(t, w, 400)
			visit := w.only(t)
			visitNear(t, visit.Confidence, test.confidence)
			if visit.State != test.state || visit.Source != VisitReceipt || *visit.DedupKey != ReceiptVisitKey(visitID(400)) ||
				(name == "two branches") != (visit.PlaceID == nil && len(visit.Candidates) == 2) ||
				!visitSame(w.ledger[visitID(1400)].VisitID, &visit.ID) {
				t.Fatalf("visit = %s", visit.State)
			}
			visitRunReceipt(t, w, 400)
			if again := w.only(t); again.Version != visit.Version || w.patches != 1 {
				t.Fatal("second run changed the visit")
			}
		})
	}

	// 이름이 비슷해도 시·군·구를 모르거나 유사도가 0.6보다 낮으면 만들지 않는다.
	for name, change := range map[string]func(*ReceiptSource){
		"no area":   func(s *ReceiptSource) { s.MerchantName = visitText("すすきのラーメン") },
		"different": func(s *ReceiptSource) { s.At, s.MerchantName = &visitSusukin, visitText("すすきの薬局") },
		"no time":   func(s *ReceiptSource) { s.Phone, s.IssuedAt, s.TimeKnown = visitText("0112345678"), nil, false },
		"refund":    func(s *ReceiptSource) { s.Phone, s.Kind = visitText("0112345678"), receipt.KindRefund },
		"unchecked": func(s *ReceiptSource) { s.Phone, s.ReviewState = visitText("0112345678"), "needs_review" },
	} {
		w := newVisitWorld()
		w.add(1, "すすきのラーメン", place.Restaurant, visitOdori)
		w.catalog[0].Phone = visitText("+81 11-234-5678")
		visitAddReceipt(w, 400, visitNoon, nil)
		w.change(400, change)
		visitRunReceipt(t, w, 400)
		if len(w.visits) != 0 {
			t.Errorf("%s became a visit", name)
		}
	}
}

func visitReceiptWorld(t *testing.T) *visitWorld {
	t.Helper()
	w := newVisitWorld()
	w.add(1, "すすきのラーメン", place.Restaurant, visitOdori)
	w.catalog[0].Phone = visitText("+81 11-234-5678")
	visitAddReceipt(w, 400, visitNoon, visitText("すすきのラーメン"))
	w.change(400, func(s *ReceiptSource) { s.Phone = visitText("0112345678") })
	return w
}

// 비공개 영수증과 비공개 거래는 어느 작업에서도 공동 방문을 만들지 않는다.
func TestPrivateReceiptMakesNoVisit(t *testing.T) {
	for name, hide := range map[string]func(*visitWorld){
		"receipt": func(w *visitWorld) { w.change(400, func(s *ReceiptSource) { s.Visibility = ledger.VisibilityPrivate }) },
		"transaction": func(w *visitWorld) {
			transaction := w.ledger[visitID(1400)]
			transaction.Visibility = ledger.VisibilityPrivate
			w.ledger[visitID(1400)] = transaction
		},
	} {
		w := visitReceiptWorld(t)
		hide(w)
		visitRunReceipt(t, w, 400)
		if len(w.visits) != 0 || w.patches != 0 {
			t.Errorf("%s: visits %d, patches %d", name, len(w.visits), w.patches)
		}
	}
	w := visitReceiptWorld(t)
	w.change(400, func(s *ReceiptSource) { s.Visibility = ledger.VisibilityPrivate })
	w.add(2, "大通書店", place.Shopping, visitNorth(visitOdori, 30))
	w.shoot(200, visitOdori, 0, 10, 20)
	visitRunCluster(t, w)
	if visit := w.only(t); visit.PlaceID != nil || w.patches != 0 {
		t.Fatal("private receipt decided the place of a shared visit")
	}
}

func TestReceiptCleanup(t *testing.T) {
	for name, remove := range map[string]func(*visitWorld){
		"rejected":  func(w *visitWorld) { w.change(400, func(s *ReceiptSource) { s.ReviewState = "rejected" }) },
		"private":   func(w *visitWorld) { w.change(400, func(s *ReceiptSource) { s.Visibility = ledger.VisibilityPrivate }) },
		"trash":     func(w *visitWorld) { w.gone[visitID(400)] = true },
		"invisible": func(w *visitWorld) { delete(w.receipts, visitID(400)) },
	} {
		t.Run(name, func(t *testing.T) {
			w := visitReceiptWorld(t)
			original := w.receipts[visitID(400)]
			visitRunReceipt(t, w, 400)
			w.only(t)
			remove(w)
			visitRunReceipt(t, w, 400)
			if len(w.visits) != 0 || w.ledger[visitID(1400)].VisitID != nil {
				t.Fatal("visit or link remains")
			}
			// 다시 확정하거나 공개하면 방문도 다시 만든다.
			w.receipts[visitID(400)] = original
			w.gone[visitID(400)] = false
			visitRunReceipt(t, w, 400)
			if visit := w.only(t); !visitSame(w.ledger[visitID(1400)].VisitID, &visit.ID) {
				t.Fatal("restored receipt is not linked")
			}
		})
	}

	// 사람이 지운 방문은 영수증이 바뀌어도 다시 만들지 않는다.
	w := visitReceiptWorld(t)
	visitRunReceipt(t, w, 400)
	w.remove(w.only(t).ID)
	visitRunReceipt(t, w, 400)
	if len(w.visits) != 0 {
		t.Fatal("deleted visit came back")
	}

	// 별점을 남긴 방문은 지우지 않고 영수증과의 연결만 끊는다.
	w = visitReceiptWorld(t)
	visitRunReceipt(t, w, 400)
	visit := w.only(t)
	stars := 5
	visit.Ratings = []Rating{{UserSub: "sub-b", Stars: &stars}}
	w.visits[visit.ID] = visit
	w.change(400, func(s *ReceiptSource) { s.ReviewState = "rejected" })
	visitRunReceipt(t, w, 400)
	if kept := w.only(t); kept.DedupKey != nil || kept.Source == VisitReceipt || w.ledger[visitID(1400)].VisitID != nil {
		t.Fatal("rated visit still points to the receipt")
	}
}

// 다른 신호로 만든 방문에 합친 영수증을 거절해도 그 방문은 남는다.
func TestReceiptMergedIntoArrival(t *testing.T) {
	w := visitReceiptWorld(t)
	in := visitSignal(100, VisitGeofence, visitOdori, visitNoon.Add(-30*time.Minute), 20*time.Minute)
	in.PlaceID = &w.catalog[0].ID
	if _, err := w.recorder(t, nil).RecordVisit(t.Context(), "sub-a", Signal{VisitInput: in}); err != nil {
		t.Fatal(err)
	}
	visitRunReceipt(t, w, 400)
	visit := w.only(t)
	visitNear(t, visit.Confidence, .985)
	if visit.ID != visitID(100) || visit.DedupKey != nil || visit.State != VisitConfirmed {
		t.Fatal("receipt was not merged into the arrival")
	}
	w.change(400, func(s *ReceiptSource) { s.ReviewState = "rejected" })
	visitRunReceipt(t, w, 400)
	if w.only(t).ID != visitID(100) || w.ledger[visitID(1400)].VisitID != nil {
		t.Fatal("arrival visit was removed or still linked")
	}
}

func TestReceiptTimeCorrection(t *testing.T) {
	w := visitReceiptWorld(t)
	visitRunReceipt(t, w, 400)
	later := visitNoon.Add(3 * time.Hour)
	w.change(400, func(s *ReceiptSource) { s.IssuedAt = &later })
	visitRunReceipt(t, w, 400)
	if visit := w.only(t); !visit.ArrivedAt.Equal(later) || !visitSame(w.ledger[visitID(1400)].VisitID, &visit.ID) {
		t.Fatalf("arrived at %s", visit.ArrivedAt)
	}
}
