package com.seonology.journey.core.location

import android.annotation.SuppressLint
import android.app.PendingIntent
import android.content.Context
import android.content.Intent
import com.google.android.gms.location.Geofence
import com.google.android.gms.location.GeofencingRequest
import com.google.android.gms.location.LocationServices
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
            .setInitialTrigger(GeofencingRequest.INITIAL_TRIGGER_ENTER)
            .addGeofences(
                targets.map {
                    Geofence.Builder()
                        .setRequestId(it.cardId)
                        .setCircularRegion(it.lat, it.lng, it.radiusM.toFloat())
                        .setExpirationDuration(EXPIRES_MS)
                        .setTransitionTypes(Geofence.GEOFENCE_TRANSITION_ENTER)
                        .build()
                },
            )
            .build()
        return attempt {
            client.addGeofences(request, receiver).await()
            true
        } ?: false
    }

    override suspend fun clear() {
        attempt { client.removeGeofences(receiver).await() }
    }

    private companion object {
        /** 날짜가 바뀌면 다시 등록한다. 그 확인이 늦어져도 비지 않도록 하루보다 길게 둔다. */
        val EXPIRES_MS = TimeUnit.DAYS.toMillis(2)
    }
}
