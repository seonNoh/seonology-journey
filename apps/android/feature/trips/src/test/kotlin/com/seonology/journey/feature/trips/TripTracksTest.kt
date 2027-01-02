package com.seonology.journey.feature.trips

import com.seonology.journey.core.database.TrackPointRow
import com.seonology.journey.core.database.TrackRow
import com.seonology.journey.core.model.EncodedPolyline
import com.seonology.journey.core.model.ZoneInfo
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test
import java.time.Instant

/** 좌표는 지어낸 값이다. */
class TripTracksTest {
    private data class Zone(override val lat: Double, override val lng: Double, override val radiusM: Int) : ZoneInfo

    private val days = listOf(Fixtures.day(1, "2020-12-24"), Fixtures.day(2, "2020-12-25"))

    /** 여행지의 12월 24일 9시부터 [from]분에서 [to]분까지, 위도 [lat]에서 북쪽으로 0.01도 이동한 구간 */
    private fun track(id: String, sub: String, from: Long, to: Long, lat: Double, day: String? = "d1", polyline: String? = null): TrackRow {
        val line = polyline ?: EncodedPolyline.encode(listOf(lat to 20.0, lat + 0.01 to 20.0))
        val (start, end) = listOf(from, to).map { BASE + it * 60_000 }
        val payload = """{"id":"$id","trip_id":"t1","user_sub":"$sub","mode":"unknown","started_at":"${Instant.ofEpochMilli(start)}","ended_at":"${Instant.ofEpochMilli(end)}",
            "polyline":"${line.replace("\\", "\\\\")}","distance_m":1112,"version":1}"""
        return TrackRow(id, "t1", day, sub, "unknown", start, end, 1112, payload)
    }

    private fun lines(tracks: List<TrackRow>, points: List<TrackPointRow> = emptyList(), me: String? = "me", zones: List<ZoneInfo> = emptyList()) =
        TripTracks.lines(tracks, points, me, zones, days, "Asia/Tokyo")

    @Test
    fun `내 구간 사이만 점선으로 잇고 상대의 구간 사이는 잇지 않는다`() {
        val both = listOf(track("a", "me", 0, 10, 10.0), track("b", "me", 30, 40, 10.02), track("c", "you", 0, 10, 11.0), track("d", "you", 30, 40, 11.02))
        val lines = lines(both)
        assertEquals(listOf(MapLine(listOf(10.01 to 20.0, 10.02 to 20.0), mine = true, gap = true, dayId = "d1")), lines.filter { it.gap })
        assertEquals(2, lines.count { it.mine && !it.gap })
        val partner = lines.filter { !it.mine }
        assertEquals(listOf(listOf(11.0 to 20.0, 11.01 to 20.0), listOf(11.02 to 20.0, 11.03 to 20.0)), partner.map { it.points })
        assertTrue(partner.none { it.gap })
    }

    @Test
    fun `내가 누구인지 모르면 어느 구간도 잇지 않는다`() {
        val lines = lines(listOf(track("a", "me", 0, 10, 10.0), track("b", "me", 30, 40, 10.02)), me = null)
        assertEquals(2, lines.size)
        assertTrue(lines.none { it.gap || it.mine })
    }

    @Test
    fun `내 경로도 기록 제외 구역에서 끊긴 사이는 잇지 않는다`() {
        val apart = listOf(track("a", "me", 0, 10, 10.0), track("b", "me", 30, 40, 10.02))
        assertTrue(lines(apart, zones = listOf(Zone(10.015, 20.0, 200))).none { it.gap })
        assertEquals(1, lines(apart, zones = listOf(Zone(10.5, 20.0, 200))).count { it.gap })
        // 10분이 지나지 않았는데 끊긴 곳은 구역에 들렀다가 같은 쪽으로 나온 것이다.
        assertTrue(lines(listOf(track("a", "me", 0, 10, 10.0), track("b", "me", 15, 20, 10.02))).none { it.gap })
    }

    @Test
    fun `아직 보내지 않은 위치도 여행지의 날짜에 맞춰 그린다`() {
        fun point(minute: Long, lat: Double, segment: Int) = TrackPointRow(0, "t1", BASE + minute * 60_000, lat, 20.0, 10.0, segment)
        val points = listOf(point(60, 10.03, 0), point(61, 10.031, 0), point(15 * 60, 10.04, 1), point(15 * 60 + 1, 10.041, 1), point(20 * 60, 10.05, 2))
        val lines = lines(listOf(track("a", "me", 0, 10, 10.0)), points)
        assertEquals(listOf("d1", "d1", "d2"), lines.filter { !it.gap }.map { it.dayId }) // 24일 9시, 10시, 25일 0시
        assertEquals(listOf("d1", null), lines.filter { it.gap }.map { it.dayId })
        assertEquals(lines, TripTracks.visible(lines, PlanList.ALL))
        assertEquals(3, TripTracks.visible(lines, "d1").size)
        assertEquals(1, TripTracks.visible(lines, "d2").size)
        assertTrue(TripTracks.visible(lines, PlanList.UNASSIGNED).isEmpty())
    }

    @Test
    fun `읽을 수 없는 선은 그리지 않는다`() = assertTrue(lines(listOf(track("a", "me", 0, 10, 10.0, polyline = "!!"), track("b", "you", 0, 10, 10.0, polyline = ""))).isEmpty())

    private companion object {
        /** 여행지의 12월 24일 9시 */
        val BASE = Instant.parse("2020-12-24T00:00:00Z").toEpochMilli()
    }
}
