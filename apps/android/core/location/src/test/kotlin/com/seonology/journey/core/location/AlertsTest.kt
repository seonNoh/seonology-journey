package com.seonology.journey.core.location

import android.app.Notification
import android.content.Context
import com.seonology.journey.api.model.HereContext
import com.seonology.journey.api.poly.ContextAlertData
import com.seonology.journey.core.location.Fixtures.Companion.cardJson
import com.seonology.journey.core.network.ApiJson
import kotlinx.coroutines.runBlocking
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import java.time.Instant
import java.util.TimeZone

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36], qualifiers = "ko")
class AlertsTest {
    private val f = Fixtures()
    private val zone = TimeZone.getDefault()
    private var answer: String? = null
    private val source = HereSource { _, _ -> answer?.let { ApiJson.decodeFromString<HereContext>(it) } }
    private val point = GeoPoint(35.0, 135.0)

    @Before
    fun tokyo() = TimeZone.setDefault(TimeZone.getTimeZone("Asia/Tokyo"))

    @After
    fun close() {
        TimeZone.setDefault(zone)
        f.db.close()
    }

    private fun departure() = DepartureAlert(f.context, f.ongoing, f.db.planCards(), f.preferences, { f.here }, source, f.notifier) { f.now }
    private fun nearby() = NearbyAlert(f.context, f.ongoing, f.db.planCards(), f.preferences, source, f.notifier) { f.now }
    private fun titles() = f.notifications().map { it.extras.getCharSequence(Notification.EXTRA_TITLE).toString() }
    private fun bodies() = f.notifications().map { it.extras.getCharSequence(Notification.EXTRA_TEXT).toString() }

    @Test
    fun `출발 알림은 같은 일정과 시각에 한 번만 나오고, 시각이 바뀌면 다시 나온다`() = runBlocking {
        f.trip()
        f.card("공항행", "transit", day = "day-1", start = "2027-01-10T02:00:00Z")
        assertTrue(departure().check())
        assertEquals(listOf("출발 11:00 · 공항선 · 승강장 3"), bodies())
        assertFalse(departure().check())

        f.card("공항행", "transit", day = "day-1", start = "2027-01-10T02:20:00Z") // 20분 지연
        assertTrue(departure().check())
        assertEquals(listOf("출발 11:20 · 공항선 · 승강장 3"), bodies())
    }

    @Test
    fun `1_15_1이 이미 알린 일정은 업데이트한 뒤 다시 알리지 않는다`() = runBlocking {
        f.trip()
        f.card("공항행", "transit", day = "day-1", start = "2027-01-10T02:00:00Z")
        f.context.getSharedPreferences("journey_departure", Context.MODE_PRIVATE).edit().putBoolean("공항행@2027-01-10T02:00:00Z", true).commit()
        assertFalse(departure().check())
    }

    @Test
    fun `앞의 일정을 알린 뒤에는 같은 시간대의 다음 일정을 알린다`() = runBlocking {
        f.trip()
        f.card("공항행", "transit", day = "day-1", start = "2027-01-10T02:00:00Z")
        f.card("공연", "schedule", day = "day-1", start = "2027-01-10T02:10:00Z", more = ""","booking_ref":"R-1"""")
        f.card("끝난 버스", "transit", day = "day-1", status = "completed", start = "2027-01-10T01:50:00Z")
        assertTrue(departure().check())
        assertTrue(departure().check())
        assertEquals(setOf("공항행", "공연"), titles().toSet())
        assertFalse(departure().check())
    }

    @Test
    fun `알림 권한이 없으면 기록하지 않고 허용한 뒤에 알린다`() = runBlocking {
        f.trip()
        f.card("공항행", "transit", day = "day-1", start = "2027-01-10T02:00:00Z")
        f.allowNotifications(false)
        assertFalse(departure().check())
        f.allowNotifications(true)
        assertTrue(departure().check())
    }

    @Test
    fun `서버가 계산한 출발 시각을 앞에 붙인다`() = runBlocking {
        f.trip()
        f.card("공항행", "transit", day = "day-1", start = "2027-01-10T02:00:00Z")
        f.here = point
        answer = """{"nearby_cards":[],"next_departure":{"leave_at":"2027-01-10T01:35:00Z","card":${cardJson("공항행", "transit")}}}"""
        assertTrue(departure().check())
        assertEquals("10:35에 출발 · 출발 11:00 · 공항선 · 승강장 3", bodies().single())
    }

    @Test
    fun `출발 알림은 조용한 시간에도 나오고, 종류를 끄면 나오지 않는다`() = runBlocking {
        f.trip()
        f.card("공항행", "transit", day = "day-1", start = "2027-01-10T02:00:00Z")
        f.settings("""{"departure":false}""", "09:00", "12:00")
        assertFalse(departure().check())
        f.settings("{}", "09:00", "12:00")
        assertTrue(departure().check())
    }

    @Test
    fun `도착하면 숙소와 예약 안내를 가까운 장소보다 먼저 알린다`() = runBlocking {
        f.trip()
        answer = """{"nearby_cards":[{"card":${cardJson("시장", "visit_candidate")},"distance_m":120}],"reservation_briefing":{"voucher_media_ids":[],
            "card":${cardJson("숙소", "lodging", more = ""","booking_ref":"R-77","place_name_local":"テスト旅館"""")}}}"""
        assertTrue(nearby().arrived(listOf("시장"), point))
        assertEquals("숙소", titles().single())
        assertEquals("テスト旅館\n예약 번호 R-77", bodies().single())

        // 같은 숙소는 그날 다시 알리지 않고 다음 후보로 넘어간다.
        assertTrue(nearby().arrived(listOf("시장"), point))
        assertEquals(setOf("숙소", "근처: 시장"), titles().toSet())
        assertFalse(nearby().arrived(listOf("시장"), point))
    }

    @Test
    fun `서버에 연결되지 않으면 도착한 지오펜스의 저장된 일정으로 알리고, 다음 날 다시 알린다`() = runBlocking {
        f.trip()
        f.card("시장", more = ""","notes":"메모"""")
        assertTrue(nearby().arrived(listOf("없는 일정", "시장"), null))
        assertEquals("근처: 시장", titles().single())
        assertEquals("메모", bodies().single())
        assertFalse(nearby().arrived(listOf("시장"), null))
        f.now = Instant.parse("2027-01-11T01:00:00Z")
        assertTrue(nearby().arrived(listOf("시장"), null))
    }

    @Test
    fun `조용한 시간이거나 근처 알림을 끄면 알리지 않는다`() = runBlocking {
        f.trip()
        f.card("시장")
        f.settings(from = "09:00", to = "12:00")
        assertFalse(nearby().arrived(listOf("시장"), null))
        f.settings("""{"nearby":false}""")
        assertFalse(nearby().arrived(listOf("시장"), null))
        f.settings()
        assertTrue(nearby().arrived(listOf("시장"), null))
    }

    @Test
    fun `실시간 연결로 온 현장 알림을 같은 번호로 표시한다`() = runBlocking {
        val alerts = RealtimeAlerts(f.context, f.preferences, f.notifier) { f.now }
        val near = ApiJson.decodeFromString<com.seonology.journey.api.model.NearbyCard>("""{"card":${cardJson("시장", "visit_candidate")},"distance_m":120.4}""")
        assertTrue(alerts.show(ContextAlertData.Nearby(near)))
        assertTrue(alerts.show(ContextAlertData.Nearby(near)))
        assertEquals(listOf("근처: 시장"), titles())
        assertEquals(listOf("120m"), bodies())
    }
}
