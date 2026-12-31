package com.seonology.journey.core.location

import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.util.Log
import com.google.android.gms.location.Geofence
import com.google.android.gms.location.GeofencingEvent
import dagger.hilt.android.AndroidEntryPoint
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withTimeoutOrNull
import javax.inject.Inject

/** 지오펜스 도착 */
@AndroidEntryPoint
class GeofenceReceiver : BroadcastReceiver() {
    @Inject
    lateinit var alert: NearbyAlert

    @Inject
    lateinit var guide: LocationGuide

    override fun onReceive(context: Context, intent: Intent) {
        val event = GeofencingEvent.fromIntent(intent) ?: return
        if (event.hasError()) {
            // 위치 서비스를 끄면 등록이 모두 사라진다. 다시 켠 뒤의 확인 때 새로 등록하게 한다.
            Log.w("JourneyLocation", "지오펜스 오류: ${event.errorCode}")
            guide.invalidate()
            return
        }
        if (event.geofenceTransition != Geofence.GEOFENCE_TRANSITION_ENTER) return
        val ids = event.triggeringGeofences?.map { it.requestId }.orEmpty()
        val point = event.triggeringLocation?.let { GeoPoint(it.latitude, it.longitude) }
        val pending = goAsync()
        CoroutineScope(Dispatchers.IO).launch {
            try {
                withTimeoutOrNull(LIMIT_MS) { attempt { alert.arrived(ids, point) } }
            } finally {
                pending.finish()
            }
        }
    }

    private companion object {
        /** 수신기는 10초를 넘기면 시스템이 멈춘다. */
        const val LIMIT_MS = 9_000L
    }
}

/**
 * 휴대폰을 다시 켜거나 앱을 업데이트했을 때 지오펜스를 다시 등록한다.
 * 수신기의 제한 시간 안에 끝나지 않을 수 있어 작업에 맡긴다.
 */
class GeofenceBootReceiver : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent) {
        if (intent.action == Intent.ACTION_BOOT_COMPLETED || intent.action == Intent.ACTION_MY_PACKAGE_REPLACED) GeofenceRefreshWorker.request(context)
    }
}
