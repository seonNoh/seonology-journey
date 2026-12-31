package com.seonology.journey.feature.trips

import androidx.navigation3.runtime.NavKey
import com.seonology.journey.core.model.CardCategory
import com.seonology.journey.core.model.CardStatus
import kotlinx.serialization.json.JsonPrimitive
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test
import java.time.Instant

class TripsModelTest {
    private val form = TripForm("겨울 여행", "2020-12-24", "2020-12-26")

    @Test
    fun `진행 중인 여행이 먼저이고 지난 여행은 연도별로 묶는다`() {
        val trips = listOf(
            Fixtures.trip("later", start = "2021-03-01"), Fixtures.trip("soon", start = "2020-12-24"),
            Fixtures.trip("now", start = "2020-12-30", status = "ongoing"),
            Fixtures.trip("a", start = "2019-05-01", status = "completed"), Fixtures.trip("b", start = "2020-05-01", status = "completed"),
            Fixtures.trip("c", start = "2019-08-01", status = "completed"),
        )
        assertEquals(listOf("now", "soon", "later"), TripList.current(trips).map { it.id })
        assertEquals(listOf("2020" to listOf("b"), "2019" to listOf("c", "a")), TripList.archive(trips).map { (year, all) -> year to all.map { it.id } })
    }

    @Test
    fun `입력 오류를 항목별로 구분한다`() {
        assertNull(form.error())
        assertEquals(TripFormError.TITLE, form.copy(title = " ").error())
        assertEquals(TripFormError.DATE, form.copy(start = "2020-13-01").error())
        assertEquals(TripFormError.RANGE, form.copy(end = "2020-12-23").error())
        assertEquals(TripFormError.COUNTRY, form.copy(countries = emptyList()).error())
        assertEquals(TripFormError.ZONE, form.copy(countries = listOf("OTHER"), timezone = "Paris").error())
        assertNull(form.copy(countries = listOf("OTHER"), timezone = "Europe/Paris").error())
    }

    @Test
    fun `시간대는 일본이 들어가면 도쿄이고 한국만이면 서울이다`() {
        fun zone(vararg countries: String) = form.copy(countries = countries.toList(), timezone = "Europe/Paris").fields()["timezone"]
        assertEquals(JsonPrimitive("Asia/Tokyo"), zone("KR", "JP"))
        assertEquals(JsonPrimitive("Asia/Seoul"), zone("KR", "OTHER"))
        assertEquals(JsonPrimitive("Europe/Paris"), zone("OTHER"))
    }

    @Test
    fun `여행을 고치면 바뀐 칸만 보낸다`() {
        val before = TripForm.of(Fixtures.trip())
        assertTrue(before.changes(before).isEmpty())
        assertEquals(mapOf("title" to JsonPrimitive("새 제목")), before.copy(title = " 새 제목 ").changes(before).toMap())
    }

    @Test
    fun `전송되지 않은 여행은 서버가 모르는 여행이다`() {
        assertFalse(Fixtures.trip(version = 0).onServer)
        assertTrue(Fixtures.trip(version = 1).onServer)
    }

    private val days = listOf(Fixtures.day(1, "2020-12-24", "시내"), Fixtures.day(2, "2020-12-25"))
    private val items = listOf(
        Fixtures.card("none", more = "\"day_id\":\"d1\""),
        Fixtures.card("late", more = "\"day_id\":\"d1\",\"start_at\":\"2020-12-24T18:00:00+09:00\""),
        Fixtures.card("early", "transit", more = "\"day_id\":\"d1\",\"start_at\":\"2020-12-24T00:05:00Z\""),
        Fixtures.card("wish", "visit_candidate", status = "candidate"),
        Fixtures.card("lost", more = "\"day_id\":\"지워진 날\""),
    )

    @Test
    fun `일차와 분류로 거른다`() {
        fun ids(day: String, category: CardCategory? = null) = PlanList.visible(items, days, day, category).map { it.card.id }
        assertEquals(5, ids(PlanList.ALL).size)
        assertEquals(listOf("none", "late", "early"), ids("d1"))
        assertEquals(listOf("wish", "lost"), ids(PlanList.UNASSIGNED), "없는 일차의 카드도 미배정에서 찾을 수 있어야 한다")
        assertEquals(listOf("early"), ids("d1", CardCategory.TRANSIT))
    }

    @Test
    fun `날짜별로 묶고 시각이 이른 순서로 놓는다`() {
        val groups = PlanList.byDay(items, days)
        assertEquals(listOf("d1", null), groups.map { it.day?.id })
        assertEquals(listOf("early", "late", "none"), groups.first().items.map { it.card.id })
        assertEquals(listOf("d1", "d2", null), PlanList.byDay(items, days, emptyDays = true).map { it.day?.id })
    }

    @Test
    fun `보드는 분류 순서로 묶고 빈 분류를 뺀다`() {
        assertEquals(listOf(CardCategory.SCHEDULE, CardCategory.TRANSIT, CardCategory.VISIT_CANDIDATE), PlanList.board(items).map { it.first })
    }

    @Test
    fun `교통과 숙소와 확정 일정은 일차가 있어야 한다`() {
        assertTrue(PlanList.requiresDay(CardCategory.TRANSIT, CardStatus.PLANNED))
        assertTrue(PlanList.requiresDay(CardCategory.LODGING, CardStatus.CANDIDATE))
        assertTrue(PlanList.requiresDay(CardCategory.SCHEDULE, CardStatus.CONFIRMED))
        assertFalse(PlanList.requiresDay(CardCategory.SCHEDULE, CardStatus.PLANNED))
    }

    @Test
    fun `다음 이동은 저장된 교통 카드에서 가장 이른 것이다`() {
        val now = Instant.parse("2020-12-24T00:00:00Z")
        fun transit(id: String, at: String, status: String = "planned") = Fixtures.card(id, "transit", status = status, more = "\"start_at\":\"$at\"").card
        val cards = listOf(
            transit("tomorrow", "2020-12-25T08:00:00Z"), transit("next", "2020-12-24T09:05:00+09:00"),
            transit("done", "2020-12-24T00:01:00Z", "completed"), transit("past", "2020-12-23T23:50:00Z"),
        )
        assertEquals("next", NearbyPlan.next(cards, now)?.card?.id)
        assertEquals(5L, NearbyPlan.minutesLeft("2020-12-24T09:05:00+09:00", now))
        assertEquals(-1L, NearbyPlan.minutesLeft("2020-12-23T23:59:30Z", now))
        assertNull(NearbyPlan.next(cards.filter { it.id != "next" }, now))
    }

    @Test
    fun `길찾기는 이동 수단을 따르고 항공편에는 없다`() {
        fun transit(mode: String) =
            CardLinks.directions(Fixtures.card("c", "transit", details = "\"mode\":\"$mode\",\"dep_station\":\"중앙역\",\"arr_station\":\"공항역\"").card)
        assertTrue(transit("rail")!!.endsWith("&travelmode=transit"))
        assertTrue(transit("car")!!.endsWith("&travelmode=driving"))
        assertNull(transit("flight"))
        val place = Fixtures.card("p", "dining", more = "\"geom\":{\"lat\":1.5,\"lng\":2.5}").card
        assertEquals("https://www.google.com/maps/dir/?api=1&destination=1.5%2C2.5", CardLinks.directions(place))
        assertNull(CardLinks.directions(Fixtures.card("q", "dining").card))
        assertNull(CardLinks.web("javascript:alert(1)"))
    }

    @Test
    fun `지도는 고른 일정과 첫 일정과 현재 위치의 순서로 시작한다`() {
        val pins = listOf(MapPin("a", "A", 1.0, 2.0), MapPin("b", "B", 3.0, 4.0))
        assertEquals(3.0, MapStart.of(pins, "b", 9.0 to 9.0).lat)
        assertEquals(1.0, MapStart.of(pins, null, 9.0 to 9.0).lat)
        assertEquals(9.0, MapStart.of(emptyList(), null, 9.0 to 9.0).lat)
        assertEquals(5f, MapStart.of(emptyList(), null, null).zoom, "아무 위치도 모르면 특정한 곳을 가리키지 않는다")
    }

    @Test
    fun `여행 안의 화면을 바꿔도 뒤로 가기 한 번이면 일정이다`() {
        val stack = mutableListOf<NavKey>(TripsKey)
        stack.openTripScreen(TripPlanKey("t1", "c1"))
        stack.openTripScreen(ChecklistKey("t1"))
        stack.openTripScreen(NearbyKey("t1"))
        assertEquals(listOf(TripsKey, TripPlanKey("t1", "c1"), NearbyKey("t1")), stack)
        stack.openTripScreen(TripPlanKey("t1"))
        assertEquals(listOf(TripsKey, TripPlanKey("t1", "c1")), stack)
        stack.openTripScreen(TripPlanKey("t2"))
        assertEquals(TripPlanKey("t2"), stack.last())
        assertEquals(3, stack.size)
    }
}
