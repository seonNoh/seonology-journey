package com.seonology.journey.feature.media

import androidx.navigation3.runtime.EntryProviderScope
import androidx.navigation3.runtime.NavKey

/** `:app`이 넘기는 화면 이동과 다른 모듈의 기능 */
class MediaNavigation(
    /** 사진의 화면을 연다. 주소는 `MediaKeys.kt`에 있다. */
    val navigate: (NavKey) -> Unit,
    val back: () -> Unit,
    /** 여행의 일정을 연다(`:feature:trips`의 `TripPlanKey`). */
    val openTrip: (tripId: String) -> Unit,
    /** 사진에 연결된 장소를 연다(`:feature:places`의 `PlaceKey`). 지난 방문도 그 화면에 있다. */
    val openPlace: (placeId: String) -> Unit,
    /** 사진에 연결된 거래를 연다(`:feature:ledger`의 `TransactionKey`). 가계부 잠금은 그 화면이 처리한다. */
    val openTransaction: (id: String) -> Unit,
    /** `BuildConfig.MAPS_ENABLED`. 지도 키가 없으면 지도 대신 안내를 보여 준다. */
    val mapsEnabled: Boolean,
)

/**
 * 화면 묶음 하나. 폴더(`album/`, `map/`, `cleanup/`, …)마다 `fun EntryProviderScope<NavKey>.albumEntries(nav: MediaNavigation)` 모양으로 만든다.
 * 함수 안에서 `entry<AlbumsKey> { … }`를 부른다.
 */
typealias MediaEntries = EntryProviderScope<NavKey>.(MediaNavigation) -> Unit

/** 사진의 화면을 모두 넣는다. 화면을 더하거나 뺄 때 이 파일을 고치지 않도록 묶음을 `:app`이 넘긴다. [GalleryKey]와 [CaptureKey]는 `:app`이 직접 연결한다. */
fun EntryProviderScope<NavKey>.mediaEntries(nav: MediaNavigation, screens: List<MediaEntries>) = screens.forEach { it(nav) }
