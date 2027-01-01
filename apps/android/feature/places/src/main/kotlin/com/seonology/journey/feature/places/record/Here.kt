package com.seonology.journey.feature.places.record

import android.Manifest
import android.annotation.SuppressLint
import android.content.Context
import android.content.pm.PackageManager
import android.location.Location
import android.location.LocationManager
import android.os.CancellationSignal
import android.os.SystemClock
import com.seonology.journey.api.model.Coordinates
import kotlinx.coroutines.suspendCancellableCoroutine
import kotlinx.coroutines.withTimeoutOrNull
import java.util.concurrent.TimeUnit
import kotlin.coroutines.resume

/**
 * 장소 기록을 열었을 때의 현재 위치. 권한이 없거나 찾지 못하면 null이고, 권한을 새로 요청하지 않는다.
 * 검색에는 `coarse`로 줄여 보낸다. 직접 등록하는 핀은 사람이 「지금 위치」를 눌렀을 때만 이 값을 쓴다.
 */
@SuppressLint("MissingPermission") // 아래에서 확인한다
internal suspend fun Context.here(): Coordinates? {
    val allowed = listOf(Manifest.permission.ACCESS_FINE_LOCATION, Manifest.permission.ACCESS_COARSE_LOCATION).any { checkSelfPermission(it) == PackageManager.PERMISSION_GRANTED }
    if (!allowed) return null
    val manager = getSystemService(LocationManager::class.java) ?: return null
    val providers = manager.getProviders(true)
    val last = providers.mapNotNull { runCatching { manager.getLastKnownLocation(it) }.getOrNull() }.maxByOrNull { it.elapsedRealtimeNanos }
    if (last != null && SystemClock.elapsedRealtimeNanos() - last.elapsedRealtimeNanos < TimeUnit.MINUTES.toNanos(FRESH_MINUTES)) return last.coordinates()
    val provider = listOf(LocationManager.FUSED_PROVIDER, LocationManager.NETWORK_PROVIDER, LocationManager.GPS_PROVIDER).firstOrNull { it in providers } ?: return null
    return withTimeoutOrNull(TimeUnit.SECONDS.toMillis(WAIT_SECONDS)) { current(manager, provider) }?.coordinates()
}

@SuppressLint("MissingPermission")
private suspend fun Context.current(manager: LocationManager, provider: String): Location? = suspendCancellableCoroutine { waiting ->
    val cancel = CancellationSignal()
    waiting.invokeOnCancellation { cancel.cancel() }
    runCatching { manager.getCurrentLocation(provider, cancel, mainExecutor) { if (waiting.isActive) waiting.resume(it) } }
        .onFailure { if (waiting.isActive) waiting.resume(null) }
}

private fun Location.coordinates() = Coordinates(latitude, longitude)

private const val FRESH_MINUTES = 5L
private const val WAIT_SECONDS = 15L
