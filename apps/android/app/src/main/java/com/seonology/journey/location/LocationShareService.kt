package com.seonology.journey.location

import android.annotation.SuppressLint
import android.content.Context
import android.content.Intent
import android.content.pm.ServiceInfo
import android.os.BatteryManager
import android.os.Build
import android.os.Looper
import androidx.core.app.NotificationCompat
import androidx.core.app.ServiceCompat
import androidx.core.content.ContextCompat
import androidx.lifecycle.LifecycleService
import com.google.android.gms.location.LocationCallback
import com.google.android.gms.location.LocationRequest
import com.google.android.gms.location.LocationResult
import com.google.android.gms.location.LocationServices
import com.google.android.gms.location.Priority
import com.seonology.journey.JourneyApplication
import com.seonology.journey.R
import com.seonology.journey.api.model.LocationPresenceData
import com.seonology.journey.notify.Notifier
import java.time.Instant
import java.time.ZoneOffset

/**
 * 2인 실시간 위치 공유(설계서 6.5·7.2).
 * 여정의 live_share_on 과 기기 토글이 모두 켜진 동안 30초마다 좌표를 WebSocket 으로 보낸다.
 * 정확도 100m 를 넘는 좌표는 보내지 않고, 이동 이력은 기기에도 남기지 않는다.
 */
class LocationShareService : LifecycleService() {
    private val fused by lazy { LocationServices.getFusedLocationProviderClient(this) }
    private var tripId: String? = null

    private val callback = object : LocationCallback() {
        override fun onLocationResult(result: LocationResult) {
            val location = result.lastLocation ?: return
            val container = (application as JourneyApplication).container
            container.realtime.sendLocation(
                LocationPresenceData(
                    lat = location.latitude,
                    lng = location.longitude,
                    accuracyM = location.accuracy.toDouble(),
                    batteryPct = batteryPct(),
                    recordedAt = Instant.ofEpochMilli(location.time).atOffset(ZoneOffset.UTC).toString(),
                ),
            )
        }
    }

    @SuppressLint("MissingPermission")
    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        super.onStartCommand(intent, flags, startId)
        val trip = intent?.getStringExtra(EXTRA_TRIP_ID)
        if (trip == null || !LocationPermissions.hasFine(this)) {
            stopSelf()
            return START_NOT_STICKY
        }
        val notification = NotificationCompat.Builder(this, Notifier.CHANNEL_SHARING)
            .setSmallIcon(R.drawable.ic_stat_journey)
            .setContentTitle("위치 공유 중")
            .setContentText("상대에게 현재 위치를 보내고 있습니다")
            .setContentIntent(Notifier.openAppIntent(this))
            .setOngoing(true)
            .build()
        ServiceCompat.startForeground(
            this,
            NOTIFICATION_ID,
            notification,
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) ServiceInfo.FOREGROUND_SERVICE_TYPE_LOCATION else 0,
        )
        val container = (application as JourneyApplication).container
        if (tripId != trip) {
            tripId?.let { container.realtime.release(HOLDER) }
            tripId = trip
            container.realtime.acquire(HOLDER, trip)
        }
        fused.removeLocationUpdates(callback)
        fused.requestLocationUpdates(
            LocationRequest.Builder(Priority.PRIORITY_HIGH_ACCURACY, INTERVAL_MS).build(),
            callback,
            Looper.getMainLooper(),
        )
        return START_STICKY
    }

    override fun onDestroy() {
        fused.removeLocationUpdates(callback)
        (application as JourneyApplication).container.realtime.release(HOLDER)
        super.onDestroy()
    }

    private fun batteryPct(): Int =
        (getSystemService(BATTERY_SERVICE) as BatteryManager)
            .getIntProperty(BatteryManager.BATTERY_PROPERTY_CAPACITY)
            .coerceIn(0, 100)

    companion object {
        private const val NOTIFICATION_ID = 4100
        private const val INTERVAL_MS = 30_000L
        private const val HOLDER = "share-service"
        private const val EXTRA_TRIP_ID = "tripId"

        fun start(context: Context, tripId: String) {
            ContextCompat.startForegroundService(
                context,
                Intent(context, LocationShareService::class.java).putExtra(EXTRA_TRIP_ID, tripId),
            )
        }

        fun stop(context: Context) {
            context.stopService(Intent(context, LocationShareService::class.java))
        }
    }
}
