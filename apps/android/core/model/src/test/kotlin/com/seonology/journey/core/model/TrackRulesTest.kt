package com.seonology.journey.core.model

import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test
import java.time.LocalDate
import kotlin.math.PI
import kotlin.math.sin
import kotlin.random.Random

/** 좌표는 적도와 본초 자오선 근처의 바다에 지어낸 값이다. */
class TrackRulesTest {
    private data class Zone(override val lat: Double, override val lng: Double, override val radiusM: Int) : ZoneInfo
    private data class Trip(override val status: String, override val endDate: String, override val id: String = "t", override val startDate: String = "2027-01-10") : TripInfo

    /** 적도에서 1m에 해당하는 각도 */
    private val meter = 180 / (PI * 6_371_000)

    /** 원점에서 동쪽으로 [east]m, 북쪽으로 [north]m 떨어진 [minute]분의 위치 */
    private fun at(minute: Double, east: Double, north: Double = 0.0) = TrackPoint((minute * 60_000).toLong(), north * meter, east * meter)

    @Test
    fun `종료일까지만 기록하고 진행 중이 아닌 여행은 기록하지 않는다`() {
        val last = LocalDate.parse("2027-01-11")
        assertTrue(TrackRules.recordable(Trip("ongoing", "2027-01-11"), last))
        assertFalse(TrackRules.recordable(Trip("ongoing", "2027-01-11"), last.plusDays(1)))
        assertFalse(TrackRules.recordable(Trip("planning", "2027-01-11"), last))
        assertFalse(TrackRules.recordable(Trip("completed", "2027-01-11"), last))
        assertFalse(TrackRules.recordable(Trip("ongoing", "날짜 아님"), last))
    }

    @Test
    fun `설정의 값으로 간격을 정하고 끈 상태이면 없다`() {
        assertEquals(60_000L to 50f, TrackPace.of("balanced")!!.let { it.intervalMs to it.minMoveM })
        assertEquals(15_000L to 10f, TrackPace.of("precise")!!.let { it.intervalMs to it.minMoveM })
        assertNull(TrackPace.of("off"))
        assertNull(TrackPace.of(null))
    }

    @Test
    fun `10분 이상 끊기면 구간을 나눈다`() {
        val line = listOf(at(0.0, 0.0), at(9.9, 100.0), at(19.9, 200.0), at(20.0, 300.0))
        assertEquals(listOf(2, 2), TrackRules.split(line, emptyList()).map { it.size })
    }

    @Test
    fun `구역 안의 위치를 빼고 구역 앞뒤를 잇지 않는다`() {
        val zone = Zone(0.0, 0.0, 200)
        val line = listOf(at(0.0, -400.0), at(1.0, -300.0), at(2.0, 0.0), at(3.0, 300.0), at(4.0, 400.0))
        val parts = TrackRules.split(line, listOf(zone))
        assertEquals(listOf(listOf(line[0], line[1]), listOf(line[3], line[4])), parts)
    }

    @Test
    fun `두 위치가 모두 밖에 있어도 선이 구역을 지나면 나눈다`() {
        val zone = listOf(Zone(0.0, 0.0, 200))
        assertEquals(2, TrackRules.split(listOf(at(0.0, -1_000.0), at(1.0, 1_000.0)), zone).size)
        assertEquals(1, TrackRules.split(listOf(at(0.0, -1_000.0, 250.0), at(1.0, 1_000.0, 250.0)), zone).size)
    }

    @Test
    fun `들렀다가 같은 쪽으로 나와도 잇지 않는다`() {
        val line = listOf(at(0.0, 400.0), at(1.0, 300.0), at(2.0, 100.0), at(3.0, 300.0), at(4.0, 400.0))
        assertEquals(listOf(2, 2), TrackRules.split(line, listOf(Zone(0.0, 0.0, 200))).map { it.size })
    }

    @Test
    fun `날짜 변경선을 지나는 선은 짧은 쪽으로 계산한다`() {
        val from = TrackPoint(0, 0.0, 179.999)
        val to = TrackPoint(1, 0.0, -179.999)
        assertTrue(TrackRules.crosses(from, to, listOf(Zone(0.0, 180.0, 50))))
        assertFalse(TrackRules.crosses(from, to, listOf(Zone(0.0, 0.0, 50))))
    }

    @Test
    fun `직선 위의 위치는 빼고 10m 넘게 벗어난 위치는 남긴다`() {
        val straight = (0..20).map { at(it.toDouble(), it * 50.0, if (it % 2 == 0) 0.0 else 9.0) }
        assertEquals(listOf(straight.first(), straight.last()), TrackRules.simplify(straight))
        val corner = listOf(at(0.0, 0.0), at(1.0, 50.0, 11.0), at(2.0, 100.0))
        assertEquals(corner, TrackRules.simplify(corner))
        val loop = listOf(at(0.0, 0.0), at(1.0, 100.0), at(2.0, 100.0, 100.0), at(3.0, 0.0))
        assertEquals(loop, TrackRules.simplify(loop), "출발한 곳으로 돌아와도 모양이 남아야 한다")
    }

    @Test
    fun `줄인 선은 원래 위치에서 10m 안에 있고 기록 제외 구역에 닿지 않는다`() {
        val random = Random(7)
        repeat(200) { round ->
            val line = (0..120).map { at(it / 4.0, it * 30.0, 300 * sin(it / 9.0 + round) + random.nextDouble(-8.0, 8.0)) }
            val zones = listOf(Zone(random.nextDouble(-400.0, 400.0) * meter, random.nextDouble(0.0, 3_600.0) * meter, 150))
            for (part in TrackRules.split(line, zones)) {
                val short = TrackRules.simplify(part)
                for (point in part) {
                    val near = Zone(point.lat, point.lng, 0)
                    // crosses는 구역을 11m 넓혀 본다(반올림 1m, 오차 10m).
                    assertTrue(short.size == 1 || short.zipWithNext().any { (a, b) -> TrackRules.crosses(a, b, listOf(near)) })
                }
                // 넓히지 않은 구역과 줄인 선의 거리를 1m 간격으로 잰다.
                for ((a, b) in short.zipWithNext()) {
                    val steps = TrackRules.lengthM(listOf(a, b)).toInt().coerceAtLeast(1)
                    for (i in 0..steps) {
                        val lat = a.lat + (b.lat - a.lat) * i / steps
                        val lng = a.lng + (b.lng - a.lng) * i / steps
                        assertFalse(PlaceZones.isPrivate(zones, lat, lng))
                    }
                }
            }
        }
    }

    @Test
    fun `Google 문서의 예시와 같은 글자로 바꾼다`() {
        val line = listOf(38.5 to -120.2, 40.7 to -120.95, 43.252 to -126.453)
        assertEquals("_p~iF~ps|U_ulLnnqC_mqNvxq`@", EncodedPolyline.encode(line))
        assertEquals(line, EncodedPolyline.decode("_p~iF~ps|U_ulLnnqC_mqNvxq`@"))
    }

    @Test
    fun `바꾼 선을 다시 읽으면 소수점 다섯째 자리까지 같다`() {
        val random = Random(3)
        val line = List(500) { random.nextDouble(-90.0, 90.0) to random.nextDouble(-180.0, 180.0) } + listOf(90.0 to 180.0, -90.0 to -180.0, 0.0 to 0.0)
        val read = EncodedPolyline.decode(EncodedPolyline.encode(line))!!
        assertEquals(line.size, read.size)
        line.zip(read).forEach { (a, b) ->
            assertEquals(a.first, b.first, 0.0000051)
            assertEquals(a.second, b.second, 0.0000051)
        }
        assertEquals(read, EncodedPolyline.decode(EncodedPolyline.encode(read)))
    }

    @Test
    fun `형식에 맞지 않는 글자는 읽지 않는다`() {
        assertEquals(emptyList<Pair<Double, Double>>(), EncodedPolyline.decode(""))
        listOf("_p~iF", "_p~iF~ps|", "가나", "~~~~~~~~~~~~~~", "!!").forEach { assertNull(EncodedPolyline.decode(it), it) }
    }

    @Test
    fun `문자열에 좌표가 나오지 않는다`() = assertEquals("TrackPoint(7)", TrackPoint(7, 12.5, 34.5).toString())
}
