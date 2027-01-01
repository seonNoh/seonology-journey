package com.seonology.journey.feature.trips

import androidx.compose.runtime.getValue
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.navigation3.runtime.EntryProviderScope
import androidx.navigation3.runtime.NavKey
import kotlinx.coroutines.flow.StateFlow
import kotlinx.serialization.Serializable

@Serializable
data object TripsKey : NavKey

@Serializable
data object CalendarKey : NavKey

/** 여행 하나에 속한 화면. [tripId]는 인터넷 없이 만든 여행의 임시 ID여도 된다. */
sealed interface TripKey : NavKey {
    val tripId: String
}

/** 여행의 일정. [cardId]를 주면 그 카드를 연 채로 시작한다. */
@Serializable
data class TripPlanKey(override val tripId: String, val cardId: String? = null) : TripKey

@Serializable
data class TripExpensesKey(override val tripId: String) : TripKey

@Serializable
data class ChecklistKey(override val tripId: String) : TripKey

@Serializable
data class NearbyKey(override val tripId: String) : TripKey

/** `:app`이 넘기는 화면 이동과 다른 모듈의 기능 */
class TripsNavigation(
    /** 화면을 연다. 뒤로 가기 목록에는 [openTripScreen]으로 넣는다. */
    val navigate: (NavKey) -> Unit,
    val back: () -> Unit,
    val openGallery: (tripId: String) -> Unit,
    /** `BuildConfig.MAPS_ENABLED`. 지도 키가 없으면 지도 대신 안내를 보여 준다. */
    val mapsEnabled: Boolean,
    /** `LocationShare.on` */
    val sharing: StateFlow<Boolean>,
    /** 켤 때는 여행의 `live_share_on`을 저장한 뒤에 부른다. */
    val onSharingChange: (tripId: String, on: Boolean) -> Unit,
    /** 여행을 열 때마다 부른다. `LocationShare.onTripSelected`에 연결해 다른 여행의 공유를 끈다. */
    val onTripSelected: (tripId: String) -> Unit,
    /** 그 여행의 지출 입력을 연다(`:feature:ledger`의 `ExpenseEntryKey`). */
    val onOpenExpenseEntry: (tripId: String) -> Unit = {},
    /** 거래 상세를 연다(`:feature:ledger`의 `TransactionKey`). */
    val onOpenTransaction: (id: String) -> Unit = {},
)

/**
 * 여행의 화면을 뒤로 가기 목록에 넣는다. 지출, 준비물, 주변은 일정 위에 하나만 두므로,
 * 화면을 여러 번 바꿔도 뒤로 가기 한 번이면 일정으로 돌아온다.
 */
fun MutableList<NavKey>.openTripScreen(key: NavKey) {
    if (key is TripKey) {
        while ((lastOrNull() as? TripKey)?.let { it !is TripPlanKey && it.tripId == key.tripId } == true) removeAt(lastIndex)
        if (key is TripPlanKey && key.cardId == null && (lastOrNull() as? TripPlanKey)?.tripId == key.tripId) return
    }
    if (lastOrNull() != key) add(key)
}

fun EntryProviderScope<NavKey>.tripsEntries(nav: TripsNavigation) {
    fun open(tripId: String, tab: TripTab) = when (tab) {
        TripTab.PLAN -> nav.navigate(TripPlanKey(tripId))
        TripTab.EXPENSES -> nav.navigate(TripExpensesKey(tripId))
        TripTab.CHECKLIST -> nav.navigate(ChecklistKey(tripId))
        TripTab.NEARBY -> nav.navigate(NearbyKey(tripId))
        TripTab.PHOTOS -> nav.openGallery(tripId)
    }
    entry<TripsKey> {
        TripsRoute(onOpenTrip = { nav.navigate(TripPlanKey(it)) }, onOpenCalendar = { nav.navigate(CalendarKey) })
    }
    entry<CalendarKey> { CalendarRoute(onBack = nav.back, onOpenTrip = { nav.navigate(TripPlanKey(it)) }) }
    entry<TripPlanKey> { key ->
        TripPlanRoute(key.tripId, key.cardId, nav.mapsEnabled, onBack = nav.back, onTab = ::open, onTripSelected = nav.onTripSelected)
    }
    entry<TripExpensesKey> { key ->
        TripExpensesRoute(
            key.tripId, onBack = nav.back, onTab = { open(key.tripId, it) },
            onOpenExpenseEntry = nav.onOpenExpenseEntry, onOpenTransaction = nav.onOpenTransaction,
        )
    }
    entry<ChecklistKey> { key -> ChecklistRoute(key.tripId, onBack = nav.back, onTab = { open(key.tripId, it) }) }
    entry<NearbyKey> { key ->
        val sharing by nav.sharing.collectAsStateWithLifecycle()
        NearbyRoute(
            key.tripId, nav.mapsEnabled, sharing,
            onBack = nav.back, onTab = ::open, onSharingChange = nav.onSharingChange, onTripSelected = nav.onTripSelected,
        )
    }
}
