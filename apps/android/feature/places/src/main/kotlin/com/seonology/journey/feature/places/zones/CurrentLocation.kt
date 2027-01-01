package com.seonology.journey.feature.places.zones

import android.Manifest
import android.annotation.SuppressLint
import android.content.Context
import android.content.pm.PackageManager
import android.location.Location
import android.location.LocationManager
import android.os.CancellationSignal
import dagger.hilt.android.qualifiers.ApplicationContext
import kotlinx.coroutines.suspendCancellableCoroutine
import kotlinx.coroutines.withTimeoutOrNull
import java.util.concurrent.TimeUnit
import javax.inject.Inject
import kotlin.coroutines.resume

/** 구역의 가운데로 쓸 현재 위치. 누를 때 한 번만 읽고 저장하거나 로그에 적지 않는다. */
class CurrentLocation @Inject constructor(@param:ApplicationContext private val context: Context) {
    private val manager get() = context.getSystemService(LocationManager::class.java)

    fun allowed(): Boolean = PERMISSIONS.any { context.checkSelfPermission(it) == PackageManager.PERMISSION_GRANTED }

    /** 지난 위치는 다른 곳일 수 있어 쓰지 않는다. 15초 안에 확인하지 못하면 null이다. */
    suspend fun read(): Pair<Double, Double>? {
        if (!allowed()) return null
        val enabled = manager.getProviders(true)
        val provider = listOf(LocationManager.FUSED_PROVIDER, LocationManager.GPS_PROVIDER, LocationManager.NETWORK_PROVIDER).firstOrNull { it in enabled } ?: return null
        return withTimeoutOrNull(TimeUnit.SECONDS.toMillis(15)) { request(provider) }?.let { it.latitude to it.longitude }
    }

    @SuppressLint("MissingPermission") // read()에서 확인한다
    private suspend fun request(provider: String): Location? = suspendCancellableCoroutine { waiting ->
        val cancel = CancellationSignal()
        waiting.invokeOnCancellation { cancel.cancel() }
        runCatching { manager.getCurrentLocation(provider, cancel, context.mainExecutor) { if (waiting.isActive) waiting.resume(it) } }
            .onFailure { if (waiting.isActive) waiting.resume(null) }
    }

    companion object {
        val PERMISSIONS = arrayOf(Manifest.permission.ACCESS_FINE_LOCATION, Manifest.permission.ACCESS_COARSE_LOCATION)
    }
}
