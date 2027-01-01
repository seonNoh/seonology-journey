package com.seonology.journey.feature.places.visited

import com.seonology.journey.api.model.CountryCode
import com.seonology.journey.core.database.AreaVisits
import com.seonology.journey.feature.places.PlaceFixtures
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/**
 * 적도 위의 지어낸 땅. 왼쪽(01000)과 오른쪽(01001)이 가운데 선을 함께 쓰고, 왼쪽에는 구멍이 있으며 오른쪽은 떨어진 섬을 하나 더 가진다.
 * 오른쪽은 가운데 선을 거꾸로(-1) 지난다.
 */
internal fun topology(left: String = "01000", right: String = "01001") = """{"type":"Topology","transform":{"scale":[0.01,0.01],"translate":[150,0]},
    "arcs":[[[100,0],[0,100]],[[100,100],[-100,0],[0,-100],[100,0]],[[100,0],[100,0],[0,100],[-100,0]],[[20,20],[20,0],[0,20],[-20,0],[0,-20]],[[300,0],[10,0],[0,10],[-10,-10]]],
    "objects":{"areas":{"type":"GeometryCollection","geometries":[
      {"type":"Polygon","arcs":[[0,1],[3]],"properties":{"code":"$left","name":"左町","prefecture":"海県"}},
      {"type":"MultiPolygon","arcs":[[[2,-1]],[[4]]],"properties":{"code":"$right","name":"右町","prefecture":"海県"}}]}}}"""

class AreaMapTest {
    @Test
    fun `이웃한 지역이 함께 쓰는 선과 거꾸로 지나는 선을 이어 경계를 만든다`() {
        val map = AreaMap.parse(topology())
        assertEquals(listOf("01000", "01001"), map.shapes.map { it.code })
        assertEquals(listOf(2, 2), map.shapes.map { it.rings.size })
        assertEquals("01000", map.at(0.1f, -0.1f)?.code)
        assertEquals("01001", map.at(1.5f, -0.5f)?.code)
        assertEquals("01001", map.at(3.07f, -0.03f)?.code) // 떨어진 섬
        assertNull(map.at(0.3f, -0.3f)) // 왼쪽의 구멍
        assertNull(map.at(2.5f, -0.5f)) // 바다
        assertEquals(3.1f, map.bounds.width, 0.01f)
    }

    @Test
    fun `경계가 아닌 글은 읽지 않는다`() {
        for (text in listOf("<!doctype html><html></html>", "{}", """{"type":"Topology","transform":{"scale":[1,1],"translate":[0,0]},"arcs":[],"objects":{}}""")) {
            assertTrue(text, runCatching { AreaMap.parse(text) }.isFailure)
        }
    }

    @Test
    fun `도쿄는 먼 섬을 빼고 화면에 맞춘다`() {
        val map = AreaMap.parse(topology("13101", "13421"))
        assertEquals(1f, map.focus.width, 0.01f)
        assertEquals(3.1f, map.bounds.width, 0.01f)
        assertEquals("13421", map.at(1.5f, -0.5f)?.code) // 옮겨서 보면 누를 수 있다
    }

    @Test
    fun `휴대폰의 방문 수를 우선하고 이름과 쓴 돈은 서버의 집계에서 가져온다`() {
        val local = listOf(
            AreaVisits("01000", 5, "2020-10-11", "2020-12-20"), AreaVisits("13101", 1, "2020-11-01", "2020-11-01"),
            AreaVisits("13000", 9, "2020-11-01", "2020-11-01"), AreaVisits("KR-11110", 2, "2020-11-01", "2020-11-02"),
        )
        val japan = AreaBook.merge(CountryCode.JP, PlaceFixtures().areas(), local)
        assertEquals(listOf("01000" to 5, "13101" to 1), japan.map { it.code to it.visitCount }) // 소속이 정해지지 않은 13000은 뺀다
        assertEquals(listOf(5_320L, null), japan.map { it.spentMinorJpy })
        assertEquals("2020-12-20", japan.first().lastOn)
        assertEquals(listOf("KR-11110"), AreaBook.merge(CountryCode.KR, null, local).map { it.code })
        assertEquals("01", AreaBook.mainPrefecture(japan))
        assertEquals("01", AreaBook.mainPrefecture(emptyList()))
        assertNull(AreaBook.prefectureOf("KR-11110"))
        assertEquals("kr.topojson" to "jp-47.topojson", AreaBoundaries.fileName(null) to AreaBoundaries.fileName("47"))
    }

    @Test
    fun `일본어 화면에서는 한국 지역의 이름을 로마자로 적는다`() {
        val names = mapOf(
            "종로구" to "Jongno-gu", "중구" to "Jung-gu", "강릉시" to "Gangneung-si", "울릉군" to "Ulleung-gun", "해운대구" to "Haeundae-gu", "신안군" to "Sinan-gun",
            "철원군" to "Cheorwon-gun", "밀양시" to "Miryang-si", "횡성군" to "Hoengseong-gun", "합천군" to "Hapcheon-gun", "김해시" to "Gimhae-si",
            "계룡시" to "Gyeryong-si", "시흥시" to "Siheung-si", "관악구" to "Gwanak-gu", "고양시덕양구" to "Goyang-si Deogyang-gu", "안산시상록구" to "Ansan-si Sangnok-gu",
            "창원시마산합포구" to "Changwon-si Masanhappo-gu", "서귀포시" to "Seogwipo-si", "울진군" to "Uljin-gun", "의령군" to "Uiryeong-gun",
        )
        assertEquals(names, names.mapValues { (name, _) -> AreaNames.shown(name, japanese = true) })
        assertEquals("종로구", AreaNames.shown("종로구", japanese = false))
        assertEquals("札幌市", AreaNames.shown("札幌市", japanese = true))
        assertFalse(AreaNames.KR_REGIONS.size != 16)
    }
}
