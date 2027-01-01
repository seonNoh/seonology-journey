package main

import (
	"context"
	"errors"
	"time"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/ai"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/hotpepper"
	googleplaces "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/places"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/places/provider"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres"
	pgreceipts "git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/postgres/receipts"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/transit"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/outbound/weather"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/discover"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/kit"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/ledger"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/places"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

// placeProviders는 장소와 추천이 쓰는 외부 서비스이다.
// 설정하지 않은 서비스는 값이 없는 인터페이스로 둔다. nil 포인터를 넣으면 nil과 같지 않아 그 단계를 건너뛰지 않는다.
type placeProviders struct {
	Search    ports.PlacesPort
	Details   places.GoogleDetails
	Nearby    discover.GoogleNearby
	Routes    discover.RouteMatrix
	HotPepper places.HotPepper
	Links     places.LinkResolver
	Extractor places.Extractor
	Forecast  discover.Forecaster
	Snow      discover.SnowObserver
}

// googleAdapters는 하루 한도를 함께 쓰는 Google 어댑터이다. 키가 없으면 nil이다.
type googleAdapters struct {
	places *googleplaces.GooglePlacesAdapter
	routes *transit.GoogleRoutesDriveWalkAdapter
}

func newPlaceProviders(cfg config, cache provider.Cache, google googleAdapters) placeProviders {
	env := cfg.ProviderEnv
	found := placeProviders{
		Links:    googleplaces.NewLinkResolver(),
		Forecast: weather.NewOpenMeteo(env.http("OPEN_METEO"), cache),
		Snow:     weather.NewJMA(env.http("JMA"), cache),
	}
	if google.places != nil {
		found.Search, found.Details, found.Nearby = google.places, google.places, google.places
	}
	if google.routes != nil {
		found.Routes = google.routes
	}
	if adapter, err := hotpepper.New(hotpepper.Config{HTTP: env.http("HOTPEPPER"), APIKey: cfg.HotPepperKey}, cache); err == nil {
		found.HotPepper = adapter
	}
	if adapter, err := ai.NewLiteLLMPlaceExtractor(liteLLM(cfg)); err == nil {
		found.Extractor = adapter
	}
	return found
}

// cardsWithLegs는 카드의 위치나 순서가 바뀌면 card.legs 작업을 등록하는 카드 저장소이다.
type cardsWithLegs struct {
	postgres.Cards
	jobs kit.JobQueue
}

var _ application.CardLegsEnqueuer = cardsWithLegs{}

func (c cardsWithLegs) EnqueueCardLegs(ctx context.Context, before, after *domain.PlanCard) error {
	card := after
	if card == nil {
		card = before
	}
	if card == nil || !legsChanged(before, after) {
		return nil
	}
	_, err := c.jobs.EnqueueJob(ctx, places.NewCardLegsJob(card.TripID, time.Now()))
	return err
}

// legsChanged는 카드 사이의 이동이 달라지는 변경인지 확인한다. 좌표가 없는 카드는 이동에 들어가지 않는다.
func legsChanged(before, after *domain.PlanCard) bool {
	if before == nil || after == nil {
		return before != nil && before.Geom != nil || after != nil && after.Geom != nil
	}
	return !samePointer(before.Geom, after.Geom) ||
		after.Geom != nil && (before.Status != after.Status || before.SortOrder != after.SortOrder || !samePointer(before.DayID, after.DayID))
}

func samePointer[T domain.Point | domain.ID](a, b *T) bool {
	return a == b || a != nil && b != nil && *a == *b
}

// receiptVisits는 거래의 공개 범위를 바꿨을 때 그 거래의 영수증으로 만든 방문을 다시 보게 한다.
type receiptVisits struct {
	receipts pgreceipts.Store
	jobs     kit.JobQueue
}

func (v receiptVisits) audienceChanged(ctx context.Context, userSub string, saved ledger.Transaction) error {
	for _, id := range saved.ReceiptIDs {
		receipt, err := v.receipts.Receipt(ctx, userSub, id)
		if errors.Is(err, domain.ErrNotFound) {
			continue
		}
		if err != nil {
			return err
		}
		if _, err := v.jobs.EnqueueJob(ctx, places.NewVisitReceiptJob(receipt.OwnerSub, id, receipt.Version)); err != nil {
			return err
		}
	}
	return nil
}

// userPush는 한 사람의 모든 기기에 알림을 보낸다. 등록이 만료된 기기는 지운다.
type userPush struct {
	devices ports.PushDeviceRepository
	sender  ports.PushDelivery
}

var _ discover.Pusher = userPush{}

func (p userPush) SendPush(ctx context.Context, userSub string, message ports.PushMessage) error {
	ids, err := p.devices.ListDevices(ctx, userSub)
	if err != nil {
		return err
	}
	var failed []error
	for _, id := range ids {
		device, err := p.devices.GetDevice(ctx, userSub, id)
		if err == nil {
			err = p.sender.PushDevice(ctx, device, message)
			if errors.Is(err, domain.ErrNotFound) {
				err = p.devices.DeleteDevice(ctx, userSub, id)
			}
		}
		if err != nil && !errors.Is(err, domain.ErrNotFound) {
			failed = append(failed, err)
		}
	}
	return errors.Join(failed...)
}
