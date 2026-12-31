package com.seonology.journey.feature.trips

import android.Manifest
import android.annotation.SuppressLint
import android.content.Context
import android.content.pm.PackageManager
import android.location.Location
import android.location.LocationManager
import android.net.ConnectivityManager
import android.net.Network
import android.net.NetworkCapabilities
import android.os.CancellationSignal
import android.os.SystemClock
import dagger.hilt.android.qualifiers.ApplicationContext
import kotlinx.coroutines.channels.awaitClose
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.callbackFlow
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.suspendCancellableCoroutine
import kotlinx.coroutines.withTimeoutOrNull
import java.util.concurrent.TimeUnit
import javax.inject.Inject
import kotlin.coroutines.resume

/** 인터넷에 연결되어 있는지. 화면이 보이는 동안만 확인한다. */
class Connection @Inject constructor(@ApplicationContext private val context: Context) {
    private val manager get() = context.getSystemService(ConnectivityManager::class.java)

    fun now(): Boolean =
        manager.getNetworkCapabilities(manager.activeNetwork)?.hasCapability(NetworkCapabilities.NET_CAPABILITY_INTERNET) == true

    val online: Flow<Boolean> = callbackFlow {
        val callback = object : ConnectivityManager.NetworkCallback() {
            override fun onAvailable(network: Network) {
                trySend(true)
            }

            override fun onLost(network: Network) {
                trySend(now())
            }
        }
        trySend(now())
        manager.registerDefaultNetworkCallback(callback)
        awaitClose { manager.unregisterNetworkCallback(callback) }
    }.distinctUntilChanged()
}

/** 화면을 열 때 현재 위치를 한 번 읽는다. 5분 안에 확인한 위치가 있으면 그대로 쓴다. */
class Locator @Inject constructor(@ApplicationContext private val context: Context) {
    private val manager get() = context.getSystemService(LocationManager::class.java)

    fun allowed(): Boolean = granted(Manifest.permission.ACCESS_FINE_LOCATION) || granted(Manifest.permission.ACCESS_COARSE_LOCATION)

    /** 상대에게 보낼 만큼 정확한 위치를 허용했는지 */
    fun precise(): Boolean = granted(Manifest.permission.ACCESS_FINE_LOCATION)

    private fun granted(permission: String) = context.checkSelfPermission(permission) == PackageManager.PERMISSION_GRANTED

    @SuppressLint("MissingPermission") // allowed()에서 확인한다
    suspend fun current(): Location? {
        if (!allowed()) return null
        val providers = manager.getProviders(true)
        val last = providers.mapNotNull { runCatching { manager.getLastKnownLocation(it) }.getOrNull() }.maxByOrNull { it.elapsedRealtimeNanos }
        if (last != null && SystemClock.elapsedRealtimeNanos() - last.elapsedRealtimeNanos < TimeUnit.MINUTES.toNanos(5)) return last
        val provider = listOf(LocationManager.FUSED_PROVIDER, LocationManager.NETWORK_PROVIDER, LocationManager.GPS_PROVIDER)
            .firstOrNull { it in providers } ?: return last
        return withTimeoutOrNull(TimeUnit.SECONDS.toMillis(15)) { request(provider) } ?: last
    }

    @SuppressLint("MissingPermission")
    private suspend fun request(provider: String): Location? = suspendCancellableCoroutine { waiting ->
        val cancel = CancellationSignal()
        waiting.invokeOnCancellation { cancel.cancel() }
        runCatching { manager.getCurrentLocation(provider, cancel, context.mainExecutor) { if (waiting.isActive) waiting.resume(it) } }
            .onFailure { if (waiting.isActive) waiting.resume(null) }
    }
}
