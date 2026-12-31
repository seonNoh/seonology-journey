package com.seonology.journey.core.media

import android.annotation.SuppressLint
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.job.JobInfo
import android.app.job.JobParameters
import android.app.job.JobScheduler
import android.app.job.JobService
import android.content.ComponentName
import android.content.Context
import android.net.NetworkCapabilities
import android.net.NetworkRequest
import android.os.Build
import androidx.annotation.RequiresApi
import androidx.core.app.NotificationCompat
import androidx.hilt.work.HiltWorker
import androidx.work.Constraints
import androidx.work.CoroutineWorker
import androidx.work.ExistingWorkPolicy
import androidx.work.NetworkType
import androidx.work.OneTimeWorkRequestBuilder
import androidx.work.WorkManager
import androidx.work.WorkerParameters
import androidx.work.workDataOf
import dagger.assisted.Assisted
import dagger.assisted.AssistedInject
import dagger.hilt.android.AndroidEntryPoint
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.launch
import java.util.concurrent.TimeUnit
import javax.inject.Inject

/** 올릴 파일이 생겼을 때 전송을 시작한다. 시험에서는 횟수를 세는 것으로 바꾼다. */
fun interface UploadStarter {
    fun start(bytes: Long)
}

/** 대기열의 파일을 올린다. 화면을 닫아도 이어진다. */
@HiltWorker
class MediaUploadWorker @AssistedInject constructor(
    @Assisted context: Context,
    @Assisted parameters: WorkerParameters,
    private val runner: UploadRunner,
) : CoroutineWorker(context, parameters) {
    override suspend fun doWork(): Result {
        if (!runner.run()) retry(applicationContext, inputData.getInt(ATTEMPT, 0) + 1)
        return Result.success()
    }

    companion object {
        private const val ATTEMPT = "attempt"
        private const val RETRY = "upload-retry"
        private const val TAG = "upload"

        /** 조건마다 이름을 나눠, 와이파이를 기다리는 동영상이 사진 전송을 막지 않게 한다. */
        fun request(context: Context, wifi: Boolean = false, charging: Boolean = false) {
            val constraints = Constraints.Builder()
                .setRequiredNetworkType(if (wifi) NetworkType.UNMETERED else NetworkType.CONNECTED)
                .setRequiresCharging(charging).setRequiresBatteryNotLow(true).build()
            WorkManager.getInstance(context).enqueueUniqueWork(
                "upload-$wifi-$charging", ExistingWorkPolicy.APPEND_OR_REPLACE,
                OneTimeWorkRequestBuilder<MediaUploadWorker>().setConstraints(constraints).addTag(TAG).build(),
            )
        }

        /** 다시 보낼 때까지 기다리는 작업을 따로 둔다. Result.retry()를 쓰면 그동안 새로 찍은 사진도 함께 기다린다. */
        private fun retry(context: Context, attempt: Int) {
            val seconds = (30L shl (attempt - 1).coerceAtMost(7)).coerceAtMost(3_600)
            val constraints = Constraints.Builder().setRequiredNetworkType(NetworkType.CONNECTED).setRequiresBatteryNotLow(true).build()
            WorkManager.getInstance(context).enqueueUniqueWork(
                RETRY, ExistingWorkPolicy.REPLACE,
                OneTimeWorkRequestBuilder<MediaUploadWorker>().setConstraints(constraints).setInitialDelay(seconds, TimeUnit.SECONDS)
                    .setInputData(workDataOf(ATTEMPT to attempt)).addTag(TAG).build(),
            )
        }

        /** 로그아웃할 때 예약한 전송을 모두 취소한다. */
        fun cancel(context: Context) {
            WorkManager.getInstance(context).cancelAllWorkByTag(TAG)
        }
    }
}

/** 전송 진행률을 표시하는 알림 채널 */
object UploadChannel {
    const val ID = "upload"

    /** 여러 번 불러도 된다. 사용자가 바꾼 소리와 중요도는 그대로이다. */
    fun create(context: Context) {
        val channel = NotificationChannel(ID, context.getString(R.string.upload_channel), NotificationManager.IMPORTANCE_LOW)
        context.getSystemService(NotificationManager::class.java).createNotificationChannel(channel)
    }
}

/** 「지금 올리기」. 화면이 보일 때 시작하며 WorkManager의 10분 제한을 받지 않는다. */
object UploadNow {
    /** WorkManager는 100,000번부터 쓴다(`JourneyApplication`). */
    private const val JOB_ID = 4_100

    fun start(context: Context, bytes: Long) {
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.UPSIDE_DOWN_CAKE) return MediaUploadWorker.request(context)
        val job = JobInfo.Builder(JOB_ID, ComponentName(context, UploadJobService::class.java)).setUserInitiated(true)
            .setRequiredNetwork(NetworkRequest.Builder().addCapability(NetworkCapabilities.NET_CAPABILITY_INTERNET).build())
            .setEstimatedNetworkBytes(0, bytes).build()
        // 앱이 화면에 보이지 않으면 거절된다.
        val started = context.getSystemService(JobScheduler::class.java).schedule(job)
        if (started != JobScheduler.RESULT_SUCCESS) MediaUploadWorker.request(context)
    }

    fun cancel(context: Context) = context.getSystemService(JobScheduler::class.java).cancel(JOB_ID)
}

@SuppressLint("SpecifyJobSchedulerIdRange")
@AndroidEntryPoint
@RequiresApi(Build.VERSION_CODES.UPSIDE_DOWN_CAKE)
class UploadJobService : JobService() {
    @Inject
    lateinit var runner: UploadRunner
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Default)
    private var running: Job? = null

    override fun onStartJob(params: JobParameters): Boolean {
        UploadChannel.create(this)
        show(params, 0, 0)
        running = scope.launch {
            val finished = runner.run { item, sent -> show(params, sent, item.byteSize) }
            jobFinished(params, !finished)
        }
        return true
    }

    override fun onStopJob(params: JobParameters): Boolean {
        running?.cancel()
        return true
    }

    private fun show(params: JobParameters, sent: Long, total: Long) {
        val notification = NotificationCompat.Builder(this, UploadChannel.ID).setSmallIcon(android.R.drawable.stat_sys_upload)
            .setContentTitle(getString(R.string.uploading)).setOngoing(true).setOnlyAlertOnce(true)
            .setProgress(1_000, if (total == 0L) 0 else (sent * 1_000 / total).toInt(), total == 0L).build()
        setNotification(params, NOTIFICATION_ID, notification, JOB_END_NOTIFICATION_POLICY_REMOVE)
    }

    private companion object {
        const val NOTIFICATION_ID = 41
    }
}
