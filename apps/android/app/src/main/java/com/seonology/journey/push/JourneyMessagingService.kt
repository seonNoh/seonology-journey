package com.seonology.journey.push

import android.annotation.SuppressLint
import android.content.Context
import com.google.firebase.FirebaseApp
import com.google.firebase.messaging.FirebaseMessaging
import com.google.firebase.messaging.FirebaseMessagingService
import com.google.firebase.messaging.RemoteMessage
import com.seonology.journey.BuildConfig
import com.seonology.journey.JourneyApplication
import com.seonology.journey.api.model.PushDeviceRequest
import com.seonology.journey.data.remote.JourneyApi
import com.seonology.journey.notify.Notifier
import kotlinx.coroutines.launch
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.tasks.await

/**
 * FCM 수신. google-services.json 을 빌드 때 주입하지 않으면 BuildConfig.PUSH_ENABLED 가 false 이고
 * FirebaseApp 이 초기화되지 않아 이 서비스는 호출되지 않는다.
 */
class JourneyMessagingService : FirebaseMessagingService() {
    override fun onMessageReceived(message: RemoteMessage) {
        val title = message.notification?.title ?: message.data["title"] ?: return
        val body = message.notification?.body ?: message.data["body"].orEmpty()
        Notifier.show(this, Notifier.CHANNEL_PUSH, message.messageId.hashCode(), title, body)
    }

    /** 토큰이 바뀌면 서버에 다시 등록한다. */
    override fun onNewToken(token: String) {
        val container = (application as JourneyApplication).container
        container.appScope.launch { container.push.register(token) }
    }
}

/**
 * FCM 토큰의 서버 등록(`POST /api/v1/push/devices`)과 삭제(`DELETE /api/v1/push/devices/{deviceId}`).
 * 등록한 deviceId 와 그때의 토큰을 기기에 두고, WebSocket 접속(`?deviceId=`)과 로그아웃 때 쓴다.
 */
class PushRegistrar(
    private val context: Context,
    private val api: JourneyApi,
    private val signedIn: () -> Boolean,
) {
    private val prefs = context.getSharedPreferences(PREFS, Context.MODE_PRIVATE)
    private val lock = Mutex()

    /** 푸시를 쓸 수 있는지. 빌드에 FCM 설정이 있고 FirebaseApp 이 올라왔을 때만 true. */
    fun available(): Boolean = available(context)

    /** 현재 기기의 서버 등록 ID. 등록 전이거나 푸시가 꺼진 빌드면 null. */
    fun deviceId(): String? = prefs.getString(KEY_DEVICE_ID, null)

    /** 로그인 직후·앱 시작 때 현재 토큰을 받아 등록한다. */
    suspend fun registerCurrent() {
        if (!available() || !signedIn()) return
        val token = runCatching { FirebaseMessaging.getInstance().token.await() }.getOrNull() ?: return
        register(token)
    }

    /** 새 토큰을 등록한다. 같은 토큰이 이미 등록돼 있으면 건너뛰고, 바뀌었으면 이전 등록을 지운다. */
    @SuppressLint("ApplySharedPref") // 다음 WebSocket 접속이 새 deviceId 를 쓰도록 바로 기록한다.
    suspend fun register(token: String) = lock.withLock {
        if (!available() || !signedIn()) return@withLock
        val previousId = prefs.getString(KEY_DEVICE_ID, null)
        if (previousId != null && prefs.getString(KEY_TOKEN, null) == token) return@withLock
        val registered = runCatching {
            api.registerPushDevice(PushDeviceRequest(provider = PushDeviceRequest.Provider.FCM, token = token))
        }.getOrNull() ?: return@withLock
        prefs.edit().putString(KEY_DEVICE_ID, registered.deviceId).putString(KEY_TOKEN, token).commit()
        if (previousId != null && previousId != registered.deviceId) {
            runCatching { api.deletePushDevice(previousId) }
        }
    }

    /**
     * 로그아웃 때 호출한다. 서버 등록을 지우고(401 강제 로그아웃처럼 토큰이 이미 무효이면 실패한다)
     * 기기의 FCM 토큰을 폐기해 남은 서버 등록으로도 이 기기에 알림이 오지 않게 한다.
     */
    @SuppressLint("ApplySharedPref") // 로그아웃 뒤 남은 deviceId 로 접속하지 않도록 바로 지운다.
    suspend fun unregister() = lock.withLock {
        val deviceId = prefs.getString(KEY_DEVICE_ID, null)
        prefs.edit().remove(KEY_DEVICE_ID).remove(KEY_TOKEN).commit()
        if (deviceId != null) runCatching { api.deletePushDevice(deviceId) }
        if (available()) runCatching { FirebaseMessaging.getInstance().deleteToken().await() }
    }

    companion object {
        private const val PREFS = "journey_push"
        private const val KEY_DEVICE_ID = "device_id"
        private const val KEY_TOKEN = "fcm_token"

        fun available(context: Context): Boolean =
            BuildConfig.PUSH_ENABLED && FirebaseApp.getApps(context).isNotEmpty()
    }
}
