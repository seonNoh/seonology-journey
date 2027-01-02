package com.seonology.journey.core.location

import com.seonology.journey.api.model.UserSettings
import com.seonology.journey.core.database.UserSettingsDao
import com.seonology.journey.core.database.UserSettingsRow
import com.seonology.journey.core.model.ActiveTrip
import com.seonology.journey.core.model.TrackPace
import com.seonology.journey.core.model.TrackRules
import com.seonology.journey.core.network.ApiJson
import com.seonology.journey.core.sync.Edits
import com.seonology.journey.core.sync.LocalChange
import com.seonology.journey.core.sync.SyncEngine
import com.seonology.journey.core.sync.SyncTrigger
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.flow.stateIn
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import java.time.Instant
import java.time.ZoneId
import javax.inject.Inject
import javax.inject.Singleton

/** 지금 기록해야 하는 여행과 간격 */
data class TrackPlan(val tripId: String, val pace: TrackPace)

/** 설정을 저장하는 곳. 휴대폰에 먼저 저장하고 연결되면 보낸다. */
fun interface SettingsSink {
    suspend fun save(change: LocalChange)
}

class SyncSettingsSink @Inject constructor(private val engine: SyncEngine, private val trigger: SyncTrigger) : SettingsSink {
    override suspend fun save(change: LocalChange) {
        engine.save(change)
        trigger.request()
    }
}

/**
 * 이동 경로 기록을 시작하고 멈춘다. 설정이 켜져 있고 진행 중인 여행이 있을 때만 기록한다.
 *
 * [refresh]는 앱이 화면에 나올 때, 동기화가 끝났을 때, 지오펜스의 신호를 받았을 때, 위치를 받을 때, 기록하는 동안 15분마다 부른다.
 * 여행이 끝나거나 설정을 끄거나 권한을 거두면 [plan]이 null이 되고 [TrackService]가 스스로 멈춘다.
 */
@Singleton
class Tracker internal constructor(
    private val settings: UserSettingsDao,
    private val rooms: TrackRooms,
    private val access: LocationAccess,
    private val recorder: TrackRecorder,
    private val sender: TrackSender,
    private val launcher: TrackLauncher,
    private val work: TrackWork,
    private val changes: SettingsSink,
    scope: CoroutineScope,
    private val now: () -> Instant,
) : TrackSettings {
    @Inject
    constructor(
        settings: UserSettingsDao,
        rooms: TrackRooms,
        access: LocationAccess,
        recorder: TrackRecorder,
        sender: TrackSender,
        launcher: TrackLauncher,
        work: TrackWork,
        changes: SettingsSink,
    ) : this(settings, rooms, access, recorder, sender, launcher, work, changes, CoroutineScope(SupervisorJob() + Dispatchers.Default), Instant::now)

    override val mode: StateFlow<UserSettings.TrackMode?> =
        settings.observe().map { it?.trackMode }.distinctUntilChanged().stateIn(scope, SharingStarted.Eagerly, null)

    private val recording = MutableStateFlow<String?>(null)
    override val recordingTrip: StateFlow<String?> = recording.asStateFlow()

    private val _plan = MutableStateFlow<TrackPlan?>(null)
    internal val plan: StateFlow<TrackPlan?> = _plan.asStateFlow()

    /** 기록할지를 바꾸는 자료. 바뀔 때마다 서비스가 [refresh]를 부른다. */
    internal val inputs: Flow<Any> = combine(settings.observe().map { it?.trackMode }, rooms.trips.observeAll()) { mode, trips ->
        mode to trips.map { listOf(it.id, it.status, it.endDate, it.timezone) }
    }.distinctUntilChanged()

    private val lock = Mutex()

    override suspend fun setMode(mode: UserSettings.TrackMode) {
        val row = settings.observe().first() ?: return
        changes.save(Edits.updateSettings(row.id, buildJsonObject { put("track_mode", mode.value) }))
        refresh(visible = true)
    }

    /**
     * 기록할지 다시 정하고, 필요하면 서비스를 시작한다. 여러 번 불러도 된다.
     * [visible]은 앱이 화면에 보이는지이다. 보이지 않을 때는 항상 허용 권한이 있어야 시작한다.
     */
    suspend fun refresh(visible: Boolean = false): Unit = update(visible, launch = true)

    internal suspend fun update(visible: Boolean, launch: Boolean): Unit = lock.withLock {
        val signedIn = rooms.sync.state() != null
        val next = if (signedIn) current() else null
        if (signedIn) recorder.open()
        recorder.dropDeletedTrips()
        launcher.remember(next != null)
        _plan.value = next
        if (next != null) {
            work.startChecks()
            if (launch && recording.value == null && (visible || access.background)) launcher.start(visible)
        }
        // 기록을 멈추는 중이면 서비스가 마지막 위치를 저장한 뒤에 보낸다.
        if (recording.value == null || next != null) send(next)
        // 이 확인을 부른 작업까지 취소되므로 마지막에 멈춘다.
        if (next == null) work.stopChecks()
    }

    /** 끝난 구간을 보낼 묶음으로 바꾼다. */
    internal suspend fun pack() = lock.withLock {
        if (rooms.sync.state() == null) return@withLock
        recorder.open()
        recorder.pack(recording.value ?: current()?.tripId, now().toEpochMilli())
    }

    /** 위치를 저장하고, 그사이 여행이 끝났는지 확인한다. */
    internal suspend fun received(tripId: String, fixes: List<TrackFix>) {
        recorder.record(tripId, fixes)
        update(visible = false, launch = false)
    }

    internal fun started(tripId: String) {
        recording.value = tripId
    }

    /** 서비스가 마지막 위치까지 저장하고 멈췄다. */
    internal suspend fun stopped() = lock.withLock {
        recording.value = null
        send(_plan.value)
    }

    /** 시스템이 서비스를 멈췄다. 모은 위치는 다음 [refresh]에서 보낸다. */
    internal fun destroyed() {
        recording.value = null
    }

    /** 로그아웃할 때 DB를 비우기 전에 부른다. 돌아온 뒤에는 위치를 저장하지도 보내지도 않는다. */
    suspend fun clear() {
        lock.withLock {
            _plan.value = null
            launcher.remember(false)
            recorder.close()
            launcher.stop()
            recording.value = null
            work.cancel()
        }
        sender.await()
    }

    private suspend fun send(plan: TrackPlan?) {
        if (recorder.isOpen && recorder.pending(plan?.tripId, now().toEpochMilli())) work.send()
    }

    /**
     * 처음 동기화가 끝나기 전에는 기록 제외 구역을 아직 받지 못했을 수 있어 시작하지 않는다. 이미 기록하고 있으면 목록을 다시 받는 동안에도 계속한다.
     */
    private suspend fun current(): TrackPlan? {
        val pace = TrackPace.of(settings.observe().first()?.trackMode?.value) ?: return null
        if (!access.fine || recording.value == null && rooms.sync.state()?.complete != true) return null
        val at = now()
        val trips = rooms.trips.observeAll().first().filter { TrackRules.recordable(it, it.today(at)) }
        // 기록하던 여행이 아직 진행 중이면 다른 여행으로 바꾸지 않는다.
        val trip = trips.find { it.id == recording.value } ?: ActiveTrip.select(trips, at.atZone(ZoneId.systemDefault()).toLocalDate())
        return trip?.let { TrackPlan(it.id, pace) }
    }

    private val UserSettingsRow.trackMode: UserSettings.TrackMode?
        get() = runCatching { ApiJson.decodeFromString<UserSettings>(payload).trackMode }.getOrNull()
}
