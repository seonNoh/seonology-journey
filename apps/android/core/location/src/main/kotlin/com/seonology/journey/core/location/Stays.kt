package com.seonology.journey.core.location

import android.content.Context
import com.seonology.journey.api.model.PlanCard
import com.seonology.journey.core.database.GeofenceItemRow
import com.seonology.journey.core.database.PlanCardDao
import com.seonology.journey.core.database.TripDayDao
import com.seonology.journey.core.model.GeofenceKind
import com.seonology.journey.core.model.StayRules
import com.seonology.journey.core.model.VisitSource
import com.seonology.journey.core.model.VisitState
import com.seonology.journey.core.notify.NotifyPreferences
import com.seonology.journey.core.notify.NotifyPreferencesSource
import com.seonology.journey.core.sync.LocalChange
import com.seonology.journey.core.sync.PlaceEdits
import com.seonology.journey.core.sync.SyncEngine
import com.seonology.journey.core.sync.SyncTrigger
import dagger.hilt.android.qualifiers.ApplicationContext
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import java.time.Duration
import java.time.Instant
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import java.time.temporal.ChronoUnit
import javax.inject.Inject

/** 방문을 저장하는 곳. 휴대폰에 먼저 저장하고 연결되면 `POST /visits`로 보낸다. */
fun interface VisitSink {
    suspend fun save(visit: LocalChange.Create)
}

class SyncVisitSink @Inject constructor(private val engine: SyncEngine, private val trigger: SyncTrigger) : VisitSink {
    override suspend fun save(visit: LocalChange.Create) {
        engine.save(visit)
        trigger.request()
    }
}

/**
 * 정해진 시간 넘게 머문 곳을 확인 전(`suggested`) 방문으로 기록한다. 알림과 조건이 달라 조용한 시간에도, 그날 이미 알린 곳에서도 기록한다.
 * 기록 제외 구역 안의 신호는 버린다.
 */
class StayRecorder internal constructor(
    context: Context,
    private val fences: SignaledFences,
    private val cards: PlanCardDao,
    private val days: TripDayDao,
    private val preferences: NotifyPreferencesSource,
    private val visits: VisitSink,
    private val now: () -> Instant,
) {
    @Inject
    constructor(
        @ApplicationContext context: Context,
        fences: SignaledFences,
        cards: PlanCardDao,
        days: TripDayDao,
        preferences: NotifyPreferencesSource,
        visits: VisitSink,
    ) : this(context, fences, cards, days, preferences, visits, Instant::now)

    private val recorded = RecordedStays(context)

    /** 일정이면 그 카드도 함께 읽어 둔다. [onSchedule]은 카드에 적힌 시각에 머물렀는지이다. */
    private class Stay(val fence: GeofenceItemRow, val card: PlanCard?, val arrived: Instant) {
        val onSchedule = card != null && !card.allDay && StayRules.onSchedule(card.startAt, card.endAt, arrived)
    }

    /**
     * 기록했으면 true. 가게가 붙어 있으면 여러 구역에서 신호가 오므로, 지금 들어 있는 구역 가운데 한 곳만 고른다.
     * 시각이 맞는 일정을 먼저, 그다음 가장 가까운 곳을 고른다. 고른 곳이 이번에 신호를 보낸 곳이 아니면 그곳의 신호를 기다린다.
     */
    suspend fun stayed(ids: List<String>, point: GeoPoint?): Boolean = lock.withLock {
        if (!preferences.current().enabled(NotifyPreferences.NEARBY)) return@withLock false
        val at = now()
        val signaled = fences.of(ids, point)
        val inside = if (point == null) emptyList() else fences.active(at.toEpochMilli(), point).filter { it.distance(point) <= it.radiusM }
        val stay = (signaled + inside).distinctBy { it.id }.mapNotNull { stay(it, at) }
            .minWithOrNull(compareBy<Stay>({ !it.onSchedule }, { it.fence.distance(point) }, { it.fence.type?.ordinal }))
        if (stay == null || stay.fence.id !in ids || recorded.recently(stay.fence.refId, at)) return@withLock false
        visits.save(visit(stay))
        recorded.record(stay.fence.refId, at)
        true
    }

    private suspend fun stay(fence: GeofenceItemRow, at: Instant): Stay? {
        val arrived = at - Duration.ofMinutes((fence.dwellMinutes ?: return null).toLong())
        if (fence.type != GeofenceKind.TODAY) return Stay(fence, null, arrived)
        val row = cards.find(fence.refId)?.takeIf { days.openToday(it, at.localDate()) } ?: return null
        return Stay(fence, row.card() ?: return null, arrived)
    }

    /**
     * 시각이 맞는 일정은 `card`로 보낸다. 서버는 이 신호의 신뢰도를 0.9로 보고 장소가 정해지면 바로 확정한다.
     * 시각이 없거나 다른 때에 머문 일정은 확인을 거치도록 `geofence`로 보낸다. 떠난 시각은 아직 모르므로 보내지 않는다.
     */
    private fun visit(stay: Stay): LocalChange.Create {
        val fence = stay.fence
        val card = stay.card
        val zone = card?.timezone?.let { runCatching { ZoneId.of(it) }.getOrNull() } ?: ZoneId.systemDefault()
        return PlaceEdits.createVisit(
            buildJsonObject {
                put("source", (if (stay.onSchedule) VisitSource.CARD else VisitSource.GEOFENCE).value)
                put("state", VisitState.SUGGESTED.value)
                put("arrived_at", stay.arrived.truncatedTo(ChronoUnit.SECONDS).atZone(zone).format(DateTimeFormatter.ISO_OFFSET_DATE_TIME))
                put("timezone", zone.id)
                put("place_name", card?.placeName ?: fence.name)
                if (card == null) {
                    put("place_id", fence.refId)
                } else {
                    put("card_id", card.id)
                    put("trip_id", card.tripId)
                    put("geom", buildJsonObject { put("lat", fence.lat); put("lng", fence.lng) })
                }
            },
        )
    }

    private companion object {
        val lock = Mutex()
    }
}
