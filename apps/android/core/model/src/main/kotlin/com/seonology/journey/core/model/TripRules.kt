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

    /** 좌표의 출처. 지오펜스로 등록하기 전에 `PlaceZones.geofenceAllowed`로 확인한다. */
    val externalProvider: String?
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

/**
 * 휴대폰에 등록하는 알림 구역의 종류. [value]는 서버의 `kind`와 같다.
 * 순서는 여러 곳에 한꺼번에 도착했을 때의 우선순위이다. [onEnter]는 도착했을 때, [onDwell]은 머물렀을 때 알림을 보내는지를 나타낸다.
 * [slots]의 합은 96개이며, 앱당 상한 100개에서 4개를 비워 둔다.
 */
enum class GeofenceKind(val value: String, val slots: Int, val radiusM: Int, val keepDays: Long, val onEnter: Boolean, val onDwell: Boolean) {
    /** 오늘 일정과 아직 가지 않은 방문 후보. 날짜가 바뀌면 다시 등록하며, 그 확인이 늦어져도 비지 않도록 이틀 동안 둔다. */
    TODAY("today", 30, 150, 2, onEnter = true, onDwell = false),
    WISH("wish", 30, 200, 7, onEnter = true, onDwell = false),
    REVISIT("revisit", 20, 150, 7, onEnter = true, onDwell = true),
    ROAD_STATION("road_station", 15, 200, 7, onEnter = false, onDwell = true),

    /** 이동 감지. 벗어나면 그 주변의 목록을 새로 받는다. */
    MOVE("move", 1, 5_000, 7, onEnter = false, onDwell = false),
    ;

    companion object {
        fun of(value: String?): GeofenceKind? = entries.find { it.value == value }
    }
}

/** 등록할 알림 구역 하나. [refId]는 일정이면 카드의 번호, 나머지는 장소의 번호이다. [dwellMinutes]를 머물면 방문으로 기록하며, null이면 기록하지 않는다. */
data class GeofenceTarget(
    val kind: GeofenceKind,
    val refId: String,
    val name: String,
    val lat: Double,
    val lng: Double,
    val dwellMinutes: Int? = null,
    val radiusM: Int = kind.radiusM,
) {
    /** 지오펜스의 번호. 수신기가 종류를 알 수 있도록 `종류:번호`로 쓴다. */
    val requestId: String get() = "${kind.value}:$refId"

    companion object {
        /** 1.17.0까지는 카드의 번호만 등록했다. 종류가 없으면 null이다. */
        fun kindOf(requestId: String): GeofenceKind? = GeofenceKind.of(requestId.substringBefore(':', ""))
    }
}

/** 일정 카드가 오늘의 현장 안내에 들어가는지. 지오펜스와 「주변」 화면이 함께 쓴다. */
private class CardScope(days: List<DayInfo>, today: LocalDate) {
    private val todayDayIds = days.filter { LocalDate.parse(it.travelDate) == today }.map { it.id }.toSet()

    fun isToday(card: CardInfo) = card.dayId != null && card.dayId in todayDayIds
    fun contains(card: CardInfo) = isToday(card) || CardCategory.of(card.category) == CardCategory.VISIT_CANDIDATE && isOpen(card)
    fun isOpen(card: CardInfo) = CardStatus.of(card.status).let { it != CardStatus.COMPLETED && it != CardStatus.SKIPPED }
}

object GeofencePlanner {
    /** 등록하는 구역의 합계 */
    val MAX_ACTIVE = GeofenceKind.entries.sumOf { it.slots }

    /**
     * 아직 끝나지 않은 오늘의 카드와 방문 후보. 좌표는 확인하지 않는다.
     * 서버가 준 오늘 일정 가운데 휴대폰에서 이미 끝냈거나 다른 날로 옮긴 것을 이 목록으로 거른다.
     */
    fun <C : CardInfo> open(cards: List<C>, days: List<DayInfo>, today: LocalDate): List<C> {
        val scope = CardScope(days, today)
        return cards.filter { scope.contains(it) && scope.isOpen(it) }
    }

    /** 카드에 저장된 좌표를 지오펜스로 등록해도 되는지. Google과 카카오에서 받은 좌표는 등록하지 않는다. */
    fun usable(card: CardInfo): Boolean = card.lat != null && card.lng != null && PlaceZones.geofenceAllowed(card.externalProvider)

    /** 종류마다 [here]에서 가까운 순으로 정해진 수까지 고른다. 기록 제외 구역 안의 곳은 뺀다. 이동 감지는 알림도 기록도 남기지 않으므로 집에서도 등록한다. */
    fun select(targets: List<GeofenceTarget>, zones: List<ZoneInfo>, here: Pair<Double, Double>?): List<GeofenceTarget> {
        val open = targets.distinctBy { it.requestId }
            .filter { it.kind == GeofenceKind.MOVE || !PlaceZones.isPrivate(zones, it.lat, it.lng) }
            .groupBy { it.kind }
        return GeofenceKind.entries.flatMap { kind ->
            val group = open[kind].orEmpty()
            val near = if (here == null || group.size <= kind.slots) group else group.sortedBy { distanceM(here.first, here.second, it.lat, it.lng) }
            near.take(kind.slots)
        }
    }
}

/** 방문으로 기록할 만큼 머물렀는지의 기준. 서버의 `ArrivalDwell`과 같다. */
object StayRules {
    /** 일정 카드의 시각 앞뒤로 이 시간 안에 머물러야 그 일정의 방문으로 본다. */
    private val CARD_MARGIN = Duration.ofMinutes(60)

    fun dwellMinutes(category: PlaceCategory?): Int = when (category) {
        PlaceCategory.RESTAURANT, PlaceCategory.CAFE, PlaceCategory.BAKERY, PlaceCategory.BAR -> 10
        PlaceCategory.ROAD_STATION -> 5
        else -> 15
    }

    /** 교통 일정은 역이나 공항이므로 방문으로 기록하지 않는다. */
    fun dwellMinutes(card: CardInfo): Int? = when (CardCategory.of(card.category)) {
        CardCategory.TRANSIT -> null
        CardCategory.DINING -> 10
        else -> 15
    }

    /** 카드에 시각이 없으면 거짓이다. */
    fun onSchedule(startAt: String?, endAt: String?, arrived: Instant): Boolean {
        val start = instant(startAt) ?: return false
        val end = instant(endAt)?.takeIf { it > start } ?: start
        return arrived >= start - CARD_MARGIN && arrived <= end + CARD_MARGIN
    }

    private fun instant(text: String?) = text?.let { runCatching { OffsetDateTime.parse(it).toInstant() }.getOrNull() }
}

/**
 * 서버(context/here)에 닿지 않을 때 휴대폰에 저장된 카드로 반경 안 후보를 고른다.
 * 서버와 같이 카드에 정한 반경을 쓰고, 당일 숙소와 예약 번호가 있는 식사·일정 카드는 200m를 쓴다.
 * 화면에 보여 줄 뿐 지오펜스로 등록하지 않으므로 Google과 카카오에서 받은 좌표도 쓴다.
 */
object NearbyLocal {
    private const val BRIEFING_RADIUS_M = 200
    private const val LIMIT = 50

    fun <C : CardInfo> within(cards: List<C>, days: List<DayInfo>, today: LocalDate, lat: Double, lng: Double): List<Pair<C, Double>> {
        val scope = CardScope(days, today)
        return cards.filter(scope::contains)
            .mapNotNull { card ->
                val distance = distanceM(lat, lng, card.lat ?: return@mapNotNull null, card.lng ?: return@mapNotNull null)
                val radius = if (scope.isToday(card) && card.needsBriefing) BRIEFING_RADIUS_M else card.geofenceRadiusM
                (card to distance).takeIf { distance <= radius }
            }
            .sortedBy { it.second }
            .take(LIMIT)
    }
}

/** 도착하면 예약 안내를 먼저 보여 줄 카드. 숙소와, 예약 번호가 있는 식사·일정 */
val CardInfo.needsBriefing: Boolean
    get() = when (CardCategory.of(category)) {
        CardCategory.LODGING -> true
        CardCategory.DINING, CardCategory.SCHEDULE -> !bookingRef.isNullOrBlank()
        else -> false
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
