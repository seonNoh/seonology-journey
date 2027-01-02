package com.seonology.journey.core.location

import android.annotation.SuppressLint
import android.app.Notification
import android.app.Service
import android.content.Context
import android.content.Intent
import android.content.pm.ServiceInfo
import android.os.IBinder
import android.os.Looper
import androidx.core.app.NotificationCompat
import androidx.core.app.ServiceCompat
import androidx.core.content.ContextCompat
import androidx.core.content.edit
import com.google.android.gms.location.LocationCallback
import com.google.android.gms.location.LocationRequest
import com.google.android.gms.location.LocationResult
import com.google.android.gms.location.LocationServices
import com.google.android.gms.location.Priority
import com.seonology.journey.core.model.TrackPace
import com.seonology.journey.core.notify.Channels
import com.seonology.journey.core.notify.Notifier
import dagger.hilt.android.AndroidEntryPoint
import dagger.hilt.android.qualifiers.ApplicationContext
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.collectLatest
import kotlinx.coroutines.job
import kotlinx.coroutines.joinAll
import kotlinx.coroutines.launch
import kotlinx.coroutines.withTimeoutOrNull
import javax.inject.Inject
import com.seonology.journey.core.notify.R as NotifyR

/** 기록 서비스를 시작하고 멈춘다. 시험에서는 호출만 적는 것으로 바꾼다. */
interface TrackLauncher {
    /** [visible]은 앱이 화면에 보이는지이다. 시스템이 거절하면 false이다. */
    fun start(visible: Boolean): Boolean
    fun stop()

    /** 재부팅한 뒤에 기록을 이어야 하는지를 적어 둔다. */
    fun remember(on: Boolean)
}

class ServiceTrackLauncher @Inject constructor(@ApplicationContext private val context: Context) : TrackLauncher {
    override fun start(visible: Boolean): Boolean = launch(context, visible)

    override fun stop() {
        context.stopService(Intent(context, TrackService::class.java))
    }

    override fun remember(on: Boolean) = prefs(context).edit { putBoolean(KEY_ON, on) }

    companion object {
        private const val KEY_ON = "on"
        private fun prefs(context: Context) = context.getSharedPreferences("journey_track_service", Context.MODE_PRIVATE)

        /**
         * 재부팅이나 앱 업데이트 방송을 받은 수신기가 바로 부른다. 작업에 맡기면 백그라운드 시작이 허용되는 시간이 지난다.
         * 그사이 여행이 끝났으면 서비스가 확인하고 바로 멈춘다.
         */
        internal fun restore(context: Context, access: LocationAccess = AndroidLocationAccess(context)): Boolean =
            prefs(context).getBoolean(KEY_ON, false) && access.fine && access.background && launch(context, visible = false)

        private fun launch(context: Context, visible: Boolean): Boolean = try {
            val intent = Intent(context, TrackService::class.java)
            // startForegroundService로 시작하면, 시스템이 위치 서비스를 거절했을 때 앱이 강제로 종료된다. 화면에 보일 때는 쓰지 않는다.
            if (visible) context.startService(intent) else ContextCompat.startForegroundService(context, intent)
            true
        } catch (_: IllegalStateException) {
            false // 백그라운드에서 시작할 수 없는 때이다. 앱을 열거나 다음 신호를 받으면 시작한다.
        } catch (_: SecurityException) {
            false
        }
    }
}

/** 여행 중에 이동 경로를 기록한다. 기록할지와 멈출지는 [Tracker.plan]을 따른다. */
@AndroidEntryPoint
class TrackService : Service() {
    @Inject
    lateinit var tracker: Tracker

    @Inject
    lateinit var access: LocationAccess

    @Inject
    lateinit var notifier: Notifier

    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Main.immediate)

    /** 받은 위치를 저장하는 일. 멈추기 전에 모두 끝나기를 기다린다. */
    private val saving = CoroutineScope(scope.coroutineContext + SupervisorJob(scope.coroutineContext.job))
    private val client by lazy { LocationServices.getFusedLocationProviderClient(this) }
    private var plan: TrackPlan? = null
    private var watch: Job? = null
    private var lastStart = 0

    private val callback = object : LocationCallback() {
        override fun onLocationResult(result: LocationResult) {
            val trip = plan?.tripId ?: return
            val fixes = result.locations.map { TrackFix(it.time, it.latitude, it.longitude, if (it.hasAccuracy()) it.accuracy else null) }
            saving.launch { attempt { tracker.received(trip, fixes) } }
        }
    }

    override fun onBind(intent: Intent?): IBinder? = null

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        lastStart = startId
        if (!foreground()) {
            stopSelf()
            return START_NOT_STICKY
        }
        if (watch == null) watch = scope.launch { watch() }
        // 항상 허용이 아니면 앱이 화면에 없을 때 다시 시작할 수 없다. 앱을 열면 이어진다.
        return if (access.background) START_STICKY else START_NOT_STICKY
    }

    private suspend fun watch() {
        attempt { tracker.update(visible = false, launch = false) }
        scope.launch { tracker.inputs.collect { attempt { tracker.update(visible = false, launch = false) } } }
        tracker.plan.collectLatest { next -> if (next == null || !request(next)) finish() }
    }

    /** 위치를 받기 시작한다. 여행이나 간격이 바뀌면 새 조건으로 다시 요청한다. */
    @SuppressLint("MissingPermission") // Tracker.plan은 권한이 있을 때만 값이 있다
    private suspend fun request(next: TrackPlan): Boolean {
        if (plan == next) return true
        plan?.let { flush() }
        plan = next
        return try {
            client.requestLocationUpdates(trackRequest(next.pace), callback, Looper.getMainLooper())
            tracker.started(next.tripId)
            true
        } catch (_: SecurityException) {
            false
        }
    }

    /** 묶어 둔 위치까지 저장하고 멈춘다. */
    private suspend fun finish() {
        if (plan != null) flush()
        client.removeLocationUpdates(callback)
        plan = null
        attempt { tracker.stopped() }
        ServiceCompat.stopForeground(this, ServiceCompat.STOP_FOREGROUND_REMOVE)
        stopSelf(lastStart) // 그사이 다시 시작했으면 멈추지 않는다
    }

    private suspend fun flush() {
        withTimeoutOrNull(FLUSH_MS) {
            attempt { client.flushLocations().await() }
            delay(DELIVERY_MS) // 위치는 메인 스레드의 메시지로 따로 온다
        }
        saving.coroutineContext.job.children.toList().joinAll()
    }

    /** 권한을 거뒀거나 앱이 화면에서 사라진 뒤에 시작하면 시스템이 거절한다. */
    private fun foreground(): Boolean = try {
        ServiceCompat.startForeground(this, NOTIFICATION_ID, notification(), ServiceInfo.FOREGROUND_SERVICE_TYPE_LOCATION)
        true
    } catch (_: SecurityException) {
        false
    } catch (_: IllegalStateException) {
        false
    }

    private fun notification(): Notification = NotificationCompat.Builder(this, Channels.SHARING)
        .setSmallIcon(NotifyR.drawable.ic_stat_journey)
        .setContentTitle(getString(R.string.track_recording_title))
        .setContentText(getString(R.string.track_recording_text))
        .setContentIntent(notifier.openApp())
        .setOngoing(true)
        .build()

    override fun onDestroy() {
        client.removeLocationUpdates(callback)
        scope.cancel()
        plan = null
        tracker.destroyed()
        super.onDestroy()
    }

    internal companion object {
        /** 4100은 위치 공유가 쓴다. 알림 채널은 둘 다 `sharing`이다. */
        const val NOTIFICATION_ID = 4101
        private const val FLUSH_MS = 3_000L
        private const val DELIVERY_MS = 300L
    }
}

/** 요청하기 전의 위치는 받지 않는다. 기록을 켜기 전에 있던 곳이 남지 않는다. */
internal fun trackRequest(pace: TrackPace): LocationRequest = LocationRequest.Builder(Priority.PRIORITY_HIGH_ACCURACY, pace.intervalMs)
    .setMinUpdateIntervalMillis(pace.intervalMs) // 기본값은 간격의 절반이다
    .setMinUpdateDistanceMeters(pace.minMoveM)
    .setMaxUpdateDelayMillis(TrackPace.BATCH_MS)
    .setMaxUpdateAgeMillis(0)
    .build()
