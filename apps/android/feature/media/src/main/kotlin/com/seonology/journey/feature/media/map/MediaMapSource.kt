package com.seonology.journey.feature.media.map

import com.seonology.journey.api.model.MediaItem
import com.seonology.journey.core.database.MediaDao
import com.seonology.journey.core.database.MediaPoint
import com.seonology.journey.core.database.MediaRow
import com.seonology.journey.core.network.ApiJson
import com.seonology.journey.core.network.MediaApi
import com.seonology.journey.core.network.mapBox
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.withTimeoutOrNull
import javax.inject.Inject
import kotlin.math.pow
import kotlin.math.round

/** 지도의 사각형. [west]가 [east]보다 크면 날짜 변경선을 넘는다. */
internal data class MapBounds(val west: Double, val south: Double, val east: Double, val north: Double) {
    /** 서버와 Room은 서쪽이 동쪽보다 큰 사각형을 받지 않는다. */
    fun split(): List<MapBounds> = if (west <= east) listOf(this) else listOf(copy(east = 180.0), copy(west = -180.0))

    override fun toString() = "MapBounds"
}

/** 지금 보이는 범위. [zoom]은 서버가 받는 정수 배율이다. */
internal data class MapViewport(val bounds: MapBounds, val zoom: Int)

/** 지도의 묶음 하나. 대표 사진은 [mediaId]이다. */
internal data class MapCluster(val mediaId: String, val lat: Double, val lng: Double, val count: Int, val thumbUrl: String?) {
    override fun toString() = "MapCluster($mediaId, $count)"
}

/** [local]이면 휴대폰에 저장된 사진으로 묶은 것이다. */
internal data class MapClusters(val items: List<MapCluster> = emptyList(), val local: Boolean = false)

internal object MapGrid {
    const val MAX_ZOOM = 24

    /** 64픽셀 칸 하나의 크기(도). 서버의 묶음과 같은 식이다. */
    fun cellSize(zoom: Int): Double = 360.0 / 2.0.pow(zoom) / 4

    /** 0을 더해 -0.0을 0.0으로 바꾼다. 둘을 다른 칸으로 세면 적도와 본초 자오선에서 묶음이 나뉜다. */
    private fun index(degrees: Double, size: Double): Double = round(degrees / size) + 0.0

    /** [cluster]가 든 칸. 묶음을 눌렀을 때 그 안의 사진을 찾는다. */
    fun cell(cluster: MapCluster, zoom: Int): MapBounds {
        val size = cellSize(zoom)
        val x = index(cluster.lng, size) * size
        val y = index(cluster.lat, size) * size
        return MapBounds(
            west = (x - size / 2).coerceAtLeast(-180.0), south = (y - size / 2).coerceAtLeast(-90.0),
            east = (x + size / 2).coerceAtMost(180.0), north = (y + size / 2).coerceAtMost(90.0),
        )
    }

    /** 대표는 즐겨찾기한 사진, 최근에 찍은 사진 순서이다. */
    fun cluster(points: List<MediaPoint>, zoom: Int): List<MapCluster> {
        val size = cellSize(zoom)
        return points.groupBy { index(it.lng, size) to index(it.lat, size) }.values.map { cell ->
            val cover = cell.maxWith(compareBy({ it.isFavorite }, { it.takenAtMs }, { it.id }))
            MapCluster(cover.id, cell.sumOf { it.lat } / cell.size, cell.sumOf { it.lng } / cell.size, cell.size, null)
        }
    }

    /** 모든 사진이 들어가는 가장 좁은 범위. 날짜 변경선 양쪽에 사진이 있으면 태평양 쪽으로 잇는다. */
    fun around(points: List<MediaPoint>): MapBounds? {
        if (points.isEmpty()) return null
        val lngs = points.map { it.lng }.distinct().sorted()
        // 사진이 없는 가장 넓은 구간을 뺀 나머지가 범위이다.
        val gap = lngs.indices.maxBy { i -> if (i == lngs.lastIndex) lngs.first() + 360 - lngs.last() else lngs[i + 1] - lngs[i] }
        return MapBounds(
            west = lngs[(gap + 1) % lngs.size], south = points.minOf { it.lat }, east = lngs[gap], north = points.maxOf { it.lat },
        )
    }
}

/** 지도의 묶음을 서버에서 받고, 받지 못하면 Room의 좌표로 만든다. */
internal class MediaMapSource @Inject constructor(private val api: MediaApi, private val media: MediaDao) {
    suspend fun clusters(view: MapViewport, tripId: String?): MapClusters {
        val zoom = view.zoom.coerceIn(0, MapGrid.MAX_ZOOM)
        return remote(view.bounds, zoom, tripId)?.let { MapClusters(it) } ?: MapClusters(saved(view.bounds, zoom, tripId), local = true)
    }

    /** 위치가 있는 모든 사진의 범위 */
    suspend fun around(tripId: String?): MapBounds? =
        MapGrid.around(media.within(south = -90.0, west = -180.0, north = 90.0, east = 180.0, tripId = tripId))

    /** 묶음에 든 사진. 최근에 찍은 것부터 [MAX_PHOTOS]장까지 */
    suspend fun photos(cluster: MapCluster, zoom: Int, tripId: String?): List<MediaItem> {
        val ids = points(MapGrid.cell(cluster, zoom), tripId).map { it.id }.take(MAX_PHOTOS)
        val found = rows(ids)
        return ids.mapNotNull { found[it]?.item() }
    }

    private suspend fun remote(bounds: MapBounds, zoom: Int, tripId: String?): List<MapCluster>? = try {
        withTimeoutOrNull(REMOTE_MILLIS) {
            bounds.split().flatMap { api.mediaMap(mapBox(west = it.west, south = it.south, east = it.east, north = it.north), zoom, trip = tripId).items }
                .map { MapCluster(it.mediaId, it.geom.lat, it.geom.lng, it.count, it.thumbUrl) }
        }
    } catch (e: CancellationException) {
        throw e
    } catch (_: Exception) {
        null // 인터넷이 없거나 서버가 아직 지원하지 않거나 여행을 보내기 전이다
    }

    private suspend fun saved(bounds: MapBounds, zoom: Int, tripId: String?): List<MapCluster> {
        val clusters = MapGrid.cluster(points(bounds, tripId), zoom)
        val covers = rows(clusters.map { it.mediaId })
        return clusters.map { cluster -> cluster.copy(thumbUrl = covers[cluster.mediaId]?.item()?.let { it.thumbSmUrl ?: it.thumbLgUrl }) }
    }

    private suspend fun points(bounds: MapBounds, tripId: String?): List<MediaPoint> =
        bounds.split().flatMap { media.within(south = it.south, west = it.west, north = it.north, east = it.east, tripId = tripId) }.distinctBy { it.id }

    private suspend fun rows(ids: List<String>): Map<String, MediaRow> = ids.chunked(QUERY_SIZE).flatMap { media.findAll(it) }.associateBy { it.id }

    private fun MediaRow.item(): MediaItem? = runCatching { ApiJson.decodeFromString(MediaItem.serializer(), payload) }.getOrNull()

    companion object {
        const val MAX_PHOTOS = 200
        private const val QUERY_SIZE = 500
        private const val REMOTE_MILLIS = 5_000L
    }
}
