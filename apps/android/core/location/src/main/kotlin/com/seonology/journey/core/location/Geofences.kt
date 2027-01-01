package com.seonology.journey.core.location

import android.annotation.SuppressLint
import android.app.PendingIntent
import android.content.Context
import android.content.Intent
import com.google.android.gms.location.Geofence
import com.google.android.gms.location.GeofencingRequest
import com.google.android.gms.location.LocationServices
import com.seonology.journey.core.model.GeofenceKind
import com.seonology.journey.core.model.GeofenceTarget
import dagger.hilt.android.qualifiers.ApplicationContext
import java.util.concurrent.TimeUnit
import javax.inject.Inject

/** 휴대폰에 등록한 지오펜스 */
interface GeofenceRegistrar {
    /** 모두 지우고 [targets]만 등록한다. 위치 서비스가 꺼져 있는 등의 이유로 등록하지 못하면 false이다. */
    suspend fun replace(targets: List<GeofenceTarget>): Boolean
    suspend fun clear()
}

class PlayGeofenceRegistrar @Inject constructor(@ApplicationContext private val context: Context) : GeofenceRegistrar {
    private val client = LocationServices.getGeofencingClient(context)

    /** 시스템이 도착한 장소를 붙여 보내므로 바꿀 수 있는 PendingIntent여야 한다. */
    private val receiver: PendingIntent by lazy {
        PendingIntent.getBroadcast(
            context, 0, Intent(context, GeofenceReceiver::class.java), PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_MUTABLE,
        )
    }

    @SuppressLint("MissingPermission")
    override suspend fun replace(targets: List<GeofenceTarget>): Boolean {
        clear()
        if (targets.isEmpty()) return true
        val request = GeofencingRequest.Builder()
            .setInitialTrigger(GeofencingRequest.INITIAL_TRIGGER_ENTER or GeofencingRequest.INITIAL_TRIGGER_DWELL)
            .addGeofences(targets.map(::geofence))
            .build()
        return attempt {
            client.addGeofences(request, receiver).await()
            true
        } ?: false
    }

    override suspend fun clear() {
        attempt { client.removeGeofences(receiver).await() }
    }
}

/** 머무름을 감지하려면 머물 시간을 함께 정해야 한다. 이동 감지는 벗어날 때만 알린다. */
internal fun geofence(target: GeofenceTarget): Geofence = Geofence.Builder()
    .setRequestId(target.requestId)
    .setCircularRegion(target.lat, target.lng, target.radiusM.toFloat())
    .setExpirationDuration(TimeUnit.DAYS.toMillis(target.kind.keepDays))
    .setTransitionTypes(transitions(target))
    .apply { target.dwellMinutes?.let { setLoiteringDelay(TimeUnit.MINUTES.toMillis(it.toLong()).toInt()) } }
    .build()

internal fun transitions(target: GeofenceTarget): Int {
    if (target.kind == GeofenceKind.MOVE) return Geofence.GEOFENCE_TRANSITION_EXIT
    val enter = if (target.kind.onEnter) Geofence.GEOFENCE_TRANSITION_ENTER else 0
    val dwell = if (target.dwellMinutes != null) Geofence.GEOFENCE_TRANSITION_DWELL else 0
    return enter or dwell
}
