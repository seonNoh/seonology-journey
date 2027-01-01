package http

import (
	"time"

	"github.com/oapi-codegen/nullable"

	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/inbound/http/gen"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/places"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/ports"
)

func pointModel(value domain.Point) gen.Coordinates { return gen.Coordinates(value) }
func pointInput(value gen.Coordinates) domain.Point { return domain.Point(value) }

func nullablePoint(value *domain.Point) nullable.Nullable[gen.Coordinates] {
	return nullableValue(mapPointer(value, pointModel))
}

func placeNameModel(value places.Name) gen.LocalizedName {
	return gen.LocalizedName{Original: value.Original, Ko: nullableValue(value.Ko), Ja: nullableValue(value.Ja)}
}

func savedPlaceModel(value places.SavedPlace) gen.SavedPlace {
	return gen.SavedPlace{
		Address:           nullableValue(value.Address),
		AgainBy:           nonNil(value.AgainBy),
		Alias:             nullableValue(value.Alias),
		AreaCode:          nullableValue(value.AreaCode),
		AreaName:          nullableValue(value.AreaName),
		Attribution:       nullableValue(value.Source.Attribution()),
		AverageStars:      nullableValue(value.AverageStars),
		Category:          gen.PlaceCategory(value.Category),
		CountryCode:       gen.CountryCode(value.CountryCode),
		CoverUrl:          nullableValue(value.CoverURL),
		Cuisine:           nullableValue(value.Cuisine),
		DistanceM:         nullableInt(value.DistanceM),
		Geom:              pointModel(value.Geom),
		GooglePlaceId:     nullableValue(value.GooglePlaceID),
		Hidden:            value.Hidden,
		Id:                idModel(value.ID),
		Indoor:            nullableValue(value.Indoor),
		LastVisitedOn:     nullableDate(value.LastVisitedOn),
		Memo:              nullableValue(value.Memo),
		Name:              placeNameModel(value.Name),
		OpeningHours:      nullableValue(value.OpeningHours),
		Phone:             nullableValue(value.Phone),
		ProfileVersion:    nullableInt(value.ProfileVersion),
		Source:            gen.SavedPlaceSource(value.Source),
		SpendPerPersonJpy: nullableValue(value.SpendPerPersonJPY),
		Tags:              nonNil(value.Tags),
		Version:           int32(value.Version),
		VisitCount:        int32(value.VisitCount),
		Website:           nullableValue(value.Website),
		Wished:            value.Wished,
	}
}

// unsignedPlaceModel은 멱등 키와 함께 저장할 응답이다. 만료되는 사진 주소를 뺀다.
func unsignedPlaceModel(value places.SavedPlace) gen.SavedPlace {
	value.CoverURL = nil
	return savedPlaceModel(value)
}

func placeQueryInput(params gen.ListPlacesParams) (places.PlaceQuery, error) {
	query := places.PlaceQuery{PageRequest: pageRequest(params.Cursor, params.Limit), Category: (*string)(params.Category), AreaCode: params.Area,
		TripID: mapPointer(params.Trip, idInput)}
	if params.Status != nil {
		query.Status = places.Status(*params.Status)
	}
	if params.Sort != nil {
		query.Sort = places.Sort(*params.Sort)
	}
	if params.Q != nil {
		query.Q = *params.Q
	}
	if (params.Lat == nil) != (params.Lng == nil) {
		return query, domain.ErrValidation
	}
	if params.Lat != nil {
		query.Near = &domain.Point{Lat: *params.Lat, Lng: *params.Lng}
	}
	return query, nil
}

func placeInput(body gen.SavedPlaceCreateRequest) places.PlaceInput {
	return places.PlaceInput{
		ID:            idInput(body.Id),
		Name:          body.Name,
		Category:      string(body.Category),
		Geom:          pointInput(body.Geom),
		CountryCode:   domain.CountryCode(body.CountryCode),
		Address:       mapPatch(body.Address, identity[string]).Value,
		Phone:         mapPatch(body.Phone, identity[string]).Value,
		Website:       mapPatch(body.Website, identity[string]).Value,
		GooglePlaceID: mapPatch(body.GooglePlaceId, identity[string]).Value,
		CatalogID:     mapPatch(body.CatalogId, idInput).Value,
		Memo:          mapPatch(body.Memo, identity[string]).Value,
		Tags:          optionalSlice(body.Tags),
	}
}

// placePatchInput은 이름, 분류, 위치를 거절한다. 요청에 장소의 버전이 없어 상대가 고친 값을 덮어쓸 수 있다.
func placePatchInput(body gen.SavedPlacePatchRequest) (places.PlacePatch, error) {
	if body.Name != nil || body.Category != nil || body.Geom != nil {
		return places.PlacePatch{}, domain.ErrValidation
	}
	return places.PlacePatch{
		ProfileVersion: mapPointer(body.ProfileVersion, intInput),
		Alias:          mapPatch(body.Alias, identity[string]),
		Memo:           mapPatch(body.Memo, identity[string]),
		Tags:           body.Tags,
		Cuisine:        mapPatch(body.Cuisine, identity[string]),
		CoverMediaID:   mapPatch(body.CoverMediaId, idInput),
		Hidden:         body.Hidden,
		MergeInto:      mapPointer(body.MergeInto, idInput),
	}, nil
}

func placeDetailModel(value places.Detail) gen.PlaceDetail {
	stats := value.History.Stats
	return gen.PlaceDetail{
		Dishes: mapItems(value.History.Dishes, func(dish places.DishSummary) gen.DishSummary {
			return gen.DishSummary{
				Comment:    nullableValue(dish.Comment),
				CoverUrl:   nullableValue(dish.CoverURL),
				DislikedBy: nonNil(dish.DislikedBy),
				LastPrice:  nullableValue(mapPointer(dish.LastPrice, moneyModel)),
				LikedBy:    nonNil(dish.LikedBy),
				Name:       dish.Name,
				NameKo:     nullableValue(dish.NameKo),
				Times:      int32(dish.Times),
			}
		}),
		Google: mapPointer(value.Google, googleDetailModel),
		Hotpepper: mapPointer(value.HotPepper, func(shop places.HotPepperShop) gen.HotPepperShop {
			return gen.HotPepperShop{
				Attribution:   shop.Attribution,
				Budget:        nullableValue(shop.Budget),
				BudgetAverage: nullableValue(shop.BudgetAverage),
				ClosedDays:    nullableValue(shop.ClosedDays),
				OpeningHours:  nullableValue(shop.OpeningHours),
				Url:           shop.URL,
			}
		}),
		Media: mapItems(value.History.Media, mediaItemModel),
		Place: savedPlaceModel(value.Place),
		Stats: gen.PlaceStats{
			AverageMinorJpy:   nullableValue(stats.AverageJPY),
			DaysSince:         nullableInt(stats.DaysSince),
			LastTotal:         nullableValue(mapPointer(stats.LastTotal, moneyModel)),
			LastVisitedOn:     nullableDate(stats.LastVisitedOn),
			PerPersonMinorJpy: nullableValue(stats.PerPersonJPY),
			SpentMinorJpy:     stats.SpentJPY,
			Stars: mapItems(stats.Stars, func(stars places.PersonStars) gen.PersonStars {
				return gen.PersonStars{UserSub: stars.UserSub, Average: nullableValue(stars.Average), Again: nullableInt(stars.Again)}
			}),
			VisitCount: int32(stats.VisitCount),
		},
		Transactions: mapItems(value.Transactions, transactionModel),
		Visits:       mapItems(value.History.Visits, visitModel),
		Wish:         nullableValue(mapPointer(value.History.Wish, wishModel)),
	}
}

func googleDetailModel(value ports.GooglePlace) gen.GooglePlaceDetail {
	model := gen.GooglePlaceDetail{
		OpeningHours: []string{},
		Phone:        nullableValue(value.Phone),
		Photos: mapItems(value.Photos, func(photo ports.GooglePhoto) gen.GooglePlacePhoto {
			return gen.GooglePlacePhoto{
				Authors: mapItems(photo.Authors, func(author ports.GooglePhotoAuthor) gen.GooglePhotoAuthor {
					return gen.GooglePhotoAuthor{Name: author.Name, Uri: nullableValue(author.URL)}
				}),
				HeightPx: nullableInt(positive(photo.HeightPx)),
				Url:      photo.URL,
				WidthPx:  nullableInt(positive(photo.WidthPx)),
			}
		}),
		Rating:          nullableValue(value.Rating),
		UserRatingCount: nullableInt(value.UserRatingCount),
		WebsiteUri:      nullableValue(value.WebsiteURL),
	}
	if value.MapsURL != nil {
		model.GoogleMapsUri = *value.MapsURL
	}
	// 이번 주의 영업시간에는 공휴일이 반영되어 있으므로 먼저 쓴다.
	for _, hours := range []*ports.GoogleHours{value.RegularHours, value.CurrentHours} {
		if hours == nil {
			continue
		}
		if hours.OpenNow != nil {
			model.OpenNow = nullableValue(hours.OpenNow)
		}
		if len(hours.WeekdayDescriptions) > 0 {
			model.OpeningHours = hours.WeekdayDescriptions
		}
	}
	return model
}

func positive(value int) *int {
	if value <= 0 {
		return nil
	}
	return &value
}

func resolveInput(body gen.PlaceResolveRequest) places.ResolveInput {
	return places.ResolveInput{
		Text:          mapPatch(body.Text, identity[string]).Value,
		URL:           mapPatch(body.Url, identity[string]).Value,
		ImageUploadID: mapPointer(body.ImageUploadId, idInput),
		Country:       (*domain.CountryCode)(body.Country),
		Near:          mapPatch(body.Near, pointInput).Value,
	}
}

func placeCandidateModel(value places.Candidate) gen.PlaceCandidate {
	return gen.PlaceCandidate{
		Address:       nullableValue(value.Address),
		CatalogId:     nullableID(value.CatalogID),
		Category:      nullableValue((*gen.PlaceCategory)(value.Category)),
		Confidence:    value.Confidence,
		Geom:          nullablePoint(value.Geom),
		GooglePlaceId: nullableValue(value.GooglePlaceID),
		Name:          placeNameModel(value.Name),
		SourceText:    nullableValue(value.SourceText),
	}
}

func visitModel(value places.Visit) gen.Visit {
	return gen.Visit{
		AreaCode:   nullableValue(value.AreaCode),
		ArrivedAt:  value.ArrivedAt,
		Candidates: mapItems(value.Candidates, placeCandidateModel),
		CardId:     nullableID(value.CardID),
		Confidence: nullableValue(value.Confidence),
		DayId:      nullableID(value.DayID),
		Dishes:     mapItems(value.Dishes, dishModel),
		Geom:       nullablePoint(value.Geom),
		Id:         idModel(value.ID),
		LeftAt:     nullableValue(value.LeftAt),
		MediaCount: int32(value.MediaCount),
		Note:       nullableValue(value.Note),
		PlaceId:    nullableID(value.PlaceID),
		PlaceName:  value.PlaceName,
		Ratings: mapItems(value.Ratings, func(rating places.Rating) gen.VisitRating {
			return gen.VisitRating{UserSub: rating.UserSub, Stars: nullableInt(rating.Stars), Again: nullableInt(rating.Again), Comment: nullableValue(rating.Comment)}
		}),
		Source:        gen.VisitSource(value.Source),
		SpentMinorJpy: nullableValue(value.SpentJPY),
		State:         gen.VisitState(value.State),
		Timezone:      value.Timezone,
		TripId:        nullableID(value.TripID),
		Version:       int32(value.Version),
		VisitedOn:     dateModel(value.VisitedOn),
		Visitors:      nonNil(value.Visitors),
	}
}

func visitQueryInput(params gen.ListVisitsParams) places.VisitQuery {
	return places.VisitQuery{PageRequest: pageRequest(params.Cursor, params.Limit), State: (*places.VisitState)(params.State), PlaceID: mapPointer(params.Place, idInput),
		TripID: mapPointer(params.Trip, idInput), From: mapPointer(params.From, dateInput), To: mapPointer(params.To, dateInput)}
}

func placeVisitInput(body gen.VisitCreateRequest) places.VisitInput {
	return places.VisitInput{
		ID:            idInput(body.Id),
		Source:        places.VisitSource(body.Source),
		State:         (*places.VisitState)(body.State),
		PlaceID:       mapPatch(body.PlaceId, idInput).Value,
		GooglePlaceID: mapPatch(body.GooglePlaceId, identity[string]).Value,
		PlaceName:     body.PlaceName,
		ArrivedAt:     body.ArrivedAt,
		LeftAt:        mapPatch(body.LeftAt, identity[time.Time]).Value,
		Timezone:      body.Timezone,
		Geom:          mapPatch(body.Geom, pointInput).Value,
		TripID:        mapPatch(body.TripId, idInput).Value,
		CardID:        mapPatch(body.CardId, idInput).Value,
		Confidence:    mapPatch(body.Confidence, identity[float64]).Value,
		PhotoCount:    mapPatch(body.PhotoCount, intInput).Value,
		Visitors:      optionalSlice(body.Visitors),
		Note:          mapPatch(body.Note, identity[string]).Value,
		DedupKey:      mapPatch(body.DedupKey, identity[string]).Value,
	}
}

func visitPatchInput(body gen.VisitPatchRequest) places.VisitPatch {
	return places.VisitPatch{
		Version:   int(body.Version),
		PlaceID:   mapPatch(body.PlaceId, idInput),
		State:     (*places.VisitState)(body.State),
		ArrivedAt: body.ArrivedAt,
		LeftAt:    mapPatch(body.LeftAt, identity[time.Time]),
		TripID:    mapPatch(body.TripId, idInput),
		Visitors:  body.Visitors,
		Note:      mapPatch(body.Note, identity[string]),
	}
}

func dishModel(value places.Dish) gen.VisitDish {
	return gen.VisitDish{
		Comment:       nullableValue(value.Comment),
		DislikedBy:    nonNil(value.DislikedBy),
		Id:            idModel(value.ID),
		LikedBy:       nonNil(value.LikedBy),
		MediaId:       nullableID(value.MediaID),
		Name:          value.Name,
		NameKo:        nullableValue(value.NameKo),
		Price:         nullableValue(mapPointer(value.Price, moneyModel)),
		ReceiptItemId: nullableID(value.ReceiptItemID),
		Version:       int32(value.Version),
		VisitId:       idModel(value.VisitID),
	}
}

func dishInput(body gen.VisitDishInput) (places.DishInput, error) {
	input := places.DishInput{ID: idInput(body.Id), Name: body.Name, NameKo: mapPatch(body.NameKo, identity[string]).Value,
		ReceiptItemID: mapPatch(body.ReceiptItemId, idInput).Value, MediaID: mapPatch(body.MediaId, idInput).Value}
	if price, err := body.Price.Get(); err == nil {
		value, err := moneyInput(price)
		if err != nil {
			return input, err
		}
		input.Price = &value
	}
	return input, nil
}

func dishPatchInput(body gen.VisitDishPatchRequest) places.DishPatch {
	return places.DishPatch{
		Version: int(body.Version),
		Name:    body.Name,
		NameKo:  mapPatch(body.NameKo, identity[string]),
		Verdict: mapPatch(body.Verdict, intInput),
		Comment: mapPatch(body.Comment, identity[string]),
		MediaID: mapPatch(body.MediaId, idInput),
	}
}

func wishModel(value places.Wish) gen.WishPlace {
	return gen.WishPlace{
		AddedBy:      value.AddedBy,
		ArchivedAt:   nullableValue(value.ArchivedAt),
		CreatedAt:    value.CreatedAt,
		Id:           idModel(value.ID),
		LikedBy:      nonNil(value.LikedBy),
		NotifyNearby: value.NotifyNearby,
		PlaceId:      idModel(value.PlaceID),
		Reason:       nullableValue(value.Reason),
		SourceUrl:    nullableValue(value.SourceURL),
		Tags:         nonNil(value.Tags),
		TripId:       nullableID(value.TripID),
		Version:      int32(value.Version),
	}
}

func zoneModel(value places.Zone) gen.PrivateZone {
	return gen.PrivateZone{Geom: pointModel(value.Geom), Id: idModel(value.ID), Label: value.Label, RadiusM: int32(value.RadiusM), Version: int32(value.Version)}
}
