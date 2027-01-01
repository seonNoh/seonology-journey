package com.seonology.journey.core.model

import java.math.BigDecimal
import java.math.RoundingMode
import java.time.Duration
import java.time.Instant

/** 사진 한 장의 시각과 위치. [category]는 사진이 들어 있는 장소의 분류이고 모르면 null이다. */
data class PhotoPoint(val at: Instant, val lat: Double, val lng: Double, val category: PlaceCategory? = null) {
    /** 데이터 클래스의 기본 문자열에는 좌표가 들어 있다. */
    override fun toString() = "PhotoPoint($at)"
}

/** 한곳에서 찍은 사진 묶음. [lat]과 [lng]는 묶음의 중심이다. */
data class VisitCluster(val start: Instant, val end: Instant, val count: Int, val lat: Double, val lng: Double, val confidence: Double) {
    override fun toString() = "VisitCluster($start, $count)"
}

/** 사진의 시각과 위치로 방문을 찾는다. 서버의 `internal/domain/place`와 같은 규칙이며 `discover.json`으로 함께 시험한다. */
object VisitClusters {
    private const val RADIUS_M = 200.0
    private const val WIDE_RADIUS_M = 600.0
    private const val MOVING_KMH = 20.0
    private val WIDE = setOf(PlaceCategory.PARK, PlaceCategory.SKI, PlaceCategory.AQUARIUM_ZOO)
    private val GAP = Duration.ofHours(3)
    private val LONG_STAY = Duration.ofMinutes(10)

    /** 묶음의 중심에서 벗어날 수 있는 거리 */
    fun radiusM(category: PlaceCategory?): Double = if (category in WIDE) WIDE_RADIUS_M else RADIUS_M

    /** 사진 묶음이 방문일 가능성 */
    fun confidence(count: Int, span: Duration): Double = when {
        count >= 3 && span >= LONG_STAY -> 0.8
        count >= 2 -> 0.6
        else -> 0.4
    }

    /** 한 사람의 사진을 시간순으로 묶는다. 이동하면서 찍은 사진 한 장은 방문으로 보지 않는다. */
    fun of(photos: List<PhotoPoint>): List<VisitCluster> {
        val groups = mutableListOf<Group>()
        for (photo in photos.sortedWith(compareBy({ it.at }, { it.lat }, { it.lng }))) {
            val last = groups.lastOrNull()
            if (last != null && last.accepts(photo)) last.add(photo) else groups += Group(photo)
        }
        return groups.filterIndexed { i, group -> group.count > 1 || !moving(groups, i) }.map {
            VisitCluster(it.start, it.end, it.count, round5(it.lat), round5(it.lng), confidence(it.count, Duration.between(it.start, it.end)))
        }
    }

    private class Group(first: PhotoPoint) {
        val start = first.at
        var end = first.at
        var count = 1
        var lat = first.lat
        var lng = first.lng

        fun accepts(photo: PhotoPoint) =
            distanceM(lat, lng, photo.lat, photo.lng) <= radiusM(photo.category) && Duration.between(end, photo.at) <= GAP

        fun add(photo: PhotoPoint) {
            lat = (lat * count + photo.lat) / (count + 1)
            lng = (lng * count + photo.lng) / (count + 1)
            end = photo.at
            count++
        }
    }

    /** 앞뒤 묶음과의 이동 속도가 모두 시속 20km 이상이다. 묶음이 하나뿐이면 이동으로 보지 않는다. */
    private fun moving(groups: List<Group>, i: Int): Boolean {
        val speeds = listOfNotNull(
            groups.getOrNull(i - 1)?.let { speedKmh(it, groups[i]) },
            groups.getOrNull(i + 1)?.let { speedKmh(groups[i], it) },
        )
        return speeds.isNotEmpty() && speeds.min() >= MOVING_KMH
    }

    /** 간격이 1분보다 짧으면 1분으로 계산한다. */
    private fun speedKmh(from: Group, to: Group): Double {
        val hours = maxOf(Duration.between(from.end, to.start).toMillis() / 3_600_000.0, 1 / 60.0)
        return distanceM(from.lat, from.lng, to.lat, to.lng) / 1_000 / hours
    }

    /** 소수점 다섯째 자리(약 1m) */
    private fun round5(value: Double): Double = BigDecimal(value).setScale(5, RoundingMode.HALF_EVEN).toDouble()
}
