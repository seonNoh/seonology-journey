package com.seonology.journey

import androidx.compose.runtime.mutableStateOf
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
import com.seonology.journey.feature.media.UploadsKey
import com.seonology.journey.feature.places.NearbyPlacesKey
import com.seonology.journey.feature.places.PlaceKey
import com.seonology.journey.feature.places.PlacesKey
import com.seonology.journey.feature.places.WeekendKey
import com.seonology.journey.feature.settings.SettingsKey
import com.seonology.journey.feature.today.TodayKey
import com.seonology.journey.feature.today.review.ReviewKey
import com.seonology.journey.feature.trips.NearbyKey
import com.seonology.journey.feature.trips.TripExpensesKey
import com.seonology.journey.feature.trips.TripPlanKey
import com.seonology.journey.feature.trips.TripsKey
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class AppNavigationTest {
    private val nav = AppNavigation(mutableStateOf(AppTab.TODAY), AppTab.entries.associateWith { mutableListOf(it.root) })
    private fun keys(tab: AppTab) = nav.stacks.getValue(tab).toList()

    @Test
    fun `4단계의 메뉴는 오늘, 여행, 사진, 장소, 가계부, 설정 여섯 개이다`() =
        assertEquals(listOf(TodayKey, TripsKey, GalleryKey(), PlacesKey, LedgerKey, SettingsKey), AppTab.entries.map { it.root })

    @Test
    fun `메뉴를 바꿨다가 돌아와도 보던 화면이 남고 다시 누르면 첫 화면으로 간다`() {
        nav.select(AppTab.TRIPS)
        nav.navigate(TripPlanKey("t"))
        nav.select(AppTab.SETTINGS)
        nav.select(AppTab.TRIPS)
        assertEquals(TripPlanKey("t"), nav.top)
        nav.select(AppTab.TRIPS)
        assertEquals(TripsKey, nav.top)
    }

    @Test
    fun `뒤로 가면 메뉴의 첫 화면을 거쳐 오늘로 돌아간다`() {
        nav.select(AppTab.PHOTOS)
        nav.navigate(GalleryKey("t"))
        nav.back()
        assertEquals(GalleryKey(), nav.top)
        nav.back()
        assertEquals(AppTab.TODAY, nav.tab)
        nav.back()
        assertEquals(TodayKey, nav.top)
    }

    @Test
    fun `알림으로 연 일정은 여행 목록 위에 놓는다`() {
        nav.navigate(CaptureKey())
        nav.open(NotificationTarget(NotificationTarget.TAB_SCHEDULE, "t", "c"), null)
        assertEquals(AppTab.TRIPS, nav.tab)
        assertEquals(listOf(TripsKey, TripPlanKey("t", "c")), keys(AppTab.TRIPS))
        assertEquals("촬영 화면은 닫는다", listOf(TodayKey), keys(AppTab.TODAY))
    }

    @Test
    fun `근처 알림은 일정을 거쳐 여행 목록으로 돌아간다`() {
        nav.select(AppTab.TRIPS)
        nav.navigate(TripPlanKey("old"))
        nav.navigate(TripExpensesKey("old"))
        nav.open(NotificationTarget(NotificationTarget.TAB_NEARBY, "t", "c"), null)
        assertEquals(listOf(TripsKey, TripPlanKey("t"), NearbyKey("t")), keys(AppTab.TRIPS))
    }

    @Test
    fun `1_15_1이 만든 알림에는 여행이 없어 보고 있던 여행을 연다`() {
        nav.open(NotificationTarget(NotificationTarget.TAB_NEARBY), "active")
        assertEquals(NearbyKey("active"), nav.top)
        nav.open(NotificationTarget(NotificationTarget.TAB_NEARBY), null)
        assertEquals("여행이 없으면 목록을 연다", TripsKey, nav.top)
        nav.open(NotificationTarget("gallery"), null)
        assertEquals(GalleryKey(), nav.top)
        nav.open(NotificationTarget("settings"), null)
        assertEquals(SettingsKey, nav.top)
    }

    @Test
    fun `바로가기는 촬영과 지출 입력을 오늘 위에 놓는다`() {
        nav.select(AppTab.TRIPS)
        nav.open(AppShortcut.RECEIPT, null)
        assertEquals(listOf(TodayKey, ReceiptCaptureKey()), keys(AppTab.TODAY))
        assertEquals(true, nav.top.fullScreen)
        nav.open(AppShortcut.EXPENSE, null)
        assertEquals("앞의 촬영 화면은 닫는다", listOf(TodayKey, ExpenseEntryKey()), keys(AppTab.TODAY))
        nav.back()
        assertEquals("잠긴 가계부를 거치지 않는다", TodayKey, nav.top)
    }

    @Test
    fun `바로가기로 근처와 오늘 일정을 연다`() {
        nav.open(AppShortcut.NEARBY, "active")
        assertEquals(listOf(TripsKey, TripPlanKey("active"), NearbyKey("active")), keys(AppTab.TRIPS))
        nav.open(AppShortcut.NEARBY, null)
        assertEquals("여행이 없으면 지금 주변을 연다", listOf(PlacesKey, NearbyPlacesKey), keys(AppTab.PLACES))
        assertEquals(AppTab.PLACES, nav.tab)
        nav.open(AppShortcut.TODAY, null)
        assertEquals(TodayKey, nav.top)
    }

    @Test
    fun `확인할 것과 가계부 알림은 그 화면을 연다`() {
        nav.open(NotificationTarget(NotificationTarget.TAB_REVIEW), null)
        assertEquals(listOf(TodayKey, ReviewKey), keys(AppTab.TODAY))
        nav.open(NotificationTarget(NotificationTarget.TAB_LEDGER), null)
        assertEquals(LedgerKey, nav.top)
    }

    @Test
    fun `장소와 주말 알림은 장소의 첫 화면 위에 놓는다`() {
        nav.open(NotificationTarget(NotificationTarget.TAB_PLACES, placeId = "p"), null)
        assertEquals(AppTab.PLACES, nav.tab)
        assertEquals(listOf(PlacesKey, PlaceKey("p")), keys(AppTab.PLACES))
        nav.open(NotificationTarget(NotificationTarget.TAB_WEEKEND), "active")
        assertEquals(listOf(PlacesKey, WeekendKey), keys(AppTab.PLACES))
        nav.open(NotificationTarget(NotificationTarget.TAB_PLACES), null)
        assertEquals("장소가 없으면 첫 화면을 연다", PlacesKey, nav.top)
    }

    @Test
    fun `사진은 화면이 가리키는 여행에 넣는다`() {
        assertNull(nav.tripId)
        nav.navigate(TripPlanKey("t"))
        assertEquals("t", nav.tripId)
        nav.navigate(GalleryKey("t2"))
        assertEquals("t2", nav.tripId)
    }

    @Test
    fun `여행의 앨범과 사진 지도와 정리할 사진에서도 그 여행을 가리킨다`() {
        for (key in listOf(AlbumsKey("t"), MediaMapKey("t"), CleanupKey("t"))) {
            nav.navigate(key)
            assertEquals("t", nav.tripId)
            nav.back()
        }
        nav.navigate(GalleryKey("t"))
        nav.navigate(MediaViewerKey("m", "other"))
        assertEquals("크게 보기에서는 연 화면의 여행을 따른다", "t", nav.tripId)
        nav.back()
        nav.navigate(UploadsKey)
        assertNull(nav.tripId)
    }

    @Test
    fun `크게 보기는 메뉴를 숨기고 알림으로 다른 화면을 열어도 남는다`() {
        nav.select(AppTab.PHOTOS)
        nav.navigate(MediaViewerKey("m"))
        assertTrue(nav.top.fullScreen)
        nav.navigate(CaptureKey())
        nav.open(NotificationTarget(NotificationTarget.TAB_REVIEW), null)
        assertEquals("촬영 화면만 닫는다", listOf(GalleryKey(), MediaViewerKey("m")), keys(AppTab.PHOTOS))
    }
}
