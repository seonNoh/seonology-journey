package places

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/place"
)

var _ Jobs = (*Recorder)(nil)

const (
	visitDay = 24 * time.Hour
	// visitPlacelessPhotos보다 적은 사진은 150m 안에 장소가 있을 때만 방문으로 본다.
	visitPlacelessPhotos = 3
	visitStayMeters      = 200
	visitStayMargin      = time.Hour
	visitReceiptMargin   = 90 * time.Minute
)

// JobHandlers는 작업 처리기에 등록할 함수이다.
func (r *Recorder) JobHandlers() map[string]func(context.Context, domain.OutboxJob) error {
	return map[string]func(context.Context, domain.OutboxJob) error{
		VisitReceiptJob: visitOwnerJob(r.visitReceipt),
		VisitClusterJob: visitOwnerJob(r.visitCluster),
		CardLegsJob: func(ctx context.Context, job domain.OutboxJob) error {
			payload, err := visitPayload[LegsPayload](job)
			if err != nil {
				return err
			}
			return r.visitLegs(ctx, payload)
		},
		TripCoordinatesJob: func(ctx context.Context, _ domain.OutboxJob) error { return r.visitCoordinates(ctx) },
	}
}

func visitPayload[T any](job domain.OutboxJob) (T, error) {
	var payload T
	if err := json.Unmarshal(job.Payload, &payload); err != nil {
		return payload, fmt.Errorf("%w: %s 작업", domain.ErrValidation, job.JobType)
	}
	return payload, nil
}

func visitOwnerJob[T any](run func(context.Context, string, T) error) func(context.Context, domain.OutboxJob) error {
	return func(ctx context.Context, job domain.OutboxJob) error {
		payload, err := visitPayload[T](job)
		if err != nil {
			return err
		}
		if job.OwnerSub == nil || *job.OwnerSub == "" {
			return fmt.Errorf("%w: %s 작업", domain.ErrValidation, job.JobType)
		}
		return run(ctx, *job.OwnerSub, payload)
	}
}

// visitCluster는 하루치 사진과 위치로 방문을 만든다. 여러 번 실행해도 같은 사진을 두 번 더하지 않는다.
func (r *Recorder) visitCluster(ctx context.Context, userSub string, payload ClusterPayload) error {
	day, err := time.Parse(time.DateOnly, string(payload.Day))
	if err != nil {
		return fmt.Errorf("%w: %s 작업", domain.ErrValidation, VisitClusterJob)
	}
	return r.Tx.WithinTx(ctx, func(ctx context.Context) error {
		session, err := r.visitOpen(ctx, userSub, nil)
		if err != nil {
			return err
		}
		sources, err := r.Signals.ClusterSources(ctx, userSub, day.Add(-visitDay), day.Add(2*visitDay))
		if err != nil {
			return err
		}
		photos, err := visitOutside(ctx, r, session, sources.Photos, func(photo PhotoSample) domain.Point { return photo.At })
		if err != nil {
			return err
		}
		points, err := visitOutside(ctx, r, session, sources.Points, func(point LocationPoint) domain.Point { return point.At })
		if err != nil {
			return err
		}
		if err := r.visitPhotoDay(ctx, session, day, photos, sources.Receipts); err != nil {
			return err
		}
		for _, stop := range sources.Stops {
			if stop.StartAt == nil || !visitOnDay(day, *stop.StartAt, *stop.StartAt) {
				continue
			}
			if err := r.visitStay(ctx, session, stop, points); err != nil {
				return err
			}
		}
		return nil
	})
}

func visitOnDay(day, start, end time.Time) bool {
	return !end.Before(day) && start.Before(day.Add(visitDay))
}

func visitPhotoKey(id string) string { return "photo:" + id }

func (r *Recorder) visitPhotoDay(ctx context.Context, session *visitSession, day time.Time, photos []PhotoSample, receipts []ReceiptSource) error {
	byID := make(map[string]PhotoSample, len(photos))
	samples := make([]place.Photo, 0, len(photos))
	keys := make([]string, 0, len(photos))
	for _, photo := range photos {
		id := photo.MediaID.String()
		byID[id] = photo
		samples = append(samples, place.Photo{ID: id, At: photo.TakenAt, Point: visitPoint(photo.At), Category: photo.Category})
		keys = append(keys, visitPhotoKey(id))
	}
	clusters := place.Clusters(samples)
	if len(clusters) == 0 {
		return nil
	}
	found, err := r.Signals.VisitsByKey(ctx, session.userSub, keys)
	if err != nil {
		return err
	}
	for key, visit := range found {
		session.keys[key] = visit
	}
	nearest := visitClusterReceipts(clusters, receipts)
	for i, cluster := range clusters {
		if !visitOnDay(day, cluster.Start, cluster.End) {
			continue
		}
		members := make([]PhotoSample, 0, len(cluster.PhotoIDs))
		for _, id := range cluster.PhotoIDs {
			members = append(members, byID[id])
		}
		if err := r.visitPhotos(ctx, session, cluster, members, nearest[i]); err != nil {
			return err
		}
	}
	return nil
}

// visitClusterReceipts는 묶음마다 시각이 가장 가까운 영수증이다.
func visitClusterReceipts(clusters []place.Cluster, receipts []ReceiptSource) map[int]*ReceiptSource {
	nearest := make(map[int]*ReceiptSource)
	gaps := make(map[int]time.Duration)
	for i, source := range receipts {
		if !visitReceiptActive(source) || source.IssuedAt == nil || !source.TimeKnown {
			continue
		}
		index := place.ReceiptCluster(clusters, *source.IssuedAt)
		if index < 0 {
			continue
		}
		gap := max(clusters[index].Start.Sub(*source.IssuedAt), source.IssuedAt.Sub(clusters[index].End), 0)
		if before, ok := gaps[index]; !ok || gap < before {
			nearest[index], gaps[index] = &receipts[i], gap
		}
	}
	return nearest
}

// visitPhotos는 사진 묶음 하나를 저장한다.
func (r *Recorder) visitPhotos(ctx context.Context, session *visitSession, cluster place.Cluster, members []PhotoSample, source *ReceiptSource) error {
	center := domain.Point{Lat: cluster.Center.Lat, Lng: cluster.Center.Lng}
	if private, err := r.visitPrivate(ctx, session, []domain.Point{center}); err != nil || private[0] {
		return err
	}
	linked, deleted := visitLinked(session, members)
	if deleted {
		return nil
	}
	spot, receiptConfidence, err := r.visitClusterPlace(ctx, session, source, center)
	if err != nil {
		return err
	}
	if spot == nil {
		source = nil
	}
	if linked != nil {
		return r.visitRegroup(ctx, session, *linked, cluster, members, source, spot, receiptConfidence)
	}

	id, err := visitNewID()
	if err != nil {
		return err
	}
	in := visitEvidence{outside: true, Signal: Signal{VisitInput: VisitInput{ID: id, Source: VisitPhoto, ArrivedAt: cluster.Start, Geom: &center,
		DedupKey: visitText(visitPhotoKey(cluster.PhotoIDs[0])), Visitors: []string{session.userSub}}}}
	if cluster.End.After(cluster.Start) {
		in.LeftAt = &cluster.End
	}
	var zones []*string
	for _, photo := range members {
		in.MediaIDs = append(in.MediaIDs, photo.MediaID)
		zones = append(zones, photo.Timezone)
		if in.TripID == nil {
			in.TripID = photo.TripID
		}
	}
	if source != nil {
		zones = append(zones, source.IssuedTZ)
	}
	if in.Timezone, err = r.visitTimezone(ctx, center, zones...); err != nil {
		return err
	}
	confidence := cluster.Confidence
	if source != nil {
		in.PlaceID, in.into = &spot.id, source.VisitID
		if source.VisitID == nil { // 이미 방문이 있으면 영수증의 신뢰도가 그 방문에 들어 있다
			confidence = place.CombineConfidence(confidence, receiptConfidence)
		}
	} else {
		found, err := r.Signals.NearestPlaces(ctx, center)
		if err != nil {
			return err
		}
		if len(found) == 0 && len(members) < visitPlacelessPhotos {
			return nil
		}
		if len(found) == 1 {
			in.PlaceID = &found[0].ID
		} else {
			in.Candidates = visitCandidates(found)
		}
	}
	in.confidence = &confidence
	recorded, err := r.visitRecord(ctx, session, in)
	if err != nil || recorded.Visit == nil || source == nil {
		return err
	}
	return r.visitLink(ctx, session.userSub, *source, recorded.Visit, visitFood(members, *source))
}

// visitLinked는 묶음의 사진이 이미 들어 있는 방문이다. 그 방문을 사람이 지웠으면 deleted가 참이다.
func visitLinked(session *visitSession, members []PhotoSample) (linked *domain.ID, deleted bool) {
	counts := make(map[domain.ID]int)
	for _, photo := range members {
		if photo.VisitID == nil {
			continue
		}
		counts[*photo.VisitID]++
		if linked == nil || counts[*photo.VisitID] > counts[*linked] {
			linked = photo.VisitID
		}
	}
	if linked != nil {
		return linked, false
	}
	for _, photo := range members {
		visit, ok := session.keys[visitPhotoKey(photo.MediaID.String())]
		if ok && visit != nil {
			return &visit.ID, false
		}
		deleted = deleted || ok
	}
	return nil, deleted
}

// visitRegroup은 이미 저장한 방문에 나중에 올라온 사진과 영수증을 더한다.
func (r *Recorder) visitRegroup(ctx context.Context, session *visitSession, id domain.ID, cluster place.Cluster, members []PhotoSample,
	source *ReceiptSource, spot *visitSpot, receiptConfidence float64) error {
	before, err := r.Visits.LockVisit(ctx, session.userSub, id)
	if errors.Is(err, domain.ErrNotFound) {
		return nil
	}
	if err != nil || before.State == VisitRejected {
		return err
	}
	after := before
	var known, fresh []PhotoSample
	for _, photo := range members {
		switch {
		case photo.VisitID == nil:
			fresh = append(fresh, photo)
		case *photo.VisitID == id:
			known = append(known, photo)
		}
	}
	if len(fresh) > 0 {
		if after.Confidence != nil {
			confidence := visitRegrade(*after.Confidence, known, cluster.Confidence)
			after.Confidence = &confidence
		}
		visitExtend(&after, cluster.Start, cluster.End, cluster.End.After(cluster.Start))
	}
	if source != nil && source.VisitID != nil && *source.VisitID != id {
		// 같은 영수증으로 따로 만든 방문이 있으면 사진이 있는 방문으로 모은다. 다른 기록이 더해진 방문은 그대로 둔다.
		removed, err := r.visitRemoveReceipt(ctx, session.userSub, *source.VisitID)
		if err != nil {
			return err
		}
		if removed {
			source.VisitID = nil
		} else {
			source = nil
		}
	}
	if source != nil {
		switch {
		case visitSame(after.PlaceID, &spot.id):
		case after.State == VisitSuggested:
			visitSetPlace(&after, *spot)
		default: // 사람이 확정한 장소를 영수증으로 바꾸지 않는다
			source = nil
		}
	}
	if source != nil && source.VisitID == nil && after.Confidence != nil {
		confidence := place.CombineConfidence(*after.Confidence, receiptConfidence)
		after.Confidence = &confidence
	}
	if after.State == VisitSuggested && visitSettled(after) {
		after.State = VisitConfirmed
	}
	saved, err := r.visitSave(ctx, session.userSub, before, after)
	if err != nil {
		return err
	}
	if len(fresh) > 0 {
		ids := make([]domain.ID, 0, len(fresh))
		for _, photo := range fresh {
			ids = append(ids, photo.MediaID)
		}
		if err := r.Signals.LinkMedia(ctx, session.userSub, id, ids); err != nil {
			return err
		}
	}
	if source == nil {
		return nil
	}
	return r.visitLink(ctx, session.userSub, *source, &saved, visitFood(members, *source))
}

// visitRegrade는 전에 더한 사진의 신뢰도를 빼고 늘어난 묶음의 신뢰도를 더한다.
func visitRegrade(confidence float64, known []PhotoSample, cluster float64) float64 {
	if len(known) > 0 {
		first, last := known[0].TakenAt, known[0].TakenAt
		for _, photo := range known {
			if photo.TakenAt.Before(first) {
				first = photo.TakenAt
			}
			if photo.TakenAt.After(last) {
				last = photo.TakenAt
			}
		}
		before := place.PhotoConfidence(len(known), last.Sub(first))
		confidence = max(0, 1-(1-confidence)/(1-before))
	}
	return place.CombineConfidence(confidence, cluster)
}

// visitFood는 영수증의 앞뒤 90분 안에 찍은 음식 사진이다.
func visitFood(members []PhotoSample, source ReceiptSource) []domain.ID {
	var found []domain.ID
	for _, photo := range members {
		if photo.Food && source.IssuedAt != nil && photo.TakenAt.Sub(*source.IssuedAt).Abs() <= visitReceiptMargin {
			found = append(found, photo.MediaID)
		}
	}
	return found
}

// visitStay는 일정 시각의 앞뒤 60분 안에 카드의 200m 안에서 10분 이상 머물렀으면 방문으로 저장한다.
func (r *Recorder) visitStay(ctx context.Context, session *visitSession, stop CardStop, points []LocationPoint) error {
	run := visitLongestStay(stop, points)
	if len(run) == 0 {
		return nil
	}
	// 카드의 좌표는 Google에서 받은 값일 수 있으므로 방문에는 휴대폰의 위치를 쓴다.
	var center domain.Point
	for _, point := range run {
		center.Lat += point.At.Lat / float64(len(run))
		center.Lng += point.At.Lng / float64(len(run))
	}
	id, err := visitNewID()
	if err != nil {
		return err
	}
	timezone, err := r.visitTimezone(ctx, center)
	if err != nil {
		return err
	}
	_, err = r.visitRecord(ctx, session, visitEvidence{dayID: stop.DayID, Signal: Signal{VisitInput: VisitInput{ID: id, Source: VisitCard,
		PlaceID: stop.PlaceID, ArrivedAt: run[0].RecordedAt, LeftAt: &run[len(run)-1].RecordedAt, Timezone: timezone, Geom: &center,
		TripID: &stop.TripID, CardID: &stop.CardID, Visitors: []string{session.userSub},
		DedupKey: visitText("card:" + stop.CardID.String() + ":" + session.userSub)}}})
	return err
}

// visitLongestStay는 카드를 벗어나지 않고 이어진 위치 가운데 가장 긴 구간이다. 10분이 안 되면 nil이다.
func visitLongestStay(stop CardStop, points []LocationPoint) []LocationPoint {
	from, to := stop.StartAt.Add(-visitStayMargin), stop.StartAt.Add(visitStayMargin)
	if stop.EndAt != nil && stop.EndAt.After(*stop.StartAt) {
		to = stop.EndAt.Add(visitStayMargin)
	}
	sorted := slices.SortedFunc(slices.Values(points), func(a, b LocationPoint) int { return a.RecordedAt.Compare(b.RecordedAt) })
	var run, longest []LocationPoint
	stay := func(run []LocationPoint) time.Duration {
		if len(run) == 0 {
			return 0
		}
		return run[len(run)-1].RecordedAt.Sub(run[0].RecordedAt)
	}
	for _, point := range sorted {
		if point.RecordedAt.Before(from) || point.RecordedAt.After(to) || point.AccuracyM != nil && *point.AccuracyM > visitStayMeters {
			continue
		}
		if visitPoint(point.At).MetersTo(visitPoint(stop.At)) > visitStayMeters {
			run = nil
			continue
		}
		run = append(run, point)
		if stay(run) >= visitCardStay && stay(run) > stay(longest) {
			longest = slices.Clone(run)
		}
	}
	return longest
}

// visitTimezone은 names에서 처음 나오는 올바른 시간대이다. 없으면 위치의 나라로 정한다.
func (r *Recorder) visitTimezone(ctx context.Context, at domain.Point, names ...*string) (string, error) {
	for _, name := range names {
		if name != nil {
			if _, ok := visitZone(*name); ok {
				return *name, nil
			}
		}
	}
	area, err := r.Places.AreaAt(ctx, at)
	if err != nil {
		return "", err
	}
	if area != nil && area.CountryCode == domain.CountryKR {
		return "Asia/Seoul", nil
	}
	return "Asia/Tokyo", nil
}

func visitText(text string) *string { return &text }
