package com.seonology.journey.core.location

import android.content.Context
import androidx.core.content.edit
import com.seonology.journey.core.database.PlanCardDao
import com.seonology.journey.core.database.TripDao
import com.seonology.journey.core.database.TripDayDao
import com.seonology.journey.core.database.TripRow
import com.seonology.journey.core.model.ActiveTrip
import com.seonology.journey.core.model.GeofencePlanner
import com.seonology.journey.core.model.TripStatus
import com.seonology.journey.core.notify.NotifyPreferences
import com.seonology.journey.core.notify.NotifyPreferencesSource
import dagger.hilt.android.qualifiers.ApplicationContext
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import java.time.Instant
import java.time.LocalDate
import java.time.ZoneId
import javax.inject.Inject
import javax.inject.Singleton

/** 진행 중인 여행. 없으면 근처 알림과 출발 알림을 모두 끈다. */
class OngoingTrip @Inject constructor(private val trips: TripDao) {
    suspend fun get(now: Instant): TripRow? =
        ActiveTrip.select(trips.observeAll().first().filter { it.status == TripStatus.ONGOING.value }, now.atZone(ZoneId.systemDefault()).toLocalDate())
}

/** 여행지의 오늘. 집과 시차가 있어도 여행 일정의 날짜와 맞는다. */
internal fun TripRow.today(now: Instant): LocalDate = now.atZone(runCatching { ZoneId.of(timezone) }.getOrDefault(ZoneId.systemDefault())).toLocalDate()

enum class GuideState {
    /** 진행 중인 여행이 없거나 위치 권한이 없음 */
    Off,

    /** 출발 알림만 켜짐. 항상 허용 권한이 없거나 근처 알림을 껐음 */
    DepartureOnly,
    Registered,
    Unchanged,

    /** 등록하지 못함. 다음 확인 때 다시 등록한다. */
    Failed,
}

/**
 * 근처 알림과 출발 알림의 등록 상태를 Room에 저장된 여행과 맞춘다. 인터넷이 필요 없다.
 *
 * 앱이 화면에 나올 때, 동기화가 끝났을 때, 위치 권한을 허용한 뒤에 [sync]를 부른다. 15분마다 [DepartureWorker]도 부르므로
 * 앱을 열지 않아도 날짜가 바뀌면 그날의 일정으로 다시 등록된다.
 */
@Singleton
class LocationGuide internal constructor(
    context: Context,
    private val ongoing: OngoingTrip,
    private val days: TripDayDao,
    private val cards: PlanCardDao,
    private val preferences: NotifyPreferencesSource,
    private val access: LocationAccess,
    private val location: CurrentLocation,
    private val geofences: GeofenceRegistrar,
    private val checks: DepartureChecks,
    private val now: () -> Instant,
) {
    @Inject
    constructor(
        @ApplicationContext context: Context,
        ongoing: OngoingTrip,
        days: TripDayDao,
        cards: PlanCardDao,
        preferences: NotifyPreferencesSource,
        access: LocationAccess,
        location: CurrentLocation,
        geofences: GeofenceRegistrar,
        checks: DepartureChecks,
    ) : this(context, ongoing, days, cards, preferences, access, location, geofences, checks, Instant::now)

    private val prefs = context.getSharedPreferences(PREFS, Context.MODE_PRIVATE)
    private val sent = SentAlerts(context)
    private val lock = Mutex()

    /** [force]이면 등록한 내용이 같아도 다시 등록한다. 재부팅한 뒤처럼 시스템이 지오펜스를 지웠을 때 쓴다. */
    suspend fun sync(force: Boolean = false): GuideState = lock.withLock {
        val trip = ongoing.get(now())
        if (trip == null || !access.fine) {
            forget()
            checks.stop()
            return@withLock GuideState.Off
        }
        checks.start()
        if (!access.background || !preferences.current().enabled(NotifyPreferences.NEARBY)) {
            forget()
            return@withLock GuideState.DepartureOnly
        }

        val today = trip.today(now())
        val tripCards = cards.observe(trip.id).first()
        val tripDays = days.observe(trip.id).first()
        val plan = "$today ${trip.id} ${(tripCards.map { it.copy(payload = "") } to tripDays.map { it.copy(payload = "") }).hashCode()}"
        if (!force && prefs.getString(KEY_PLAN, null) == plan) return@withLock GuideState.Unchanged

        var targets = GeofencePlanner.plan(tripCards, tripDays, today, null)
        // 상한에 닿았을 때만 현재 위치를 찾아 가까운 곳을 고른다. 이동하면 고를 곳이 달라지므로 저장하지 않고 다음에도 다시 고른다.
        val full = targets.size == GeofencePlanner.MAX_ACTIVE
        if (full) location.get()?.let { targets = GeofencePlanner.plan(tripCards, tripDays, today, it.lat to it.lng) }
        val registered = geofences.replace(targets)
        prefs.edit(commit = true) { if (registered && !full) putString(KEY_PLAN, plan) else remove(KEY_PLAN) }
        if (registered) GuideState.Registered else GuideState.Failed
    }

    /** 시스템이 지오펜스를 쓸 수 없게 됐다고 알렸을 때. 다음 확인 때 다시 등록한다. */
    fun invalidate() = prefs.edit(commit = true) { remove(KEY_PLAN) }

    /** 로그아웃할 때 지오펜스, 출발 확인, 알림 기록을 모두 지운다. */
    suspend fun clear() = lock.withLock {
        forget()
        checks.stop()
        sent.clear()
    }

    private suspend fun forget() {
        geofences.clear()
        invalidate()
    }

    private companion object {
        const val PREFS = "journey_geofence"
        const val KEY_PLAN = "plan"
    }
}

/** 이미 표시한 알림의 기록 */
internal class SentAlerts(context: Context) {
    /** 1.15.1과 이름과 키가 같다. 업데이트한 직후에 같은 출발 알림이 다시 나오지 않는다. */
    private val departures = context.getSharedPreferences("journey_departure", Context.MODE_PRIVATE)
    private val nearby = context.getSharedPreferences("journey_nearby", Context.MODE_PRIVATE)

    /** 지연되거나 바뀐 일정은 시작 시각이 달라져 다시 알린다. */
    fun departed(cardId: String, startAt: String?) = departures.getBoolean("$cardId@$startAt", false)
    fun departure(cardId: String, startAt: String?) = departures.edit { putBoolean("$cardId@$startAt", true) }

    /** 같은 장소는 하루에 한 번만 알린다. 다시 등록할 때 이미 그 안에 있으면 시스템이 도착으로 또 알리기 때문이다. */
    fun visited(cardId: String, today: LocalDate) = nearby.getBoolean("$cardId@$today", false)
    fun visit(cardId: String, today: LocalDate) = nearby.edit {
        nearby.all.keys.filterNot { it.endsWith("@$today") }.forEach(::remove)
        putBoolean("$cardId@$today", true)
    }

    fun clear() {
        departures.edit { clear() }
        nearby.edit { clear() }
    }
}
