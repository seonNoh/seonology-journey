package com.seonology.journey.domain

import com.seonology.journey.api.model.CardCategory
import com.seonology.journey.api.model.CardStatus
import com.seonology.journey.api.model.PlanCard
import com.seonology.journey.api.model.Trip
import com.seonology.journey.api.model.TripDay
import com.seonology.journey.api.model.TripStatus
import java.time.Instant
import java.time.LocalDate
import java.time.OffsetDateTime
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import kotlin.math.atan2
import kotlin.math.cos
import kotlin.math.sin
import kotlin.math.sqrt

/**
 * 오프라인으로 미러링할 활성 여정을 고른다.
 * 진행 중(`ongoing`) 여정이 있으면 그것을, 없으면 오늘 이후 가장 먼저 시작하는 계획 중 여정을,
 * 그것도 없으면 가장 최근에 시작한 여정을 고른다.
 */
object ActiveTrip {
    fun select(trips: List<Trip>, today: LocalDate): Trip? {
        trips.filter { it.status == TripStatus.ONGOING }
            .minByOrNull { LocalDate.parse(it.startDate) }
            ?.let { return it }
        trips.filter { it.status == TripStatus.PLANNING && !LocalDate.parse(it.endDate).isBefore(today) }
            .minByOrNull { LocalDate.parse(it.startDate) }
            ?.let { return it }
        return trips.maxByOrNull { LocalDate.parse(it.startDate) }
    }
}

/** 지오펜스로 등록할 카드와 반경(설계서 6.5). */
data class GeofenceTarget(val cardId: String, val lat: Double, val lng: Double, val radiusM: Int)

object GeofencePlanner {
    /** Android GeofencingClient 의 앱당 활성 지오펜스 상한. */
    const val MAX_ACTIVE = 50

    /** 숙소·예약 매장 현장 브리핑 반경. */
    const val BRIEFING_RADIUS_M = 200

    /**
     * 미방문 방문 후보 카드와 당일 카드 가운데 좌표가 있는 것을 고른다.
     * 당일 숙소와 예약 번호가 있는 식사·일정 카드는 200m, 나머지는 카드의 geofence_radius_m 을 쓴다.
     * 50개를 넘으면 현재 위치에서 가까운 순으로 자른다.
     */
    fun plan(
        cards: List<PlanCard>,
        days: List<TripDay>,
        today: LocalDate,
        here: Pair<Double, Double>?,
    ): List<GeofenceTarget> {
        val todayDayIds = days.filter { LocalDate.parse(it.travelDate) == today }.map { it.id }.toSet()
        val targets = cards.mapNotNull { card ->
            val geom = card.geom ?: return@mapNotNull null
            val isToday = card.dayId != null && card.dayId in todayDayIds
            val openCandidate = card.category == CardCategory.VISIT_CANDIDATE &&
                card.status != CardStatus.COMPLETED && card.status != CardStatus.SKIPPED
            if (!isToday && !openCandidate) return@mapNotNull null
            val briefing = isToday && (
                card.category == CardCategory.LODGING ||
                    (!card.bookingRef.isNullOrBlank() &&
                        (card.category == CardCategory.DINING || card.category == CardCategory.SCHEDULE))
                )
            val radius = if (briefing) BRIEFING_RADIUS_M else card.geofenceRadiusM
            GeofenceTarget(card.id, geom.lat, geom.lng, radius)
        }
        if (here == null || targets.size <= MAX_ACTIVE) return targets.take(MAX_ACTIVE)
        return targets.sortedBy { distanceM(here.first, here.second, it.lat, it.lng) }.take(MAX_ACTIVE)
    }
}

/** 서버(context/here)에 닿지 않을 때 기기에 저장된 카드로 반경 안 후보를 고른다. 지오펜스와 같은 대상·반경을 쓴다. */
object NearbyLocal {
    fun within(
        cards: List<PlanCard>,
        days: List<TripDay>,
        today: LocalDate,
        lat: Double,
        lng: Double,
    ): List<Pair<PlanCard, Double>> {
        val byId = cards.associateBy { it.id }
        return GeofencePlanner.plan(cards, days, today, lat to lng)
            .map { it to distanceM(lat, lng, it.lat, it.lng) }
            .filter { (target, distance) -> distance <= target.radiusM }
            .sortedBy { it.second }
            .mapNotNull { (target, distance) -> byId[target.cardId]?.let { it to distance } }
    }
}

object DepartureWindow {
    /** 출발 알림을 확인하는 범위. 다음 교통·예약 일정 카드 시작 90분~30분 전. */
    const val EARLIEST_MIN = 90L
    const val LATEST_MIN = 30L

    fun due(cards: List<PlanCard>, now: Instant): PlanCard? = cards
        .filter {
            it.category == CardCategory.TRANSIT ||
                (it.category == CardCategory.SCHEDULE && !it.bookingRef.isNullOrBlank())
        }
        .mapNotNull { card -> card.startAt?.let { card to OffsetDateTime.parse(it).toInstant() } }
        .filter { (_, start) ->
            val minutes = java.time.Duration.between(now, start).toMinutes()
            minutes in LATEST_MIN..EARLIEST_MIN
        }
        .minByOrNull { it.second }
        ?.first
}

object PresencePolicy {
    /** 서버가 반영하는 정확도 상한(설계서 7.2). 이보다 나쁜 좌표는 보내지 않는다. */
    const val MAX_ACCURACY_M = 100.0

    fun shouldSend(accuracyM: Float?): Boolean = accuracyM != null && accuracyM <= MAX_ACCURACY_M

    /**
     * 위치를 보내도 되는지. 지금 열린 소켓의 여정, 공유를 시작한 여정이 같고 그 여정의 live_share_on 이
     * 켜져 있으며 정확도가 100m 이하일 때만 true. 여정을 바꾸는 사이 다른 여정 방으로 좌표가 가지 않게 한다.
     */
    fun allow(socketTrip: String?, shareTrip: String?, liveShareOn: Boolean, accuracyM: Float?): Boolean =
        socketTrip != null && socketTrip == shareTrip && liveShareOn && shouldSend(accuracyM)
}

fun distanceM(lat1: Double, lng1: Double, lat2: Double, lng2: Double): Double {
    val r = 6_371_000.0
    val dLat = Math.toRadians(lat2 - lat1)
    val dLng = Math.toRadians(lng2 - lng1)
    val a = sin(dLat / 2) * sin(dLat / 2) +
        cos(Math.toRadians(lat1)) * cos(Math.toRadians(lat2)) * sin(dLng / 2) * sin(dLng / 2)
    return r * 2 * atan2(sqrt(a), sqrt(1 - a))
}

/** 시각·날짜 표시. 카드에 적힌 시간대 기준으로 보여 준다. */
object TimeText {
    private val hm = DateTimeFormatter.ofPattern("HH:mm")
    private val md = DateTimeFormatter.ofPattern("M.d")

    fun hourMinute(iso: String?, zone: String): String? = iso?.let {
        runCatching { OffsetDateTime.parse(it).atZoneSameInstant(ZoneId.of(zone)).format(hm) }.getOrNull()
    }

    fun monthDay(date: String): String = runCatching { LocalDate.parse(date).format(md) }.getOrDefault(date)

    fun weekday(date: String): String = runCatching {
        when (LocalDate.parse(date).dayOfWeek.value) {
            1 -> "월"
            2 -> "화"
            3 -> "수"
            4 -> "목"
            5 -> "금"
            6 -> "토"
            else -> "일"
        }
    }.getOrDefault("")

    fun range(start: String, end: String): String = "${monthDay(start)} – ${monthDay(end)}"
}

/** 카테고리 화면 라벨(설계서 5.3). */
fun CardCategory.label(): String = when (this) {
    CardCategory.SCHEDULE -> "일정"
    CardCategory.TRANSIT -> "교통"
    CardCategory.LODGING -> "숙소"
    CardCategory.DINING -> "식사"
    CardCategory.VISIT_CANDIDATE -> "방문예정"
    CardCategory.ETC -> "기타"
}

fun CardStatus.label(): String = when (this) {
    CardStatus.CANDIDATE -> "후보"
    CardStatus.PLANNED -> "계획"
    CardStatus.CONFIRMED -> "확정"
    CardStatus.COMPLETED -> "완료"
    CardStatus.SKIPPED -> "건너뜀"
}

fun TripStatus.label(): String = when (this) {
    TripStatus.PLANNING -> "예정"
    TripStatus.ONGOING -> "진행 중"
    TripStatus.COMPLETED -> "완료"
}
