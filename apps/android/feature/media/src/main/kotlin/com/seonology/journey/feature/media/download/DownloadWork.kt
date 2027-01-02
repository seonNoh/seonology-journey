package com.seonology.journey.feature.media.download

import android.annotation.SuppressLint
import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.content.Context
import android.content.pm.ServiceInfo
import androidx.core.app.NotificationCompat
import androidx.hilt.work.HiltWorker
import androidx.work.BackoffPolicy
import androidx.work.Constraints
import androidx.work.CoroutineWorker
import androidx.work.Data
import androidx.work.ExistingWorkPolicy
import androidx.work.ForegroundInfo
import androidx.work.NetworkType
import androidx.work.OneTimeWorkRequestBuilder
import androidx.work.WorkInfo
import androidx.work.WorkManager
import androidx.work.WorkerParameters
import androidx.work.workDataOf
import com.seonology.journey.feature.media.R
import dagger.Binds
import dagger.Module
import dagger.assisted.Assisted
import dagger.assisted.AssistedInject
import dagger.hilt.InstallIn
import dagger.hilt.android.qualifiers.ApplicationContext
import dagger.hilt.components.SingletonComponent
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.map
import java.io.File
import java.util.concurrent.TimeUnit
import javax.inject.Inject

/** 내려받기의 상태 */
internal sealed interface DownloadStatus {
    /** [retrying]이면 연결이 끊겨 멈췄고, 연결되면 이어서 받는다. */
    data class Waiting(val retrying: Boolean) : DownloadStatus
    data class Running(val files: Int, val totalFiles: Int, val bytes: Long, val totalBytes: Long) : DownloadStatus
    data class Finished(val result: DownloadResult) : DownloadStatus
    data object Canceled : DownloadStatus
}

/** 내려받기를 시작하고 지켜본다. 화면과 앱을 닫아도 이어지고, 다시 시작하면 이미 받은 파일을 건너뛴다. */
class OriginalDownloads @Inject constructor(@param:ApplicationContext private val context: Context) {
    private val work get() = WorkManager.getInstance(context)

    fun start(target: DownloadTarget) {
        val online = Constraints.Builder().setRequiredNetworkType(NetworkType.CONNECTED).build()
        val request = OneTimeWorkRequestBuilder<OriginalDownloadWorker>().setConstraints(online).setInputData(DownloadInput.write(context, target))
            .setBackoffCriteria(BackoffPolicy.EXPONENTIAL, 30, TimeUnit.SECONDS).addTag(TAG).build()
        work.enqueueUniqueWork(name(target), ExistingWorkPolicy.KEEP, request)
    }

    fun cancel(target: DownloadTarget) {
        work.cancelUniqueWork(name(target))
    }

    /** 로그아웃할 때 부른다. 갤러리에 이미 저장한 파일은 남는다. */
    fun cancelAll() {
        work.cancelAllWorkByTag(TAG)
        DownloadInput.clear(context)
    }

    /** 시작한 적이 없으면 null이다. */
    internal fun observe(target: DownloadTarget): Flow<DownloadStatus?> = work.getWorkInfosForUniqueWorkFlow(name(target)).map { it.lastOrNull()?.status() }

    private fun name(target: DownloadTarget) = "$TAG-${target.key}"

    private companion object {
        const val TAG = "original-download"
    }
}

/** 작업에 넘기는 값. 고른 사진의 번호는 작업에 넣을 수 있는 10KB를 넘을 수 있어 파일에 적는다. */
internal object DownloadInput {
    private const val TRIP = "trip"
    private const val ALBUM = "album"
    private const val PHOTOS = "photos"

    fun write(context: Context, target: DownloadTarget): Data = when (target) {
        is DownloadTarget.Trip -> workDataOf(TRIP to target.id)
        is DownloadTarget.Album -> workDataOf(ALBUM to target.id)
        is DownloadTarget.Photos -> {
            dir(context).mkdirs()
            File(dir(context), target.key).writeText(target.ids.joinToString("\n"))
            workDataOf(PHOTOS to target.key)
        }
    }

    /** 로그아웃해서 파일을 지웠으면 null이다. */
    fun read(context: Context, data: Data): DownloadTarget? =
        data.getString(TRIP)?.let(DownloadTarget::Trip) ?: data.getString(ALBUM)?.let(DownloadTarget::Album)
            ?: data.getString(PHOTOS)?.let { File(dir(context), it) }?.takeIf { it.isFile }?.let { DownloadTarget.Photos(it.readLines().filter(String::isNotBlank)) }

    fun forget(context: Context, target: DownloadTarget) {
        if (target is DownloadTarget.Photos) File(dir(context), target.key).delete()
    }

    fun clear(context: Context) = dir(context).listFiles().orEmpty().forEach { it.delete() }

    private fun dir(context: Context) = File(context.noBackupFilesDir, "downloads")
}

@HiltWorker
internal class OriginalDownloadWorker @AssistedInject constructor(
    @Assisted context: Context,
    @Assisted parameters: WorkerParameters,
    private val planner: DownloadPlanner,
    private val downloader: OriginalDownloader,
) : CoroutineWorker(context, parameters) {
    override suspend fun doWork(): Result {
        val target = DownloadInput.read(applicationContext, inputData) ?: return Result.failure()
        val plan = planner.plan(target)
        enterForeground()
        var shown = -1
        val result = downloader.run(plan.files) { progress ->
            setProgress(DownloadData.progress(progress, plan))
            val percent = percent(progress.bytes, plan.bytes)
            if (percent != shown) {
                shown = percent
                show(percent)
            }
        }
        if (result.stop == DownloadStop.CONNECTION && runAttemptCount < MAX_RETRIES) return Result.retry()
        DownloadInput.forget(applicationContext, target)
        return Result.success(DownloadData.result(result.copy(missing = result.missing + plan.pending + plan.skipped)))
    }

    /** `dataSync`는 `:core:media`의 매니페스트에 있다. 다시 시도할 때 앱이 화면에 보이지 않으면 거절된다. 그때는 일반 작업으로 받고, 10분이 지나면 시스템이 멈췄다가 이어서 실행한다. */
    @SuppressLint("SpecifyForegroundServiceType") // lint는 이 모듈의 매니페스트만 본다
    private suspend fun enterForeground() {
        try {
            val channel = NotificationChannel(CHANNEL, applicationContext.getString(R.string.download_channel), NotificationManager.IMPORTANCE_LOW)
            applicationContext.getSystemService(NotificationManager::class.java).createNotificationChannel(channel)
            setForeground(ForegroundInfo(notificationId, notification(0), ServiceInfo.FOREGROUND_SERVICE_TYPE_DATA_SYNC))
            foreground = true
        } catch (e: CancellationException) {
            throw e
        } catch (_: IllegalStateException) { // ForegroundServiceStartNotAllowedException
        } catch (_: SecurityException) {
        }
    }

    private var foreground = false

    /** 두 여행을 함께 받을 때 알림이 서로 지우지 않도록 번호를 나눈다. */
    private val notificationId = NOTIFICATION_ID + (id.hashCode() and 0xFF)

    private fun show(percent: Int) {
        if (foreground) applicationContext.getSystemService(NotificationManager::class.java).notify(notificationId, notification(percent))
    }

    private fun notification(percent: Int): Notification = NotificationCompat.Builder(applicationContext, CHANNEL)
        .setSmallIcon(android.R.drawable.stat_sys_download).setContentTitle(applicationContext.getString(R.string.download_running))
        .setOngoing(true).setOnlyAlertOnce(true).setProgress(100, percent, false)
        .addAction(0, applicationContext.getString(R.string.download_stop), WorkManager.getInstance(applicationContext).createCancelPendingIntent(id)).build()

    private companion object {
        const val CHANNEL = "download"
        const val NOTIFICATION_ID = 4_300
        const val MAX_RETRIES = 5
    }
}

internal fun percent(part: Long, whole: Long): Int = if (whole <= 0) 0 else (part * 100 / whole).coerceIn(0, 100).toInt()

/** 작업과 화면이 주고받는 값 */
internal object DownloadData {
    private const val FILES = "files"
    private const val TOTAL_FILES = "total_files"
    private const val BYTES = "bytes"
    private const val TOTAL_BYTES = "total_bytes"
    private const val SAVED = "saved"
    private const val EXISTING = "existing"
    private const val MISSING = "missing"
    private const val FAILED = "failed"
    private const val STOP = "stop"

    fun progress(progress: DownloadProgress, plan: DownloadPlan) =
        workDataOf(FILES to progress.files, TOTAL_FILES to plan.files.size, BYTES to progress.bytes, TOTAL_BYTES to plan.bytes)

    fun running(data: Data) =
        DownloadStatus.Running(data.getInt(FILES, 0), data.getInt(TOTAL_FILES, 0), data.getLong(BYTES, 0), data.getLong(TOTAL_BYTES, 0))

    fun result(result: DownloadResult) = workDataOf(
        SAVED to result.saved, EXISTING to result.existing, MISSING to result.missing, FAILED to result.failed, STOP to result.stop?.name,
    )

    fun result(data: Data) = DownloadResult(
        data.getInt(SAVED, 0), data.getInt(EXISTING, 0), data.getInt(MISSING, 0), data.getInt(FAILED, 0),
        data.getString(STOP)?.let { name -> DownloadStop.entries.find { it.name == name } },
    )
}

private fun WorkInfo.status(): DownloadStatus = when (state) {
    WorkInfo.State.RUNNING -> DownloadData.running(progress)
    WorkInfo.State.SUCCEEDED, WorkInfo.State.FAILED -> DownloadStatus.Finished(DownloadData.result(outputData))
    WorkInfo.State.CANCELLED -> DownloadStatus.Canceled
    WorkInfo.State.ENQUEUED, WorkInfo.State.BLOCKED -> DownloadStatus.Waiting(retrying = runAttemptCount > 0)
}

@Module
@InstallIn(SingletonComponent::class)
internal abstract class DownloadModule {
    @Binds
    abstract fun store(store: MediaStoreOriginals): OriginalStore
}
