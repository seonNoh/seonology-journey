package com.seonology.journey.feature.places.nearby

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
import dagger.Binds
import dagger.Module
import dagger.hilt.InstallIn
import dagger.hilt.android.qualifiers.ApplicationContext
import dagger.hilt.components.SingletonComponent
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
internal fun Context.online(): Flow<Boolean> = callbackFlow {
    val manager = getSystemService(ConnectivityManager::class.java)
    fun now() = manager.getNetworkCapabilities(manager.activeNetwork)?.hasCapability(NetworkCapabilities.NET_CAPABILITY_INTERNET) == true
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

/** 추천 화면이 휴대폰에서 읽는 값. 화면 시험은 가짜 구현을 쓴다. */
interface DiscoverDevice {
    val online: Flow<Boolean>

    /** 정확하거나 대략적인 위치를 볼 수 있음 */
    fun locationAllowed(): Boolean

    /** 현재 위치(위도, 경도). 저장하거나 로그에 남기지 않는다. 권한이 없거나 찾지 못하면 null이다. */
    suspend fun locate(): Pair<Double, Double>?
}

internal class AndroidDiscoverDevice @Inject constructor(@ApplicationContext private val context: Context) : DiscoverDevice {
    private val manager get() = context.getSystemService(LocationManager::class.java)

    override val online = context.online()

    override fun locationAllowed() = granted(Manifest.permission.ACCESS_FINE_LOCATION) || granted(Manifest.permission.ACCESS_COARSE_LOCATION)

    private fun granted(permission: String) = context.checkSelfPermission(permission) == PackageManager.PERMISSION_GRANTED

    /** 5분 안에 확인한 위치가 있으면 그대로 쓴다. */
    @SuppressLint("MissingPermission") // locationAllowed()에서 확인한다
    override suspend fun locate(): Pair<Double, Double>? {
        if (!locationAllowed()) return null
        val providers = manager.getProviders(true)
        val last = providers.mapNotNull { runCatching { manager.getLastKnownLocation(it) }.getOrNull() }.maxByOrNull { it.elapsedRealtimeNanos }
        val fresh = last != null && SystemClock.elapsedRealtimeNanos() - last.elapsedRealtimeNanos < TimeUnit.MINUTES.toNanos(5)
        val provider = listOf(LocationManager.FUSED_PROVIDER, LocationManager.NETWORK_PROVIDER, LocationManager.GPS_PROVIDER).firstOrNull { it in providers }
        val found = if (fresh || provider == null) last else withTimeoutOrNull(TimeUnit.SECONDS.toMillis(15)) { request(provider) } ?: last
        return found?.let { it.latitude to it.longitude }
    }

    @SuppressLint("MissingPermission")
    private suspend fun request(provider: String): Location? = suspendCancellableCoroutine { waiting ->
        val cancel = CancellationSignal()
        waiting.invokeOnCancellation { cancel.cancel() }
        runCatching { manager.getCurrentLocation(provider, cancel, context.mainExecutor) { if (waiting.isActive) waiting.resume(it) } }
            .onFailure { if (waiting.isActive) waiting.resume(null) }
    }
}

@Module
@InstallIn(SingletonComponent::class)
internal abstract class DiscoverDeviceModule {
    @Binds
    abstract fun device(device: AndroidDiscoverDevice): DiscoverDevice
}
