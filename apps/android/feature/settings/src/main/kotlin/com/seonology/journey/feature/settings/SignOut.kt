package com.seonology.journey.feature.settings

import com.seonology.journey.core.auth.SessionTerminator
import com.seonology.journey.core.database.OutboxDao
import com.seonology.journey.core.sync.SyncEngine
import com.seonology.journey.core.sync.SyncOutcome
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.withContext
import javax.inject.Inject

/** 올리기 대기열의 건수. [failed], [failedReceipts], [failedVisits], [failedTracks]는 다시 시도하지 않는 것이다. */
data class UploadCounts(
    val waiting: Int = 0,
    val failed: Int = 0,
    val receipts: Int = 0,
    val failedReceipts: Int = 0,
    val visits: Int = 0,
    val failedVisits: Int = 0,
    val tracks: Int = 0,
    val failedTracks: Int = 0,
)

/** 올릴 사진, 동영상, 영수증, 지난 방문, 이동 경로. `:app`이 `:core:media`, `:core:location`, `:feature:ledger`, `:feature:places`의 대기열로 구현한다. */
interface PendingUploads {
    fun counts(): Flow<UploadCounts>

    /** 기다리는 파일, 영수증, 지난 방문, 이동 경로를 지금 올리기 시작한다. */
    fun send()
}

/** 로그아웃하면 사라지는 것. [blocked], [failedUploads], [failedReceipts], [failedVisits], [failedTracks]는 사람이 확인하기 전에는 보낼 수 없다. */
data class Unsent(
    val changes: Int = 0,
    val uploads: Int = 0,
    val blocked: Int = 0,
    val failedUploads: Int = 0,
    val receipts: Int = 0,
    val failedReceipts: Int = 0,
    /** 사진에서 찾아 보내는 지난 방문 */
    val visits: Int = 0,
    val failedVisits: Int = 0,
    /** 이동 경로의 전송 묶음 */
    val tracks: Int = 0,
    val failedTracks: Int = 0,
) {
    val sendable: Int get() = changes + uploads + receipts + visits + tracks
    val stuck: Int get() = blocked + failedUploads + failedReceipts + failedVisits + failedTracks
    val allChanges: Int get() = changes + blocked
    val allUploads: Int get() = uploads + failedUploads
    val allReceipts: Int get() = receipts + failedReceipts
    val allVisits: Int get() = visits + failedVisits
    val allTracks: Int get() = tracks + failedTracks
    val isEmpty: Boolean get() = sendable + stuck == 0
}

enum class SendProblem { Offline, LoginExpired, Blocked }

class SignOut internal constructor(
    private val outbox: OutboxDao,
    private val uploads: PendingUploads,
    private val sync: suspend () -> SyncOutcome,
    private val terminate: suspend () -> Unit,
) {
    @Inject
    constructor(
        outbox: OutboxDao,
        uploads: PendingUploads,
        engine: SyncEngine,
        terminator: SessionTerminator,
        preferences: UserPreferences,
        trash: TripTrash,
        status: SyncStatus,
        account: AccountStore,
    ) : this(
        outbox, uploads, engine::run,
        {
            terminator.signOut()
            preferences.forgetUnsent()
            trash.clear()
            status.clear()
            account.clear()
        },
    )

    fun unsent(): Flow<Unsent> = combine(outbox.observeWaiting(), outbox.observeProblems(), uploads.counts()) { waiting, problems, files ->
        Unsent(
            waiting, files.waiting, problems.size, files.failed, files.receipts, files.failedReceipts, files.visits, files.failedVisits, files.tracks, files.failedTracks,
        )
    }

    /**
     * 남은 변경, 사진, 영수증, 지난 방문, 이동 경로를 보낸다. 모두 보냈으면 null, 남았으면 그 이유이다.
     * 사진은 와이파이나 충전을 기다릴 수 있어 오래 걸릴 수 있다. 부른 코루틴을 취소하면 기다리기만 그만두고 전송은 이어진다.
     */
    suspend fun send(): SendProblem? {
        uploads.send()
        when (sync()) {
            SyncOutcome.SignedOut -> return SendProblem.LoginExpired
            is SyncOutcome.RetryIn -> if (unsent().first().sendable > 0) return SendProblem.Offline
            SyncOutcome.Done -> Unit
        }
        val left = unsent().first { it.sendable == 0 }
        return if (left.isEmpty) null else SendProblem.Blocked
    }

    /** 로그인이 풀리면 이 화면이 사라진다. 자료를 지우는 도중에 멈추지 않도록 끝까지 실행한다. */
    suspend fun finish() = withContext(NonCancellable) { terminate() }
}
