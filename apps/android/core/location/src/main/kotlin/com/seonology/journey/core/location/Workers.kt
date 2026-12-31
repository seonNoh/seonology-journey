package com.seonology.journey.core.location

import android.content.Context
import androidx.hilt.work.HiltWorker
import androidx.work.CoroutineWorker
import androidx.work.ExistingPeriodicWorkPolicy
import androidx.work.ExistingWorkPolicy
import androidx.work.OneTimeWorkRequestBuilder
import androidx.work.PeriodicWorkRequestBuilder
import androidx.work.WorkManager
import androidx.work.WorkerParameters
import dagger.assisted.Assisted
import dagger.assisted.AssistedInject
import dagger.hilt.android.qualifiers.ApplicationContext
import java.util.concurrent.TimeUnit
import javax.inject.Inject

/** 시스템이 지운 지오펜스를 Room의 여행, 날짜, 일정으로 다시 등록한다. 인터넷이 없어도 된다. */
@HiltWorker
class GeofenceRefreshWorker @AssistedInject constructor(
    @Assisted context: Context,
    @Assisted parameters: WorkerParameters,
    private val guide: LocationGuide,
) : CoroutineWorker(context, parameters) {
    /** 켜진 직후에는 위치 서비스가 준비되지 않았을 수 있어 30초, 1분, 2분 뒤에 다시 등록한다. 그 뒤는 15분 간격 확인이 맡는다. */
    override suspend fun doWork(): Result =
        if (guide.sync(force = true) == GuideState.Failed && runAttemptCount < RETRIES) Result.retry() else Result.success()

    companion object {
        const val WORK = "geofence-refresh"
        private const val RETRIES = 3

        fun request(context: Context) {
            WorkManager.getInstance(context)
                .enqueueUniqueWork(WORK, ExistingWorkPolicy.REPLACE, OneTimeWorkRequestBuilder<GeofenceRefreshWorker>().build())
        }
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
