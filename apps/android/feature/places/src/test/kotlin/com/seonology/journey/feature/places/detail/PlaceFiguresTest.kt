package com.seonology.journey.feature.places.detail

import com.seonology.journey.api.model.SavedPlace
import com.seonology.journey.core.database.OutboxEntry
import com.seonology.journey.core.database.VisitSpent
import com.seonology.journey.core.network.ApiJson
import com.seonology.journey.core.sync.Entities
import com.seonology.journey.core.sync.PlaceEdits
import com.seonology.journey.feature.places.PlaceFixtures
import com.seonology.journey.feature.places.R
import com.seonology.journey.feature.places.list.decode
import com.seonology.journey.feature.places.rating.RatingDraft
import com.seonology.journey.feature.places.rating.VisitRatingState
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/** 화면 없이 확인하는 계산과 저장할 내용 */
class PlaceFiguresTest {
    private val fixtures = PlaceFixtures()

    @Test
    fun `방문과 메뉴를 휴대폰의 자료로 계산한다`() {
        val rows = listOf(fixtures.visit, PlaceFixtures.visit("v0", "p1", "x", "2020-10-01"))
        val dishes = listOf(
            fixtures.cake, fixtures.latte, PlaceFixtures.dish("d3", "v0", "라 테", 500, liked = listOf("a")), // 공백만 다른 이름은 같은 메뉴이다
        )
        val figures = PlaceFigures.of(rows, dishes, listOf(VisitSpent("v1", 1_321)), "a")
        assertEquals(listOf("v1", "v0"), figures.visits.map { it.id })
        assertEquals(1_321L to 661L, figures.spentMinorJpy to figures.perPersonMinorJpy) // 두 사람이 쓴 방문 하나
        assertEquals(listOf("라테" to 2, "치즈 케이크" to 1), figures.dishes.map { it.name to it.times })
        assertEquals(Triple(2, 0, 600L), figures.dishes.first().let { Triple(it.liked, it.disliked, it.price?.minor) })
        assertEquals(listOf(PersonRating(mine = false, average = 4.0, again = 1)), figures.people)
    }

    @Test
    fun `거래가 없으면 쓴 돈을 0으로 적지 않는다`() {
        val figures = PlaceFigures.of(listOf(fixtures.visit), emptyList(), emptyList(), "a")
        assertNull(figures.spentMinorJpy)
        assertNull(figures.perPersonMinorJpy)
    }

    @Test
    fun `별칭과 메모는 바뀐 칸만 보내고 비운 칸은 null로 보낸다`() {
        assertNull(profileChanges("별칭", null, " 별칭 ", ""))
        assertEquals("""{"memo":"창가 자리"}""", profileChanges("별칭", null, "별칭", "창가 자리").toString())
        assertEquals("""{"alias":null}""", profileChanges("별칭", "메모", "", "메모").toString())
    }

    @Test
    fun `길찾기 주소에는 장소만 들어간다`() {
        val place = fixtures.savedPlace(fixtures.cafe)
        assertEquals("https://www.google.com/maps/dir/?api=1&destination=30.000000%2C150.000000", directionsUrl(place))
        assertTrue(directionsUrl(place.copy(googlePlaceId = "g/1")).endsWith("&destination_place_id=g%2F1"))
    }

    @Test
    fun `출처마다 정한 문구를 쓰고 직접 등록한 장소에는 쓰지 않는다`() {
        assertNull(sourceLabel(SavedPlace.Source.USER))
        val labels = SavedPlace.Source.entries.mapNotNull(::sourceLabel)
        assertEquals(4, labels.size)
        assertEquals(R.string.places_source_tourapi, sourceLabel(SavedPlace.Source.TOURAPI))
    }

    @Test
    fun `외부 값은 있는 구역만 읽고 로그용 문자열에 남기지 않는다`() {
        assertEquals(OutsideInfo(), fixtures.detail().outside())
        val info = ApiJson.decodeFromString<OutsideInfo>(
            """{"google":{"rating":4.2,"user_rating_count":12,"opening_hours":["月曜日: 9時00分～18時00分"],"google_maps_uri":"https://maps.google.com/?cid=1",
            "photos":[{"url":"https://example.com/1","authors":[{"name":"사진가"}]}]}}""",
        )
        assertNull(info.hotpepper)
        assertEquals("사진가", info.google?.photos?.single()?.authors?.single()?.name)
        assertFalse("4.2" in info.toString())
    }

    @Test
    fun `충돌한 글만 나란히 보여 주고 좌표는 내용에 넣지 않는다`() {
        val entry = OutboxEntry(
            opId = "o1", entity = Entities.PLACE_PROFILE, entityId = "p1", method = "PATCH", path = "places/p1", body = """{"memo":"나","alias":"같음","geom":{"lat":1,"lng":2}}""",
            theirs = """{"memo":"상대","alias":"같음","geom":{"lat":3,"lng":4}}""", state = OutboxEntry.CONFLICT, createdAt = 1,
        )
        assertEquals(listOf(PlaceDiff("memo", "나", "상대")), PlaceProblems.describe(entry).diffs)
        assertTrue(PlaceProblems.describe(entry.copy(state = OutboxEntry.REJECTED)).canResend)
        assertFalse(PlaceProblems.describe(entry.copy(state = OutboxEntry.REJECTED, lastError = "missing")).canResend)
    }

    @Test
    fun `평가는 달라진 것만 저장하고 메뉴의 평가를 다시 누르면 지운다`() {
        val state = VisitRatingState(
            decode(fixtures.visit.payload), fixtures.cafe, listOfNotNull(decode(fixtures.latte.payload), decode(fixtures.cake.payload)), "a",
        )
        val before = RatingDraft.of(state.mine)
        assertTrue(before.changes("v1", state).isEmpty())
        assertTrue(before.copy(verdicts = mapOf("d1" to 1)).changes("v1", state).isEmpty()) // 이미 좋음이다
        val draft = before.copy(stars = 5, again = 1, comment = " 또 오자 ", verdicts = mapOf("d1" to 0, "d2" to 1))
        assertEquals(
            listOf(PlaceEdits.rateVisit("v1", 5, 1, "또 오자"), PlaceEdits.rateDish("d1", null), PlaceEdits.rateDish("d2", true)), draft.changes("v1", state),
        )
    }

    @Test
    fun `메뉴 가격의 통화는 장소의 나라를 따른다`() {
        fun currency(country: String) = VisitRatingState(place = fixtures.cafe.let { it.copy(place = it.place.copy(countryCode = country)) }).currency
        assertEquals(listOf("JPY", "KRW", null), listOf("JP", "KR", "OTHER").map(::currency))
    }
}
