package com.seonology.journey.core.location

import android.content.Context
import com.seonology.journey.api.model.PlanCard
import com.seonology.journey.api.poly.CardDetails
import com.seonology.journey.api.poly.ContextAlertData
import com.seonology.journey.core.database.GeofenceItemRow
import com.seonology.journey.core.database.PlaceDao
import com.seonology.journey.core.database.PlanCardDao
import com.seonology.journey.core.database.PlanCardRow
import com.seonology.journey.core.database.PrivateZoneDao
import com.seonology.journey.core.database.TripDayDao
import com.seonology.journey.core.database.VisitDao
import com.seonology.journey.core.database.VisitDishDao
import com.seonology.journey.core.database.WishPlaceDao
import com.seonology.journey.core.designsystem.format
import com.seonology.journey.core.model.CardCategory
import com.seonology.journey.core.model.CardStatus
import com.seonology.journey.core.model.DepartureWindow
import com.seonology.journey.core.model.GeofenceKind
import com.seonology.journey.core.model.Money
import com.seonology.journey.core.model.OpeningHours
import com.seonology.journey.core.model.PlaceZones
import com.seonology.journey.core.model.TimeText
import com.seonology.journey.core.model.needsBriefing
import com.seonology.journey.core.network.ApiJson
import com.seonology.journey.core.notify.Channels
import com.seonology.journey.core.notify.JourneyNotification
import com.seonology.journey.core.notify.NotificationTarget
import com.seonology.journey.core.notify.Notifier
import com.seonology.journey.core.notify.NotifyPreferences
import com.seonology.journey.core.notify.NotifyPreferencesSource
import com.seonology.journey.core.sync.RealtimeTripClient
import dagger.hilt.android.qualifiers.ApplicationContext
import kotlinx.coroutines.flow.first
import java.time.Instant
import java.time.LocalDate
import java.time.LocalTime
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import java.time.format.FormatStyle
import javax.inject.Inject

private fun target(card: PlanCard) = NotificationTarget(NotificationTarget.TAB_NEARBY, card.tripId, card.id)

/** 같은 일정의 알림은 번호가 같아, 휴대폰과 서버가 함께 알려도 하나만 남는다. */
private fun departure(card: PlanCard, body: String) = JourneyNotification(Channels.DEPARTURE, card.id.hashCode(), card.title, body, target(card))
private fun nearby(card: PlanCard, title: String, body: String) = JourneyNotification(Channels.NEARBY, card.id.hashCode(), title, body, target(card))

private fun Instant.localTime(): LocalTime = atZone(ZoneId.systemDefault()).toLocalTime()

/** 알림을 세는 날짜. 여행 중에도 휴대폰의 시간대를 쓴다. */
internal fun Instant.localDate(): LocalDate = atZone(ZoneId.systemDefault()).toLocalDate()

internal fun PlanCardRow.card(): PlanCard? = runCatching { ApiJson.decodeFromString<PlanCard>(payload) }.getOrNull()

/** 곧 시작하는 교통이나 예약 일정을 알린다. 같은 일정의 같은 시각은 한 번만 알린다. */
class DepartureAlert internal constructor(
    private val context: Context,
    private val ongoing: OngoingTrip,
    private val cards: PlanCardDao,
    private val preferences: NotifyPreferencesSource,
    private val location: CurrentLocation,
    private val here: HereSource,
    private val notifier: Notifier,
    private val now: () -> Instant,
) {
    @Inject
    constructor(
        @ApplicationContext context: Context,
        ongoing: OngoingTrip,
        cards: PlanCardDao,
        preferences: NotifyPreferencesSource,
        location: CurrentLocation,
        here: HereSource,
        notifier: Notifier,
    ) : this(context, ongoing, cards, preferences, location, here, notifier, Instant::now)

    private val sent = SentAlerts(context)

    /** 알림을 표시했으면 true. 출발은 놓치면 안 되므로 조용한 시간에도 알린다. */
    suspend fun check(): Boolean {
        val trip = ongoing.get(now()) ?: return false
        if (!preferences.current().enabled(NotifyPreferences.DEPARTURE)) return false
        val waiting = cards.observe(trip.id).first().filter {
            it.status != CardStatus.COMPLETED.value && it.status != CardStatus.SKIPPED.value && !sent.departed(it.id, it.startAt)
        }
        val row = DepartureWindow.due(waiting, now()) ?: return false
        val card = row.card() ?: return false
        val leaveAt = location.get()?.let { here.at(trip.id, it) }?.nextDeparture?.takeIf { it.card.id == row.id }?.leaveAt
        val start = if (card.category == CardCategory.TRANSIT) R.string.departure_transit_at else R.string.departure_event_at
        val transit = (card.details as? CardDetails.Transit)?.value
        val body = listOfNotNull(
            TimeText.hourMinute(leaveAt, row.timezone)?.let { context.getString(R.string.departure_leave_at, it) },
            TimeText.hourMinute(row.startAt, row.timezone)?.let { context.getString(start, it) },
            transit?.lineName,
            transit?.depPlatform?.let { context.getString(R.string.departure_platform, it) },
        ).joinToString(" · ")
        // 권한이 없어 표시하지 못했으면 기록하지 않고 다음 확인 때 다시 알린다.
        return notifier.show(departure(card, body)).also { if (it) sent.departure(row.id, row.startAt) }
    }
}

/**
 * 지오펜스의 신호로 근처 알림을 보낸다. 숙소와 예약, 오늘 일정, 찜한 곳, 다시 갈 곳, 도로 휴게소 순으로 한 곳만 알린다.
 * 수신기의 제한 시간이 10초이므로 휴대폰에 저장된 자료만 쓴다.
 */
class NearbyAlert internal constructor(
    private val context: Context,
    private val fences: SignaledFences,
    private val rooms: NearbyRooms,
    private val preferences: NotifyPreferencesSource,
    private val notifier: Notifier,
    private val now: () -> Instant,
) {
    @Inject
    constructor(
        @ApplicationContext context: Context,
        fences: SignaledFences,
        rooms: NearbyRooms,
        preferences: NotifyPreferencesSource,
        notifier: Notifier,
    ) : this(context, fences, rooms, preferences, notifier, Instant::now)

    private val sent = SentAlerts(context)
    private val inside = AlreadyInside(context)

    /** 알릴 내용이 있는 구역. 카드는 오늘 일정에만 있다. */
    private class Arrival(val fence: GeofenceItemRow, val card: PlanCard?, val briefing: Boolean, val refs: Set<String>)

    /** [ids]는 신호를 보낸 지오펜스, [dwelled]는 머물렀는지이다. 표시했으면 true이다. */
    suspend fun arrived(ids: List<String>, point: GeoPoint?, dwelled: Boolean): Boolean {
        val at = now()
        val preferences = preferences.current()
        if (!preferences.enabled(NotifyPreferences.NEARBY) || preferences.quiet(at.localTime())) return false
        val arrivedNow = ids.filterNot { inside.contains(it, at) }
        val signaled = fences.of(arrivedNow, point).filter { fence -> fence.type?.let { if (dwelled) it.onDwell else it.onEnter } == true }
        if (signaled.isEmpty()) return false
        val around = fences.active(at.toEpochMilli(), point)
        val arrivals = signaled.mapNotNull { arrival(it, around, at) }
            .sortedWith(compareBy({ !it.briefing }, { it.fence.type?.ordinal }, { it.fence.distance(point) }))
        // 이미 알린 곳은 건너뛰고 다음 후보로 넘어간다.
        return arrivals.any { arrival -> sent.nearby(arrival.refs, at.localDate()) { notifier.show(notification(arrival)) } }
    }

    /** 같은 장소가 오늘 일정에도 있으면 예약 번호와 메모가 있는 일정으로 알린다. 그 장소의 번호를 모두 남겨 다른 구역에서 또 알리지 않는다. */
    private suspend fun arrival(fence: GeofenceItemRow, around: List<GeofenceItemRow>, at: Instant): Arrival? {
        val same = (listOf(fence) + around.filter { samePlace(fence, it) }).distinctBy { it.id }
        val refs = same.map { it.refId }.toSet()
        for (item in same) {
            if (item.type != GeofenceKind.TODAY) continue
            val row = rooms.cards.find(item.refId)?.takeIf { rooms.days.openToday(it, at.localDate()) } ?: continue
            return Arrival(item, row.card() ?: continue, row.needsBriefing, refs)
        }
        if (fence.type == GeofenceKind.TODAY || fence.type == GeofenceKind.WISH && !worthVisiting(fence.refId, at)) return null
        return Arrival(fence, null, briefing = false, refs)
    }

    /** 찜을 그대로 두었고, 닫힌 것이 확실하지 않은 곳. 영업시간을 모르면 알린다. */
    private suspend fun worthVisiting(placeId: String, at: Instant): Boolean {
        if (rooms.wishes.observePlace(placeId).first()?.notifyNearby != true) return false
        val local = at.atZone(ZoneId.systemDefault()).toLocalDateTime()
        return OpeningHours.isOpen(rooms.places.find(placeId)?.openingHours, local) != false
    }

    private suspend fun notification(arrival: Arrival): JourneyNotification {
        val card = arrival.card ?: return placeNotification(arrival.fence)
        if (arrival.briefing) {
            return nearby(card, card.title, lines(card.placeNameLocal ?: card.address, card.bookingRef?.let { context.getString(R.string.booking_ref, it) }))
        }
        return nearby(card, context.getString(R.string.nearby_title, card.title), lines(card.subtitle, card.notes, card.placeNameLocal))
    }

    private suspend fun placeNotification(fence: GeofenceItemRow): JourneyNotification {
        val last = lastVisit(fence.refId)
        val label = when (fence.type) {
            GeofenceKind.WISH -> R.string.nearby_wish
            GeofenceKind.ROAD_STATION -> if (last == null) R.string.nearby_road_station_new else R.string.nearby_road_station
            else -> if (last == null) R.string.nearby_revisit else null
        }?.let(context::getString)
        return JourneyNotification(
            channel = Channels.NEARBY,
            id = fence.refId.hashCode(),
            title = context.getString(R.string.nearby_title, fence.name),
            body = lines(label, last?.full),
            target = NotificationTarget(NotificationTarget.TAB_PLACES, placeId = fence.refId),
            bodyWithoutAmounts = last?.takeIf { it.full != it.withoutAmounts }?.let { lines(label, it.withoutAmounts) },
        )
    }

    private class LastVisit(val full: String, val withoutAmounts: String)

    /** 지난번에 간 날짜와 먹은 메뉴. 금액은 메뉴의 값을 쓰고, 하나도 없으면 그 방문에 쓴 돈을 쓴다. */
    private suspend fun lastVisit(placeId: String): LastVisit? {
        val visit = rooms.visits.latest(placeId) ?: return null
        val locale = context.resources.configuration.locales[0]
        val date = runCatching { LocalDate.parse(visit.visitedOn).format(DateTimeFormatter.ofLocalizedDate(FormatStyle.MEDIUM).withLocale(locale)) }.getOrNull()
        val dishes = rooms.dishes.ofVisit(visit.id).take(DISHES).map { dish ->
            val name = dish.nameKo?.takeIf { locale.language == "ko" && it.isNotBlank() } ?: dish.name
            name to price(dish.priceMinor, dish.currency)?.format(locale)
        }
        val spent = if (dishes.any { it.second != null }) null else rooms.visits.observeSpent(placeId).first().find { it.visitId == visit.id }?.spentMinorJpy
        val heading = context.getString(R.string.nearby_last_visit, date ?: visit.visitedOn)
        val names = dishes.joinToString(", ") { it.first }
        val priced = dishes.joinToString(", ") { (name, price) -> listOfNotNull(name, price).joinToString(" ") }
        val total = spent?.takeIf { it > 0 }?.let { context.getString(R.string.nearby_last_spent, Money(it, Money.JPY).format(locale)) }
        return LastVisit(full = lines(heading, priced, total), withoutAmounts = lines(heading, names))
    }

    private fun price(minor: Long?, currency: String?): Money? = if (minor == null || currency?.length != 3) null else Money(minor, currency)

    private fun lines(vararg parts: String?) = parts.filterNot { it.isNullOrBlank() }.joinToString("\n")

    private companion object {
        const val DISHES = 3
    }
}

/** 근처 알림의 내용을 만들 때 읽는 테이블 */
class NearbyRooms @Inject constructor(
    val cards: PlanCardDao,
    val days: TripDayDao,
    val places: PlaceDao,
    val wishes: WishPlaceDao,
    val visits: VisitDao,
    val dishes: VisitDishDao,
)

/** 앱을 보는 동안 여행의 실시간 연결로 온 현장 알림(`context.alert`)을 표시한다. `:app`이 앱의 범위에서 [run]을 한 번 실행한다. */
class RealtimeAlerts internal constructor(
    private val context: Context,
    private val preferences: NotifyPreferencesSource,
    private val zones: PrivateZoneDao,
    private val notifier: Notifier,
    private val now: () -> Instant,
) {
    @Inject
    constructor(@ApplicationContext context: Context, preferences: NotifyPreferencesSource, zones: PrivateZoneDao, notifier: Notifier) :
        this(context, preferences, zones, notifier, Instant::now)

    private val sent = SentAlerts(context)

    suspend fun run(trips: RealtimeTripClient): Nothing = trips.alerts.collect { show(it) }

    internal suspend fun show(alert: ContextAlertData): Boolean {
        val preferences = preferences.current()
        return when (alert) {
            is ContextAlertData.Departure -> {
                if (!preferences.enabled(NotifyPreferences.DEPARTURE)) return false
                val card = alert.departure.card
                val leaveAt = TimeText.hourMinute(alert.departure.leaveAt, card.timezone)?.let { context.getString(R.string.departure_leave_at, it) }
                notifier.show(departure(card, listOfNotNull(leaveAt, card.placeName).joinToString(" · ")))
            }

            is ContextAlertData.Nearby -> {
                if (!preferences.enabled(NotifyPreferences.NEARBY) || preferences.quiet(now().localTime())) return false
                val card = alert.nearbyCard.card
                if (card.geom?.let { PlaceZones.isPrivate(zones.all(), it.lat, it.lng) } == true) return false
                val distance = context.getString(R.string.nearby_distance, alert.nearbyCard.distanceM.toInt())
                val body = listOfNotNull(distance, card.placeNameLocal, card.notes).joinToString(" · ")
                // 서버는 머무는 동안 같은 알림을 되풀이해 보낸다. 지오펜스의 알림과 함께 세어 하루에 한 번만 표시한다.
                sent.nearby(listOf(card.id), now().localDate()) {
                    notifier.show(nearby(card, context.getString(R.string.nearby_title, card.title), body))
                }
            }
        }
    }
}
