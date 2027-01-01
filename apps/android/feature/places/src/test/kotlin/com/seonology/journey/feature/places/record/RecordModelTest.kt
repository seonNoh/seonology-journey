package com.seonology.journey.feature.places.record

import com.seonology.journey.api.model.Coordinates
import com.seonology.journey.api.model.CountryCode
import com.seonology.journey.api.model.LocalizedName
import com.seonology.journey.api.model.PlaceCandidate
import com.seonology.journey.core.database.VisitSpent
import com.seonology.journey.core.model.Money
import com.seonology.journey.core.model.PlaceCategory
import com.seonology.journey.feature.places.PlaceFixtures
import kotlinx.serialization.json.JsonPrimitive
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test
import java.time.OffsetDateTime
import java.time.ZoneId

/** 지어낸 이름과 바다 위의 좌표만 쓴다. */
class RecordModelTest {
    private val fixtures = PlaceFixtures()
    private val google = PlaceCandidate(LocalizedName("地図食堂"), 0.8, address = "波の町 1-2", geom = Coordinates(30.0, 150.0), googlePlaceId = "g1")

    @Test
    fun `지도 주소 세 종류를 글에서 찾아 따로 보낸다`() {
        val links = listOf(
            "https://maps.app.goo.gl/AbC123", "https://www.google.com/maps/place/x/@30.0,150.0,17z?entry=ttu", "https://goo.gl/maps/xyz",
            "https://naver.me/AbC", "https://map.naver.com/p/entry/place/1", "https://kko.to/AbC", "https://place.map.kakao.com/1",
        )
        for (link in links) {
            val request = PlaceLinks.request("파도 카페\n$link")
            assertEquals(link to "파도 카페", request.url to request.text)
            assertNull(PlaceLinks.request(link).text)
        }
    }

    @Test
    fun `지도가 아닌 주소와 지도처럼 보이는 주소는 글로 보낸다`() {
        for (link in listOf("https://www.instagram.com/p/abc/", "https://www.google.com/search?q=maps", "https://maps.app.goo.gl.example.com/x", "https://example.com/?u=https://naver.me/a")) {
            assertNull(PlaceLinks.map(link), link)
            assertEquals(link, PlaceLinks.request(link).text)
        }
        assertEquals("https://www.instagram.com/p/abc/", PlaceLinks.source("맛있는 집 https://www.instagram.com/p/abc/."))
        assertNull(PlaceLinks.source("파도 카페"))
    }

    @Test
    fun `긴 글은 서버가 받는 길이로 자른다`() {
        val text = PlaceLinks.request("가".repeat(6_000)).text!!
        assertEquals(5_000, text.length)
        assertEquals(5_000, PlaceLinks.request("𠮷".repeat(6_000)).text!!.let { it.codePointCount(0, it.length) })
    }

    @Test
    fun `장소 자료에 있는 후보는 바로 저장하고 Google에만 있는 후보는 이름과 핀을 확인한다`() {
        assertEquals("p2", (RecordModel.target(fixtures.candidate()) as RecordTarget.Known).placeId)
        val draft = RecordModel.target(google) as RecordTarget.Draft
        assertEquals("" to null, draft.name to draft.pin) // Google의 이름과 좌표를 미리 채우지 않는다
        assertFalse(draft.ready)
        assertEquals("우리가 적은 이름", (RecordModel.target(google.copy(sourceText = "우리가 적은 이름")) as RecordTarget.Draft).name)
    }

    @Test
    fun `직접 등록하는 장소의 본문에는 사람이 정한 이름과 핀, Google의 장소 번호만 있다`() {
        val body = RecordModel.place(RecordTarget.Draft(" 바다 식당 ", google, Coordinates(31.0, 151.0), PlaceCategory.RESTAURANT))
        assertEquals(setOf("name", "category", "geom", "country_code", "google_place_id"), body.keys)
        assertEquals(JsonPrimitive("바다 식당"), body["name"])
        assertEquals("""{"lat":31.0,"lng":151.0}""", body["geom"].toString())
        assertFalse("地図食堂" in body.toString() || "波の町" in body.toString())
    }

    @Test
    fun `방문의 시각은 0초여도 초까지 적는다`() {
        val body = RecordModel.visit("p1", OffsetDateTime.parse("2027-01-05T12:30:00+09:00"), ZoneId.of("Asia/Tokyo"))
        assertEquals(JsonPrimitive("2027-01-05T12:30:00+09:00"), body["arrived_at"])
        assertEquals(JsonPrimitive("Asia/Tokyo"), body["timezone"])
    }

    @Test
    fun `핀의 나라를 나눈다`() {
        // 시청과 현청이 있는 도시의 대략적인 위치
        val cities = mapOf(
            CountryCode.KR to listOf(37.6 to 127.0, 35.2 to 129.1, 33.5 to 126.5, 36.0 to 129.4, 37.5 to 130.9),
            CountryCode.JP to listOf(35.7 to 139.7, 43.1 to 141.3, 33.6 to 130.4, 34.2 to 129.3, 35.5 to 133.0, 26.2 to 127.7),
            CountryCode.OTHER to listOf(0.0 to 0.0, 48.9 to 2.4),
        )
        for ((country, points) in cities) for ((lat, lng) in points) assertEquals(country, RecordModel.country(Coordinates(lat, lng)), "$lat,$lng")
    }

    @Test
    fun `지난 방문에는 가장 최근 방문의 메뉴와 금액, 두 사람의 평가가 들어간다`() {
        val visits = listOf(PlaceFixtures.visit("v9", "p1", "파도 카페", "2020-12-10"), fixtures.visit)
        val dishes = listOf(PlaceFixtures.dish("d9", "v9", "라테", 600, liked = listOf("a"), disliked = listOf("b")), fixtures.cake)
        val last = LastVisit.of(visits, dishes, listOf(VisitSpent("v9", 1_320), VisitSpent("v1", 5)), me = "a")!!
        assertEquals(listOf("2020-12-10", 2, Money(1_320, "JPY")), listOf(last.visitedOn, last.count, last.spent))
        assertEquals(listOf(LastDish("라테", null, Money(600, "JPY"), mine = true, partner = false)), last.dishes)
        assertEquals(null to 4, last.mine to last.partner?.stars)
    }

    @Test
    fun `내가 누구인지 모르면 평가를 나누지 않고 다녀온 적이 없으면 비어 있다`() {
        val last = LastVisit.of(listOf(fixtures.visit), listOf(fixtures.latte), emptyList(), me = null)!!
        assertTrue(last.mine == null && last.partner == null && last.dishes.single().mine == null && last.spent == null)
        assertNull(LastVisit.of(emptyList(), listOf(fixtures.latte), emptyList(), "a"))
    }
}
