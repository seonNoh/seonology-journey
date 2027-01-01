package com.seonology.journey.core.model

import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.double
import kotlinx.serialization.json.int
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test
import java.security.MessageDigest
import java.time.Duration
import java.time.Instant
import java.time.OffsetDateTime
import kotlin.math.PI

class VisitClustersTest {
    private val file = javaClass.getResource("/discover.json")!!.readBytes()
    private val vectors = Json.parseToJsonElement(file.decodeToString()).jsonObject

    /** 반지름 6,371,000m인 지구에서 남북으로 1m에 해당하는 위도 */
    private val meter = 180 / (PI * 6_371_000)
    private val noon = Instant.parse("2020-10-10T03:00:00Z")

    private fun JsonObject.text(key: String) = getValue(key).jsonPrimitive.content
    private fun JsonObject.number(key: String) = getValue(key).jsonPrimitive.double
    private fun instant(text: String): Instant = OffsetDateTime.parse(text).toInstant()
    private fun photo(minutes: Long, meters: Double = 0.0, category: PlaceCategory? = null) =
        PhotoPoint(noon.plus(Duration.ofMinutes(minutes)), 10.0 + meters * meter, 20.0, category)

    private fun counts(vararg photos: PhotoPoint) = VisitClusters.of(photos.toList()).map { it.count }

    @Test
    fun `서버와 같은 예시 파일을 쓴다`() {
        val hash = MessageDigest.getInstance("SHA-256").digest(file).joinToString("") { "%02x".format(it) }
        assertEquals("6d48b6b57677984802744e24055c69ed3b54b9d7046428a3bd1c5980b91d36af", hash)
    }

    @Test
    fun `예시의 사진 묶음이 모두 같다`() {
        val example = vectors.getValue("clusters").jsonObject
        val photos = example.getValue("photos").jsonArray.map { it as JsonArray }
            .map { (at, lat, lng) -> PhotoPoint(instant(at.jsonPrimitive.content), lat.jsonPrimitive.double, lng.jsonPrimitive.double) }
        val expected = example.getValue("visits").jsonArray.map { it.jsonObject }.map {
            VisitCluster(instant(it.text("start")), instant(it.text("end")), it.getValue("count").jsonPrimitive.int, it.number("lat"), it.number("lng"), it.number("confidence"))
        }
        assertEquals(3, expected.size)
        assertEquals(expected, VisitClusters.of(photos))
        assertEquals(expected, VisitClusters.of(photos.reversed())) // 읽은 순서와 상관없다
    }

    @Test
    fun `예시의 신뢰도가 모두 같다`() {
        val examples = vectors.getValue("photo_visit").jsonArray.map { it.jsonObject }
        assertEquals(4, examples.size)
        for (it in examples) {
            val span = Duration.ofMinutes(it.getValue("minutes").jsonPrimitive.int.toLong())
            assertEquals(it.number("confidence"), VisitClusters.confidence(it.getValue("count").jsonPrimitive.int, span), "$it")
        }
    }

    @Test
    fun `중심에서 200m까지 묶고 공원과 스키장과 동물원은 600m까지 묶는다`() {
        assertEquals(listOf(2), counts(photo(0), photo(30, 199.9)))
        assertEquals(listOf(1, 1), counts(photo(0), photo(30, 200.1)))
        for (category in PlaceCategory.entries) {
            val wide = category in setOf(PlaceCategory.PARK, PlaceCategory.SKI, PlaceCategory.AQUARIUM_ZOO)
            assertEquals(if (wide) listOf(2) else listOf(1, 1), counts(photo(0), photo(30, 599.9, category)), "$category")
            assertEquals(listOf(1, 1), counts(photo(0), photo(30, 600.1, category)), "$category")
        }
    }

    @Test
    fun `3시간까지는 같은 묶음이고 넘으면 새 묶음이다`() {
        assertEquals(listOf(2), counts(photo(0), photo(180)))
        assertEquals(listOf(1, 1), counts(photo(0), photo(181)))
    }

    @Test
    fun `앞뒤로 모두 시속 20km 이상일 때만 한 장짜리 묶음을 버린다`() {
        // 30분에 10km는 시속 20km이다.
        assertEquals(listOf(2, 2), counts(photo(0), photo(10), photo(40, 10_010.0), photo(70, 20_020.0), photo(80, 20_020.0)))
        assertEquals(listOf(2, 1, 2), counts(photo(0), photo(10), photo(40, 9_990.0), photo(70, 20_020.0), photo(80, 20_020.0)))
        assertEquals(listOf(2, 2, 2), counts(photo(0), photo(10), photo(40, 10_010.0), photo(40, 10_010.0), photo(70, 20_020.0), photo(80, 20_020.0)))
        assertEquals(listOf(1), counts(photo(0))) // 앞뒤가 없으면 이동인지 알 수 없다
        assertEquals(emptyList<Int>(), counts())
    }

    @Test
    fun `같은 시각의 사진도 나누는 오류 없이 이동으로 본다`() {
        assertEquals(emptyList<Int>(), counts(photo(0), photo(0, 5_000.0)))
    }

    @Test
    fun `문자열에 좌표가 들어가지 않는다`() {
        val texts = listOf("${photo(0)}", "${VisitClusters.of(listOf(photo(0))).single()}")
        assertTrue(texts.all { "2020-10-10" in it })
        assertFalse(texts.any { "10.0" in it || "20.0" in it })
    }
}
