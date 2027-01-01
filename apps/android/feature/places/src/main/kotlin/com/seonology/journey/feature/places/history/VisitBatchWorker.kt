package com.seonology.journey.feature.places.history

import android.content.Context
import androidx.hilt.work.HiltWorker
import androidx.work.BackoffPolicy
import androidx.work.Constraints
import androidx.work.CoroutineWorker
import androidx.work.ExistingWorkPolicy
import androidx.work.NetworkType
import androidx.work.OneTimeWorkRequestBuilder
import androidx.work.WorkManager
import androidx.work.WorkerParameters
import dagger.Binds
import dagger.Module
import dagger.assisted.Assisted
import dagger.assisted.AssistedInject
import dagger.hilt.InstallIn
import dagger.hilt.android.qualifiers.ApplicationContext
import dagger.hilt.components.SingletonComponent
import java.util.concurrent.TimeUnit
import javax.inject.Inject

/** 방문 묶음의 전송을 예약한다. 시험에서는 횟수를 세는 것으로 바꾼다. */
interface VisitBatchStarter {
    /** 방금 저장한 묶음을 바로 보낸다. 다시 시도하려고 기다리던 작업도 지금 시작한다. */
    fun start()

    /** 앱을 열거나 다시 로그인했을 때 남은 묶음을 보낸다. 이미 예약된 작업은 그대로 둔다. */
    fun resume()

    /** 로그아웃할 때 예약한 전송을 취소한다. */
    fun cancel()
}

/** 방문 묶음을 보내는 작업. 화면과 앱을 닫아도 이어진다. 사진 파일은 열지 않는다. */
@HiltWorker
class VisitBatchWorker @AssistedInject constructor(
    @Assisted context: Context,
    @Assisted parameters: WorkerParameters,
    private val runner: VisitBatchRunner,
) : CoroutineWorker(context, parameters) {
    override suspend fun doWork(): Result = if (runner.run()) Result.success() else Result.retry()

    companion object {
        const val WORK = "visit-batch"
    }
}

class WorkManagerVisitBatchStarter @Inject constructor(@param:ApplicationContext private val context: Context) : VisitBatchStarter {
    /** 전송 중인 작업을 바꿔도 된다. 멈춘 묶음은 같은 키로 다시 보낸다. */
    override fun start() = enqueue(ExistingWorkPolicy.REPLACE)
    override fun resume() = enqueue(ExistingWorkPolicy.KEEP)

    override fun cancel() {
        WorkManager.getInstance(context).cancelUniqueWork(VisitBatchWorker.WORK)
    }

    private fun enqueue(policy: ExistingWorkPolicy) {
        val online = Constraints.Builder().setRequiredNetworkType(NetworkType.CONNECTED).build()
        val request = OneTimeWorkRequestBuilder<VisitBatchWorker>().setConstraints(online).setBackoffCriteria(BackoffPolicy.EXPONENTIAL, 30, TimeUnit.SECONDS).build()
        WorkManager.getInstance(context).enqueueUniqueWork(VisitBatchWorker.WORK, policy, request)
    }
}

@Module
@InstallIn(SingletonComponent::class)
internal abstract class HistoryModule {
    @Binds
    abstract fun starter(starter: WorkManagerVisitBatchStarter): VisitBatchStarter
}
