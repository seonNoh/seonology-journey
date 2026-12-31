package com.seonology.journey.feature.today

import com.seonology.journey.core.database.PlanCardRow
import com.seonology.journey.core.database.TripRow
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Test
import java.time.Instant
import java.time.OffsetDateTime

class TodayModelTest {
    private val now: Instant = Instant.parse("2026-12-20T03:00:00Z") // 도쿄 12시

    private fun trip(id: String, start: String, end: String, status: String = "planning", zone: String = "Asia/Tokyo") =
        TripRow(id, "여행 $id", status, start, end, zone, "{}")

    private fun card(id: String, startAt: String?, status: String = "planned", zone: String = "Asia/Tokyo", payload: String = "{}") = PlanCardRow(
        id = id, tripId = "t", dayId = null, category = "dining", status = status, title = "일정 $id", startAt = startAt,
        startAtMs = startAt?.let { OffsetDateTime.parse(it).toInstant().toEpochMilli() }, timezone = zone, sortOrder = 0.0,
        lat = null, lng = null, geofenceRadiusM = 350, bookingRef = null, payload = payload,
    )

    @Test
    fun `여행 중인 것이 먼저이고 나머지는 출발이 가까운 순서이다`() {
        val trips = TodayModel.trips(
            listOf(
                trip("later", "2027-02-01", "2027-02-03"),
                trip("soon", "2026-12-24", "2026-12-26"),
                trip("now", "2026-12-19", "2026-12-21", "ongoing"),
                trip("done", "2026-12-18", "2026-12-22", "completed"),
                trip("past", "2026-12-01", "2026-12-19"),
            ),
            now,
        )
        assertEquals(listOf("now", "soon", "later"), trips.map { it.id })
        assertEquals(listOf(TripPhase.During(2), TripPhase.Before(4), TripPhase.Before(43)), trips.map { it.phase })
    }

    @Test
    fun `출발일은 0일이고 날짜는 여행의 시간대로 센다`() {
        val lateNight = Instant.parse("2026-12-20T15:30:00Z") // 도쿄는 21일 0시 30분, 런던은 20일
        val phases = TodayModel.trips(
            listOf(trip("tokyo", "2026-12-21", "2026-12-22"), trip("london", "2026-12-21", "2026-12-22", zone = "Europe/London")),
            lateNight,
        ).associate { it.id to it.phase }
        assertEquals(TripPhase.Before(0), phases["tokyo"])
        assertEquals(TripPhase.Before(1), phases["london"])
    }

    @Test
    fun `읽을 수 없는 날짜와 시간대가 있어도 멈추지 않는다`() {
        val trips = TodayModel.trips(listOf(trip("broken", "", ""), trip("zone", "2026-12-30", "2026-12-31", zone = "Nowhere/City")), now)
        assertEquals(listOf("zone"), trips.map { it.id })
    }

    @Test
    fun `다음 일정은 지난 것과 후보를 빼고 이른 것부터 세 건이다`() {
        val next = TodayModel.next(
            listOf(
                card("past", "2026-12-20T11:59:00+09:00"),
                card("candidate", "2026-12-20T12:10:00+09:00", status = "candidate"),
                card("d", "2026-12-22T09:00:00+09:00"),
                card("c", "2026-12-21T09:00:00+09:00"),
                card("b", "2026-12-20T18:00:00+09:00"),
                card("a", "2026-12-20T12:00:00+09:00"),
                card("none", null),
            ),
            now,
        )
        assertEquals(listOf("a", "b", "c"), next.map { it.cardId })
        assertEquals(listOf(0, 0, 1), next.map { it.inDays })
    }
}
