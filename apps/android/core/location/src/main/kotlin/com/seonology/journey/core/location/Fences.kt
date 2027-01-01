package com.seonology.journey.core.location

import com.seonology.journey.api.model.GeofencePlan
import com.seonology.journey.api.model.GeofenceRequest
import com.seonology.journey.core.database.GeofenceItemDao
import com.seonology.journey.core.database.GeofenceItemRow
import com.seonology.journey.core.database.PrivateZoneDao
import com.seonology.journey.core.model.GeofenceKind
import com.seonology.journey.core.model.GeofenceTarget
import com.seonology.journey.core.model.PlaceText
import com.seonology.journey.core.model.PlaceZones
import com.seonology.journey.core.model.distanceM
import com.seonology.journey.core.network.PlacesApi
import com.seonology.journey.core.network.coarse
import kotlinx.coroutines.withTimeoutOrNull
import javax.inject.Inject

/** 서버가 고른 주변의 알림 구역. 연결되지 않으면 null이고, 부른 쪽은 마지막으로 저장한 목록을 쓴다. */
fun interface FenceSource {
    suspend fun near(point: GeoPoint): GeofencePlan?
}

class ApiFenceSource @Inject constructor(private val api: PlacesApi) : FenceSource {
    override suspend fun near(point: GeoPoint): GeofencePlan? =
        withTimeoutOrNull(TIMEOUT_MS) { attempt { api.geofences(GeofenceRequest(coarse(point.lat, point.lng))) } }

    private companion object {
        const val TIMEOUT_MS = 20_000L
    }
}

internal val GeofenceItemRow.type: GeofenceKind? get() = GeofenceKind.of(kind)

/** 도착과 머무름을 함께 감지하는 구역은 `enter`와 [GeofenceItemRow.dwellMinutes]로 나타낸다. 서버의 형식과 같다. */
internal fun GeofenceTarget.row(expiresAtMs: Long) = GeofenceItemRow(
    id = requestId,
    kind = kind.value,
    refId = refId,
    name = name,
    lat = lat,
    lng = lng,
    radiusM = radiusM,
    transition = when {
        kind == GeofenceKind.MOVE -> "exit"
        kind.onEnter -> "enter"
        else -> "dwell"
    },
    dwellMinutes = dwellMinutes,
    expiresAtMs = expiresAtMs,
)

internal fun GeofenceItemRow.target(): GeofenceTarget? = type?.let { GeofenceTarget(it, refId, name, lat, lng, dwellMinutes, radiusM) }

/** [point]에서 구역의 중심까지의 거리. 위치를 모르면 0이라 순서에 영향을 주지 않는다. */
internal fun GeofenceItemRow.distance(point: GeoPoint?): Double = point?.let { distanceM(it.lat, it.lng, lat, lng) } ?: 0.0

/** 일정과 찜처럼 서로 다른 구역이 같은 장소를 가리키는지. 출처가 달라 좌표가 조금씩 다르므로 이름과 거리를 함께 본다. */
internal fun samePlace(a: GeofenceItemRow, b: GeofenceItemRow): Boolean {
    if (a.refId == b.refId) return true
    if (distanceM(a.lat, a.lng, b.lat, b.lng) > SAME_PLACE_M) return false
    val (short, long) = listOf(a.name, b.name).map(PlaceText::searchable).sortedBy { it.length }
    return short.length >= 2 && short in long
}

private const val SAME_PLACE_M = 100.0

/** 신호를 보낸 구역. 기록 제외 구역 안의 신호와, 기록 제외 구역 안에 있는 곳은 모두 버린다. */
class SignaledFences @Inject constructor(private val items: GeofenceItemDao, private val zones: PrivateZoneDao) {
    suspend fun of(ids: List<String>, point: GeoPoint?): List<GeofenceItemRow> = visible(ids.mapNotNull { items.find(it) }, point)

    /** 지금 등록된 모든 구역 */
    suspend fun active(nowMs: Long, point: GeoPoint?): List<GeofenceItemRow> = visible(items.active(nowMs), point)

    private suspend fun visible(rows: List<GeofenceItemRow>, point: GeoPoint?): List<GeofenceItemRow> {
        val private = zones.all()
        if (point != null && PlaceZones.isPrivate(private, point.lat, point.lng)) return emptyList()
        return rows.filter { it.type != GeofenceKind.MOVE && !PlaceZones.isPrivate(private, it.lat, it.lng) }
    }
}
