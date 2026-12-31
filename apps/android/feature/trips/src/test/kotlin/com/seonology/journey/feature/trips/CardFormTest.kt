package com.seonology.journey.feature.trips

import com.seonology.journey.api.model.VoucherDraft
import com.seonology.journey.core.model.CardCategory
import com.seonology.journey.core.model.CardStatus
import com.seonology.journey.core.network.ApiJson
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

class CardFormTest {
    private val zone = "Asia/Tokyo"
    private val days = listOf(Fixtures.day(1, "2020-12-24"), Fixtures.day(2, "2020-12-25"))
    private val base = CardForm.new(CardCategory.SCHEDULE, days[0]).copy(title = "전시")

    @Test
    fun `입력 오류를 항목별로 구분한다`() {
        assertNull(base.error())
        assertEquals(CardFormError.TITLE, base.copy(title = "").error())
        assertEquals(CardFormError.DAY, base.withDay(null).copy(category = CardCategory.TRANSIT).error())
        assertEquals(CardFormError.DAY, CardForm(title = "시각만", startTime = "09:00").error())
        assertEquals(CardFormError.TIME, base.copy(startTime = "25:00").error())
        assertEquals(CardFormError.RANGE, base.copy(startTime = "10:00", endTime = "09:00").error())
        assertNull(base.copy(startTime = "22:00", endTime = "01:00", endDate = "2020-12-25").error(), "자정을 넘는 일정")
        assertEquals(CardFormError.NUMBER, base.copy(cost = "천 엔").error())
        assertEquals(CardFormError.NUMBER, base.withCategory(CardCategory.LODGING).copy(details = mapOf("nights" to "0")).error())
        assertEquals(CardFormError.ALARM, base.copy(alarms = "60, -5").error())
    }

    @Test
    fun `시각은 카드의 시간대와 초를 붙여 보낸다`() {
        val fields = base.copy(startTime = "9:05").fields(zone)
        assertEquals(JsonPrimitive("2020-12-24T09:05:00+09:00"), fields["start_at"])
        assertEquals(JsonNull, fields["end_at"])
    }

    @Test
    fun `새 카드는 비운 칸을 보내지 않고 알림은 서버의 기본값을 쓴다`() {
        val fields = base.created(zone)
        assertTrue(fields.values.none { it is JsonNull })
        assertFalse("alarm_minutes" in fields)
        assertEquals(JsonPrimitive(zone), fields["timezone"])
        assertEquals("[60,10]", base.copy(alarms = "60, 10").created(zone)["alarm_minutes"].toString())
    }

    @Test
    fun `고친 칸만 보내고 비운 칸은 null로 보낸다`() {
        val item = Fixtures.card("c", more = "\"day_id\":\"d1\",\"start_at\":\"2020-12-24T00:05:00Z\",\"notes\":\"메모\",\"cost_amount\":1200.0,\"cost_currency\":\"JPY\"")
        val before = CardForm.of(item)
        assertEquals("09:05", before.startTime)
        assertEquals("1200", before.cost)
        assertTrue(before.changes(before, zone).isEmpty())
        assertEquals(mapOf("notes" to JsonNull), before.copy(notes = " ").changes(before, zone).toMap())
    }

    @Test
    fun `화면이 다루지 않는 상세는 그대로 돌려보낸다`() {
        val item = Fixtures.card("c", "transit", details = "\"mode\":\"rail\",\"polyline\":\"abc\",\"새로운 칸\":7")
        val before = CardForm.of(item)
        val details = before.copy(details = before.details + ("dep_platform" to "3")).changes(before, zone)["details"] as JsonObject
        assertEquals(JsonPrimitive("abc"), details["polyline"])
        assertEquals(JsonPrimitive(7), details["새로운 칸"])
        assertEquals(JsonPrimitive("3"), details["dep_platform"])
    }

    @Test
    fun `일차를 바꾸면 시작과 종료가 같은 간격으로 옮겨진다`() {
        val stay = base.copy(startTime = "15:00", endTime = "10:00", endDate = "2020-12-25").withDay(days[1])
        assertEquals("2020-12-25" to "2020-12-26", stay.startDate to stay.endDate)
    }

    @Test
    fun `방문 예정으로 바꾸면 후보가 되고 되돌리면 계획이 된다`() {
        val candidate = base.withCategory(CardCategory.VISIT_CANDIDATE)
        assertEquals(CardStatus.CANDIDATE, candidate.status)
        assertEquals(CardStatus.PLANNED, candidate.withCategory(CardCategory.DINING).status)
    }

    @Test
    fun `장소를 골라도 입력한 제목은 바꾸지 않는다`() {
        val place = FoundPlace("p1", "google", "온천 호텔", "温泉ホテル", "주소", 1.0, 2.0, "03-0000-0000", "JP", json("""{"check_in_time":"15:00","amenities":["온천"]}"""))
        val form = base.copy(category = CardCategory.LODGING).withPlace(place)
        assertEquals("전시", form.title)
        assertEquals("15:00", form.details["check_in_time"])
        assertEquals("03-0000-0000", form.details["phone"])
        assertTrue("amenities" in form.extra)
        assertEquals("온천 호텔", base.copy(title = "").withPlace(place).title)
    }

    @Test
    fun `출발역과 도착역을 고르면 비어 있던 제목을 채운다`() {
        val from = FoundPlace("s1", "odpt", "중앙역", lat = 1.0, lng = 2.0)
        val to = FoundPlace("s2", "odpt", "공항역", lat = 3.0, lng = 4.0)
        val form = CardForm.new(CardCategory.TRANSIT, days[0]).withStation(from, true).withStation(to, false)
        assertEquals("중앙역 → 공항역", form.title)
        assertEquals(1.0, form.lat, "지도에는 출발역을 표시한다")
        assertEquals("항구역 → 공항역", form.withStation(from.copy(name = "항구역"), true).title)
        assertEquals("내 제목", form.copy(title = "내 제목").withStation(to, true).title)
    }

    @Test
    fun `예약표에서 읽은 값으로 칸을 채우고 읽지 못한 칸은 남긴다`() {
        val draft = ApiJson.decodeFromString<VoucherDraft>(
            """{"title":"온천 숙소","category":"lodging","media_id":"m1","booking_ref":"AB12","start_at":"2020-12-25T15:00:00+09:00",
            "cost_amount":32000.0,"cost_currency":"JPY","details":{"category":"lodging","check_in_time":"15:00","nights":1}}""",
        )
        val form = base.copy(notes = "내 메모").withDraft(draft, days, zone)
        assertEquals(CardCategory.LODGING, form.category)
        assertEquals("d2", form.dayId)
        assertEquals("15:00", form.startTime)
        assertEquals("32000", form.cost)
        assertEquals("1", form.details["nights"])
        assertEquals("내 메모", form.notes)
        assertNull(form.error())
    }

    @Test
    fun `입력을 JSON으로 보관했다가 그대로 되살린다`() {
        val form = CardForm.of(Fixtures.card("c", "transit", details = "\"mode\":\"rail\",\"polyline\":\"abc\"")).copy(alarms = "10")
        assertEquals(form, ApiJson.decodeFromString<CardForm>(ApiJson.encodeToString(form)))
    }
}
