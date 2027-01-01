package places

import (
	"context"
	"errors"
	"math"
	"slices"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/place"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/receipt"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

const visitLedgerMedia = 100 // 거래 하나에 붙일 수 있는 사진 수. ledger의 maxMedia와 같다

// visitReceiptActive는 방문을 만들 수 있는 영수증이다.
// 방문은 두 사람에게 모두 보이므로 비공개 영수증으로는 만들지 않는다.
func visitReceiptActive(source ReceiptSource) bool {
	return source.Kind == receipt.KindSale && source.Visibility == ledger.VisibilityShared && source.TransactionID != nil &&
		(source.ReviewState == "confirmed" || source.ReviewState == "auto_confirmed")
}

// visitReceipt는 실행할 때의 영수증을 보고 방문을 만들거나 정리한다.
func (r *Recorder) visitReceipt(ctx context.Context, userSub string, payload ReceiptVisitPayload) error {
	return r.Tx.WithinTx(ctx, func(ctx context.Context) error {
		source, deleted, err := r.Receipts.LockReceiptSource(ctx, userSub, payload.ReceiptID)
		if errors.Is(err, domain.ErrNotFound) {
			// 그사이에 지웠거나 다른 사람이 비공개로 바꾼 영수증이다. 남은 방문만 키로 찾아 정리한다.
			source, deleted, err = ReceiptSource{ReceiptID: payload.ReceiptID}, true, nil
		}
		if err != nil {
			return err
		}
		key := ReceiptVisitKey(payload.ReceiptID)
		session, err := r.visitOpen(ctx, userSub, []string{key})
		if err != nil {
			return err
		}
		active := !deleted && visitReceiptActive(source)
		if active {
			transaction, err := r.Ledger.GetTransaction(ctx, userSub, *source.TransactionID)
			if err != nil && !errors.Is(err, domain.ErrNotFound) {
				return err
			}
			active = err == nil && transaction.Visibility != ledger.VisibilityPrivate && transaction.Status != ledger.StatusVoided
		}
		if !active {
			return r.visitReceiptClear(ctx, session, source, key)
		}
		if source.IssuedAt == nil || !source.TimeKnown {
			return nil // 시각을 모르면 다른 신호와 한 방문인지 판정할 수 없다
		}
		if err := r.visitReceiptRecord(ctx, session, source, key); err != nil {
			return err
		}
		// 사진이 먼저 올라왔으면 사진 묶음의 장소를 이 영수증으로 정한다.
		_, err = r.Jobs.EnqueueJob(ctx, NewVisitClusterJob(userSub, *source.IssuedAt, r.Now()))
		return err
	})
}

func (r *Recorder) visitReceiptRecord(ctx context.Context, session *visitSession, source ReceiptSource, key string) error {
	var confidence float64
	if visit, ok := session.keys[key]; ok {
		if visit == nil { // 사람이 지운 방문
			return nil
		}
		// 영수증의 시각을 고쳤고 그 뒤로 아무도 바꾸지 않은 방문만 다시 만든다.
		if visit.Version > 1 || visit.ArrivedAt.Equal(*source.IssuedAt) {
			return r.visitLink(ctx, session.userSub, source, visit, nil)
		}
		removed, err := r.visitRemoveReceipt(ctx, session.userSub, visit.ID)
		if err != nil {
			return err
		}
		if !removed {
			return r.visitLink(ctx, session.userSub, source, visit, nil)
		}
		if visit.Confidence != nil {
			confidence = *visit.Confidence
		}
		delete(session.keys, key)
	} else if source.VisitID != nil {
		return nil // 사진의 방문이나 사람이 고른 방문에 이미 연결했다
	}

	spot, computed, candidates, err := r.visitReceiptPlace(ctx, session, source, nil)
	if err != nil {
		return err
	}
	if candidates, err = visitOutside(ctx, r, session, candidates, func(item Candidate) domain.Point { return *item.Geom }); err != nil {
		return err
	}
	if spot == nil && len(candidates) == 0 {
		return nil
	}
	if confidence == 0 {
		confidence = computed
	}
	id, err := visitNewID()
	if err != nil {
		return err
	}
	in := visitEvidence{confidence: &confidence, Signal: Signal{Candidates: candidates, VisitInput: VisitInput{ID: id, Source: VisitReceipt,
		PlaceName: source.MerchantName, ArrivedAt: *source.IssuedAt, TripID: source.TripID, CardID: source.CardID,
		Visitors: []string{session.userSub}, DedupKey: &key}}}
	var at domain.Point
	if spot != nil {
		in.PlaceID, at = &spot.id, spot.at
	} else {
		at = *candidates[0].Geom
	}
	// 영수증을 찍은 위치는 집일 수 있으므로 방문의 좌표로 쓰지 않는다. 좌표는 장소의 값이다.
	if in.Timezone, err = r.visitTimezone(ctx, at, source.IssuedTZ); err != nil {
		return err
	}
	recorded, err := r.visitRecord(ctx, session, in)
	if err != nil || recorded.Visit == nil {
		return err
	}
	return r.visitLink(ctx, session.userSub, source, recorded.Visit, nil)
}

// visitReceiptPlace는 영수증의 장소와 신뢰도이다. near는 사진 묶음의 중심이며, 없으면 영수증을 찍은 위치로 시·군·구를 정한다.
func (r *Recorder) visitReceiptPlace(ctx context.Context, session *visitSession, source ReceiptSource, near *domain.Point) (*visitSpot, float64, []Candidate, error) {
	for _, id := range []*domain.ID{source.PlaceID, source.MerchantPlaceID} {
		if id == nil {
			continue
		}
		saved, err := r.Places.Place(ctx, session.userSub, *id)
		if err == nil {
			return visitSavedSpot(saved), place.ReceiptPhoneConfidence, nil, nil
		}
		if !errors.Is(err, domain.ErrNotFound) {
			return nil, 0, nil, err
		}
	}
	lookup := place.Lookup{Country: string(domain.CountryJP)}
	if source.IssuedTZ != nil && *source.IssuedTZ == "Asia/Seoul" {
		lookup.Country = string(domain.CountryKR)
	}
	if source.MerchantName != nil {
		lookup.Name = *source.MerchantName
	}
	if source.Phone != nil {
		lookup.Phone = *source.Phone
	}
	at := near
	if at == nil && source.At != nil {
		private, err := r.visitPrivate(ctx, session, []domain.Point{*source.At})
		if err != nil {
			return nil, 0, nil, err
		}
		if !private[0] {
			at = source.At
		}
	}
	if at != nil {
		area, err := r.Places.AreaAt(ctx, *at)
		if err != nil {
			return nil, 0, nil, err
		}
		if area != nil {
			lookup.AreaCode = area.Code
		}
	}
	phone := place.NormalizePhone(lookup.Phone, lookup.Country)
	if phone == "" && (lookup.Name == "" || lookup.AreaCode == "") {
		return nil, 0, nil, nil
	}
	found, unique, err := r.visitFind(ctx, session.userSub, lookup)
	if err != nil || len(found) == 0 {
		return nil, 0, nil, err
	}
	confidence := place.ReceiptNameConfidence
	if unique && phone != "" && found[0].Phone != nil && place.NormalizePhone(*found[0].Phone, string(found[0].CountryCode)) == phone {
		confidence = place.ReceiptPhoneConfidence
	}
	if !unique {
		return nil, confidence, visitCandidates(found), nil
	}
	return visitCatalogSpot(found[0]), confidence, nil, nil
}

func (r *Recorder) visitClusterPlace(ctx context.Context, session *visitSession, source *ReceiptSource, center domain.Point) (*visitSpot, float64, error) {
	if source == nil {
		return nil, 0, nil
	}
	spot, confidence, _, err := r.visitReceiptPlace(ctx, session, *source, &center)
	return spot, confidence, err
}

// visitLink는 거래에 방문, 장소, 음식 사진을 적는다. 이미 적힌 방문과 장소는 바꾸지 않는다.
func (r *Recorder) visitLink(ctx context.Context, userSub string, source ReceiptSource, visit *Visit, food []domain.ID) error {
	if source.TransactionID == nil || visit == nil || visit.State == VisitRejected {
		return nil
	}
	transaction, err := r.Ledger.GetTransaction(ctx, userSub, *source.TransactionID)
	if errors.Is(err, domain.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if transaction.Visibility == ledger.VisibilityPrivate || transaction.Status == ledger.StatusVoided {
		return nil
	}
	patch := ledger.TransactionPatch{Version: transaction.Version}
	changed := false
	if transaction.VisitID == nil {
		patch.VisitID, changed = ports.PatchField[domain.ID]{Set: true, Value: &visit.ID}, true
	}
	if transaction.PlaceID == nil && visit.PlaceID != nil {
		patch.PlaceID, changed = ports.PatchField[domain.ID]{Set: true, Value: visit.PlaceID}, true
	}
	media := slices.Clone(transaction.MediaIDs)
	for _, id := range food {
		if len(media) < visitLedgerMedia && !slices.Contains(media, id) {
			media = append(media, id)
		}
	}
	if len(media) > len(transaction.MediaIDs) {
		patch.MediaIDs, changed = &media, true
	}
	if !changed {
		return nil
	}
	_, err = r.Ledger.Patch(ctx, userSub, transaction.ID, patch)
	return err
}

// visitReceiptClear는 거절하거나 지우거나 비공개로 바꾼 영수증의 방문을 정리한다.
func (r *Recorder) visitReceiptClear(ctx context.Context, session *visitSession, source ReceiptSource, key string) error {
	if visit := session.keys[key]; visit != nil {
		removed, err := r.visitRemoveReceipt(ctx, session.userSub, visit.ID)
		if err != nil {
			return err
		}
		if !removed {
			if err := r.visitDetachReceipt(ctx, session.userSub, visit.ID); err != nil {
				return err
			}
		}
	}
	if source.TransactionID == nil {
		return nil
	}
	transaction, err := r.Ledger.GetTransaction(ctx, session.userSub, *source.TransactionID)
	if errors.Is(err, domain.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	shared := slices.ContainsFunc(transaction.ReceiptIDs, func(id domain.ID) bool { return id != source.ReceiptID })
	if transaction.VisitID == nil || shared || transaction.Status == ledger.StatusVoided {
		return nil
	}
	_, err = r.Ledger.Patch(ctx, session.userSub, transaction.ID,
		ledger.TransactionPatch{Version: transaction.Version, VisitID: ports.PatchField[domain.ID]{Set: true}})
	return err
}

// visitRemoveReceipt는 영수증 말고는 근거가 없는 방문을 지운다. 지우지 않았으면 거짓이다.
func (r *Recorder) visitRemoveReceipt(ctx context.Context, userSub string, id domain.ID) (bool, error) {
	visit, err := r.visitLoad(ctx, userSub, id)
	if errors.Is(err, domain.ErrNotFound) {
		return true, nil
	}
	if err != nil || !visitOnlyReceipt(visit) {
		return false, err
	}
	// 지운 방문의 키는 다시 만들지 않는 표시로 쓰인다. 영수증을 다시 확정하면 만들어야 하므로 키를 비우고 지운다.
	// 사람이 제외한 방문은 키를 남겨 다시 제안하지 않는다.
	if visit.State != VisitRejected && visit.DedupKey != nil {
		visit.DedupKey = nil
		if _, err := r.Visits.SaveVisit(ctx, userSub, visit, visit.Version); err != nil {
			return false, err
		}
	}
	return true, r.Visits.DeleteVisit(ctx, userSub, id)
}

// visitDetachReceipt는 다른 기록이 더해진 방문에서 영수증의 표시만 뺀다.
func (r *Recorder) visitDetachReceipt(ctx context.Context, userSub string, id domain.ID) error {
	before, err := r.visitLoad(ctx, userSub, id)
	if err != nil {
		return err
	}
	after := before
	after.DedupKey = nil
	after.Source = VisitManual
	if before.MediaCount > 0 {
		after.Source = VisitPhoto
	}
	_, err = r.visitSave(ctx, userSub, before, after)
	return err
}

// visitLoad는 방문을 잠근 뒤 평가, 메뉴, 사진 수까지 읽는다.
func (r *Recorder) visitLoad(ctx context.Context, userSub string, id domain.ID) (Visit, error) {
	if _, err := r.Visits.LockVisit(ctx, userSub, id); err != nil {
		return Visit{}, err
	}
	return r.Visits.Visit(ctx, userSub, id)
}

// visitOnlyReceipt는 사진, 평가, 메뉴, 메모가 없고 신뢰도가 영수증 하나의 값인 방문이다.
func visitOnlyReceipt(visit Visit) bool {
	if visit.Source != VisitReceipt || visit.MediaCount > 0 || len(visit.Ratings) > 0 || len(visit.Dishes) > 0 || visit.Note != nil || visit.Confidence == nil {
		return false
	}
	return slices.ContainsFunc([]float64{place.ReceiptPhoneConfidence, place.ReceiptNameConfidence}, func(value float64) bool {
		return math.Abs(value-*visit.Confidence) < 1e-3
	})
}
