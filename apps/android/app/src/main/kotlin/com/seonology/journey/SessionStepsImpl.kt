package com.seonology.journey

import android.content.Context
import coil3.SingletonImageLoader
import com.seonology.journey.core.auth.SessionSteps
import com.seonology.journey.core.database.JourneyDatabase
import com.seonology.journey.core.location.LocationGuide
import com.seonology.journey.core.location.LocationShare
import com.seonology.journey.core.location.Tracker
import com.seonology.journey.core.media.UploadQueue
import com.seonology.journey.core.media.convert.ConvertQueue
import com.seonology.journey.core.notify.Notifier
import com.seonology.journey.core.notify.PushRegistrar
import com.seonology.journey.core.sync.RealtimeTripClient
import com.seonology.journey.core.sync.SyncEngine
import com.seonology.journey.core.sync.SyncSocket
import com.seonology.journey.feature.ledger.receipt.ReceiptQueueController
import com.seonology.journey.feature.media.download.OriginalDownloads
import com.seonology.journey.feature.media.player.PlaybackCache
import com.seonology.journey.feature.places.history.VisitBatchRunner
import com.seonology.journey.feature.places.history.VisitBatchStarter
import com.seonology.journey.feature.places.visited.AreaBoundaries
import com.seonology.journey.feature.settings.AccountStore
import com.seonology.journey.feature.settings.SyncStatus
import com.seonology.journey.feature.settings.TripTrash
import com.seonology.journey.feature.settings.UserPreferences
import com.seonology.journey.feature.trips.TripsLocalData
import dagger.hilt.android.qualifiers.ApplicationContext
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import javax.inject.Inject

/** 로그아웃할 때와 다른 사람이 로그인할 때 휴대폰에서 거두는 것 */
class SessionStepsImpl @Inject constructor(
    @param:ApplicationContext private val context: Context,
    private val share: LocationShare,
    private val socket: SyncSocket,
    private val realtime: RealtimeTripClient,
    private val guide: LocationGuide,
    private val push: PushRegistrar,
    private val notifier: Notifier,
    private val tracker: Tracker,
    private val uploads: UploadQueue,
    private val convert: ConvertQueue,
    private val downloads: OriginalDownloads,
    private val receipts: ReceiptQueueController,
    private val visits: VisitBatchStarter,
    private val visitRunner: VisitBatchRunner,
    private val areas: AreaBoundaries,
    private val lock: LedgerLockController,
    private val engine: SyncEngine,
    private val db: JourneyDatabase,
    private val trips: TripsLocalData,
    private val trash: TripTrash,
    private val preferences: UserPreferences,
    private val status: SyncStatus,
    private val account: AccountStore,
    private val playback: PlaybackCache,
) : SessionSteps {
    override suspend fun stopLocationShare() = share.stop()

    override suspend fun releaseRealtime() {
        socket.stop()
        realtime.shutdown()
    }

    override suspend fun clearLocationGuide() = guide.clear()

    override suspend fun unregisterPush() {
        push.unregister()
        notifier.cancelAll()
    }

    /** 전송과 동기화를 멈춘 뒤에 DB를 비운다. DB를 비우지 못해도 나머지는 지우고, 실패는 부른 쪽에 알린다. */
    override suspend fun clearData() {
        try {
            try {
                receipts.clearAll() // files/receipts와 영수증 대기열. 전송을 멈춘 뒤에 DB를 비운다
            } finally {
                try {
                    visits.cancel()
                    downloads.cancelAll()
                    convert.clear() // 만든 파일을 전송 대기열에 넣으므로 대기열보다 먼저 비운다
                } finally {
                    uploads.clear { engine.clear { visitRunner.clear { wipe() } } } // files/uploads와 올리기 설정도 지운다
                }
            }
        } finally {
            lock.lock()
            trips.clear() // files/vouchers와 저장된 지도도 지운다
            areas.clear() // files/areas. 파일 이름에서 다녀온 지역을 짐작할 수 있다
            trash.clear()
            preferences.forgetUnsent()
            status.clear()
            account.clear()
            try {
                playback.clearPlaybackCache()
            } finally {
                withContext(Dispatchers.IO) { SingletonImageLoader.get(context).apply { memoryCache?.clear() }.diskCache?.clear() }
            }
        }
    }

    /** 이동 경로는 DB를 비우기 바로 전에 닫는다. 그 뒤에 온 위치와 동기화 신호가 앞사람의 경로를 다시 저장하지 않는다. */
    private suspend fun wipe() = try {
        tracker.clear()
    } finally {
        db.wipe()
    }

    /**
     * 앞서 로그인한 사람과 다른 사람이 로그인할 때. 푸시 등록까지 거둬야 앞사람의 알림이 이 휴대폰으로 오지 않는다.
     * 자료를 지우지 못하면 예외를 던져 로그인을 멈춘다.
     */
    suspend fun clearForOtherPerson() {
        stopLocationShare()
        releaseRealtime()
        clearLocationGuide()
        unregisterPush()
        clearData()
    }
}
