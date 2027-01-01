package com.seonology.journey.feature.places.nearby

import android.content.Context
import com.seonology.journey.api.poly.RecommendReason
import com.seonology.journey.core.model.PlaceCategory
import com.seonology.journey.core.testing.Devices
import com.seonology.journey.feature.places.R
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.annotation.Config

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36], qualifiers = Devices.FOLDED)
class DiscoverTextTest {
    private val context: Context get() = RuntimeEnvironment.getApplication()

    private fun sentence(code: String, vararg params: Pair<String, String>): String? =
        reasonText(RecommendReason(code, mapOf(*params)))?.let { context.getString(it.text, *it.args.toTypedArray()) }

    private fun all() = listOf(
        sentence("near", "min" to "8", "mode" to "walk"), sentence("near", "min" to "12", "mode" to "car"), sentence("open_now", "time" to "21:00"),
        sentence("rain_indoor"), sentence("within_budget"), sentence("wish", "name" to "B"), sentence("both_again"), sentence("long_ago", "months" to "2"),
        sentence("season", "kind" to "sakura"), sentence("season", "kind" to "maple"), sentence("new_area"), sentence("road_station"),
        sentence("snow_warning", "cm" to "15"), sentence("snow_excluded", "cm" to "30"),
    )

    @Test
    fun `추천 이유를 한국어 문구로 바꾼다`() = assertEquals(
        listOf(
            "걸어서 8분", "차로 12분", "21:00까지 영업", "비가 와도 괜찮은 실내", "오늘 남은 예산 안", "B님이 찜한 곳", "둘 다 또 가고 싶다고 한 곳", "2개월 전에 다녀온 곳",
            "벚꽃이 피는 때", "단풍이 드는 때", "처음 가는 지역", "아직 스탬프가 없는 도로 휴게소", "주말 예상 강설 15cm. 도로 상황 확인 필요", "주말 예상 강설 30cm",
        ),
        all(),
    )

    @Test
    @Config(qualifiers = Devices.FOLDED_JA)
    fun `추천 이유를 일본어 문구로 바꾼다`() = assertEquals(
        listOf(
            "徒歩8分", "車で12分", "21:00まで営業", "雨でも楽しめる屋内", "今日の残り予算内", "Bさんのお気に入り", "二人とも「また行きたい」", "2か月前に訪問",
            "桜の見頃", "紅葉の見頃", "初めての地域", "スタンプがまだない道の駅", "週末の予想降雪15cm。道路状況の確認が必要", "週末の予想降雪30cm",
        ),
        all(),
    )

    @Test
    fun `모르는 코드와 값이 빠지거나 잘못된 이유는 표시하지 않는다`() {
        assertNull(sentence("later_version", "min" to "3"))
        assertNull(sentence("near", "min" to "8"))
        assertNull(sentence("near", "min" to "8", "mode" to "transit"))
        assertNull(sentence("near", "mode" to "walk"))
        assertNull(sentence("open_now", "time" to "밤"))
        assertNull(sentence("wish", "name" to " "))
        assertNull(sentence("long_ago", "months" to "0"))
        assertNull(sentence("season", "kind" to "snow"))
        assertNull(sentence("snow_warning"))
    }

    @Test
    fun `강설 이유에만 주의 표시를 붙인다`() {
        assertTrue(reasonText(RecommendReason("snow_warning", mapOf("cm" to "18")))!!.warning)
        assertFalse(reasonText(RecommendReason("new_area"))!!.warning)
    }

    @Test
    fun `출처는 나온 것만 한 번씩 쓰고 직접 등록한 장소에는 붙이지 않는다`() {
        assertEquals(listOf(Attribution.OVERTURE, Attribution.ROAD_STATION, Attribution.OPEN_METEO), Attribution.of(listOf("road_station", "overture", "user", "overture"), weather = true))
        assertTrue(Attribution.of(listOf("user", "unknown"), weather = false).isEmpty())
    }

    @Test
    @Config(qualifiers = Devices.FOLDED_JA)
    fun `일본어 화면의 문구에는 한글이 없다`() {
        val hangul = Regex("[\\uAC00-\\uD7A3\\u3131-\\u318E]")
        val strings = R.string::class.java.fields.filter { it.name.startsWith("discover_") }.associate { it.name to context.getString(it.getInt(null)) }
        assertTrue(strings.size > 100)
        assertEquals(emptyMap<String, String>(), strings.filterValues(hangul::containsMatchIn))
        val fixed = Attribution.entries.map { it.fixed ?: context.getString(it.translated) }
        assertTrue("韓国観光公社" in fixed && "国土交通省" in fixed)
        assertFalse(fixed.any(hangul::containsMatchIn))
    }

    @Test
    fun `모든 분류에 이름이 있고 거리를 짧게 쓴다`() {
        assertEquals(PlaceCategory.entries.size, PlaceCategory.entries.map { context.getString(it.label()) }.distinct().size)
        assertEquals(listOf("450m", "1.2km", "13.5km"), listOf(450.2, 1_240.0, 13_518.0).map(::distanceText))
    }
}
