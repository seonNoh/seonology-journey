package com.seonology.journey.feature.places.list

import com.seonology.journey.api.model.CountryCode
import com.seonology.journey.core.database.VisitSpent
import com.seonology.journey.core.network.ApiFailure
import com.seonology.journey.feature.places.PlaceFixtures
import com.seonology.journey.feature.places.detail.GoogleInfo
import com.seonology.journey.feature.places.detail.HotPepperInfo
import com.seonology.journey.feature.places.detail.OnlineInfo
import com.seonology.journey.feature.places.detail.OutsideInfo
import com.seonology.journey.feature.places.detail.PlaceDetailState
import com.seonology.journey.feature.places.detail.PlaceFigures
import com.seonology.journey.feature.places.rating.VisitRatingState
import com.seonology.journey.feature.places.visited.AreaBook
import com.seonology.journey.feature.places.visited.AreaMap
import com.seonology.journey.feature.places.visited.VisitedAreasState
import com.seonology.journey.feature.places.visited.topology
import com.seonology.journey.feature.places.zones.PrivateZonesState

/** 화면 시험과 화면 비교가 함께 쓰는 상태 */
internal class PlaceSamples(japanese: Boolean = false) {
    private val fixtures = PlaceFixtures(japanese)

    val list = PlacesListState(listOf(fixtures.cafe, fixtures.ramen), listOf(fixtures.cafe, fixtures.onsen))

    val detail = PlaceDetailState(
        place = fixtures.savedPlace(fixtures.cafe), alias = fixtures.cafe.alias, memo = fixtures.t("창가 자리가 조용함", "窓側の席が静か"), me = "a", wish = decode(fixtures.wish.payload),
        figures = PlaceFigures.of(listOf(fixtures.visit), listOf(fixtures.latte, fixtures.cake), listOf(VisitSpent("v1", 1_320)), "a"),
        online = OnlineInfo(
            outside = OutsideInfo(
                HotPepperInfo(budgetAverage = "1,500円", closedDays = "月曜日", url = "https://example.com/hotpepper"),
                GoogleInfo(rating = 4.2, userRatingCount = 120, openNow = true, googleMapsUri = "https://maps.google.com/?cid=1"),
            ),
        ),
    )
    val offlineDetail = detail.copy(online = null, failure = ApiFailure.Offline)

    val rating = VisitRatingState(
        decode(fixtures.visit.payload), fixtures.cafe, listOfNotNull(decode(fixtures.latte.payload), decode(fixtures.cake.payload)), "a",
    )

    /** 지도의 오른쪽 땅은 소속이 정해지지 않은 12000이다. */
    val areas = VisitedAreasState(
        CountryCode.JP, "01", AreaBook.merge(CountryCode.JP, fixtures.areas(), emptyList()), 1_892, 1_607_000_000_000, AreaMap.parse(topology(right = "12000")),
        visited = listOf(fixtures.cafe, fixtures.ramen), wished = listOf(fixtures.onsen),
    )

    val zones = PrivateZonesState(listOf(fixtures.zone))
}
