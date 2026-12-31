package com.seonology.journey.core.location

import android.Manifest
import android.annotation.SuppressLint
import android.content.Context
import android.content.pm.PackageManager
import androidx.core.content.ContextCompat
import com.google.android.gms.location.CurrentLocationRequest
import com.google.android.gms.location.LocationServices
import com.google.android.gms.location.Priority
import com.google.android.gms.tasks.Task
import com.seonology.journey.api.model.HereContext
import com.seonology.journey.core.network.JourneyApi
import dagger.hilt.android.qualifiers.ApplicationContext
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.suspendCancellableCoroutine
import kotlinx.coroutines.withTimeoutOrNull
import javax.inject.Inject
import kotlin.coroutines.resume
import kotlin.coroutines.resumeWithException

data class GeoPoint(val lat: Double, val lng: Double)

/** 위치 권한의 상태. 설정에서 언제든 바뀌므로 쓸 때마다 읽는다. */
interface LocationAccess {
    /** 앱을 보는 동안의 정확한 위치 */
    val fine: Boolean

    /** 항상 허용. 앱을 닫은 동안의 근처 알림에 필요하다. */
    val background: Boolean
}

class AndroidLocationAccess @Inject constructor(@ApplicationContext private val context: Context) : LocationAccess {
    override val fine: Boolean get() = granted(Manifest.permission.ACCESS_FINE_LOCATION)
    override val background: Boolean get() = granted(Manifest.permission.ACCESS_BACKGROUND_LOCATION)
    private fun granted(permission: String) = ContextCompat.checkSelfPermission(context, permission) == PackageManager.PERMISSION_GRANTED
}

/** 현재 위치 한 번. 권한이 없거나 찾지 못하면 null이다. */
fun interface CurrentLocation {
    suspend fun get(): GeoPoint?
}

class PlayCurrentLocation @Inject constructor(@ApplicationContext context: Context, private val access: LocationAccess) : CurrentLocation {
    private val client = LocationServices.getFusedLocationProviderClient(context)

    /** 비행기 모드처럼 네트워크 위치가 없을 때도 잡히도록 높은 정확도로 찾는다. 1분 안의 위치가 있으면 그대로 쓴다. */
    @SuppressLint("MissingPermission")
    override suspend fun get(): GeoPoint? {
        if (!access.fine) return null
        val request = CurrentLocationRequest.Builder().setPriority(Priority.PRIORITY_HIGH_ACCURACY)
            .setMaxUpdateAgeMillis(60_000).setDurationMillis(20_000).build()
        return attempt { client.getCurrentLocation(request, null).await() ?: client.lastLocation.await() }?.let { GeoPoint(it.latitude, it.longitude) }
    }
}

/** 서버의 현장 안내(`context/here`). 연결되지 않으면 null이고, 부른 쪽은 휴대폰의 자료를 쓴다. */
fun interface HereSource {
    suspend fun at(tripId: String, point: GeoPoint): HereContext?
}

class ApiHereSource @Inject constructor(private val api: JourneyApi) : HereSource {
    override suspend fun at(tripId: String, point: GeoPoint): HereContext? =
        withTimeoutOrNull(TIMEOUT_MS) { attempt { api.here(tripId, point.lat, point.lng) } }

    private companion object {
        /** 도착 알림을 받는 수신기는 10초 안에 끝나야 한다. */
        const val TIMEOUT_MS = 7_000L
    }
}

internal suspend fun <T> attempt(block: suspend () -> T): T? = try {
    block()
} catch (e: CancellationException) {
    throw e
} catch (_: Exception) {
    null
}

internal suspend fun <T> Task<T>.await(): T = suspendCancellableCoroutine { waiting ->
    addOnCompleteListener(Runnable::run) { task ->
        val error = task.exception
        when {
            error != null -> waiting.resumeWithException(error)
            task.isCanceled -> waiting.cancel()
            else -> waiting.resume(task.result)
        }
    }
}
