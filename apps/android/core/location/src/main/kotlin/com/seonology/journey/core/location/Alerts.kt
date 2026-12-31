package com.seonology.journey.core.location

import android.content.Context
import com.seonology.journey.api.model.PlanCard
import com.seonology.journey.api.poly.CardDetails
import com.seonology.journey.api.poly.ContextAlertData
import com.seonology.journey.core.database.PlanCardDao
import com.seonology.journey.core.database.PlanCardRow
import com.seonology.journey.core.model.CardCategory
import com.seonology.journey.core.model.CardStatus
import com.seonology.journey.core.model.DepartureWindow
import com.seonology.journey.core.model.TimeText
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
import java.time.LocalTime
import java.time.ZoneId
import javax.inject.Inject

private fun target(card: PlanCard) = NotificationTarget(NotificationTarget.TAB_NEARBY, card.tripId, card.id)

/** 같은 일정의 알림은 번호가 같아, 휴대폰과 서버가 함께 알려도 하나만 남는다. */
private fun departure(card: PlanCard, body: String) = JourneyNotification(Channels.DEPARTURE, card.id.hashCode(), card.title, body, target(card))
private fun nearby(card: PlanCard, title: String, body: String) = JourneyNotification(Channels.NEARBY, card.id.hashCode(), title, body, target(card))

private fun Instant.localTime(): LocalTime = atZone(ZoneId.systemDefault()).toLocalTime()

private fun PlanCardRow.card(): PlanCard? = runCatching { ApiJson.decodeFromString<PlanCard>(payload) }.getOrNull()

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

/** 지오펜스에 들어갔을 때 숙소와 예약의 안내를 먼저, 없으면 가까운 방문 예정 장소를 알린다. */
class NearbyAlert internal constructor(
    private val context: Context,
    private val ongoing: OngoingTrip,
    private val cards: PlanCardDao,
    private val preferences: NotifyPreferencesSource,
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
        here: HereSource,
        notifier: Notifier,
    ) : this(context, ongoing, cards, preferences, here, notifier, Instant::now)

    private val sent = SentAlerts(context)

    /** [cardIds]는 도착한 지오펜스이다. 서버에 연결되지 않으면 휴대폰에 저장된 이 일정들로 알린다. */
    suspend fun arrived(cardIds: List<String>, point: GeoPoint?): Boolean {
        val trip = ongoing.get(now()) ?: return false
        val preferences = preferences.current()
        if (!preferences.enabled(NotifyPreferences.NEARBY) || preferences.quiet(now().localTime())) return false
        val today = trip.today(now())
        val context = point?.let { here.at(trip.id, it) }

        val booked = context?.reservationBriefing?.card?.takeUnless { sent.visited(it.id, today) }
        val alert = if (booked != null) {
            nearby(booked, booked.title, lines(booked.placeNameLocal ?: booked.address, booked.bookingRef?.let(::booking)))
        } else {
            val candidates = context?.nearbyCards?.map { it.card } ?: cardIds.mapNotNull { cards.find(it)?.card() }.filter { it.tripId == trip.id }
            val card = candidates.firstOrNull { !sent.visited(it.id, today) } ?: return false
            nearby(card, this.context.getString(R.string.nearby_title, card.title), lines(card.subtitle, card.notes, card.placeNameLocal))
        }
        return notifier.show(alert).also { if (it) sent.visit(checkNotNull(alert.target?.cardId), today) }
    }

    private fun booking(number: String) = context.getString(R.string.booking_ref, number)
    private fun lines(vararg parts: String?) = parts.filterNot { it.isNullOrBlank() }.joinToString("\n")
}

/** 앱을 보는 동안 여행의 실시간 연결로 온 현장 알림(`context.alert`)을 표시한다. `:app`이 앱의 범위에서 [run]을 한 번 실행한다. */
class RealtimeAlerts internal constructor(
    private val context: Context,
    private val preferences: NotifyPreferencesSource,
    private val notifier: Notifier,
    private val now: () -> Instant,
) {
    @Inject
    constructor(@ApplicationContext context: Context, preferences: NotifyPreferencesSource, notifier: Notifier) : this(context, preferences, notifier, Instant::now)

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
                val distance = context.getString(R.string.nearby_distance, alert.nearbyCard.distanceM.toInt())
                val body = listOfNotNull(distance, card.placeNameLocal, card.notes).joinToString(" · ")
                notifier.show(nearby(card, context.getString(R.string.nearby_title, card.title), body))
            }
        }
    }
}
