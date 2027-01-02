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
import android.os.PersistableBundle
import androidx.annotation.RequiresApi
import androidx.core.app.NotificationCompat
import androidx.hilt.work.HiltWorker
import androidx.work.Constraints
import androidx.work.CoroutineWorker
import androidx.work.ExistingWorkPolicy
import androidx.work.NetworkType
import androidx.work.OneTimeWorkRequestBuilder
import androidx.work.WorkInfo
import androidx.work.WorkManager
import androidx.work.WorkerParameters
import androidx.work.workDataOf
import com.seonology.journey.core.database.UploadDao
import com.seonology.journey.core.database.UploadLane
import dagger.assisted.Assisted
import dagger.assisted.AssistedInject
import dagger.hilt.android.AndroidEntryPoint
import dagger.hilt.android.qualifiers.ApplicationContext
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.launch
import java.util.concurrent.TimeUnit
import javax.inject.Inject

/** 대기 중인 파일의 조건마다 전송 작업을 등록한다. 시험에서는 횟수를 세는 것으로 바꾼다. */
fun interface UploadStarter {
    suspend fun start()
}

/** 파일이 생겼을 때, 조건이 바뀌었을 때, 앱을 시작할 때 부른다. 여러 번 불러도 작업이 쌓이지 않는다. */
class UploadWorkStarter @Inject constructor(@param:ApplicationContext private val context: Context, private val dao: UploadDao) : UploadStarter {
    override suspend fun start() = dao.lanes().forEach { MediaUploadWorker.request(context, it) }
}

/** 대기열의 파일을 올린다. 화면을 닫아도 이어진다. */
@HiltWorker
class MediaUploadWorker @AssistedInject constructor(
    @Assisted context: Context,
    @Assisted parameters: WorkerParameters,
    private val runner: UploadRunner,
    private val starter: UploadStarter,
    private val dao: UploadDao,
) : CoroutineWorker(context, parameters) {
    override suspend fun doWork(): Result {
        when (inputData.getString(MODE)) {
            LANE -> runner.runLane(UploadLane(inputData.getBoolean(WIFI, false), inputData.getBoolean(CHARGING, false)))
            NOW -> {
                runner.run(inputData.getBoolean(METERED, false))
                starter.start()
            }
            else -> return Result.success().also { starter.start() } // 기다리던 시각이 됐다
        }
        val now = System.currentTimeMillis()
        dao.nextAttemptAt(now)?.let { retry(applicationContext, it - now) }
        return Result.success()
    }

    companion object {
        private const val MODE = "mode"
        private const val LANE = "lane"
        private const val NOW = "now"
        private const val WIFI = "wifi"
        private const val CHARGING = "charging"
        private const val METERED = "metered"
        private const val RETRY = "upload-retry"
        private const val TAG = "upload"

        private val waiting = setOf(WorkInfo.State.ENQUEUED, WorkInfo.State.BLOCKED)

        fun name(lane: UploadLane) = "upload-${lane.wifi}-${lane.charging}"

        /**
         * 조건마다 이름을 나눠, 와이파이를 기다리는 동영상이 사진 전송을 막지 않게 한다.
         * 같은 조건으로 기다리는 작업이 있으면 그 작업이 새 파일도 보내므로 더 등록하지 않는다.
         */
        suspend fun request(context: Context, lane: UploadLane) {
            val manager = WorkManager.getInstance(context)
            if (manager.getWorkInfosForUniqueWorkFlow(name(lane)).first().any { it.state in waiting }) return
            val constraints = Constraints.Builder()
                .setRequiredNetworkType(if (lane.wifi) NetworkType.UNMETERED else NetworkType.CONNECTED)
                .setRequiresCharging(lane.charging).setRequiresBatteryNotLow(true).build()
            manager.enqueueUniqueWork(
                name(lane), ExistingWorkPolicy.APPEND_OR_REPLACE,
                OneTimeWorkRequestBuilder<MediaUploadWorker>().setConstraints(constraints)
                    .setInputData(workDataOf(MODE to LANE, WIFI to lane.wifi, CHARGING to lane.charging)).addTag(TAG).build(),
            )
        }

        /** 「지금 올리기」를 시스템이 거절했거나 지원하지 않을 때. 10분이 지나면 멈추지만 남은 조각부터 이어진다. */
        fun now(context: Context, metered: Boolean) {
            val network = Constraints.Builder().setRequiredNetworkType(if (metered) NetworkType.CONNECTED else NetworkType.UNMETERED).build()
            WorkManager.getInstance(context).enqueueUniqueWork(
                "upload-now", ExistingWorkPolicy.REPLACE, // 연결의 조건이 바뀌었을 수 있다. 보내던 파일은 남은 조각부터 이어진다.
                OneTimeWorkRequestBuilder<MediaUploadWorker>().setConstraints(network).setInputData(workDataOf(MODE to NOW, METERED to metered)).addTag(TAG).build(),
            )
        }

        /**
         * 다시 보낼 시각까지 기다리는 작업을 따로 둔다. Result.retry()를 쓰면 그동안 새로 찍은 사진도 함께 기다린다.
         * 이 작업은 파일을 보내지 않고 조건별 작업만 등록하므로, 새 시각으로 바꿔 등록해도 전송이 끊기지 않는다.
         */
        private fun retry(context: Context, millis: Long) {
            WorkManager.getInstance(context).enqueueUniqueWork(
                RETRY, ExistingWorkPolicy.REPLACE,
                OneTimeWorkRequestBuilder<MediaUploadWorker>().setConstraints(online).setInitialDelay(millis, TimeUnit.MILLISECONDS).addTag(TAG).build(),
            )
        }

        private val online = Constraints.Builder().setRequiredNetworkType(NetworkType.CONNECTED).build()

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

/** 「지금 올리기」. 화면이 보일 때 시작하며 WorkManager의 10분 제한을 받지 않는다. 충전을 기다리지 않는다. */
object UploadNow {
    /** WorkManager는 100,000번부터 쓴다(`JourneyApplication`). */
    internal const val JOB_ID = 4_100
    internal const val METERED = "metered"

    /** [metered]가 false이면 와이파이처럼 요금이 들지 않는 연결에서만 보낸다. */
    fun start(context: Context, bytes: Long, metered: Boolean) {
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.UPSIDE_DOWN_CAKE) return MediaUploadWorker.now(context, metered)
        val network = NetworkRequest.Builder().addCapability(NetworkCapabilities.NET_CAPABILITY_INTERNET)
            .apply { if (!metered) addCapability(NetworkCapabilities.NET_CAPABILITY_NOT_METERED) }.build()
        val job = JobInfo.Builder(JOB_ID, ComponentName(context, UploadJobService::class.java)).setUserInitiated(true)
            .setRequiredNetwork(network).setEstimatedNetworkBytes(0, bytes)
            .setExtras(PersistableBundle().apply { putBoolean(METERED, metered) }).build()
        // 앱이 화면에 보이지 않으면 거절된다.
        val started = context.getSystemService(JobScheduler::class.java).schedule(job)
        if (started != JobScheduler.RESULT_SUCCESS) MediaUploadWorker.now(context, metered)
    }

    fun cancel(context: Context) = context.getSystemService(JobScheduler::class.java).cancel(JOB_ID)
}

@SuppressLint("SpecifyJobSchedulerIdRange")
@AndroidEntryPoint
@RequiresApi(Build.VERSION_CODES.UPSIDE_DOWN_CAKE)
class UploadJobService : JobService() {
    @Inject
    lateinit var runner: UploadRunner

    @Inject
    lateinit var starter: UploadStarter
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Default)
    private var running: Job? = null

    override fun onStartJob(params: JobParameters): Boolean {
        UploadChannel.create(this)
        show(params, 0, 0)
        running = scope.launch {
            runner.run(params.extras.getBoolean(UploadNow.METERED)) { item, sent -> show(params, sent, item.byteSize) }
            starter.start() // 보내지 못한 파일은 조건별 작업이 이어서 보낸다
            jobFinished(params, false)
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
