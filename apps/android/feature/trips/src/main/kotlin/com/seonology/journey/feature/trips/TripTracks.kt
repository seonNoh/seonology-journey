package com.seonology.journey.feature.trips

import com.seonology.journey.api.model.Track
import com.seonology.journey.api.model.TripDay
import com.seonology.journey.core.database.TrackPointRow
import com.seonology.journey.core.database.TrackRow
import com.seonology.journey.core.model.EncodedPolyline
import com.seonology.journey.core.model.TrackPoint
import com.seonology.journey.core.model.TrackRules
import com.seonology.journey.core.model.ZoneInfo
import java.time.Instant
import java.time.ZoneId

/**
 * 지도에 그리는 이동 경로의 선. [points]는 위도와 경도이다.
 * [gap]은 기록이 끊긴 사이를 잇는 점선이며 내 경로에만 있다. [dayId]가 null이면 두 날짜에 걸친 선이다.
 */
data class MapLine(val points: List<Pair<Double, Double>>, val mine: Boolean, val gap: Boolean = false, val dayId: String? = null) {
    override fun toString() = "MapLine(${points.size}, $mine, $gap)"
}

object TripTracks {
    private class Part(val line: List<TrackPoint>, val dayId: String?)

    /**
     * 저장된 경로와 아직 보내지 않은 내 위치를 선으로 바꾼다.
     *
     * 상대의 구간 사이는 잇지 않는다. 이으면 기록 제외 구역 때문에 끊긴 자리가 드러난다.
     * 누구의 경로인지 모를 때([me]가 null)도 상대의 경로로 본다. 내 경로도 구역을 지나는 사이는 잇지 않는다.
     */
    fun lines(tracks: List<TrackRow>, points: List<TrackPointRow>, me: String?, zones: List<ZoneInfo>, days: List<TripDay>, timezone: String?): List<MapLine> {
        val zone = runCatching { ZoneId.of(timezone) }.getOrDefault(ZoneId.systemDefault())
        val (own, partner) = tracks.partition { me != null && it.userSub == me }
        val live = points.groupBy { it.segment }.values.flatMap { rows -> TrackRules.split(rows.map { TrackPoint(it.recordedAtMs, it.lat, it.lng) }, zones) }
            .filter { it.size > 1 }
            .map { line ->
                val date = Instant.ofEpochMilli(line.first().atMs).atZone(zone).toLocalDate().toString()
                Part(line, days.find { it.travelDate == date }?.id)
            }
        val mine = (own.mapNotNull(::part) + live).sortedBy { it.line.first().atMs }
        return partner.mapNotNull(::part).map { it.toLine(mine = false) } +
            mine.zipWithNext().mapNotNull { (before, after) -> gap(before, after, zones) } +
            mine.map { it.toLine(mine = true) }
    }

    /** 고른 날짜의 선. 날짜에 배정하지 않은 일정만 볼 때는 그리지 않는다. */
    fun visible(lines: List<MapLine>, day: String): List<MapLine> = if (day == PlanList.ALL) lines else lines.filter { it.dayId == day }

    private fun Part.toLine(mine: Boolean) = MapLine(line.map { it.lat to it.lng }, mine, dayId = dayId)

    /** 선의 처음과 끝만 시각이 있다. 가운데의 시각은 쓰지 않는다. */
    private fun part(row: TrackRow): Part? {
        val line = decode<Track>(row.payload)?.let { EncodedPolyline.decode(it.polyline) }?.takeIf { it.size > 1 } ?: return null
        return Part(line.mapIndexed { i, (lat, lng) -> TrackPoint(if (i == line.lastIndex) row.endedAtMs else row.startedAtMs, lat, lng) }, row.dayId)
    }

    /**
     * 내 경로가 끊긴 사이. 10분이 지나지 않았는데 끊긴 곳은 기록 제외 구역에 들른 것이므로 잇지 않는다.
     * 긴 구간을 나눈 곳은 앞뒤의 위치가 같아 이을 것이 없다.
     */
    private fun gap(before: Part, after: Part, zones: List<ZoneInfo>): MapLine? {
        val from = before.line.last()
        val to = after.line.first()
        if (to.atMs - from.atMs < TrackRules.GAP_MS || TrackRules.crosses(from, to, zones)) return null
        return MapLine(listOf(from.lat to from.lng, to.lat to to.lng), mine = true, gap = true, dayId = before.dayId.takeIf { it == after.dayId })
    }
}
