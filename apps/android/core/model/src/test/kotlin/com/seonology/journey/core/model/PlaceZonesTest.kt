package com.seonology.journey.core.model

import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test
import kotlin.math.PI

class PlaceZonesTest {
    private data class Zone(override val lat: Double, override val lng: Double, override val radiusM: Int) : ZoneInfo

    /** 반지름 6,371,000m인 지구에서 남북으로 1m에 해당하는 위도 */
    private val meter = 180 / (PI * 6_371_000)

    @Test
    fun `직접 찍은 핀과 공개 자료의 좌표만 지오펜스로 등록한다`() {
        listOf(null, "", "user", "overture", "osm", "tourapi", "korea_tourapi", "korea_tourapi_ja", "road_station")
            .forEach { assertTrue(PlaceZones.geofenceAllowed(it), "$it") }
        listOf("google", "google_places", "kakao", "kakao_local", "kakao_navi", "provider", "hotpepper", "Google", "user ", "새 출처")
            .forEach { assertFalse(PlaceZones.geofenceAllowed(it), it) }
    }

    @Test
    fun `카드 좌표의 출처는 서버가 정한 값을 쓰고 불분명하면 검색한 곳을 따른다`() {
        assertEquals("google_places", PlaceZones.coordinateSource(null, "google_places")) // coord_source를 보내지 않는 서버
        assertNull(PlaceZones.coordinateSource(null, null))
        assertEquals("overture", PlaceZones.coordinateSource("overture", "google_places")) // 좌표를 교체한 카드
        assertEquals("google", PlaceZones.coordinateSource("google", null))
        assertEquals("kakao", PlaceZones.coordinateSource("user", "kakao")) // 0013이 user로 적은 카카오 카드
        assertEquals("user", PlaceZones.coordinateSource("user", ""))
        assertFalse(PlaceZones.geofenceAllowed(PlaceZones.coordinateSource("provider", null)))
    }

    @Test
    fun `구역의 경계까지는 안이고 1m라도 벗어나면 밖이다`() {
        val zones = listOf(Zone(10.0, 20.0, 200), Zone(-33.0, 151.0, 50))
        assertTrue(PlaceZones.isPrivate(zones, 10.0, 20.0))
        assertTrue(PlaceZones.isPrivate(zones, 10.0 + 199.99 * meter, 20.0))
        assertFalse(PlaceZones.isPrivate(zones, 10.0 + 201 * meter, 20.0))
        assertEquals(zones[1], PlaceZones.covering(zones, -33.0 - 49 * meter, 151.0))
        assertFalse(PlaceZones.isPrivate(emptyList(), 10.0, 20.0))
    }

    @Test
    fun `날짜 변경선을 넘어도 거리를 바르게 잰다`() {
        assertTrue(PlaceZones.isPrivate(listOf(Zone(0.0, 179.9999, 200)), 0.0, -179.9999))
    }

    @Test
    fun `이름은 전각, 대소문자, 공백, 기호를 무시하고 비교한다`() {
        assertEquals(PlaceText.searchable("Cafe Blue・1号店"), PlaceText.searchable("ＣＡＦＥ　ｂｌｕｅ 1号店"))
        assertEquals("ラーメン", PlaceText.searchable("ラーメン")) // 장음 부호는 글자이다
        assertEquals("", PlaceText.searchable(" ・ "))
    }

    @Test
    fun `모르는 코드는 null이고 아는 코드는 서버의 값과 같다`() {
        assertEquals(22, PlaceCategory.entries.size)
        assertEquals(PlaceCategory.AQUARIUM_ZOO, PlaceCategory.of("aquarium_zoo"))
        assertNull(PlaceCategory.of("casino"))
        assertEquals(listOf("suggested", "confirmed", "rejected"), VisitState.entries.map { "$it" })
        assertEquals(listOf("manual", "photo", "geofence", "timeline", "receipt", "card"), VisitSource.entries.map { "$it" })
    }
}
