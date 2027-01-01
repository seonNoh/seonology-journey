package com.seonology.journey.feature.ledger.receipt

import android.content.Context
import androidx.hilt.work.HiltWorker
import androidx.work.Constraints
import androidx.work.CoroutineWorker
import androidx.work.ExistingWorkPolicy
import androidx.work.NetworkType
import androidx.work.OneTimeWorkRequestBuilder
import androidx.work.OutOfQuotaPolicy
import androidx.work.WorkManager
import androidx.work.WorkerParameters
import androidx.work.await
import androidx.work.workDataOf
import dagger.assisted.Assisted
import dagger.assisted.AssistedInject
import dagger.hilt.android.qualifiers.ApplicationContext
import java.util.concurrent.TimeUnit
import javax.inject.Inject

/** 전송을 시작한다. 시험에서는 횟수를 세는 것으로 바꾼다. */
interface ReceiptUploadStarter {
    /** [delayMillis] 뒤에 시작한다. 예약이 저장된 뒤에 끝나므로 이어서 화면을 닫거나 앱을 꺼도 된다. */
    suspend fun start(delayMillis: Long = 0)

    fun cancel()
}

/**
 * 영수증을 보내는 작업. 화면과 앱을 닫아도 이어진다.
 *
 * `docs/06.md`에는 사진 원본과 같은 `upload-false-false`로 적혀 있으나 이름을 나눴다. 같은 이름의 작업은 차례로 실행되므로,
 * 여행 사진 수백 장을 올리는 동안 영수증이 기다리게 된다. 촬영 뒤 12초 안에 결과를 보여 주려면 기다리지 않아야 한다.
 */
@HiltWorker
class ReceiptUploadWorker @AssistedInject constructor(
    @Assisted context: Context,
    @Assisted parameters: WorkerParameters,
    private val runner: ReceiptUploadRunner,
    private val settler: ReceiptSettler,
    private val starter: ReceiptUploadStarter,
) : CoroutineWorker(context, parameters) {
    override suspend fun doWork(): Result {
        if (inputData.getBoolean(WAKE, false)) {
            starter.start()
        } else {
            settler.settle()
            runner.run()?.let { starter.start(it.coerceAtLeast(1)) }
        }
        return Result.success()
    }

    companion object {
        const val WORK = "receipt-upload"

        /** 기다렸다가 [WORK]를 시작하기만 하는 작업. 예약을 바꿔도 전송 중인 [WORK]는 멈추지 않는다. */
        const val WAKE_WORK = "receipt-upload-wake"
        internal const val TAG = "receipt-upload"
        internal const val WAKE = "wake"
    }
}

class WorkManagerReceiptStarter @Inject constructor(@param:ApplicationContext private val context: Context) : ReceiptUploadStarter {
    private val online = Constraints.Builder().setRequiredNetworkType(NetworkType.CONNECTED).build()

    override suspend fun start(delayMillis: Long) {
        val request = OneTimeWorkRequestBuilder<ReceiptUploadWorker>().setConstraints(online).addTag(ReceiptUploadWorker.TAG)
        val manager = WorkManager.getInstance(context)
        if (delayMillis <= 0) {
            request.setExpedited(OutOfQuotaPolicy.RUN_AS_NON_EXPEDITED_WORK_REQUEST)
            manager.enqueueUniqueWork(ReceiptUploadWorker.WORK, ExistingWorkPolicy.APPEND_OR_REPLACE, request.build()).await()
        } else {
            request.setInitialDelay(delayMillis, TimeUnit.MILLISECONDS).setInputData(workDataOf(ReceiptUploadWorker.WAKE to true))
            manager.enqueueUniqueWork(ReceiptUploadWorker.WAKE_WORK, ExistingWorkPolicy.REPLACE, request.build()).await()
        }
    }

    override fun cancel() {
        WorkManager.getInstance(context).cancelAllWorkByTag(ReceiptUploadWorker.TAG)
    }
}
