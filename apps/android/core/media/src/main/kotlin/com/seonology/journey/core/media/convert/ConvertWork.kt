package com.seonology.journey.core.media.convert

import android.app.Notification
import android.content.Context
import android.content.pm.ServiceInfo
import android.os.Build
import android.util.Log
import androidx.core.app.NotificationCompat
import androidx.hilt.work.HiltWorker
import androidx.work.Constraints
import androidx.work.CoroutineWorker
import androidx.work.ExistingPeriodicWorkPolicy
import androidx.work.ExistingWorkPolicy
import androidx.work.ForegroundInfo
import androidx.work.NetworkType
import androidx.work.OneTimeWorkRequestBuilder
import androidx.work.PeriodicWorkRequestBuilder
import androidx.work.WorkManager
import androidx.work.WorkerParameters
import androidx.work.workDataOf
import com.seonology.journey.core.media.R
import com.seonology.journey.core.media.UploadChannel
import dagger.assisted.Assisted
import dagger.assisted.AssistedInject
import dagger.hilt.android.qualifiers.ApplicationContext
import kotlinx.coroutines.CancellationException
import retrofit2.HttpException
import java.io.IOException
import java.util.concurrent.TimeUnit
import javax.inject.Inject
import javax.inject.Singleton

/** `:app`이 로그인, 로그아웃, 화면 표시에 맞춰 부른다. 이 휴대폰의 원본은 [ConvertPreparer]가 등록한다. */
@Singleton
class ConvertQueue @Inject constructor(
    @param:ApplicationContext private val context: Context,
    private val store: ConvertStore,
    private val runner: ConvertRunner,
) {
    /** 로그인한 뒤에 한 번 부른다. 웹에서 올린 동영상을 와이파이에서 충전하는 동안 변환한다. */
    fun watch() = ConvertWorker.watch(context)

    /** 앱이 화면에 보일 때 부른다. 백그라운드에서 두 번 중단된 변환도 이어서 한다. */
    fun resume() {
        if (store.all(ConvertKind.LOCAL).isNotEmpty()) ConvertWorker.local(context)
        if (store.all(ConvertKind.WEB).any { it.canRun(foreground = true) && !it.canRun(foreground = false) }) ConvertWorker.web(context)
    }

    /** 로그아웃할 때 DB를 비우기 전에 부른다. */
    suspend fun clear() {
        ConvertWorker.cancel(context)
        runner.clear()
    }
}

/** 포그라운드 서비스로 변환한다. 시작할 수 없으면 일반 작업으로 변환하며, 그때는 10분 안에 끝나지 않으면 중단된다. */
@HiltWorker
class ConvertWorker @AssistedInject constructor(
    @Assisted context: Context,
    @Assisted parameters: WorkerParameters,
    private val runner: ConvertRunner,
) : CoroutineWorker(context, parameters) {
    override suspend fun doWork(): Result {
        if (inputData.getBoolean(WEB, false)) {
            try {
                runner.web(::enterForeground)
            } catch (e: HttpException) {
                Log.w("ConvertWorker", "변환할 동영상을 확인하지 못함: ${e.code()}") // 다음 차례에 다시 확인한다
            } catch (e: IOException) {
                Log.w("ConvertWorker", "변환할 동영상을 확인하지 못함: ${e.javaClass.simpleName}")
            }
        } else if (!runner.local(::enterForeground)) {
            retry(applicationContext)
        }
        return Result.success()
    }

    /** 앱이 화면에 보이지 않거나 하루의 제한 시간을 다 썼으면 거절된다. */
    private suspend fun enterForeground(): Boolean = try {
        UploadChannel.create(applicationContext)
        setForeground(ForegroundInfo(NOTIFICATION_ID, notification(), serviceType()))
        true
    } catch (e: CancellationException) {
        throw e
    } catch (_: IllegalStateException) { // ForegroundServiceStartNotAllowedException
        false
    } catch (_: SecurityException) {
        false
    }

    private fun notification(): Notification = NotificationCompat.Builder(applicationContext, UploadChannel.ID)
        .setSmallIcon(android.R.drawable.stat_sys_upload).setContentTitle(applicationContext.getString(R.string.converting_video))
        .setOngoing(true).setOnlyAlertOnce(true).setProgress(0, 0, true).build()

    companion object {
        private const val TAG = "convert"
        private const val WEB = "web"
        private const val NOTIFICATION_ID = 42
        private const val RETRY_MINUTES = 30L
        private const val WEB_HOURS = 6L

        /** 안드로이드 15부터는 미디어 변환용 종류가 따로 있다. */
        internal fun serviceType(): Int =
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.VANILLA_ICE_CREAM) ServiceInfo.FOREGROUND_SERVICE_TYPE_MEDIA_PROCESSING
            else ServiceInfo.FOREGROUND_SERVICE_TYPE_DATA_SYNC

        fun local(context: Context) {
            WorkManager.getInstance(context).enqueueUniqueWork(
                "convert-local", ExistingWorkPolicy.APPEND_OR_REPLACE,
                OneTimeWorkRequestBuilder<ConvertWorker>().setConstraints(batteryNotLow).addTag(TAG).build(),
            )
        }

        /** 기다리는 동안 새로 등록한 파일을 막지 않도록 이름을 나눈다. */
        private fun retry(context: Context) {
            WorkManager.getInstance(context).enqueueUniqueWork(
                "convert-retry", ExistingWorkPolicy.REPLACE,
                OneTimeWorkRequestBuilder<ConvertWorker>().setConstraints(batteryNotLow)
                    .setInitialDelay(RETRY_MINUTES, TimeUnit.MINUTES).addTag(TAG).build(),
            )
        }

        fun web(context: Context) {
            WorkManager.getInstance(context).enqueueUniqueWork(
                "convert-web-now", ExistingWorkPolicy.KEEP,
                OneTimeWorkRequestBuilder<ConvertWorker>().setConstraints(wifiAndCharging).setInputData(workDataOf(WEB to true)).addTag(TAG).build(),
            )
        }

        fun watch(context: Context) {
            WorkManager.getInstance(context).enqueueUniquePeriodicWork(
                "convert-web", ExistingPeriodicWorkPolicy.KEEP,
                PeriodicWorkRequestBuilder<ConvertWorker>(WEB_HOURS, TimeUnit.HOURS).setConstraints(wifiAndCharging)
                    .setInputData(workDataOf(WEB to true)).addTag(TAG).build(),
            )
        }

        fun cancel(context: Context) {
            WorkManager.getInstance(context).cancelAllWorkByTag(TAG)
        }

        private val batteryNotLow = Constraints.Builder().setRequiresBatteryNotLow(true).build()
        private val wifiAndCharging = Constraints.Builder().setRequiredNetworkType(NetworkType.UNMETERED).setRequiresCharging(true).build()
    }
}
