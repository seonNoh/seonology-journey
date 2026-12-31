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
    ) = TestCard(id, dayId, category.value, status.value, startAt, lat, lat?.let { 139.0 }, radius, bookingRef)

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
    fun `지오펜스는 당일 카드와 미방문 후보만, 숙소·예약은 200m`() {
        val today = LocalDate.parse("2026-12-03")
        val days = listOf(
            TestDay("d1", "2026-12-02"),
            TestDay("d2", "2026-12-03"),
        )
        val cards = listOf(
            card("yesterday", CardCategory.SCHEDULE, dayId = "d1"),
            card("hotel", CardCategory.LODGING, dayId = "d2"),
            card("lunch", CardCategory.DINING, dayId = "d2", bookingRef = "R1"),
            card("museum", CardCategory.SCHEDULE, dayId = "d2", radius = 500),
            card("cand", CardCategory.VISIT_CANDIDATE),
            card("done", CardCategory.VISIT_CANDIDATE, status = CardStatus.COMPLETED),
            card("nogeom", CardCategory.VISIT_CANDIDATE, lat = null),
        )
        val plan = GeofencePlanner.plan(cards, days, today, null).associateBy { it.cardId }
        assertEquals(setOf("hotel", "lunch", "museum", "cand"), plan.keys)
        assertEquals(200, plan["hotel"]!!.radiusM)
        assertEquals(200, plan["lunch"]!!.radiusM)
        assertEquals(500, plan["museum"]!!.radiusM)
        assertEquals(350, plan["cand"]!!.radiusM)
    }

    @Test
    fun `지오펜스는 50개를 넘으면 가까운 순으로 자른다`() {
        val cards = (0 until 80).map { i -> card("c$i", CardCategory.VISIT_CANDIDATE, lat = 35.0 + i * 0.01) }
        val plan = GeofencePlanner.plan(cards, emptyList(), LocalDate.now(), 35.0 to 139.0)
        assertEquals(50, plan.size)
        assertEquals("c0", plan.first().cardId)
        assertFalse(plan.any { it.cardId == "c79" })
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
