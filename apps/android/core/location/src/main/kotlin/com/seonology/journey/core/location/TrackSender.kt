package com.seonology.journey.core.location

import android.content.Context
import androidx.hilt.work.HiltWorker
import androidx.work.BackoffPolicy
import androidx.work.Constraints
import androidx.work.CoroutineWorker
import androidx.work.ExistingPeriodicWorkPolicy
import androidx.work.ExistingWorkPolicy
import androidx.work.NetworkType
import androidx.work.OneTimeWorkRequestBuilder
import androidx.work.PeriodicWorkRequestBuilder
import androidx.work.WorkInfo
import androidx.work.WorkManager
import androidx.work.WorkerParameters
import com.seonology.journey.core.database.TrackBatchDao
import com.seonology.journey.core.database.TrackBatchRow
import com.seonology.journey.core.database.TripDao
import com.seonology.journey.core.network.ApiJson
import com.seonology.journey.core.network.MediaApi
import com.seonology.journey.core.sync.SyncTrigger
import dagger.assisted.Assisted
import dagger.assisted.AssistedInject
import dagger.hilt.android.qualifiers.ApplicationContext
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.serialization.json.jsonObject
import java.io.IOException
import java.util.concurrent.TimeUnit
import javax.inject.Inject
import javax.inject.Singleton

/**
 * `track_batch`의 묶음을 차례로 보낸다. 다시 보낼 때도 저장한 본문과 키를 그대로 쓰므로,
 * 응답을 받지 못한 묶음을 다시 보내도 경로가 두 번 생기지 않는다.
 */
@Singleton
class TrackSender @Inject constructor(
    private val batches: TrackBatchDao,
    private val trips: TripDao,
    private val api: MediaApi,
    private val sync: SyncTrigger,
) {
    private val lock = Mutex()

    /** 보낼 수 있는 묶음을 모두 보낸다. 나중에 다시 실행해야 하면 false이다. */
    suspend fun run(): Boolean = lock.withLock {
        while (true) {
            val row = batches.next(System.currentTimeMillis()) ?: break
            when (send(row)) {
                Sent.DONE -> {
                    batches.delete(row.id)
                    sync.request()
                }

                Sent.TRIP_GONE -> batches.deleteTrip(row.tripId)
                Sent.REJECTED -> batches.save(row.copy(state = TrackBatchRow.FAILED, attempts = row.attempts + 1))
                Sent.LATER -> {
                    batches.save(row.copy(attempts = row.attempts + 1))
                    return false
                }

                Sent.SIGNED_OUT -> return true // 다시 로그인하면 `Tracker.refresh`가 이어서 보낸다
            }
        }
        batches.observeCounts().first().waiting == 0 // 남아 있으면 아직 서버에 없는 여행의 경로이다
    }

    /** 진행 중인 전송이 끝날 때까지 기다린다. 로그아웃할 때 예약을 취소한 뒤에 부른다. */
    suspend fun await() = lock.withLock {}

    /** [LATER]는 잠시 뒤에 같은 내용을 다시 보내고, [REJECTED]는 다시 보내도 결과가 같다. */
    private enum class Sent { DONE, LATER, REJECTED, TRIP_GONE, SIGNED_OUT }

    private suspend fun send(row: TrackBatchRow): Sent = try {
        val code = api.uploadTracks(row.tripId, ApiJson.parseToJsonElement(row.body).jsonObject, row.id).code()
        when {
            code in 200..299 -> Sent.DONE
            code == 401 -> Sent.SIGNED_OUT
            code == 404 && trips.find(row.tripId) == null -> Sent.TRIP_GONE
            // 409는 같은 키의 앞선 요청이 처리되는 중일 때 나온다.
            code in setOf(408, 409, 425, 429) -> Sent.LATER
            code in 400..499 -> Sent.REJECTED
            else -> Sent.LATER
        }
    } catch (e: CancellationException) {
        throw e
    } catch (_: IOException) {
        Sent.LATER
    }
}

/** 연결되면 끝난 구간을 선으로 바꿔 보낸다. 연결되기 전에는 위치를 그대로 두어 지도에 계속 표시한다. */
@HiltWorker
class TrackSendWorker @AssistedInject constructor(
    @Assisted context: Context,
    @Assisted parameters: WorkerParameters,
    private val tracker: Tracker,
    private val sender: TrackSender,
) : CoroutineWorker(context, parameters) {
    override suspend fun doWork(): Result {
        tracker.pack()
        return if (sender.run()) Result.success() else Result.retry()
    }
}

/** 기록하는 동안 15분마다 여행이 끝났는지 확인한다. 움직이지 않으면 위치가 오지 않아 서비스가 스스로 알 수 없다. */
@HiltWorker
class TrackCheckWorker @AssistedInject constructor(
    @Assisted context: Context,
    @Assisted parameters: WorkerParameters,
    private val tracker: Tracker,
) : CoroutineWorker(context, parameters) {
    override suspend fun doWork(): Result {
        attempt { tracker.refresh() }
        return Result.success()
    }
}

/** 이동 경로의 예약 작업. 시험에서는 횟수를 세는 것으로 바꾼다. */
interface TrackWork {
    suspend fun send()
    fun startChecks()
    fun stopChecks()

    /** 로그아웃할 때 모두 취소한다. */
    fun cancel()
}

class WorkManagerTrackWork @Inject constructor(@ApplicationContext private val context: Context) : TrackWork {
    private val manager get() = WorkManager.getInstance(context)

    /** 기다리는 작업이 있으면 그 작업이 새 구간도 보낸다. 실행 중이면 뒤에 이어 등록한다. */
    override suspend fun send() {
        if (manager.getWorkInfosForUniqueWorkFlow(SEND).first().any { it.state == WorkInfo.State.ENQUEUED || it.state == WorkInfo.State.BLOCKED }) return
        val online = Constraints.Builder().setRequiredNetworkType(NetworkType.CONNECTED).build()
        manager.enqueueUniqueWork(
            SEND, ExistingWorkPolicy.APPEND_OR_REPLACE,
            OneTimeWorkRequestBuilder<TrackSendWorker>().setConstraints(online).setBackoffCriteria(BackoffPolicy.EXPONENTIAL, 30, TimeUnit.SECONDS).build(),
        )
    }

    override fun startChecks() {
        manager.enqueueUniquePeriodicWork(CHECK, ExistingPeriodicWorkPolicy.KEEP, PeriodicWorkRequestBuilder<TrackCheckWorker>(15, TimeUnit.MINUTES).build())
    }

    override fun stopChecks() {
        manager.cancelUniqueWork(CHECK)
    }

    override fun cancel() {
        manager.cancelUniqueWork(SEND)
        stopChecks()
    }

    companion object {
        const val SEND = "track-send"
        const val CHECK = "track-check"
    }
}
