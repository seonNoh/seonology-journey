package com.seonology.journey.core.model

import java.time.LocalDate
import kotlin.math.IEEErem
import kotlin.math.PI
import kotlin.math.cos
import kotlin.math.hypot

/** 이동 경로의 위치 하나 */
data class TrackPoint(val atMs: Long, val lat: Double, val lng: Double) {
    /** 데이터 클래스의 기본 문자열에는 좌표가 들어 있다. */
    override fun toString() = "TrackPoint($atMs)"
}

/** 기록 간격. [value]는 설정의 `track_mode`와 같다. 끈 상태(`off`)는 여기에 없다. */
enum class TrackPace(val value: String, val intervalMs: Long, val minMoveM: Float) {
    BALANCED("balanced", 60_000, 50f),
    PRECISE("precise", 15_000, 10f),
    ;

    companion object {
        /** 위치를 모아서 받는 시간. 배터리를 아끼려고 한 번에 받는다. */
        const val BATCH_MS = 5 * 60_000L

        fun of(value: String?): TrackPace? = entries.find { it.value == value }
    }
}

/** 이동 경로를 기록하고 선으로 바꾸는 규칙. 기록 제외 구역의 판정은 서버의 `application/media/tracks.go`와 같다. */
object TrackRules {
    /** 이만큼 위치가 없으면 새 구간으로 나눈다. */
    const val GAP_MS = 10 * 60_000L

    /** 이보다 긴 구간은 이어서 나눈다. 쉬지 않고 이동해도 그때까지의 경로를 보낼 수 있다. */
    const val LONG_MS = 60 * 60_000L

    /** 선을 줄일 때 원래 위치에서 벗어날 수 있는 거리 */
    const val TOLERANCE_M = 10.0

    /** 서버에서 구로 계산한 거리와 타원체로 계산한 거리의 차이, 좌표의 반올림 */
    private const val ZONE_SCALE = 1.01
    private const val ZONE_ROUNDING_M = 1.0

    /** 기록할 여행인지. [today]는 여행 시간대의 날짜이며, 종료일이 지나면 진행 중으로 남아 있어도 기록하지 않는다. */
    fun recordable(trip: TripInfo, today: LocalDate): Boolean =
        trip.status == TripStatus.ONGOING.value && runCatching { !today.isAfter(LocalDate.parse(trip.endDate)) }.getOrDefault(false)

    /**
     * 저장하지 않을 위치인지. 줄인 선은 원래 위치에서 [TOLERANCE_M]까지 벗어날 수 있으므로 그만큼 구역을 넓게 본다.
     * 원래 위치가 모두 넓힌 구역 밖에 있으면 줄인 선도 구역에 닿지 않는다.
     */
    fun excluded(zones: List<ZoneInfo>, lat: Double, lng: Double): Boolean = zones.any { distanceM(it.lat, it.lng, lat, lng) <= it.wideM }

    /** [from]과 [to]를 선으로 이어도 되는지. 오래 끊겼거나, 두 위치가 모두 밖에 있어도 그 사이의 선이 구역을 지나면 잇지 않는다. */
    fun joins(from: TrackPoint, to: TrackPoint, zones: List<ZoneInfo>): Boolean = to.atMs - from.atMs < GAP_MS && !crosses(from, to, zones)

    /** 두 위치를 이은 직선이 구역에 닿는지 */
    fun crosses(from: TrackPoint, to: TrackPoint, zones: List<ZoneInfo>): Boolean = zones.any { zone ->
        val plane = Plane(zone.lat, zone.lng)
        // 계산할 수 없는 값(NaN)은 구역에 닿은 것으로 본다.
        !(plane.distanceM(zone.lat, zone.lng, from, to) > zone.wideM)
    }

    /** 시각 순서의 위치를 이어도 되는 구간으로 나눈다. 구역 안의 위치는 뺀다. 위치가 하나뿐인 구간도 그대로 둔다. */
    fun split(points: List<TrackPoint>, zones: List<ZoneInfo>): List<List<TrackPoint>> {
        val lines = mutableListOf<MutableList<TrackPoint>>()
        var cut = true
        for (point in points) {
            if (excluded(zones, point.lat, point.lng)) {
                cut = true
                continue
            }
            if (cut || !joins(lines.last().last(), point, zones)) lines += mutableListOf(point) else lines.last() += point
            cut = false
        }
        return lines
    }

    /** 선에서 [TOLERANCE_M] 안에 있는 위치를 뺀다(Douglas-Peucker). 처음과 끝은 남는다. */
    fun simplify(line: List<TrackPoint>): List<TrackPoint> {
        if (line.size < 3) return line
        val keep = BooleanArray(line.size)
        keep[0] = true
        keep[line.lastIndex] = true
        val ranges = ArrayDeque(listOf(0 to line.lastIndex))
        while (ranges.isNotEmpty()) {
            val (from, to) = ranges.removeLast()
            val plane = Plane(line[from].lat, line[from].lng)
            val far = (from + 1 until to).maxByOrNull { plane.distanceM(line[it].lat, line[it].lng, line[from], line[to]) } ?: continue
            if (plane.distanceM(line[far].lat, line[far].lng, line[from], line[to]) <= TOLERANCE_M) continue
            keep[far] = true
            ranges += from to far
            ranges += far to to
        }
        return line.filterIndexed { i, _ -> keep[i] }
    }

    fun lengthM(line: List<TrackPoint>): Double = line.zipWithNext { a, b -> distanceM(a.lat, a.lng, b.lat, b.lng) }.sum()

    private val ZoneInfo.wideM: Double get() = radiusM * ZONE_SCALE + ZONE_ROUNDING_M + TOLERANCE_M

    /** ([lat], [lng])을 원점으로 한 평면. 짧은 거리의 계산에만 쓴다. */
    private class Plane(private val lat: Double, private val lng: Double) {
        private val shrink = cos(Math.toRadians(lat))

        /** ([pLat], [pLng])에서 선분까지의 거리. 날짜 변경선을 지나는 선도 짧은 쪽으로 잇는다. */
        fun distanceM(pLat: Double, pLng: Double, from: TrackPoint, to: TrackPoint): Double {
            val turn = (from.lng - pLng).IEEErem(360.0)
            val ax = turn * shrink * DEGREE_M
            val bx = (turn + (to.lng - from.lng).IEEErem(360.0)) * shrink * DEGREE_M
            val ay = (from.lat - pLat) * DEGREE_M
            val by = (to.lat - pLat) * DEGREE_M
            val dx = bx - ax
            val dy = by - ay
            val length = dx * dx + dy * dy
            val at = if (length > 0) (-(ax * dx + ay * dy) / length).coerceIn(0.0, 1.0) else 0.0
            return hypot(ax + at * dx, ay + at * dy)
        }
    }

    /** 반지름 6,371km인 구의 위도 1도 */
    private const val DEGREE_M = 6_371_000 * PI / 180
}

/**
 * Google Encoded Polyline. 좌표는 소수점 다섯째 자리(약 1m)까지 남는다.
 * https://developers.google.com/maps/documentation/utilities/polylinealgorithm
 */
object EncodedPolyline {
    private const val SCALE = 1e5

    fun encode(line: List<Pair<Double, Double>>): String = buildString {
        var lastLat = 0L
        var lastLng = 0L
        for ((lat, lng) in line) {
            val nextLat = Math.round(lat * SCALE)
            val nextLng = Math.round(lng * SCALE)
            put(nextLat - lastLat)
            put(nextLng - lastLng)
            lastLat = nextLat
            lastLng = nextLng
        }
    }

    private fun StringBuilder.put(step: Long) {
        var value = (step shl 1) xor (step shr 63)
        while (value >= 0x20) {
            append(((value and 0x1f or 0x20) + 63).toInt().toChar())
            value = value shr 5
        }
        append((value + 63).toInt().toChar())
    }

    /** 위도와 경도의 목록. 형식에 맞지 않으면 null이다. */
    fun decode(text: String): List<Pair<Double, Double>>? {
        val line = mutableListOf<Pair<Double, Double>>()
        var at = 0
        fun step(): Long? {
            var value = 0L
            var shift = 0
            while (true) {
                val chunk = (text.getOrNull(at++) ?: return null).code - 63
                if (chunk !in 0..63 || shift > 30) return null
                value = value or ((chunk and 0x1f).toLong() shl shift)
                if (chunk < 0x20) return (value shr 1) xor -(value and 1)
                shift += 5
            }
        }
        var lat = 0L
        var lng = 0L
        while (at < text.length) {
            lat += step() ?: return null
            lng += step() ?: return null
            val point = lat / SCALE to lng / SCALE
            if (point.first !in -90.0..90.0 || point.second !in -180.0..180.0) return null
            line += point
        }
        return line
    }
}
