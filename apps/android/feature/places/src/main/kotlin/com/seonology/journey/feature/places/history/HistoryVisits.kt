package com.seonology.journey.feature.places.history

import com.seonology.journey.core.database.PlaceSummary
import com.seonology.journey.core.database.TripRow
import com.seonology.journey.core.database.VisitBatchRow
import com.seonology.journey.core.media.history.HistoryPhoto
import com.seonology.journey.core.model.PhotoPoint
import com.seonology.journey.core.model.PlaceCategory
import com.seonology.journey.core.model.PlaceZones
import com.seonology.journey.core.model.Uuid7
import com.seonology.journey.core.model.VisitClusters
import com.seonology.journey.core.model.VisitSource
import com.seonology.journey.core.model.VisitState
import com.seonology.journey.core.model.ZoneInfo
import com.seonology.journey.core.model.distanceM
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import java.security.MessageDigest
import java.time.Instant
import java.time.LocalDate
import java.time.ZoneId
import java.time.ZonedDateTime
import java.time.format.DateTimeFormatter
import kotlin.math.abs

/**
 * 지난 사진에서 찾은 방문 하나. 사람이 고르기 전에는 이 휴대폰의 메모리에만 있다.
 * [near]는 가까이에 있는 저장된 장소, [cover]는 첫 사진의 주소이다. 두 값은 고르는 데만 쓰고 보내지 않는다.
 */
data class HistoryVisit(
    val id: Int,
    val start: Instant,
    val end: Instant,
    val zone: ZoneId,
    val count: Int,
    val lat: Double,
    val lng: Double,
    val tripId: String? = null,
    val near: PlaceSummary? = null,
    val cover: String? = null,
) {
    val startsAt: ZonedDateTime get() = start.atZone(zone)
    val endsAt: ZonedDateTime get() = end.atZone(zone)

    /** 데이터 클래스의 기본 문자열에는 좌표가 들어 있다. */
    override fun toString() = "HistoryVisit($id)"
}

internal object HistoryVisits {
    /** 사진이 장소에 들어 있다고 보는 거리. 서버가 장소 후보를 찾는 거리와 같다. */
    private const val PLACE_M = 150.0
    private const val METERS_PER_DEGREE = 111_000.0

    /**
     * 사진을 방문으로 묶는다. [zones] 안의 사진은 묶기 전에 버리고, 묶음의 중심이 구역 안이면 그 방문도 버린다.
     * [known]은 이미 저장된 사진 방문의 도착 시각이다. 다시 가져올 때 같은 방문을 또 고르지 않게 한다.
     */
    fun build(
        photos: List<HistoryPhoto>,
        zones: List<ZoneInfo>,
        places: List<PlaceSummary>,
        trips: List<TripRow>,
        known: Set<Long>,
        device: ZoneId,
    ): List<HistoryVisit> {
        val kept = photos.filterNot { PlaceZones.isPrivate(zones, it.location.lat, it.location.lng) }
        val points = kept.map { PhotoPoint(it.takenAt, it.location.lat, it.location.lng, PlaceCategory.of(nearest(places, it.location.lat, it.location.lng)?.place?.category)) }
        val byTime = kept.groupBy { it.takenAt }
        return VisitClusters.of(points)
            .filterNot { PlaceZones.isPrivate(zones, it.lat, it.lng) || it.start.toEpochMilli() in known }
            .mapIndexed { i, cluster ->
                val trip = tripAt(trips, cluster.start)
                HistoryVisit(
                    id = i, start = cluster.start, end = cluster.end, zone = trip?.let { zone(it.timezone) } ?: zone(device.id) ?: UTC,
                    count = cluster.count, lat = cluster.lat, lng = cluster.lng, tripId = trip?.id, near = nearest(places, cluster.lat, cluster.lng),
                    cover = byTime.getValue(cluster.start).minBy { distanceM(it.location.lat, it.location.lng, cluster.lat, cluster.lng) }.uri,
                )
            }
    }

    private fun nearest(places: List<PlaceSummary>, lat: Double, lng: Double): PlaceSummary? = places
        .filter { abs(it.place.lat - lat) <= PLACE_M / METERS_PER_DEGREE } // 사진 수천 장을 비교하므로 먼 곳은 위도만 보고 거른다
        .map { it to distanceM(lat, lng, it.place.lat, it.place.lng) }
        .filter { it.second <= PLACE_M }
        .minByOrNull { it.second }?.first

    /** 그 날짜의 여행. 날짜가 겹치면 나중에 시작한 여행을 고른다. */
    private fun tripAt(trips: List<TripRow>, at: Instant): TripRow? = trips.filter { trip ->
        val date = zone(trip.timezone)?.let { at.atZone(it).toLocalDate() } ?: return@filter false
        date in LocalDate.parse(trip.startDate)..LocalDate.parse(trip.endDate)
    }.maxByOrNull { it.startDate }

    /** 서버는 지역 이름으로 된 시간대만 받는다. `GMT+09:00` 같은 이름이 하나라도 있으면 묶음 전체가 거절된다. */
    private fun zone(id: String): ZoneId? = if (id in ZoneId.getAvailableZoneIds()) ZoneId.of(id) else null

    private val UTC = ZoneId.of("UTC")
}

/** 고른 방문으로 `/visits:batch`의 본문을 만든다. 보내는 값은 [body]에 적은 칸뿐이다. */
internal object VisitBatches {
    /** 서버가 한 번에 받는 방문의 수 */
    const val SIZE = 500

    fun of(visits: List<HistoryVisit>, user: String, now: Long): List<VisitBatchRow> = visits.chunked(SIZE).map { chunk ->
        val body = JsonObject(mapOf("visits" to JsonArray(chunk.map { body(it, user) })))
        VisitBatchRow(id = Uuid7.next(), body = body.toString(), count = chunk.size, createdAt = now)
    }

    private fun body(visit: HistoryVisit, user: String): JsonObject = buildJsonObject {
        put("id", Uuid7.next())
        put("source", VisitSource.PHOTO.value)
        put("state", VisitState.CONFIRMED.value)
        put("arrived_at", visit.startsAt.format(DateTimeFormatter.ISO_OFFSET_DATE_TIME))
        if (visit.end > visit.start) put("left_at", visit.endsAt.format(DateTimeFormatter.ISO_OFFSET_DATE_TIME))
        put("timezone", visit.zone.id)
        put("geom", buildJsonObject { put("lat", visit.lat); put("lng", visit.lng) })
        visit.tripId?.let { put("trip_id", it) }
        put("photo_count", visit.count)
        put("dedup_key", dedupKey(user, visit.start))
    }

    /** `sha256(사용자|시작 시각|장소 번호)`. 사진으로 찾은 방문에는 장소 번호가 없다. 시각은 시간대가 바뀌어도 같도록 UTC로 적는다. */
    fun dedupKey(user: String, start: Instant, placeId: String = ""): String =
        MessageDigest.getInstance("SHA-256").digest("$user|$start|$placeId".toByteArray()).joinToString("") { "%02x".format(it) }
}
