package com.seonology.journey.core.location

import android.content.Context
import androidx.hilt.work.HiltWorker
import androidx.work.Constraints
import androidx.work.CoroutineWorker
import androidx.work.Data
import androidx.work.ExistingPeriodicWorkPolicy
import androidx.work.ExistingWorkPolicy
import androidx.work.NetworkType
import androidx.work.OneTimeWorkRequestBuilder
import androidx.work.PeriodicWorkRequestBuilder
import androidx.work.WorkManager
import androidx.work.WorkerParameters
import dagger.assisted.Assisted
import dagger.assisted.AssistedInject
import dagger.hilt.android.qualifiers.ApplicationContext
import java.time.Duration
import java.time.ZonedDateTime
import java.util.concurrent.TimeUnit
import javax.inject.Inject

/**
 * 지오펜스를 새로 등록한다. 재부팅, 앱 업데이트, Play 서비스의 자료 삭제, 5km 이탈 뒤에 한 번, 그리고 하루에 한 번 실행한다.
 * 인터넷이 없어도 저장된 목록으로 등록하고, 연결되면 목록을 다시 받는다.
 */
@HiltWorker
class GeofenceRefreshWorker @AssistedInject constructor(
    @Assisted context: Context,
    @Assisted parameters: WorkerParameters,
    private val guide: LocationGuide,
) : CoroutineWorker(context, parameters) {
    /** 켜진 직후에는 위치 서비스가 준비되지 않았을 수 있어 30초, 1분, 2분 뒤에 다시 등록한다. 그 뒤는 15분이나 하루 간격의 확인이 맡는다. */
    override suspend fun doWork(): Result {
        val state = guide.sync(force = true)
        val waited = inputData.getBoolean(ONLINE, false)
        if (state == GuideState.Stored && !waited) whenOnline(applicationContext)
        val again = state == GuideState.Failed || state == GuideState.Stored && waited
        return if (again && runAttemptCount < RETRIES) Result.retry() else Result.success()
    }

    companion object {
        const val WORK = "geofence-refresh"
        internal const val WORK_ONLINE = "geofence-refresh-online"
        private const val ONLINE = "online"
        private const val RETRIES = 3

        fun request(context: Context) {
            WorkManager.getInstance(context)
                .enqueueUniqueWork(WORK, ExistingWorkPolicy.REPLACE, OneTimeWorkRequestBuilder<GeofenceRefreshWorker>().build())
        }

        private fun whenOnline(context: Context) {
            val work = OneTimeWorkRequestBuilder<GeofenceRefreshWorker>()
                .setConstraints(Constraints.Builder().setRequiredNetworkType(NetworkType.CONNECTED).build())
                .setInputData(Data.Builder().putBoolean(ONLINE, true).build())
                .build()
            WorkManager.getInstance(context).enqueueUniqueWork(WORK_ONLINE, ExistingWorkPolicy.REPLACE, work)
        }
    }
}

/** 근처 알림을 켠 동안 하루에 한 번 지오펜스를 다시 등록한다. Play 서비스의 자료 삭제처럼 알림을 받지 못한 초기화를 복구한다. */
interface DailyRefresh {
    fun start()
    fun stop()
}

class WorkDailyRefresh @Inject constructor(@ApplicationContext private val context: Context) : DailyRefresh {
    /** 날짜가 바뀐 직후인 0시 10분에 맞춘다. 오늘 일정이 그때 바뀐다. */
    override fun start() {
        val now = ZonedDateTime.now()
        val next = now.toLocalDate().plusDays(1).atTime(0, 10).atZone(now.zone)
        val work = PeriodicWorkRequestBuilder<GeofenceRefreshWorker>(1, TimeUnit.DAYS)
            .setInitialDelay(Duration.between(now, next).toMillis(), TimeUnit.MILLISECONDS).build()
        WorkManager.getInstance(context).enqueueUniquePeriodicWork(WORK, ExistingPeriodicWorkPolicy.KEEP, work)
    }

    override fun stop() {
        WorkManager.getInstance(context).cancelUniqueWork(WORK)
    }

    companion object {
        const val WORK = "geofence-daily"
    }
}

/** 15분마다 곧 출발할 일정을 확인하고, 날짜나 일정이 바뀌었으면 지오펜스도 다시 맞춘다. */
@HiltWorker
class DepartureWorker @AssistedInject constructor(
    @Assisted context: Context,
    @Assisted parameters: WorkerParameters,
    private val guide: LocationGuide,
    private val alert: DepartureAlert,
) : CoroutineWorker(context, parameters) {
    override suspend fun doWork(): Result {
        attempt { guide.sync() }
        attempt { alert.check() }
        return Result.success()
    }
}

/** 여행하는 동안의 15분 간격 확인 */
interface DepartureChecks {
    fun start()
    fun stop()
}

class WorkDepartureChecks @Inject constructor(@ApplicationContext private val context: Context) : DepartureChecks {
    /** 지하철처럼 연결이 없는 곳에서도 저장된 시각으로 알리도록 연결을 조건으로 두지 않는다. */
    override fun start() {
        val work = PeriodicWorkRequestBuilder<DepartureWorker>(15, TimeUnit.MINUTES).build()
        WorkManager.getInstance(context).enqueueUniquePeriodicWork(WORK, ExistingPeriodicWorkPolicy.KEEP, work)
    }

    override fun stop() {
        WorkManager.getInstance(context).cancelUniqueWork(WORK)
    }

    companion object {
        /** 1.15.1의 작업 `journey-departure`는 클래스가 없어져 첫 실행에서 취소한다. 함께 취소되지 않도록 이름이 다르다. */
        const val WORK = "departure-check"
    }
}
