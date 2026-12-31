package com.seonology.journey.core.location

import android.annotation.SuppressLint
import android.app.Notification
import android.app.Service
import android.content.Context
import android.content.Intent
import android.content.pm.ServiceInfo
import android.os.BatteryManager
import android.os.IBinder
import android.os.Looper
import androidx.core.app.NotificationCompat
import androidx.core.app.ServiceCompat
import androidx.core.content.edit
import com.google.android.gms.location.LocationCallback
import com.google.android.gms.location.LocationRequest
import com.google.android.gms.location.LocationResult
import com.google.android.gms.location.LocationServices
import com.google.android.gms.location.Priority
import com.seonology.journey.api.model.LocationPresenceData
import com.seonology.journey.api.model.Trip
import com.seonology.journey.core.database.TripDao
import com.seonology.journey.core.database.TripRow
import com.seonology.journey.core.network.ApiJson
import com.seonology.journey.core.notify.Channels
import com.seonology.journey.core.notify.Notifier
import com.seonology.journey.core.sync.RealtimeTripClient
import dagger.hilt.android.AndroidEntryPoint
import dagger.hilt.android.qualifiers.ApplicationContext
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.launch
import java.time.Instant
import javax.inject.Inject
import javax.inject.Singleton
import com.seonology.journey.core.notify.R as NotifyR

/** 이 휴대폰에서 위치 공유를 켰는지. 저장소 이름과 키는 1.15.1과 같다. */
@Singleton
class ShareSettings @Inject constructor(@ApplicationContext context: Context) {
    private val prefs = context.getSharedPreferences("journey_share", Context.MODE_PRIVATE)
    private val _on = MutableStateFlow(prefs.getBoolean(KEY_ON, false))
    val on: StateFlow<Boolean> = _on.asStateFlow()

    internal fun set(value: Boolean) {
        prefs.edit { putBoolean(KEY_ON, value) }
        _on.value = value
    }

    private companion object {
        const val KEY_ON = "on"
    }
}

/** 여행의 두 사람 위치 공유가 켜져 있는지. 받지 못한 여행은 꺼진 것으로 본다. */
internal val TripRow.liveShareOn: Boolean get() = runCatching { ApiJson.decodeFromString<Trip>(payload).liveShareOn }.getOrDefault(false)

/** 위치 공유를 켜고 끈다. 화면, 로그아웃, 여행 전환이 모두 여기를 쓴다. */
@Singleton
class LocationShare @Inject constructor(
    @ApplicationContext private val context: Context,
    private val settings: ShareSettings,
    private val access: LocationAccess,
) {
    /** 이 휴대폰에서 켠 상태. 스위치에 표시한다. */
    val on: StateFlow<Boolean> get() = settings.on

    private var trip: String? = null

    /**
     * 앱이 화면에 보일 때만 부른다. 위치 권한이 없거나 여행의 [liveShareOn]이 꺼져 있으면 켜지 않고 false를 돌려준다.
     */
    @Synchronized
    fun start(tripId: String, liveShareOn: Boolean): Boolean {
        if (!access.fine || !liveShareOn) return false
        try {
            // startForegroundService로 시작하면, 시스템이 위치 서비스를 거절했을 때 앱이 강제로 종료된다.
            context.startService(LocationShareService.intent(context, tripId))
        } catch (_: IllegalStateException) {
            return false // 앱이 화면에 보이지 않음
        }
        trip = tripId
        settings.set(true)
        return true
    }

    /** 앱을 다시 열었을 때, 앞서 켜 둔 공유를 이어서 시작한다. */
    fun resume(tripId: String, liveShareOn: Boolean): Boolean = settings.on.value && start(tripId, liveShareOn)

    /** 보고 있는 여행이 바뀌면 부른다. 다른 여행으로 위치가 가지 않도록 끈다. */
    @Synchronized
    fun onTripSelected(tripId: String?) {
        if (trip != null && trip != tripId) stop()
    }

    @Synchronized
    fun stop() {
        trip = null
        settings.set(false)
        context.stopService(Intent(context, LocationShareService::class.java))
    }
}

/** [batteryPct]는 0~100일 때만 넣는다. 배터리 정보를 주지 않는 기기는 음수를 돌려준다. */
internal fun presence(lat: Double, lng: Double, accuracyM: Float, timeMs: Long, batteryPct: Int?) = LocationPresenceData(
    lat = lat,
    lng = lng,
    accuracyM = accuracyM.toDouble(),
    recordedAt = Instant.ofEpochMilli(timeMs).toString(), // OffsetDateTime은 초가 0이면 초를 빼고 써서 서버가 읽지 못한다
    batteryPct = batteryPct?.takeIf { it in 0..100 },
)

/**
 * 공유를 켠 동안 30초마다 위치를 보낸다. 여행의 연결이 열려 있고 정확도가 100m 이하일 때만 나가며(`RealtimeTripClient.sendLocation`),
 * 이동 기록은 휴대폰에도 남기지 않는다.
 */
@AndroidEntryPoint
class LocationShareService : Service() {
    @Inject
    lateinit var trips: TripDao

    @Inject
    lateinit var realtime: RealtimeTripClient

    @Inject
    lateinit var share: LocationShare

    @Inject
    lateinit var notifier: Notifier

    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Main.immediate)
    private val client by lazy { LocationServices.getFusedLocationProviderClient(this) }
    private var tripId: String? = null
    private var liveShareOn = false
    private var watch: Job? = null

    private val callback = object : LocationCallback() {
        override fun onLocationResult(result: LocationResult) {
            val location = result.lastLocation ?: return
            val trip = tripId ?: return
            realtime.sendLocation(trip, liveShareOn, presence(location.latitude, location.longitude, location.accuracy, location.time, battery()))
        }
    }

    override fun onBind(intent: Intent?): IBinder? = null

    @SuppressLint("MissingPermission")
    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        val trip = intent?.getStringExtra(EXTRA_TRIP)
        if (trip == null || !foreground()) {
            share.stop()
            stopSelf()
            return START_NOT_STICKY
        }
        if (tripId != trip) {
            tripId = trip
            liveShareOn = false
            realtime.acquire(HOLDER, trip)
            watch(trip)
        }
        client.removeLocationUpdates(callback)
        client.requestLocationUpdates(LocationRequest.Builder(Priority.PRIORITY_HIGH_ACCURACY, INTERVAL_MS).build(), callback, Looper.getMainLooper())
        return START_NOT_STICKY // 위치 서비스는 앱이 화면에 없을 때 다시 시작할 수 없다. 앱을 열면 이어진다.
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
        .setContentTitle(getString(R.string.sharing_title))
        .setContentText(getString(R.string.sharing_text))
        .setContentIntent(notifier.openApp())
        .setOngoing(true)
        .build()

    /** 여행의 위치 공유가 꺼지거나 여행이 지워지면, 화면이 없어도 스스로 멈춘다. */
    private fun watch(trip: String) {
        watch?.cancel()
        watch = scope.launch {
            trips.observe(trip).collect { row ->
                liveShareOn = row?.liveShareOn == true
                if (!liveShareOn) share.stop()
            }
        }
    }

    private fun battery(): Int = getSystemService(BatteryManager::class.java).getIntProperty(BatteryManager.BATTERY_PROPERTY_CAPACITY)

    override fun onDestroy() {
        client.removeLocationUpdates(callback)
        scope.cancel()
        if (tripId != null) realtime.release(HOLDER)
        tripId = null
        super.onDestroy()
    }

    companion object {
        private const val NOTIFICATION_ID = 4100
        private const val INTERVAL_MS = 30_000L
        private const val HOLDER = "share-service"
        internal const val EXTRA_TRIP = "tripId"

        internal fun intent(context: Context, tripId: String): Intent = Intent(context, LocationShareService::class.java).putExtra(EXTRA_TRIP, tripId)
    }
}
