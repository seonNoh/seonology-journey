package http

import (
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/adapters/inbound/http/gen"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/application/discover"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain"
	"git.seonology.com/seonology/seonology-journey/apps/server/internal/domain/place"
)

func nearbyInput(body gen.NearbyRequest) discover.NearbyInput {
	in := discover.NearbyInput{At: domain.Point(body.Location), Mode: discover.Mode(body.Mode),
		MaxMinutes: mapPointer(body.MaxMinutes, intInput), Mood: (*place.Mood)(body.Mood), Limit: mapPointer(body.Limit, intInput)}
	if body.Categories != nil {
		in.Categories = mapItems(*body.Categories, func(category gen.PlaceCategory) string { return string(category) })
	}
	return in
}

func nearbyModel(value discover.NearbyResult) gen.NearbyResult {
	result := gen.NearbyResult{
		Revisit: mapItems(value.Revisit, recommendationModel),
		Wished:  mapItems(value.Wished, recommendationModel),
		New:     mapItems(value.New, recommendationModel),
		Google:  []gen.GooglePlace{},
		Weather: nullableValue(mapPointer(value.Weather, areaWeatherModel)),
	}
	for _, item := range value.Google {
		// 좌표나 지도 주소가 없으면 화면에 표시할 수 없다.
		if item.Geom == nil || item.MapsURL == nil {
			continue
		}
		model := gen.GooglePlace{PlaceId: item.ID, Name: item.Name, Address: nullableValue(item.Address), Geom: gen.Coordinates(*item.Geom),
			MapsUrl: *item.MapsURL, Rating: nullableValue(item.Rating), UserRatings: nullableInt(item.UserRatingCount)}
		if item.CurrentHours != nil {
			model.OpenNow = nullableValue(item.CurrentHours.OpenNow)
		}
		result.Google = append(result.Google, model)
	}
	return result
}

func recommendationModel(value discover.Recommendation) gen.PlaceRecommendation {
	return gen.PlaceRecommendation{Id: idModel(value.ID), Place: savedPlaceModel(value.Place), Score: value.Score,
		Reasons: mapItems(value.Reasons, reasonModel), Minutes: nullableInt(value.Minutes), OpenUntil: nullableValue(value.OpenUntil)}
}

func reasonModel(value place.Reason) gen.RecommendReason {
	params := value.Params
	if params == nil {
		params = map[string]string{}
	}
	return gen.RecommendReason{Code: gen.RecommendReasonCode(value.Code), Params: params}
}

func areaWeatherModel(value discover.Weather) gen.AreaWeather {
	return gen.AreaWeather{AreaCode: value.AreaCode, Date: dateModel(value.On), Code: nullableInt(value.Code), TempMax: nullableValue(value.TempMax),
		TempMin: nullableValue(value.TempMin), RainMm: nullableValue(value.RainMM), RainProb: nullableInt(value.RainProb), SnowCm: nullableValue(value.SnowCM)}
}

func weekendModel(value discover.WeekendPlan) gen.WeekendPlan {
	excluded := mapItems(value.Excluded, func(area discover.ExcludedArea) gen.ExcludedArea {
		return gen.ExcludedArea{AreaCode: area.AreaCode, Name: area.Name, NameKo: nullableValue(area.NameKo),
			Reason: gen.ExcludedAreaReason(area.Reason), SnowCm: nullableValue(area.SnowCM)}
	})
	return gen.WeekendPlan{Saturday: dateModel(value.Saturday), OriginMinutesLimit: int32(value.MinutesLimit), ComputedAt: value.ComputedAt, Excluded: &excluded,
		Areas: mapItems(value.Areas, func(area discover.AreaRecommendation) gen.AreaRecommendation {
			return gen.AreaRecommendation{Id: idModel(area.ID), AreaCode: area.AreaCode, AreaName: placeNameModel(area.AreaName), Minutes: int32(area.Minutes),
				Visited: area.Visited, LastVisitedOn: nullableDate(area.LastVisitedOn), Weather: mapItems(area.Weather, areaWeatherModel),
				Reasons: mapItems(area.Reasons, reasonModel), Places: mapItems(area.Places, savedPlaceModel),
				EstimatedMinorJpy: nullableValue(area.EstimatedJPY), Score: area.Score}
		})}
}

func geofencePlanModel(value discover.GeofencePlan) gen.GeofencePlan {
	return gen.GeofencePlan{RefreshRadiusM: int32(value.RefreshRadiusM), ExpiresAt: value.ExpiresAt,
		Items: mapItems(value.Items, func(item discover.GeofenceItem) gen.GeofenceItem {
			return gen.GeofenceItem{Id: item.ID, Kind: gen.GeofenceItemKind(item.Kind), RefId: idModel(item.RefID), Name: item.Name, Geom: gen.Coordinates(item.Geom),
				RadiusM: int32(item.RadiusM), Transition: gen.GeofenceItemTransition(item.Transition), DwellMinutes: nullableInt(item.DwellMinutes)}
		})}
}

func visitedAreasModel(value discover.VisitedAreas) gen.VisitedAreas {
	return gen.VisitedAreas{CountryCode: gen.CountryCode(value.Country), Visited: int32(len(value.Areas)), Total: int32(value.Total), BoundariesUrl: value.BoundariesURL,
		Areas: mapItems(value.Areas, func(area discover.VisitedArea) gen.VisitedArea {
			return gen.VisitedArea{Code: area.Code, Name: placeNameModel(area.Name), Prefecture: area.Prefecture, VisitCount: int32(area.VisitCount),
				FirstOn: dateModel(area.FirstOn), LastOn: dateModel(area.LastOn), SpentMinorJpy: area.SpentJPY}
		})}
}
