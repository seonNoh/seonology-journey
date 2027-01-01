package com.seonology.journey.core.model

import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test
import java.time.Instant
import java.time.LocalDate
import java.util.Locale

class TripRulesTest {
    private data class TestTrip(override val id: String, override val status: String, override val startDate: String, override val endDate: String) : TripInfo
    private data class TestDay(override val id: String, override val travelDate: String) : DayInfo
    private data class TestCard(
        override val id: String,
        override val dayId: String?,
        override val category: String,
        override val status: String,
        override val startAt: String?,
        override val lat: Double?,
        override val lng: Double?,
        override val geofenceRadiusM: Int,
        override val bookingRef: String?,
        override val externalProvider: String? = null,
    ) : CardInfo

    private fun trip(id: String, status: TripStatus, start: String, end: String) = TestTrip(id, status.value, start, end)

    private fun card(
        id: String,
        category: CardCategory,
        dayId: String? = null,
        status: CardStatus = CardStatus.PLANNED,
        lat: Double? = 35.0,
        startAt: String? = null,
        bookingRef: String? = null,
        radius: Int = 350,
        provider: String? = null,
    ) = TestCard(id, dayId, category.value, status.value, startAt, lat, lat?.let { 139.0 }, radius, bookingRef, provider)

    private data class TestZone(override val lat: Double, override val lng: Double, override val radiusM: Int) : ZoneInfo

    private fun fence(kind: GeofenceKind, id: String, lat: Double = 35.0) = GeofenceTarget(kind, id, id, lat, 139.0)

    @Test
    fun `활성 여정은 진행 중, 다가오는 계획, 최근 순으로 고른다`() {
        val today = LocalDate.parse("2026-12-01")
        val past = trip("past", TripStatus.COMPLETED, "2026-05-01", "2026-05-05")
        val later = trip("later", TripStatus.PLANNING, "2027-01-10", "2027-01-12")
        val soon = trip("soon", TripStatus.PLANNING, "2026-12-03", "2026-12-06")
        val now = trip("now", TripStatus.ONGOING, "2026-11-30", "2026-12-02")
        assertEquals("now", ActiveTrip.select(listOf(past, later, soon, now), today)?.id)
        assertEquals("soon", ActiveTrip.select(listOf(past, later, soon), today)?.id)
        assertEquals("past", ActiveTrip.select(listOf(past), today)?.id)
        assertNull(ActiveTrip.select(emptyList(), today))
    }

    @Test
    fun `지오펜스는 끝나지 않은 당일 카드와 방문 후보만`() {
        val today = LocalDate.parse("2026-12-03")
        val days = listOf(TestDay("d1", "2026-12-02"), TestDay("d2", "2026-12-03"))
        val cards = listOf(
            card("yesterday", CardCategory.SCHEDULE, dayId = "d1"),
            card("hotel", CardCategory.LODGING, dayId = "d2"),
            card("eaten", CardCategory.DINING, dayId = "d2", status = CardStatus.COMPLETED),
            card("museum", CardCategory.SCHEDULE, dayId = "d2", radius = 500),
            card("cand", CardCategory.VISIT_CANDIDATE),
            card("done", CardCategory.VISIT_CANDIDATE, status = CardStatus.COMPLETED),
            card("skipped", CardCategory.VISIT_CANDIDATE, status = CardStatus.SKIPPED),
            card("unscheduled", CardCategory.SCHEDULE),
        )
        assertEquals(listOf("hotel", "museum", "cand"), GeofencePlanner.open(cards, days, today).map { it.id })
    }

    @Test
    fun `좌표가 없거나 Google과 카카오에서 받은 카드는 지오펜스로 등록하지 않는다`() {
        fun usable(provider: String?, lat: Double? = 35.0) = GeofencePlanner.usable(card("c", CardCategory.VISIT_CANDIDATE, lat = lat, provider = provider))
        for (allowed in listOf(null, "", "user", "overture", "osm", "tourapi", "road_station")) assertTrue(usable(allowed), "$allowed")
        for (blocked in listOf("google", "google_places", "kakao", "kakao_local", "provider", "unknown")) assertFalse(usable(blocked), blocked)
        assertFalse(usable("user", lat = null))
    }

    @Test
    fun `구역은 모두 96개이고 종류마다 정해진 수와 반경을 쓴다`() {
        assertEquals(96, GeofencePlanner.MAX_ACTIVE)
        val many = GeofenceKind.entries.flatMap { kind -> (0 until 50).map { fence(kind, "$kind-$it", 35.0 + it * 0.01) } }
        val chosen = GeofencePlanner.select(many.shuffled(), emptyList(), 35.0 to 139.0)
        assertEquals(96, chosen.size)
        assertEquals(
            mapOf(GeofenceKind.TODAY to 30, GeofenceKind.WISH to 30, GeofenceKind.REVISIT to 20, GeofenceKind.ROAD_STATION to 15, GeofenceKind.MOVE to 1),
            chosen.groupingBy { it.kind }.eachCount(),
        )
        assertEquals((0 until 30).map { "WISH-$it" }, chosen.filter { it.kind == GeofenceKind.WISH }.map { it.refId })
        assertEquals(listOf(150, 200, 150, 200, 5_000), GeofenceKind.entries.map { it.radiusM })
    }

    @Test
    fun `같은 구역은 먼저 넣은 것만 남기고, 위치를 모르면 받은 순서대로 고른다`() {
        val chosen = GeofencePlanner.select(listOf(fence(GeofenceKind.TODAY, "a", 36.0), fence(GeofenceKind.TODAY, "b"), fence(GeofenceKind.TODAY, "a")), emptyList(), null)
        assertEquals(listOf("a" to 36.0, "b" to 35.0), chosen.map { it.refId to it.lat })
        // 찜한 곳이 오늘 일정에도 있으면 번호가 같아도 종류가 달라 둘 다 등록한다.
        assertEquals(2, GeofencePlanner.select(listOf(fence(GeofenceKind.WISH, "a"), fence(GeofenceKind.REVISIT, "a")), emptyList(), null).size)
    }

    @Test
    fun `기록 제외 구역 안에는 이동 감지만 등록한다`() {
        val home = TestZone(35.0, 139.0, 200)
        val targets = listOf(fence(GeofenceKind.WISH, "옆집 카페", 35.001), fence(GeofenceKind.WISH, "먼 카페", 35.01), fence(GeofenceKind.MOVE, "here"))
        assertEquals(listOf("먼 카페", "here"), GeofencePlanner.select(targets, listOf(home), null).map { it.refId })
    }

    @Test
    fun `지오펜스의 번호에서 종류를 읽고, 종류가 없는 이전 번호는 null이다`() {
        assertEquals("road_station:p1", fence(GeofenceKind.ROAD_STATION, "p1").requestId)
        for (kind in GeofenceKind.entries) assertEquals(kind, GeofenceTarget.kindOf(fence(kind, "p1").requestId))
        assertNull(GeofenceTarget.kindOf("0190c0de-0000-7000-8000-000000000001"))
    }

    @Test
    fun `머무름은 음식점과 카페 10분, 관광지 15분, 도로 휴게소 5분`() {
        assertEquals(listOf(10, 10, 15, 5, 15), listOf(PlaceCategory.RESTAURANT, PlaceCategory.CAFE, PlaceCategory.ATTRACTION, PlaceCategory.ROAD_STATION, null).map(StayRules::dwellMinutes))
        assertEquals(10, StayRules.dwellMinutes(card("lunch", CardCategory.DINING)))
        assertEquals(15, StayRules.dwellMinutes(card("museum", CardCategory.VISIT_CANDIDATE)))
        assertNull(StayRules.dwellMinutes(card("train", CardCategory.TRANSIT)))
    }

    @Test
    fun `일정의 시각 앞뒤 60분 안에 머물러야 그 일정의 방문이다`() {
        fun on(at: String, start: String? = "2026-12-03T12:00:00+09:00", end: String? = null) = StayRules.onSchedule(start, end, Instant.parse(at))
        assertTrue(on("2026-12-03T02:00:00Z"))
        assertTrue(on("2026-12-03T04:00:00Z"))
        assertFalse(on("2026-12-03T01:59:59Z"))
        assertFalse(on("2026-12-03T04:00:01Z"))
        assertTrue(on("2026-12-03T06:00:00Z", end = "2026-12-03T14:00:00+09:00"))
        assertFalse(on("2026-12-03T03:00:00Z", start = null))
    }

    @Test
    fun `출발 알림은 90분에서 30분 전 사이의 교통·예약 카드`() {
        val now = Instant.parse("2026-12-03T00:00:00Z")
        val cards = listOf(
            card("train-far", CardCategory.TRANSIT, startAt = "2026-12-03T11:00:00+09:00"), // 120분 뒤
            card("train", CardCategory.TRANSIT, startAt = "2026-12-03T10:00:00+09:00"), // 60분 뒤
            card("tour", CardCategory.SCHEDULE, startAt = "2026-12-03T09:40:00+09:00", bookingRef = "T1"), // 40분 뒤
            card("walk", CardCategory.SCHEDULE, startAt = "2026-12-03T09:35:00+09:00"), // 예약 없음
            card("soon", CardCategory.TRANSIT, startAt = "2026-12-03T09:20:00+09:00"), // 20분 뒤
        )
        assertEquals("tour", DepartureWindow.due(cards, now)?.id)
        assertNull(DepartureWindow.due(cards.filter { it.id == "train-far" || it.id == "soon" }, now))
    }

    @Test
    fun `오프라인 근처 후보는 저장된 카드의 반경 안만 가까운 순으로`() {
        val today = LocalDate.parse("2026-12-03")
        val days = listOf(TestDay("d2", "2026-12-03"))
        val near = card("near", CardCategory.VISIT_CANDIDATE, lat = 35.001) // 약 111m
        val edge = card("edge", CardCategory.VISIT_CANDIDATE, lat = 35.003) // 약 333m, 반경 350m 안
        val far = card("far", CardCategory.VISIT_CANDIDATE, lat = 35.01) // 약 1.1km
        val hotel = card("hotel", CardCategory.LODGING, dayId = "d2", lat = 35.0025) // 약 278m, 브리핑 반경 200m 밖
        val result = NearbyLocal.within(listOf(far, edge, hotel, near), days, today, 35.0, 139.0)
        assertEquals(listOf("near", "edge"), result.map { it.first.id })
        assertTrue(result.first().second in 100.0..120.0)
    }

    @Test
    fun `「주변」 화면에는 지오펜스로 등록할 수 없는 좌표의 카드도 나온다`() {
        val cards = listOf("google_places", "kakao", "user").map { card(it, CardCategory.VISIT_CANDIDATE, provider = it) }
        val result = NearbyLocal.within(cards, emptyList(), LocalDate.parse("2026-12-03"), 35.0, 139.0)
        assertEquals(setOf("google_places", "kakao", "user"), result.map { it.first.id }.toSet())
        assertEquals(listOf("user"), cards.filter(GeofencePlanner::usable).map { it.id })
    }

    @Test
    fun `정확도 100m 이하만 공유한다`() {
        assertTrue(PresencePolicy.shouldSend(15f))
        assertTrue(PresencePolicy.shouldSend(100f))
        assertFalse(PresencePolicy.shouldSend(100.5f))
        assertFalse(PresencePolicy.shouldSend(null))
    }

    @Test
    fun `위치 전송은 소켓 여정·공유 여정·live_share_on 이 모두 맞을 때만`() {
        assertTrue(PresencePolicy.allow("A", "A", true, 15f))
        assertFalse(PresencePolicy.allow("B", "A", true, 15f))
        assertFalse(PresencePolicy.allow(null, "A", true, 15f))
        assertFalse(PresencePolicy.allow("A", null, true, 15f))
        assertFalse(PresencePolicy.allow("A", "A", false, 15f))
        assertFalse(PresencePolicy.allow("A", "A", true, 120f))
    }

    @Test
    fun `시각은 카드 시간대로 표시한다`() {
        assertEquals("09:00", TimeText.hourMinute("2026-12-03T00:00:00Z", "Asia/Tokyo"))
        assertEquals("수", TimeText.weekday("2026-12-02", Locale.KOREAN))
        assertEquals("水", TimeText.weekday("2026-12-02", Locale.JAPANESE))
        assertEquals("", TimeText.weekday("?", Locale.KOREAN))
    }

    @Test
    fun `모르는 코드 값은 null이고 문자열은 서버의 값이다`() {
        assertEquals(CardCategory.VISIT_CANDIDATE, CardCategory.of("visit_candidate"))
        assertNull(CardCategory.of("card"))
        assertEquals("ongoing", TripStatus.ONGOING.toString())
    }
}
