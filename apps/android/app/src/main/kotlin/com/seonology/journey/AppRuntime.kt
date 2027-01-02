package com.seonology.journey

import android.content.Context
import android.util.Log
import com.seonology.journey.api.model.Trip
import com.seonology.journey.core.auth.AuthManager
import com.seonology.journey.core.auth.AuthStatus
import com.seonology.journey.core.database.PrivateZoneDao
import com.seonology.journey.core.location.LocationGuide
import com.seonology.journey.core.location.LocationShare
import com.seonology.journey.core.location.RealtimeAlerts
import com.seonology.journey.core.location.Tracker
import com.seonology.journey.core.media.LegacyTheme
import com.seonology.journey.core.media.LegacyUploadMigrator
import com.seonology.journey.core.media.UploadChannel
import com.seonology.journey.core.media.UploadQueue
import com.seonology.journey.core.media.convert.ConvertQueue
import com.seonology.journey.core.network.ApiJson
import com.seonology.journey.core.notify.Notifier
import com.seonology.journey.core.notify.PushRegistrar
import com.seonology.journey.core.sync.PlacesAvailability
import com.seonology.journey.core.sync.RealtimeTripClient
import com.seonology.journey.core.sync.SyncSocket
import com.seonology.journey.core.sync.SyncWorker
import com.seonology.journey.feature.ledger.receipt.ReceiptModulesWorker
import com.seonology.journey.feature.ledger.receipt.ReceiptQueueController
import com.seonology.journey.feature.places.history.VisitBatchStarter
import com.seonology.journey.feature.settings.SyncStatus
import com.seonology.journey.feature.settings.TripTrash
import com.seonology.journey.feature.trips.TripSelection
import dagger.hilt.android.qualifiers.ApplicationContext
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.collectLatest
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.drop
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.launch
import javax.inject.Inject
import javax.inject.Singleton

/** 화면과 상관없이 앱이 켜져 있는 동안 실행하는 일. [JourneyApplication]이 한 번 시작한다. */
@Singleton
class AppRuntime @Inject constructor(
    @param:ApplicationContext private val context: Context,
    private val scope: AppScope,
    private val auth: AuthManager,
    private val notifier: Notifier,
    private val migrator: LegacyUploadMigrator,
    private val theme: LegacyTheme,
    private val uploads: UploadQueue,
    private val convert: ConvertQueue,
    private val receipts: ReceiptQueueController,
    private val push: PushRegistrar,
    private val socket: SyncSocket,
    private val realtime: RealtimeTripClient,
    private val alerts: RealtimeAlerts,
    private val status: SyncStatus,
    private val trash: TripTrash,
    private val guide: LocationGuide,
    private val share: LocationShare,
    private val tracker: Tracker,
    private val selection: TripSelection,
    private val places: PlacesAvailability,
    private val visits: VisitBatchStarter,
    private val zones: PrivateZoneDao,
) {
    private val visible = MutableStateFlow(false)

    fun start() {
        createChannels()
        receipts.start()
        run("uploads") {
            // 1.15.1의 대기열을 옮긴 뒤에 전송을 시작한다.
            attempt("migrate") { migrator.migrate() }
            auth.status.collectLatest { now ->
                if (now != AuthStatus.SignedIn) return@collectLatest
                attempt("resume") { uploads.resume() }
                attempt("convert") { convert.watch() }
                attempt("receipts") { receipts.resume() }
                attempt("visits") { visits.resume() }
                attempt("modules") { ReceiptModulesWorker.schedule(context) }
                attempt("push") { push.registerCurrent() }
            }
        }
        // 여행이 서버의 번호를 받거나 대기열의 조건이 바뀌면 기다리던 사진을 보낸다.
        run("uploads-watch") { uploads.watch() }
        run("theme") { theme.moveToSettings() }
        run("alerts") { alerts.run(realtime) }
        run("status") { status.watch() }
        run("trash") { trash.watch() }
        run("guide") {
            status.lastAt.drop(1).collect {
                attempt("guide") { guide.sync() }
                // 첫 동기화에서 기록 제외 구역을 받은 뒤에 이동 경로의 기록을 시작하고, 서버에 저장된 여행의 경로를 보낸다.
                attempt("track") { tracker.refresh(visible = visible.value) }
            }
        }
        // 기록 제외 구역을 바꾸면 그 안의 알림 구역을 바로 거둔다.
        run("zones") { zones.observeAll().distinctUntilChanged().drop(1).collect { attempt("zones") { guide.sync() } } }
        val live = combine(visible, auth.status) { shown, now -> shown && now == AuthStatus.SignedIn }.distinctUntilChanged()
        run("places") { live.collectLatest { if (it) attempt("places") { places.refresh() } } }
        run("live") {
            live.collect { live ->
                if (live) {
                    SyncWorker.request(context)
                    socket.start()
                    attempt("receipts") { receipts.resume() }
                } else {
                    socket.stop()
                }
            }
        }
        run("visible") {
            visible.collectLatest { shown ->
                if (!shown) return@collectLatest
                attempt("guide") { guide.sync() }
                attempt("share") { resumeSharing() }
                attempt("track") { tracker.refresh(visible = true) }
                attempt("convert") { convert.resume() }
            }
        }
    }

    /** 언어를 바꾸면 이름도 바뀌도록 화면을 만들 때마다 부른다. */
    fun createChannels() {
        UploadChannel.create(context)
        notifier.createChannels()
    }

    fun shown() {
        visible.value = true
    }

    fun hidden() {
        visible.value = false
    }

    /** 위치 공유를 켜 둔 채로 앱이 종료됐으면 이어서 시작한다. 그사이 여행의 공유가 꺼졌으면 스위치도 끈다. */
    private suspend fun resumeSharing() {
        if (!share.on.value) return
        val trip = selection.active.first() ?: return
        val live = runCatching { ApiJson.decodeFromString<Trip>(trip.payload).liveShareOn }.getOrDefault(false)
        if (live) share.resume(trip.id, liveShareOn = true) else share.stop()
    }

    private fun run(name: String, block: suspend () -> Unit) {
        scope.launch { attempt(name, block) }
    }

    /** 하나가 실패해도 앱과 나머지 일은 계속한다. */
    private suspend fun attempt(name: String, block: suspend () -> Unit) {
        try {
            block()
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            Log.w("JourneyApp", "앱 시작 작업 실패: $name", e)
        }
    }
}
