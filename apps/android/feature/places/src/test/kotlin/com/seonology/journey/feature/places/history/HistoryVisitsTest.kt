package com.seonology.journey.feature.places.history

import com.seonology.journey.core.database.PlaceSummary
import com.seonology.journey.core.database.TripRow
import com.seonology.journey.core.media.history.HistoryPhoto
import com.seonology.journey.core.model.ZoneInfo
import com.seonology.journey.core.network.ApiJson
import com.seonology.journey.feature.places.PlaceFixtures
import com.seonology.journey.feature.places.PlaceFixtures.Companion.LAT
import com.seonology.journey.feature.places.PlaceFixtures.Companion.LNG
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test
import java.time.Duration
import java.time.Instant
import java.time.ZoneId

class HistoryVisitsTest {
    private data class Zone(override val lat: Double, override val lng: Double, override val radiusM: Int) : ZoneInfo

    private val fixtures = PlaceFixtures()
    private fun minutes(value: Long): Instant = NOON.plus(Duration.ofMinutes(value))

    private fun build(
        photos: List<HistoryPhoto>, zones: List<ZoneInfo> = emptyList(), known: Set<Long> = emptySet(), device: ZoneId = TOKYO,
        places: List<PlaceSummary> = emptyList(), trips: List<TripRow> = emptyList(),
    ) = HistoryVisits.build(photos, zones, places, trips, known, device)

    private fun bodies(visits: List<HistoryVisit>) = VisitBatches.of(visits, "a", 1).map { ApiJson.parseToJsonElement(it.body).jsonObject.getValue("visits").jsonArray.map { visit -> visit.jsonObject } }
    private fun JsonObject.text(key: String) = getValue(key).jsonPrimitive.content

    @Test
    fun `구역 안의 사진은 묶기 전에 버린다`() {
        // 구역 안의 사진까지 묶으면 3장짜리 방문이 된다.
        val photos = listOf(photo(NOON), photo(minutes(5), 90.0), photo(minutes(10), 120.0))
        val visit = build(photos, listOf(Zone(LAT, LNG, 50))).single()
        assertEquals(2 to minutes(5), visit.count to visit.start)
    }

    @Test
    fun `사진은 모두 구역 밖이어도 묶음의 중심이 안이면 버린다`() {
        val photos = listOf(photo(NOON, -90.0), photo(minutes(5), 90.0))
        assertEquals(1, build(photos).size)
        assertTrue(build(photos, listOf(Zone(LAT, LNG, 50))).isEmpty())
    }

    @Test
    fun `공원 근처의 사진은 600m까지 한 방문으로 묶는다`() {
        val photos = listOf(photo(NOON), photo(minutes(20), 400.0))
        fun place(category: String) = PlaceFixtures.summary("p9", "물결 공원", category, lat = LAT + 400.0 / 111_195, visits = 1)
        assertEquals(2, build(photos).size)
        assertEquals(1, build(photos, places = listOf(place("park"))).size)
        assertEquals(2, build(photos, places = listOf(place("cafe"))).size)
    }

    @Test
    fun `가까운 저장된 장소와 첫 사진을 미리보기에 쓴다`() {
        val visits = build(listOf(photo(NOON, 10.0, "first.jpg"), photo(minutes(5), 10.0, "second.jpg")), places = listOf(fixtures.cafe, fixtures.onsen))
        assertEquals("p1", visits.single().near?.place?.id)
        assertTrue(visits.single().cover!!.endsWith("first.jpg"))
        assertNull(build(listOf(photo(NOON, 160.0)), places = listOf(fixtures.cafe)).single().near)
    }

    @Test
    fun `그 날짜의 여행과 시간대를 쓰고 없으면 휴대폰의 시간대를 쓴다`() {
        val trips = listOf(trip("before", "2020-10-01", "2020-10-09"), trip("seoul", "2020-10-10", "2020-10-12", "Asia/Seoul"))
        val visits = build(days(4), trips = trips, device = ZoneId.of("Europe/Paris"))
        assertEquals(listOf("seoul", "seoul", "seoul", null), visits.map { it.tripId })
        assertEquals(listOf("Asia/Seoul", "Europe/Paris"), visits.map { it.zone.id }.distinct())
        // 날짜는 여행의 시간대로 센다. 일본은 이미 10일이다.
        assertEquals("late", build(listOf(photo(Instant.parse("2020-10-09T15:30:00Z"))), trips = listOf(trip("late", "2020-10-10", "2020-10-10"))).single().tripId)
    }

    @Test
    fun `서버가 읽지 못하는 시간대는 보내지 않는다`() {
        assertEquals("UTC", build(listOf(photo(NOON)), device = ZoneId.of("GMT+09:00")).single().zone.id)
    }

    @Test
    fun `이미 저장된 사진 방문은 다시 나오지 않는다`() {
        assertEquals(listOf(minutes(24 * 60)), build(days(2), known = setOf(NOON.toEpochMilli())).map { it.start })
    }

    @Test
    fun `보내는 칸은 방문의 시각과 중심 좌표와 사진 수뿐이다`() {
        val photos = listOf(photo(NOON), photo(minutes(5)), photo(minutes(11)), photo(minutes(24 * 60)))
        val (first, second) = bodies(build(photos, places = listOf(fixtures.cafe), trips = listOf(trip("t1", "2020-10-10", "2020-10-10")))).single()
        assertEquals(
            setOf("id", "source", "state", "arrived_at", "left_at", "timezone", "geom", "trip_id", "photo_count", "dedup_key"), first.keys,
        )
        assertEquals("photo" to "confirmed", first.text("source") to first.text("state"))
        assertEquals("2020-10-10T12:00:00+09:00" to "2020-10-10T12:11:00+09:00", first.text("arrived_at") to first.text("left_at"))
        assertEquals("Asia/Tokyo" to "3", first.text("timezone") to first.text("photo_count"))
        assertEquals(setOf("lat", "lng"), first.getValue("geom").jsonObject.keys)
        assertEquals("t1", first.text("trip_id"))
        assertFalse("left_at" in second || "trip_id" in second) // 사진이 한 장이면 떠난 시각을 모른다
    }

    @Test
    fun `501건은 500건과 1건으로 나눈다`() {
        val rows = VisitBatches.of(build(days(501)), "a", 1)
        assertEquals(listOf(500, 1), rows.map { it.count })
        assertEquals(listOf(500, 1), bodies(build(days(501))).map { it.size })
        assertEquals(2, rows.map { it.id }.distinct().size)
        assertEquals(501, bodies(build(days(501))).flatten().map { it.text("dedup_key") }.distinct().size)
        assertEquals(listOf(500), VisitBatches.of(build(days(500)), "a", 1).map { it.count })
        assertTrue(VisitBatches.of(emptyList(), "a", 1).isEmpty())
    }

    @Test
    fun `중복 키는 다시 가져와도 같고 사람마다 다르다`() {
        // printf 'a|2020-10-10T03:00:00Z|' | shasum -a 256
        assertEquals("98c19890935201e093b20b81956f982b3ca943eeaf658207041db08e80639b28", VisitBatches.dedupKey("a", NOON))
        fun keys(device: String) = bodies(build(days(2), device = ZoneId.of(device))).single().map { it.text("dedup_key") }
        assertEquals(keys("Asia/Tokyo"), keys("Europe/Paris")) // 시간대가 달라도 같은 순간이다
        assertFalse(VisitBatches.dedupKey("a", NOON) == VisitBatches.dedupKey("b", NOON))
    }

    @Test
    fun `문자열에 좌표와 사진 주소가 들어가지 않는다`() {
        val text = "${HistoryFound(build(listOf(photo(NOON))))}"
        assertFalse("content://" in text || "$LAT" in text || "$LNG" in text)
    }
}
