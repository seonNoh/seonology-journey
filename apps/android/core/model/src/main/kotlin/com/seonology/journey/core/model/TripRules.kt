package com.seonology.journey.core.model

import java.time.DayOfWeek
import java.time.Duration
import java.time.Instant
import java.time.LocalDate
import java.time.OffsetDateTime
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import java.time.format.TextStyle
import java.util.Locale
import kotlin.math.atan2
import kotlin.math.cos
import kotlin.math.sin
import kotlin.math.sqrt

/*
 * 인터넷 없이 여행 자료로 계산하는 규칙. 아래 세 형식은 `:core:database`의 테이블이 구현한다.
 * 코드 값(`status`, `category`)은 서버가 보낸 문자열 그대로이며 `Codes.kt`의 `value`와 비교한다.
 */

interface TripInfo {
    val id: String
    val status: String
    val startDate: String
    val endDate: String
}

interface DayInfo {
    val id: String
    val travelDate: String
}

interface CardInfo {
    val id: String
    val dayId: String?
    val category: String
    val status: String
    val startAt: String?
    val lat: Double?
    val lng: Double?
    val geofenceRadiusM: Int
    val bookingRef: String?
}

/**
 * 처음 보여 줄 여행을 고른다.
 * 진행 중인 여행이 있으면 그것을, 없으면 오늘 이후 가장 먼저 시작하는 계획 중인 여행을,
 * 그것도 없으면 가장 최근에 시작한 여행을 고른다.
 */
object ActiveTrip {
    fun <T : TripInfo> select(trips: List<T>, today: LocalDate): T? {
        trips.filter { it.status == TripStatus.ONGOING.value }
            .minByOrNull { LocalDate.parse(it.startDate) }
            ?.let { return it }
        trips.filter { it.status == TripStatus.PLANNING.value && !LocalDate.parse(it.endDate).isBefore(today) }
            .minByOrNull { LocalDate.parse(it.startDate) }
            ?.let { return it }
        return trips.maxByOrNull { LocalDate.parse(it.startDate) }
    }
}

/** 지오펜스로 등록할 카드와 반경 */
data class GeofenceTarget(val cardId: String, val lat: Double, val lng: Double, val radiusM: Int)

object GeofencePlanner {
    /** Android GeofencingClient의 앱당 활성 지오펜스 상한 */
    const val MAX_ACTIVE = 50

    /** 숙소와 예약 매장의 현장 브리핑 반경 */
    const val BRIEFING_RADIUS_M = 200

    /**
     * 미방문 방문 후보 카드와 당일 카드 가운데 좌표가 있는 것을 고른다.
     * 당일 숙소와 예약 번호가 있는 식사·일정 카드는 200m, 나머지는 카드에 정한 반경을 쓴다.
     * 50개를 넘으면 현재 위치에서 가까운 순으로 자른다.
     */
    fun plan(cards: List<CardInfo>, days: List<DayInfo>, today: LocalDate, here: Pair<Double, Double>?): List<GeofenceTarget> {
        val todayDayIds = days.filter { LocalDate.parse(it.travelDate) == today }.map { it.id }.toSet()
        val targets = cards.mapNotNull { card ->
            val lat = card.lat ?: return@mapNotNull null
            val lng = card.lng ?: return@mapNotNull null
            val category = CardCategory.of(card.category)
            val status = CardStatus.of(card.status)
            val isToday = card.dayId != null && card.dayId in todayDayIds
            val openCandidate = category == CardCategory.VISIT_CANDIDATE && status != CardStatus.COMPLETED && status != CardStatus.SKIPPED
            if (!isToday && !openCandidate) return@mapNotNull null
            val booked = !card.bookingRef.isNullOrBlank() && (category == CardCategory.DINING || category == CardCategory.SCHEDULE)
            val briefing = isToday && (category == CardCategory.LODGING || booked)
            GeofenceTarget(card.id, lat, lng, if (briefing) BRIEFING_RADIUS_M else card.geofenceRadiusM)
        }
        if (here == null || targets.size <= MAX_ACTIVE) return targets.take(MAX_ACTIVE)
        return targets.sortedBy { distanceM(here.first, here.second, it.lat, it.lng) }.take(MAX_ACTIVE)
    }
}

/** 서버(context/here)에 닿지 않을 때 휴대폰에 저장된 카드로 반경 안 후보를 고른다. 지오펜스와 같은 대상과 반경을 쓴다. */
object NearbyLocal {
    fun <C : CardInfo> within(cards: List<C>, days: List<DayInfo>, today: LocalDate, lat: Double, lng: Double): List<Pair<C, Double>> {
        val byId = cards.associateBy { it.id }
        return GeofencePlanner.plan(cards, days, today, lat to lng)
            .map { it to distanceM(lat, lng, it.lat, it.lng) }
            .filter { (target, distance) -> distance <= target.radiusM }
            .sortedBy { it.second }
            .mapNotNull { (target, distance) -> byId[target.cardId]?.let { it to distance } }
    }
}

object DepartureWindow {
    /** 출발 알림을 확인하는 범위. 다음 교통·예약 일정 카드가 시작하기 90분에서 30분 전 */
    const val EARLIEST_MIN = 90L
    const val LATEST_MIN = 30L

    fun <C : CardInfo> due(cards: List<C>, now: Instant): C? = cards
        .filter {
            it.category == CardCategory.TRANSIT.value || it.category == CardCategory.SCHEDULE.value && !it.bookingRef.isNullOrBlank()
        }
        .mapNotNull { card -> card.startAt?.let { card to OffsetDateTime.parse(it).toInstant() } }
        .filter { (_, start) -> Duration.between(now, start).toMinutes() in LATEST_MIN..EARLIEST_MIN }
        .minByOrNull { it.second }
        ?.first
}

object PresencePolicy {
    /** 서버가 반영하는 정확도 상한. 이보다 나쁜 좌표는 보내지 않는다. */
    const val MAX_ACCURACY_M = 100.0

    fun shouldSend(accuracyM: Float?): Boolean = accuracyM != null && accuracyM <= MAX_ACCURACY_M

    /**
     * 위치를 보내도 되는지. 지금 열린 소켓의 여행과 공유를 시작한 여행이 같고, 그 여행의 `live_share_on`이
     * 켜져 있으며, 정확도가 100m 이하일 때만 true. 여행을 바꾸는 사이 다른 여행으로 좌표가 가지 않게 한다.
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

/** 시각과 날짜 표시. 카드에 적힌 시간대를 기준으로 한다. */
object TimeText {
    private val hm = DateTimeFormatter.ofPattern("HH:mm")
    private val md = DateTimeFormatter.ofPattern("M.d")

    fun hourMinute(iso: String?, zone: String): String? = iso?.let {
        runCatching { OffsetDateTime.parse(it).atZoneSameInstant(ZoneId.of(zone)).format(hm) }.getOrNull()
    }

    fun monthDay(date: String): String = runCatching { LocalDate.parse(date).format(md) }.getOrDefault(date)

    fun dayOfWeek(date: String): DayOfWeek? = runCatching { LocalDate.parse(date).dayOfWeek }.getOrNull()

    /** 요일의 짧은 이름. 한국어는 「수」, 일본어는 「水」 */
    fun weekday(date: String, locale: Locale): String = dayOfWeek(date)?.getDisplayName(TextStyle.SHORT, locale).orEmpty()

    fun range(start: String, end: String): String = "${monthDay(start)} – ${monthDay(end)}"
}
