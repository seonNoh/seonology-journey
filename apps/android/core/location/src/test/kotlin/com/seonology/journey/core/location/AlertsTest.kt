package com.seonology.journey.core.location

import android.app.Notification
import android.content.Context
import com.seonology.journey.api.model.GeofenceItem
import com.seonology.journey.api.model.HereContext
import com.seonology.journey.api.poly.ContextAlertData
import com.seonology.journey.core.location.Fixtures.Companion.cardJson
import com.seonology.journey.core.model.GeofenceKind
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
    private fun nearby() = NearbyAlert(
        f.context, f.fences, NearbyRooms(f.db.planCards(), f.db.tripDays(), f.db.places(), f.db.wishPlaces(), f.db.visits(), f.db.visitDishes()),
        f.preferences, f.notifier,
    ) { f.now }

    private suspend fun enter(vararg ids: String, at: GeoPoint? = point) = nearby().arrived(ids.toList(), at, dwelled = false)
    private suspend fun dwell(vararg ids: String, at: GeoPoint? = point) = nearby().arrived(ids.toList(), at, dwelled = true)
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
        f.card("시장")
        f.card("숙소", "lodging", day = "day-1", lat = 35.001, more = ""","booking_ref":"R-77","place_name_local":"テスト旅館"""")
        val ids = arrayOf(f.fence(GeofenceKind.TODAY, "시장"), f.fence(GeofenceKind.TODAY, "숙소", lat = 35.001))
        assertTrue(enter(*ids))
        assertEquals("숙소", titles().single())
        assertEquals("テスト旅館\n예약 번호 R-77", bodies().single())

        // 같은 숙소는 그날 다시 알리지 않고 다음 후보로 넘어간다.
        assertTrue(enter(*ids))
        assertEquals(setOf("숙소", "근처: 시장"), titles().toSet())
        assertFalse(enter(*ids))
    }

    @Test
    fun `같은 일정은 하루에 한 번만 알리고 다음 날 다시 알린다`() = runBlocking {
        f.trip()
        f.card("시장", more = ""","notes":"메모"""")
        val market = f.fence(GeofenceKind.TODAY, "시장")
        assertTrue(enter("today:없는 일정", market, at = null))
        assertEquals("근처: 시장", titles().single())
        assertEquals("메모", bodies().single())
        assertFalse(enter(market))
        f.now = Instant.parse("2027-01-11T01:00:00Z")
        assertTrue(enter(market))
    }

    @Test
    fun `끝낸 일정과 다른 날의 일정은 알리지 않는다`() = runBlocking {
        f.trip()
        f.card("다녀온 시장", status = "completed")
        f.card("내일 식당", "dining", day = "day-2")
        assertFalse(enter(f.fence(GeofenceKind.TODAY, "다녀온 시장"), f.fence(GeofenceKind.TODAY, "내일 식당")))
    }

    @Test
    fun `모든 장소를 합쳐 하루에 세 번까지 알리고, 출발 알림은 세지 않는다`() = runBlocking {
        f.trip()
        val ids = (1..4).map { f.card("곳$it", lat = 35.0 + it * 0.01); f.fence(GeofenceKind.TODAY, "곳$it", lat = 35.0 + it * 0.01) }
        assertEquals(listOf(true, true, true, false), ids.map { enter(it) })
        f.card("공항행", "transit", day = "day-1", start = "2027-01-10T02:00:00Z")
        assertTrue(departure().check())
    }

    @Test
    fun `조용한 시간이거나 근처 알림을 끄면 알리지 않는다`() = runBlocking {
        f.trip()
        f.card("시장")
        val market = f.fence(GeofenceKind.TODAY, "시장")
        f.settings(from = "09:00", to = "12:00")
        assertFalse(enter(market))
        f.settings("""{"nearby":false}""")
        assertFalse(enter(market))
        f.settings()
        assertTrue(enter(market))
    }

    @Test
    fun `기록 제외 구역 안의 신호와 구역 안에 있는 곳은 알리지 않는다`() = runBlocking {
        f.place("카페")
        f.wish("카페")
        val cafe = f.fence(GeofenceKind.WISH, "카페")
        f.zone(lat = 35.003) // 카페까지 약 330m
        assertFalse(enter(cafe, at = GeoPoint(35.0015, 135.0))) // 구역 안에서 온 신호
        assertTrue(enter(cafe))
        f.now = Instant.parse("2027-01-11T01:00:00Z")
        f.zone()
        assertFalse(enter(cafe, at = null))
    }

    @Test
    fun `찜한 곳은 닫힌 것이 확실하거나 찜을 뺐으면 알리지 않고, 영업시간을 모르면 알린다`() = runBlocking {
        for ((id, hours) in listOf("닫은 곳" to "18:00-22:00", "모르는 곳" to null, "읽을 수 없는 곳" to "점심만", "여는 곳" to "09:00-18:00")) {
            f.place(id, hours = hours)
            f.wish(id)
        }
        f.place("알림을 끈 곳")
        f.wish("알림을 끈 곳", notify = false)
        assertFalse(enter(f.fence(GeofenceKind.WISH, "닫은 곳")))
        assertFalse(enter(f.fence(GeofenceKind.WISH, "알림을 끈 곳")))
        for (id in listOf("모르는 곳", "읽을 수 없는 곳", "여는 곳")) assertTrue(id, enter(f.fence(GeofenceKind.WISH, id)))
        assertEquals(setOf("찜한 곳"), bodies().toSet())
    }

    @Test
    fun `여행 없이 다시 갈 곳에 도착하면 지난번의 메뉴와 금액을 알리고, 잠금 화면에서는 금액을 뺀다`() = runBlocking {
        f.place("라멘집")
        f.visit("v1", "라멘집", on = "2026-05-03")
        f.visit("v2", "라멘집", on = "2026-11-03")
        f.visit("v3", "라멘집", on = "2026-12-03", state = "suggested")
        f.dish("d0", "v1", "만두", 300)
        f.dish("d1", "v2", "라멘", 980)
        f.dish("d2", "v2", "교자", null)
        assertTrue(enter(f.fence(GeofenceKind.REVISIT, "라멘집", dwell = 10)))
        assertEquals("근처: 라멘집", titles().single())
        val (date, menu) = bodies().single().lines()
        assertTrue(date, date.startsWith("지난 방문 2026") && "11" in date)
        assertEquals("라멘 980엔, 교자", menu)
        val locked = f.notifications().single().publicVersion.extras.getCharSequence(Notification.EXTRA_TEXT).toString()
        assertEquals("$date\n라멘, 교자", locked)
    }

    @Test
    fun `도로 휴게소는 머물렀을 때만 알린다`() = runBlocking {
        val station = f.fence(GeofenceKind.ROAD_STATION, "휴게소", dwell = 5)
        assertFalse(enter(station))
        assertTrue(dwell(station))
        assertEquals("아직 스탬프가 없는 도로 휴게소", bodies().single())
    }

    @Test
    fun `오늘 일정과 찜한 곳이 같은 장소이면 일정으로 한 번만 알린다`() = runBlocking {
        f.trip()
        f.card("스시 마루", "dining", day = "day-1", more = ""","booking_ref":"R-1"""")
        f.place("p1")
        f.wish("p1")
        val card = f.fence(GeofenceKind.TODAY, "스시 마루")
        val wish = f.fence(GeofenceKind.WISH, "p1", name = "스시마루 본점", lat = 35.0003)
        assertTrue(enter(wish)) // 반경이 넓은 찜의 신호가 먼저 온다
        assertEquals("스시 마루", titles().single())
        assertFalse(enter(card))
    }

    @Test
    fun `자정에 다시 등록할 때 이미 안에 있던 곳은 알리지 않고, 나갔다가 돌아오면 알린다`() = runBlocking {
        f.signIn()
        f.served = listOf(Fixtures.item(GeofenceItem.Kind.REVISIT, "옆 카페", dwell = 10))
        f.guide().sync()
        assertTrue(enter("revisit:옆 카페"))

        f.now = Instant.parse("2027-01-10T15:10:00Z") // 1월 11일 0시 10분
        f.guide().sync(force = true)
        assertFalse(enter("revisit:옆 카페"))
        f.now = f.now.plusSeconds(10 * 60)
        assertFalse(dwell("revisit:옆 카페"))
        f.now = f.now.plusSeconds(9 * 3_600)
        assertTrue(enter("revisit:옆 카페"))
    }

    @Test
    fun `알림 권한이 없으면 세지 않고 허용한 뒤에 알린다`() = runBlocking {
        f.trip()
        f.card("시장")
        val market = f.fence(GeofenceKind.TODAY, "시장")
        f.allowNotifications(false)
        assertFalse(enter(market))
        f.allowNotifications(true)
        assertTrue(enter(market))
    }

    @Test
    fun `실시간 연결로 온 현장 알림은 지오펜스의 알림과 합쳐 하루에 한 번만 표시한다`() = runBlocking {
        f.trip()
        f.card("시장")
        val alerts = RealtimeAlerts(f.context, f.preferences, f.db.privateZones(), f.notifier) { f.now }
        val near = ApiJson.decodeFromString<com.seonology.journey.api.model.NearbyCard>("""{"card":${cardJson("시장", "visit_candidate")},"distance_m":120.4}""")
        assertTrue(alerts.show(ContextAlertData.Nearby(near)))
        assertFalse(alerts.show(ContextAlertData.Nearby(near)))
        assertFalse(enter(f.fence(GeofenceKind.TODAY, "시장")))
        assertEquals(listOf("근처: 시장"), titles())
        assertEquals(listOf("120m"), bodies())
    }
}
