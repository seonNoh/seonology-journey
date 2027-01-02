package com.seonology.journey

import androidx.annotation.DrawableRes
import androidx.annotation.StringRes
import androidx.compose.runtime.MutableState
import androidx.navigation3.runtime.NavKey
import com.seonology.journey.core.designsystem.JourneyIcons
import com.seonology.journey.core.notify.NotificationTarget
import com.seonology.journey.feature.ledger.ExpenseEntryKey
import com.seonology.journey.feature.ledger.LedgerKey
import com.seonology.journey.feature.ledger.ReceiptCaptureKey
import com.seonology.journey.feature.media.AlbumsKey
import com.seonology.journey.feature.media.CaptureKey
import com.seonology.journey.feature.media.CleanupKey
import com.seonology.journey.feature.media.GalleryKey
import com.seonology.journey.feature.media.MediaMapKey
import com.seonology.journey.feature.media.MediaViewerKey
import com.seonology.journey.feature.places.NearbyPlacesKey
import com.seonology.journey.feature.places.PlaceKey
import com.seonology.journey.feature.places.PlacesKey
import com.seonology.journey.feature.places.WeekendKey
import com.seonology.journey.feature.settings.SettingsKey
import com.seonology.journey.feature.today.TodayKey
import com.seonology.journey.feature.today.review.ReviewKey
import com.seonology.journey.feature.trips.NearbyKey
import com.seonology.journey.feature.trips.TripKey
import com.seonology.journey.feature.trips.TripPlanKey
import com.seonology.journey.feature.trips.TripsKey
import com.seonology.journey.feature.trips.openTripScreen
import com.seonology.journey.core.designsystem.R as Design

/** 메뉴와 첫 화면. 가계 현황은 해당 단계에서 추가한다. 600dp 미만에서는 설정을 빼고 오늘 화면의 프로필로 연다. */
enum class AppTab(val root: NavKey, @param:StringRes val label: Int, @param:DrawableRes val icon: Int) {
    TODAY(TodayKey, Design.string.nav_today, JourneyIcons.Today),
    TRIPS(TripsKey, Design.string.nav_trips, JourneyIcons.Trips),
    PHOTOS(GalleryKey(), Design.string.nav_photos, JourneyIcons.Photos),
    PLACES(PlacesKey, Design.string.nav_places, JourneyIcons.Places),
    LEDGER(LedgerKey, Design.string.nav_ledger, JourneyIcons.Ledger),
    SETTINGS(SettingsKey, Design.string.nav_settings, JourneyIcons.Settings),
}

/** 카메라를 쓰는 화면 */
private val NavKey.isCamera: Boolean get() = this is CaptureKey || this is ReceiptCaptureKey

/** 메뉴와 기록 버튼을 숨기고 화면 전체를 쓰는 화면. 촬영과 크게 보기이다. */
val NavKey.fullScreen: Boolean get() = isCamera || this is MediaViewerKey

/** 메뉴마다 이동 기록을 따로 둔다. 메뉴를 바꿨다가 돌아와도 보던 화면이 그대로 있다. */
class AppNavigation(private val current: MutableState<AppTab>, val stacks: Map<AppTab, MutableList<NavKey>>) {
    val tab: AppTab get() = current.value
    private val stack: MutableList<NavKey> get() = stacks.getValue(tab)

    /** 지금 보이는 화면 */
    val top: NavKey get() = stack.last()

    /** 화면이 가리키는 여행. 촬영하거나 올린 사진과 새로 만든 앨범을 이 여행에 넣는다. 크게 보기에서는 그 아래의 화면을 따른다. */
    val tripId: String? get() = when (val key = stack.last { it !is MediaViewerKey }) {
        is TripKey -> key.tripId
        is GalleryKey -> key.tripId
        is AlbumsKey -> key.tripId
        is MediaMapKey -> key.tripId
        is CleanupKey -> key.tripId
        else -> null
    }

    /** 보고 있는 메뉴를 다시 누르면 첫 화면으로 돌아간다. */
    fun select(tab: AppTab) {
        if (tab == current.value) reset(tab) else current.value = tab
    }

    fun navigate(key: NavKey) = stack.openTripScreen(key)

    /** 메뉴의 첫 화면에서는 오늘로 돌아간다. 오늘의 첫 화면에서는 시스템이 앱을 닫는다. */
    fun back() {
        if (stack.size > 1) stack.removeAt(stack.lastIndex) else current.value = AppTab.TODAY
    }

    /** [active]는 알림이나 바로가기에 여행이 정해지지 않았을 때 쓴다. */
    fun open(target: AppTarget, active: String?) = when (target) {
        is AppTarget.Notice -> open(target.target, active)
        is AppTarget.Shortcut -> open(target.shortcut, active)
    }

    /** 촬영과 입력은 오늘 위에 놓는다. 마치고 돌아갈 때 잠긴 가계부가 나와 본인 확인을 요구하지 않는다. */
    fun open(shortcut: AppShortcut, active: String?) {
        closeCamera()
        when (shortcut) {
            AppShortcut.RECEIPT -> show(AppTab.TODAY, listOf(ReceiptCaptureKey()))
            AppShortcut.EXPENSE -> show(AppTab.TODAY, listOf(ExpenseEntryKey()))
            // 여행이 없으면 지금 주변의 장소를 보여 준다.
            AppShortcut.NEARBY -> if (active == null) show(AppTab.PLACES, listOf(NearbyPlacesKey)) else showNearby(active)
            AppShortcut.TODAY -> show(AppTab.TODAY, emptyList())
        }
    }

    /** 알림으로 들어온 화면. 뒤로 가면 그 메뉴의 첫 화면이 나오도록 위의 화면을 함께 넣는다. */
    fun open(target: NotificationTarget, active: String?) {
        closeCamera()
        val trip = target.tripId ?: active
        when (target.tab) {
            NotificationTarget.TAB_NEARBY -> showNearby(trip)
            NotificationTarget.TAB_SCHEDULE -> show(AppTab.TRIPS, listOfNotNull(trip?.let { TripPlanKey(it, target.cardId) }))
            NotificationTarget.TAB_REVIEW -> show(AppTab.TODAY, listOf(ReviewKey))
            NotificationTarget.TAB_LEDGER -> show(AppTab.LEDGER, emptyList())
            NotificationTarget.TAB_PLACES -> show(AppTab.PLACES, listOfNotNull(target.placeId?.let(::PlaceKey)))
            NotificationTarget.TAB_WEEKEND -> show(AppTab.PLACES, listOf(WeekendKey))
            TAB_GALLERY -> show(AppTab.PHOTOS, emptyList())
            TAB_SETTINGS -> show(AppTab.SETTINGS, emptyList())
        }
    }

    /** 크게 보던 사진은 그대로 둔다. */
    private fun closeCamera() = stacks.values.forEach { keys -> keys.removeAll { it.isCamera } }

    /** 여행이 없으면 여행 목록이 나온다. */
    private fun showNearby(trip: String?) = show(AppTab.TRIPS, if (trip == null) emptyList() else listOf(TripPlanKey(trip), NearbyKey(trip)))

    private fun show(tab: AppTab, keys: List<NavKey>) {
        reset(tab)
        stacks.getValue(tab).addAll(keys)
        current.value = tab
    }

    private fun reset(tab: AppTab) = stacks.getValue(tab).run { while (size > 1) removeAt(lastIndex) }

    private companion object {
        /** 1.15.1이 쓰던 값. 업데이트하기 전에 표시된 알림을 눌렀을 때도 같은 메뉴가 열린다. */
        const val TAB_GALLERY = "gallery"
        const val TAB_SETTINGS = "settings"
    }
}
