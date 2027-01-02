package com.seonology.journey.feature.media.uploads

import android.annotation.SuppressLint
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.IntentFilter
import android.net.ConnectivityManager
import android.net.Network
import android.net.NetworkCapabilities
import android.os.BatteryManager
import androidx.core.content.ContextCompat
import com.seonology.journey.core.media.UploadQueue
import com.seonology.journey.core.media.UploadSummary
import com.seonology.journey.core.media.auto.AutoUploads
import dagger.Binds
import dagger.Module
import dagger.hilt.InstallIn
import dagger.hilt.android.qualifiers.ApplicationContext
import dagger.hilt.components.SingletonComponent
import kotlinx.coroutines.channels.awaitClose
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.callbackFlow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.distinctUntilChanged
import javax.inject.Inject

/** 전송 대기열의 조작. 시험에서는 가짜 구현을 쓴다. */
internal interface UploadControl {
    val summary: Flow<UploadSummary>

    suspend fun retry(ids: List<String>)
    suspend fun setPaused(ids: List<String>, paused: Boolean)
    suspend fun allowMetered(ids: List<String>, allow: Boolean)

    /** 「지금 올리기」. [metered]이면 모바일 데이터로도 보낸다. 동영상 원본은 빠진다. */
    suspend fun sendNow(metered: Boolean)

    /** 사진에 딸린 남은 파일을 모두 취소한다. 갤러리의 원본은 지우지 않는다. */
    suspend fun cancel(mediaId: String)

    /** 「확인할 사진」을 여행에 올린다. 읽지 못해 넣지 못한 수를 돌려준다. */
    suspend fun uploadPending(uris: List<String>, tripId: String): Int
}

internal class QueueControl @Inject constructor(private val queue: UploadQueue, private val auto: AutoUploads) : UploadControl {
    override val summary get() = queue.summary
    override suspend fun retry(ids: List<String>) = queue.retry(ids)
    override suspend fun setPaused(ids: List<String>, paused: Boolean) = queue.setPaused(ids, paused)
    override suspend fun allowMetered(ids: List<String>, allow: Boolean) = queue.allowMetered(ids, allow)
    override suspend fun sendNow(metered: Boolean) = queue.sendNow(metered)
    override suspend fun cancel(mediaId: String) = queue.cancel(listOf(mediaId))
    override suspend fun uploadPending(uris: List<String>, tripId: String) = auto.upload(uris, tripId)
}

internal interface UploadDevice {
    val conditions: Flow<DeviceConditions>
}

/** 연결 상태를 읽는 권한은 `:core:media`의 매니페스트에 있다. */
@SuppressLint("MissingPermission")
internal class PhoneDevice @Inject constructor(@param:ApplicationContext private val context: Context) : UploadDevice {
    private class Connection(val online: Boolean, val unmetered: Boolean)

    /** 전송 작업의 조건과 같은 값으로 판단한다. */
    private val connection: Flow<Connection> = callbackFlow {
        val manager = context.getSystemService(ConnectivityManager::class.java)
        fun of(now: NetworkCapabilities?) = Connection(
            online = now?.hasCapability(NetworkCapabilities.NET_CAPABILITY_INTERNET) == true,
            unmetered = now?.hasCapability(NetworkCapabilities.NET_CAPABILITY_NOT_METERED) == true,
        )
        val callback = object : ConnectivityManager.NetworkCallback() {
            override fun onCapabilitiesChanged(network: Network, capabilities: NetworkCapabilities) {
                trySend(of(capabilities))
            }

            override fun onLost(network: Network) {
                trySend(of(null))
            }
        }
        trySend(of(manager.getNetworkCapabilities(manager.activeNetwork)))
        manager.registerDefaultNetworkCallback(callback)
        awaitClose { manager.unregisterNetworkCallback(callback) }
    }

    private val charging: Flow<Boolean> = callbackFlow {
        val battery = context.getSystemService(BatteryManager::class.java)
        val receiver = object : BroadcastReceiver() {
            override fun onReceive(context: Context, intent: Intent) {
                trySend(intent.action == BatteryManager.ACTION_CHARGING)
            }
        }
        trySend(battery.isCharging)
        val filter = IntentFilter(BatteryManager.ACTION_CHARGING).apply { addAction(BatteryManager.ACTION_DISCHARGING) }
        ContextCompat.registerReceiver(context, receiver, filter, ContextCompat.RECEIVER_NOT_EXPORTED)
        awaitClose { context.unregisterReceiver(receiver) }
    }

    override val conditions: Flow<DeviceConditions> =
        combine(connection, charging) { now, charging -> DeviceConditions(now.online, now.unmetered, charging) }.distinctUntilChanged()
}

@Module
@InstallIn(SingletonComponent::class)
internal interface UploadControlModule {
    @Binds
    fun control(queue: QueueControl): UploadControl

    @Binds
    fun device(phone: PhoneDevice): UploadDevice
}
