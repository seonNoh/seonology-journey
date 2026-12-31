package com.seonology.journey

import androidx.annotation.DrawableRes
import androidx.annotation.StringRes
import androidx.compose.runtime.MutableState
import androidx.navigation3.runtime.NavKey
import com.seonology.journey.core.designsystem.JourneyIcons
import com.seonology.journey.core.notify.NotificationTarget
import com.seonology.journey.feature.media.CaptureKey
import com.seonology.journey.feature.media.GalleryKey
import com.seonology.journey.feature.settings.SettingsKey
import com.seonology.journey.feature.today.TodayKey
import com.seonology.journey.feature.trips.NearbyKey
import com.seonology.journey.feature.trips.TripKey
import com.seonology.journey.feature.trips.TripPlanKey
import com.seonology.journey.feature.trips.TripsKey
import com.seonology.journey.feature.trips.openTripScreen
import com.seonology.journey.core.designsystem.R as Design

/** 메뉴와 첫 화면. 장소, 가계부, 가계 현황은 해당 단계에서 추가한다. */
enum class AppTab(val root: NavKey, @param:StringRes val label: Int, @param:DrawableRes val icon: Int) {
    TODAY(TodayKey, Design.string.nav_today, JourneyIcons.Today),
    TRIPS(TripsKey, Design.string.nav_trips, JourneyIcons.Trips),
    PHOTOS(GalleryKey(), Design.string.nav_photos, JourneyIcons.Photos),
    SETTINGS(SettingsKey, Design.string.nav_settings, JourneyIcons.Settings),
}

/** 메뉴마다 이동 기록을 따로 둔다. 메뉴를 바꿨다가 돌아와도 보던 화면이 그대로 있다. */
class AppNavigation(private val current: MutableState<AppTab>, val stacks: Map<AppTab, MutableList<NavKey>>) {
    val tab: AppTab get() = current.value
    private val stack: MutableList<NavKey> get() = stacks.getValue(tab)

    /** 지금 보이는 화면 */
    val top: NavKey get() = stack.last()

    /** 화면이 가리키는 여행. 촬영하거나 올린 사진을 이 여행에 넣는다. */
    val tripId: String? get() = when (val key = top) {
        is TripKey -> key.tripId
        is GalleryKey -> key.tripId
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

    /** 알림으로 들어온 화면. 뒤로 가면 그 메뉴의 첫 화면이 나오도록 위의 화면을 함께 넣는다. [active]는 알림에 여행이 없을 때 쓴다. */
    fun open(target: NotificationTarget, active: String?) {
        stacks.values.forEach { keys -> keys.removeAll { it is CaptureKey } }
        val trip = target.tripId ?: active
        when (target.tab) {
            NotificationTarget.TAB_NEARBY -> show(AppTab.TRIPS, listOfNotNull(trip?.let(::TripPlanKey), trip?.let(::NearbyKey)))
            NotificationTarget.TAB_SCHEDULE -> show(AppTab.TRIPS, listOfNotNull(trip?.let { TripPlanKey(it, target.cardId) }))
            TAB_GALLERY -> show(AppTab.PHOTOS, emptyList())
            TAB_SETTINGS -> show(AppTab.SETTINGS, emptyList())
        }
    }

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
