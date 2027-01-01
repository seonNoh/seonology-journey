package com.seonology.journey.core.location

import android.content.Context
import android.content.SharedPreferences
import androidx.core.content.edit
import com.seonology.journey.core.database.GeofenceItemDao
import com.seonology.journey.core.database.GeofenceItemRow
import com.seonology.journey.core.database.PlaceDao
import com.seonology.journey.core.database.PlanCardDao
import com.seonology.journey.core.database.PlanCardRow
import com.seonology.journey.core.database.PrivateZoneDao
import com.seonology.journey.core.database.SyncDao
import com.seonology.journey.core.database.TripDao
import com.seonology.journey.core.database.TripDayDao
import com.seonology.journey.core.database.TripRow
import com.seonology.journey.core.database.WishPlaceDao
import com.seonology.journey.core.model.ActiveTrip
import com.seonology.journey.core.model.CardInfo
import com.seonology.journey.core.model.DayInfo
import com.seonology.journey.core.model.GeofenceKind
import com.seonology.journey.core.model.GeofencePlanner
import com.seonology.journey.core.model.GeofenceTarget
import com.seonology.journey.core.model.PlaceCategory
import com.seonology.journey.core.model.StayRules
import com.seonology.journey.core.model.TripStatus
import com.seonology.journey.core.notify.NotifyPreferences
import com.seonology.journey.core.notify.NotifyPreferencesSource
import dagger.hilt.android.qualifiers.ApplicationContext
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import java.time.Duration
import java.time.Instant
import java.time.LocalDate
import java.time.ZoneId
import javax.inject.Inject
import javax.inject.Singleton

/** 진행 중인 여행. 없으면 출발 알림을 끄고, 근처 알림은 찜한 곳과 다시 갈 곳으로 계속한다. */
class OngoingTrip @Inject constructor(private val trips: TripDao) {
    suspend fun get(now: Instant): TripRow? =
        ActiveTrip.select(trips.observeAll().first().filter { it.status == TripStatus.ONGOING.value }, now.atZone(ZoneId.systemDefault()).toLocalDate())
}

/** 여행지의 오늘. 집과 시차가 있어도 여행 일정의 날짜와 맞는다. */
internal fun TripRow.today(now: Instant): LocalDate = now.atZone(runCatching { ZoneId.of(timezone) }.getOrDefault(ZoneId.systemDefault())).toLocalDate()

enum class GuideState {
    /** 로그인하지 않았거나, 위치 권한이 없거나, 여행이 없는데 근처 알림도 쓸 수 없음 */
    Off,

    /** 출발 알림만 켜짐. 항상 허용 권한이 없거나 근처 알림을 껐음 */
    DepartureOnly,
    Registered,
    Unchanged,

    /** 서버에 연결되지 않아 휴대폰에 저장된 목록으로 등록함. 연결되면 다시 받는다. */
    Stored,

    /** 등록하지 못함. 다음 확인 때 다시 등록한다. */
    Failed,
}

/** 오늘 현장 안내를 보낼 카드인지. 여행에 상관없이 카드 하나만 보고 판단한다. */
internal suspend fun TripDayDao.openToday(card: PlanCardRow, today: LocalDate): Boolean {
    val day = card.dayId?.let { find(it) }
    return GeofencePlanner.open(listOf<CardInfo>(card), listOfNotNull<DayInfo>(day), today).isNotEmpty()
}

/**
 * 근처 알림과 출발 알림의 등록 상태를 맞춘다.
 *
 * 근처 알림의 구역은 서버가 현재 위치 주변에서 고른다(`POST /discover/geofences`). 오늘 일정은 휴대폰에 저장된 카드로 보충하고,
 * 서버에 연결되지 않으면 마지막으로 받은 목록(`geofence_item`)을 쓴다. 찜한 곳과 다시 갈 곳은 여행이 없을 때도 등록한다.
 *
 * 앱이 화면에 나올 때, 동기화가 끝났을 때, 위치 권한을 허용한 뒤에 [sync]를 부른다. 여행 중에는 15분마다 [DepartureWorker]가,
 * 그 밖에는 하루에 한 번 [GeofenceRefreshWorker]가 부르므로 앱을 열지 않아도 날짜가 바뀌면 다시 등록된다.
 */
@Singleton
class LocationGuide internal constructor(
    context: Context,
    private val ongoing: OngoingTrip,
    private val rooms: GuideRooms,
    private val preferences: NotifyPreferencesSource,
    private val access: LocationAccess,
    private val location: CurrentLocation,
    private val source: FenceSource,
    private val geofences: GeofenceRegistrar,
    private val checks: DepartureChecks,
    private val daily: DailyRefresh,
    private val now: () -> Instant,
) {
    @Inject
    constructor(
        @ApplicationContext context: Context,
        ongoing: OngoingTrip,
        rooms: GuideRooms,
        preferences: NotifyPreferencesSource,
        access: LocationAccess,
        location: CurrentLocation,
        source: FenceSource,
        geofences: GeofenceRegistrar,
        checks: DepartureChecks,
        daily: DailyRefresh,
    ) : this(context, ongoing, rooms, preferences, access, location, source, geofences, checks, daily, Instant::now)

    private val prefs = context.getSharedPreferences(PREFS, Context.MODE_PRIVATE)
    private val sent = SentAlerts(context)
    private val stays = RecordedStays(context)
    private val inside = AlreadyInside(context)
    private val lock = Mutex()

    /** [force]이면 등록한 내용이 같아도 목록을 새로 받아 등록한다. 재부팅처럼 시스템이 지오펜스를 지웠거나 5km를 벗어났을 때 쓴다. */
    suspend fun sync(force: Boolean = false): GuideState = lock.withLock {
        // 로그아웃한 상태이면 위치를 찾지도 보내지도 않는다.
        val signedIn = rooms.sync.state() != null
        val trip = if (signedIn) ongoing.get(now()) else null
        if (!signedIn || !access.fine) {
            stop()
            return@withLock GuideState.Off
        }
        if (trip != null) checks.start()
        val state = if (access.background && preferences.current().enabled(NotifyPreferences.NEARBY)) {
            daily.start()
            register(trip, force)
        } else {
            forget()
            daily.stop()
            if (trip == null) GuideState.Off else GuideState.DepartureOnly
        }
        // 이 확인을 부른 작업까지 취소되므로 마지막에 멈춘다.
        if (trip == null) checks.stop()
        state
    }

    private suspend fun register(trip: TripRow?, force: Boolean): GuideState {
        val at = now()
        val today = trip?.today(at) ?: at.atZone(ZoneId.systemDefault()).toLocalDate()
        val cards = trip?.let { rooms.cards.observe(it.id).first() }.orEmpty()
        val days = trip?.let { rooms.days.observe(it.id).first() }.orEmpty()
        val zones = rooms.zones.all()
        val wishes = rooms.wishes.observeActive().first().filter { it.notifyNearby }.map { it.placeId }.toSet()
        val plan = "$today ${trip?.id} " +
            listOf(cards.map { it.copy(payload = "") }, days.map { it.copy(payload = "") }, zones.map { it.id }, wishes).hashCode()
        if (!force && prefs.done(plan, at)) return GuideState.Unchanged

        val here = location.get()
        val received = here?.let { source.near(it) }
        val stored = rooms.items.active(at.toEpochMilli())
        val given = received?.items?.mapNotNull { item ->
            GeofenceKind.of(item.kind.value)?.let { GeofenceTarget(it, item.refId, item.name, item.geom.lat, item.geom.lng, item.dwellMinutes) }
        } ?: stored.mapNotNull { it.target() }.filter { it.kind != GeofenceKind.MOVE }

        val local = GeofencePlanner.open(cards, days, today).filter(GeofencePlanner::usable).mapNotNull { it.target() }
        val targets = local + given.mapNotNull { current(it, today, wishes) } + listOfNotNull(
            here?.let { GeofenceTarget(GeofenceKind.MOVE, HERE, "", it.lat, it.lng) } ?: stored.find { it.type == GeofenceKind.MOVE }?.target(),
        )
        val chosen = GeofencePlanner.select(targets, zones, here?.let { it.lat to it.lng })

        // 이미 구역 안에 있으면 등록하자마자 신호가 오므로, 수신기가 읽을 목록을 먼저 저장한다.
        val expires = if (received == null) stored.associate { it.id to it.expiresAtMs } else emptyMap()
        rooms.items.replace(chosen.map { it.row(expires[it.requestId] ?: (at + Duration.ofDays(it.kind.keepDays)).toEpochMilli()) })
        inside.keep(if (here == null) emptySet() else stored.filter { it.distance(here) <= it.radiusM }.map { it.id }.toSet(), at)
        val registered = geofences.replace(chosen)
        prefs.edit(commit = true) {
            remove(KEY_PLAN).remove(KEY_RETRY_AT)
            if (registered) putString(KEY_PLAN, plan)
            if (registered && received == null) putLong(KEY_RETRY_AT, (at + RETRY_AFTER).toEpochMilli())
        }
        return when {
            !registered -> GuideState.Failed
            received == null -> GuideState.Stored
            else -> GuideState.Registered
        }
    }

    /** 등록을 마친 내용인지. 저장된 목록으로 등록했으면 [RETRY_AFTER]가 지난 뒤에 목록을 다시 받는다. */
    private fun SharedPreferences.done(plan: String, at: Instant) =
        getString(KEY_PLAN, null) == plan && at.toEpochMilli() < getLong(KEY_RETRY_AT, Long.MAX_VALUE)

    private fun PlanCardRow.target(): GeofenceTarget? {
        return GeofenceTarget(GeofenceKind.TODAY, id, title, lat ?: return null, lng ?: return null, StayRules.dwellMinutes(this))
    }

    /** 서버가 준 구역을 휴대폰의 최신 상태와 맞춘다. 끝낸 일정과 찜을 뺀 곳은 버리고, 방문으로 기록할 시간을 채운다. */
    private suspend fun current(item: GeofenceTarget, today: LocalDate, wishes: Set<String>): GeofenceTarget? = when (item.kind) {
        GeofenceKind.TODAY -> rooms.cards.find(item.refId)?.takeIf { rooms.days.openToday(it, today) }?.let { item.copy(dwellMinutes = StayRules.dwellMinutes(it)) }
        GeofenceKind.WISH -> item.takeIf { it.refId in wishes }?.withDwell()
        GeofenceKind.REVISIT, GeofenceKind.ROAD_STATION -> item.withDwell()
        GeofenceKind.MOVE -> null
    }

    private suspend fun GeofenceTarget.withDwell(): GeofenceTarget = when {
        dwellMinutes != null -> this
        kind == GeofenceKind.ROAD_STATION -> copy(dwellMinutes = StayRules.dwellMinutes(PlaceCategory.ROAD_STATION))
        else -> copy(dwellMinutes = StayRules.dwellMinutes(PlaceCategory.of(rooms.places.find(refId)?.category)))
    }

    /** 시스템이 지오펜스를 쓸 수 없게 됐다고 알렸을 때. 다음 확인 때 다시 등록한다. */
    fun invalidate() = prefs.edit(commit = true) { remove(KEY_PLAN) }

    /** 로그아웃할 때 지오펜스, 출발 확인, 알림 기록을 모두 지운다. */
    suspend fun clear() = lock.withLock {
        stop()
        sent.clear()
        stays.clear()
        inside.clear()
    }

    private suspend fun stop() {
        forget()
        daily.stop()
        checks.stop()
    }

    private suspend fun forget() {
        geofences.clear()
        rooms.items.clear()
        invalidate()
    }

    private companion object {
        const val PREFS = "journey_geofence"
        const val KEY_PLAN = "plan"
        const val KEY_RETRY_AT = "retry_at"

        /** 이동 감지 구역의 번호 */
        const val HERE = "here"
        val RETRY_AFTER: Duration = Duration.ofMinutes(15)
    }
}

/** 알림 구역을 고를 때 읽는 테이블 */
class GuideRooms @Inject constructor(
    val sync: SyncDao,
    val days: TripDayDao,
    val cards: PlanCardDao,
    val places: PlaceDao,
    val wishes: WishPlaceDao,
    val zones: PrivateZoneDao,
    val items: GeofenceItemDao,
)

/** 이미 표시한 알림의 기록 */
internal class SentAlerts(context: Context) {
    /** 1.15.1과 이름과 키가 같다. 업데이트한 직후에 같은 출발 알림이 다시 나오지 않는다. */
    private val departures = context.getSharedPreferences("journey_departure", Context.MODE_PRIVATE)
    private val nearby = context.getSharedPreferences("journey_nearby", Context.MODE_PRIVATE)

    /** 지연되거나 바뀐 일정은 시작 시각이 달라져 다시 알린다. */
    fun departed(cardId: String, startAt: String?) = departures.getBoolean("$cardId@$startAt", false)
    fun departure(cardId: String, startAt: String?) = departures.edit { putBoolean("$cardId@$startAt", true) }

    /**
     * 근처 알림. 같은 장소는 하루에 한 번, 모두 합쳐 [DAILY_LIMIT]번까지 [show]를 부른다. 표시하지 못했으면 세지 않는다.
     * [refs]는 그 장소를 가리키는 카드와 장소의 번호이다. 다시 등록할 때 이미 그 안에 있으면 시스템이 도착으로 또 알린다.
     */
    suspend fun nearby(refs: Collection<String>, today: LocalDate, show: suspend () -> Boolean): Boolean = lock.withLock {
        val count = nearby.getInt("$COUNT@$today", 0)
        if (count >= DAILY_LIMIT || refs.any { nearby.getBoolean("$it@$today", false) } || !show()) return@withLock false
        nearby.edit {
            nearby.all.keys.filterNot { it.endsWith("@$today") }.forEach(::remove)
            refs.forEach { putBoolean("$it@$today", true) }
            putInt("$COUNT@$today", count + 1)
        }
        true
    }

    fun clear() {
        departures.edit { clear() }
        nearby.edit { clear() }
    }

    companion object {
        const val DAILY_LIMIT = 3
        private const val COUNT = "#count"

        /** 지오펜스와 실시간 연결이 동시에 알려도 한 번만 나오도록 객체가 달라도 함께 쓴다. */
        private val lock = Mutex()
    }
}

/** 방문으로 기록한 곳. 머무는 동안 지오펜스를 다시 등록하면 같은 신호가 또 온다. */
internal class RecordedStays(context: Context) {
    private val prefs = context.getSharedPreferences("journey_stays", Context.MODE_PRIVATE)

    fun recently(refId: String, at: Instant): Boolean = prefs.getLong(refId, 0) > (at - KEEP).toEpochMilli()
    fun record(refId: String, at: Instant) = prefs.edit {
        prefs.all.keys.filterNot { recently(it, at) }.forEach(::remove)
        putLong(refId, at.toEpochMilli())
    }

    fun clear() = prefs.edit { clear() }

    private companion object {
        /** 숙소에서 자는 동안 자정에 다시 등록해도 기록이 늘지 않는 시간 */
        val KEEP: Duration = Duration.ofHours(12)
    }
}

/**
 * 다시 등록하기 전부터 들어 있던 구역. 시스템은 등록할 때 이미 안에 있는 구역도 도착으로 알린다.
 * 새로 도착한 것이 아니므로 그 신호로는 알리지 않는다. 자정에 다시 등록했을 때 한밤중에 알림이 나오는 일을 막는다.
 */
internal class AlreadyInside(context: Context) {
    private val prefs = context.getSharedPreferences("journey_inside", Context.MODE_PRIVATE)

    fun keep(ids: Set<String>, at: Instant) = prefs.edit(commit = true) {
        putStringSet(KEY_IDS, ids)
        putLong(KEY_UNTIL, (at + KEEP).toEpochMilli())
    }

    fun contains(id: String, at: Instant): Boolean = at.toEpochMilli() < prefs.getLong(KEY_UNTIL, 0) && id in prefs.getStringSet(KEY_IDS, null).orEmpty()
    fun clear() = prefs.edit { clear() }

    private companion object {
        const val KEY_IDS = "ids"
        const val KEY_UNTIL = "until"

        /** 가장 긴 머무름 15분의 신호까지 걸러지는 시간 */
        val KEEP: Duration = Duration.ofMinutes(30)
    }
}
