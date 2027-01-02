package com.seonology.journey.core.location

import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.util.Log
import com.google.android.gms.location.Geofence
import com.google.android.gms.location.GeofenceStatusCodes
import com.google.android.gms.location.GeofencingEvent
import com.seonology.journey.core.model.GeofenceKind
import com.seonology.journey.core.model.GeofenceTarget
import dagger.hilt.android.AndroidEntryPoint
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withTimeoutOrNull
import javax.inject.Inject

/** 지오펜스의 신호를 받았을 때 할 일 */
internal enum class FenceAction {
    /** 도착. 알림만 확인한다. */
    Enter,

    /** 머무름. 방문으로 기록하고 알림을 확인한다. */
    Dwell,

    /** 목록을 새로 받아 등록한다. */
    Refresh,

    /** 다음 확인 때 다시 등록한다. */
    Invalidate,
    Ignore,
    ;

    companion object {
        /** [error]는 오류가 없으면 null이다. 1.17.0이 등록한 지오펜스는 번호에 종류가 없어 무시한다. */
        fun of(error: Int?, transition: Int, ids: List<String>): FenceAction = when {
            error == GeofenceStatusCodes.GEOFENCE_NOT_AVAILABLE -> Refresh
            error != null -> Invalidate
            transition == Geofence.GEOFENCE_TRANSITION_EXIT -> if (ids.any { GeofenceTarget.kindOf(it) == GeofenceKind.MOVE }) Refresh else Ignore
            ids.none { GeofenceTarget.kindOf(it) != null } -> Ignore
            transition == Geofence.GEOFENCE_TRANSITION_ENTER -> Enter
            transition == Geofence.GEOFENCE_TRANSITION_DWELL -> Dwell
            else -> Ignore
        }
    }
}

/** 지오펜스의 도착, 머무름, 이탈 */
@AndroidEntryPoint
class GeofenceReceiver : BroadcastReceiver() {
    @Inject
    lateinit var alert: NearbyAlert

    @Inject
    lateinit var stays: StayRecorder

    @Inject
    lateinit var guide: LocationGuide

    @Inject
    lateinit var tracker: Tracker

    override fun onReceive(context: Context, intent: Intent) {
        val event = GeofencingEvent.fromIntent(intent) ?: return
        val error = if (event.hasError()) event.errorCode else null
        val ids = event.triggeringGeofences?.map { it.requestId }.orEmpty()
        if (error != null) {
            // 위치 서비스를 끄면 등록이 모두 사라진다.
            Log.w("JourneyLocation", "지오펜스 오류: $error")
            guide.invalidate()
        }
        val action = FenceAction.of(error, event.geofenceTransition, ids)
        if (action == FenceAction.Refresh) GeofenceRefreshWorker.request(context)
        if (error != null) return

        val point = event.triggeringLocation?.let { GeoPoint(it.latitude, it.longitude) }
        val pending = goAsync()
        CoroutineScope(Dispatchers.IO).launch {
            try {
                // 휴대폰에 저장된 자료만 읽는다. 서버의 응답을 기다리지 않는다.
                withTimeoutOrNull(LIMIT_MS) {
                    // 지오펜스의 신호를 받은 직후에는 앱이 화면에 없어도 이동 경로의 기록을 다시 시작할 수 있다.
                    attempt { tracker.refresh() }
                    if (action == FenceAction.Dwell) attempt { stays.stayed(ids, point) }
                    if (action == FenceAction.Dwell || action == FenceAction.Enter) attempt { alert.arrived(ids, point, dwelled = action == FenceAction.Dwell) }
                }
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
 * 휴대폰을 다시 켜거나 앱을 업데이트하거나 Play 서비스의 자료를 지웠을 때 지오펜스를 다시 등록한다. 기록하던 이동 경로도 이어서 기록한다.
 * 수신기의 제한 시간 안에 끝나지 않을 수 있어 작업에 맡긴다.
 */
class GeofenceBootReceiver : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent) {
        val lost = when (intent.action) {
            Intent.ACTION_BOOT_COMPLETED, Intent.ACTION_MY_PACKAGE_REPLACED -> true
            Intent.ACTION_PACKAGE_DATA_CLEARED -> intent.data?.schemeSpecificPart == PLAY_SERVICES
            else -> false
        }
        if (lost) GeofenceRefreshWorker.request(context)
        if (lost && intent.action != Intent.ACTION_PACKAGE_DATA_CLEARED) ServiceTrackLauncher.restore(context)
    }

    private companion object {
        const val PLAY_SERVICES = "com.google.android.gms"
    }
}
