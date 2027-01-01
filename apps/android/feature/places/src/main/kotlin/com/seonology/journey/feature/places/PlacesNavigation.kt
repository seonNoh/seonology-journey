package com.seonology.journey.feature.places

import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.navigation3.runtime.EntryProviderScope
import androidx.navigation3.runtime.NavKey

/** `:app`이 넘기는 화면 이동과 다른 모듈의 기능 */
class PlacesNavigation(
    /** 장소의 화면을 연다. 주소는 `PlacesKeys.kt`에 있다. */
    val navigate: (NavKey) -> Unit,
    val back: () -> Unit,
    /** 여행의 일정을 연다(`:feature:trips`의 `TripPlanKey`). */
    val openTrip: (tripId: String) -> Unit,
    /** 거래 상세를 연다(`:feature:ledger`의 `TransactionKey`). */
    val openTransaction: (id: String) -> Unit,
    /** 확인함(`:feature:today`) */
    val openReview: () -> Unit,
    /** 지도. `:app`은 `map/PlacesMap.kt`의 `PlacesMap`을, 시험은 빈 칸을 넘긴다. 다른 화면은 이 값으로만 지도를 그린다. */
    val map: PlacesMapContent,
)

/**
 * 화면 묶음 하나. 폴더(`nearby/`, `list/`, …)마다 `fun EntryProviderScope<NavKey>.nearbyEntries(nav: PlacesNavigation)` 모양으로 만든다.
 * 함수 안에서 `entry<NearbyPlacesKey> { … }`를 부른다.
 */
typealias PlacesEntries = EntryProviderScope<NavKey>.(PlacesNavigation) -> Unit

/** 장소의 화면을 모두 넣는다. 화면을 더하거나 뺄 때 이 파일을 고치지 않도록 묶음을 `:app`이 넘긴다. */
fun EntryProviderScope<NavKey>.placesEntries(nav: PlacesNavigation, screens: List<PlacesEntries>) = screens.forEach { it(nav) }

/** 지도의 핀. [kind]에 따라 색과 모양이 다르다. */
data class PlacePin(val id: String, val title: String, val lat: Double, val lng: Double, val kind: Kind) {
    /** [GOOGLE]은 Google 지도 위에만 표시할 수 있다. [MARK]는 길게 눌러 찍은 위치이다. */
    enum class Kind { VISITED, WISHED, NEW, GOOGLE, MARK }
}

/** 지도에 그리는 원. 기록 제외 구역에 쓴다. */
data class MapCircle(val id: String, val lat: Double, val lng: Double, val radiusM: Int)

/** 지도에 그릴 내용. [me]는 현재 위치이며 저장하지 않는다. */
data class PlacesMapState(
    val pins: List<PlacePin> = emptyList(),
    val circles: List<MapCircle> = emptyList(),
    val selectedId: String? = null,
    val me: Pair<Double, Double>? = null,
)

/**
 * 지도의 모양. 구현은 `map/PlacesMap.kt`에 둔다.
 * 지도 키가 없거나 인터넷이 없으면 구현이 안내를 대신 보여 준다. [onLongPress]가 null이면 길게 눌러도 반응하지 않는다.
 */
fun interface PlacesMapContent {
    @Composable
    fun Content(state: PlacesMapState, onSelect: (id: String) -> Unit, onLongPress: ((lat: Double, lng: Double) -> Unit)?, modifier: Modifier)
}
