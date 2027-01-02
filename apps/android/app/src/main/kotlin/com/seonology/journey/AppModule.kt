package com.seonology.journey

import com.seonology.journey.core.auth.AuthConfig
import com.seonology.journey.core.auth.SessionSteps
import com.seonology.journey.core.database.ReceiptUploadDao
import com.seonology.journey.core.database.ReceiptUploadRow
import com.seonology.journey.core.database.TrackBatchDao
import com.seonology.journey.core.database.Transactor
import com.seonology.journey.core.database.VisitBatchDao
import com.seonology.journey.core.location.Tracker
import com.seonology.journey.core.media.UploadQueue
import com.seonology.journey.core.network.ApiBase
import com.seonology.journey.feature.ledger.receipt.ReceiptQueueController
import com.seonology.journey.feature.places.history.VisitBatchStarter
import com.seonology.journey.feature.settings.PendingUploads
import com.seonology.journey.feature.settings.SettingsConfig
import com.seonology.journey.feature.settings.UploadCounts
import dagger.Binds
import dagger.Module
import dagger.Provides
import dagger.hilt.InstallIn
import dagger.hilt.components.SingletonComponent
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.launch
import javax.inject.Inject
import javax.inject.Singleton

@Module
@InstallIn(SingletonComponent::class)
abstract class AppModule {
    @Binds
    abstract fun steps(steps: SessionStepsImpl): SessionSteps

    @Binds
    abstract fun uploads(uploads: QueuedUploads): PendingUploads

    companion object {
        @Provides
        fun base() = ApiBase(BuildConfig.API_BASE)

        @Provides
        fun auth() = AuthConfig(
            issuer = BuildConfig.OIDC_ISSUER,
            clientId = BuildConfig.OIDC_CLIENT_ID,
            redirectUri = BuildConfig.OIDC_REDIRECT_URI,
            certificateIdpHint = BuildConfig.CERT_IDP_HINT,
            allowHttp = BuildConfig.DEBUG,
        )

        @Provides
        fun settings() = SettingsConfig(BuildConfig.WEB_BASE)
    }
}

/** 화면을 닫아도 이어지는 일을 실행하는 범위. 앱의 프로세스와 수명이 같다. */
@Singleton
class AppScope @Inject constructor() : CoroutineScope by CoroutineScope(SupervisorJob() + Dispatchers.Default)

/** 로그아웃 화면이 묻는 사진, 영수증, 지난 방문, 이동 경로 대기열의 건수와 전송 */
class QueuedUploads @Inject constructor(
    private val queue: UploadQueue,
    private val receipts: ReceiptQueueController,
    private val rows: ReceiptUploadDao,
    private val transactor: Transactor,
    private val batches: VisitBatchDao,
    private val visits: VisitBatchStarter,
    private val tracks: TrackBatchDao,
    private val tracker: Tracker,
    private val scope: AppScope,
) : PendingUploads {
    override fun counts(): Flow<UploadCounts> =
        combine(queue.summary, receipts.counts, batches.observeCounts(), tracks.observeCounts()) { files, scans, history, lines ->
            UploadCounts(files.waiting, files.failed, scans.waiting, scans.failed, history.waiting, history.failed, lines.waiting, lines.failed)
        }

    override fun send() {
        scope.launch { queue.resume() }
        visits.start()
        scope.launch { tracker.refresh(visible = true) } // 로그아웃 화면에서 부르므로 앱이 보이는 상태이다
        scope.launch {
            // 촬영한 뒤 저장하지 않은 영수증은 10분 뒤에 보낸다. 로그아웃하려는 사람은 기다리지 않게 바로 보낸다.
            transactor.run {
                rows.observeAll().first().filter { it.state == ReceiptUploadRow.QUEUED && it.nextAttemptAt > 0 }.forEach { rows.save(it.copy(nextAttemptAt = 0)) }
            }
            receipts.resume()
        }
    }
}
