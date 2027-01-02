package com.seonology.journey.core.media

import java.time.Duration
import java.time.Instant
import java.time.LocalDate
import java.time.ZoneId
import kotlin.math.asin
import kotlin.math.cos
import kotlin.math.pow
import kotlin.math.sin
import kotlin.math.sqrt

data class GeoPoint(val lat: Double, val lng: Double)

data class ScannedMedia(val id: String, val path: String, val takenAt: Instant, val location: GeoPoint?, val ownedByApp: Boolean = false) {
    /** 데이터 클래스의 기본 문자열에는 좌표가 들어 있다. */
    override fun toString() = "ScannedMedia($id, $takenAt)"
}

/** 앞서 여행 사진으로 판정한, 위치가 있는 사진. 위치가 없는 사진과 시각을 비교할 때만 쓴다. */
data class PlacedMedia(val takenAt: Instant, val tripId: String)

/** [stops]는 일정 카드와 숙소의 위치이다. */
data class TripWindow(val id: String, val start: LocalDate, val end: LocalDate, val zone: ZoneId, val stops: List<GeoPoint>)

sealed interface UploadDecision {
    data class Upload(val tripId: String) : UploadDecision

    /** 「확인할 사진」에 모아 사람이 고른다. */
    data class Ask(val tripId: String) : UploadDecision
    data object Skip : UploadDecision
}

/** 새로 찍은 사진 가운데 여행 사진만 고른다. 휴대폰 안에서만 판단하고 제외한 사진의 정보는 보내지 않는다. */
object AutoUploadRule {
    private const val NEAR_METERS = 50_000.0
    const val CAMERA_FOLDER = "DCIM/Camera/"

    /** 위치가 없는 사진이 따라갈 사진과의 간격 */
    val neighbour: Duration = Duration.ofMinutes(60)

    /** [earlier]는 이번에 찾은 사진보다 먼저 판정한 사진이다. */
    fun decide(media: List<ScannedMedia>, trips: List<TripWindow>, earlier: List<PlacedMedia> = emptyList()): Map<String, UploadDecision> {
        val camera = media.filter { it.ownedByApp || it.path.startsWith(CAMERA_FOLDER) }
        val result = media.associateTo(linkedMapOf<String, UploadDecision>()) { it.id to UploadDecision.Skip }
        val placed = earlier.toMutableList()
        for (item in camera) {
            val candidates = trips.filter { item.takenAt in window(it) }.ifEmpty { continue }
            val near = item.location?.let { at ->
                candidates.mapNotNull { trip -> trip.stops.minOfOrNull { distance(at, it) }?.let { trip to it } }
                    .filter { it.second <= NEAR_METERS }.minByOrNull { it.second }?.first
            }
            result[item.id] = if (near == null) UploadDecision.Ask(closest(candidates, item).id) else UploadDecision.Upload(near.id)
            if (near != null) placed += PlacedMedia(item.takenAt, near.id)
        }
        // 위치가 없는 사진은 앞뒤 60분 안의 여행 사진을 따라간다.
        for (item in camera.filter { it.location == null && result[it.id] is UploadDecision.Ask }) {
            placed.map { it.tripId to Duration.between(it.takenAt, item.takenAt).abs() }.filter { it.second <= neighbour }
                .minByOrNull { it.second }?.let { result[item.id] = UploadDecision.Upload(it.first) }
        }
        return result
    }

    /** 여행지 시간으로 시작 전날부터 종료 다음 날까지 */
    fun window(trip: TripWindow): ClosedRange<Instant> =
        trip.start.minusDays(1).atStartOfDay(trip.zone).toInstant()..trip.end.plusDays(2).atStartOfDay(trip.zone).toInstant().minusMillis(1)

    private fun closest(trips: List<TripWindow>, item: ScannedMedia) =
        trips.minBy { Duration.between(it.start.atStartOfDay(it.zone).toInstant(), item.takenAt).abs() }

    fun distance(a: GeoPoint, b: GeoPoint): Double {
        val lat = Math.toRadians(b.lat - a.lat)
        val lng = Math.toRadians(b.lng - a.lng)
        val h = sin(lat / 2).pow(2) + cos(Math.toRadians(a.lat)) * cos(Math.toRadians(b.lat)) * sin(lng / 2).pow(2)
        return 2 * 6_371_008.8 * asin(sqrt(h))
    }
}
