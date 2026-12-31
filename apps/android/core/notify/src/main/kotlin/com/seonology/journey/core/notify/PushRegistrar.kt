package com.seonology.journey.core.notify

import android.annotation.SuppressLint
import android.content.Context
import com.google.firebase.FirebaseApp
import com.google.firebase.messaging.FirebaseMessaging
import com.seonology.journey.api.model.PushDeviceRequest
import com.seonology.journey.core.network.JourneyApi
import com.seonology.journey.core.network.TokenSource
import dagger.hilt.android.qualifiers.ApplicationContext
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.launch
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.tasks.await
import javax.inject.Inject
import javax.inject.Singleton

/** 휴대폰의 FCM 토큰. 시험에서는 Firebase 없이 값을 돌려주는 것으로 바꾼다. */
interface PushTokens {
    /** `google-services.json` 없이 빌드하면 Firebase가 시작되지 않아 false이다. 이때 아래 두 함수를 부르지 않는다. */
    val available: Boolean
    suspend fun current(): String?
    suspend fun delete()
}

/** 서버가 등록 토큰으로 보내므로, Firebase가 설치 번호 방식으로 바꾸며 사용 중단으로 표시한 함수를 그대로 쓴다. */
@Suppress("DEPRECATION")
class FirebasePushTokens @Inject constructor(@ApplicationContext private val context: Context) : PushTokens {
    override val available: Boolean get() = FirebaseApp.getApps(context).isNotEmpty()
    override suspend fun current(): String? = FirebaseMessaging.getInstance().token.await()
    override suspend fun delete() {
        FirebaseMessaging.getInstance().deleteToken().await()
    }
}

/**
 * FCM 토큰의 서버 등록(`push/devices`)과 삭제.
 * 저장소 `journey_push`와 두 키는 1.15.1과 같다. 바꾸면 앞서 등록한 기기를 서버에서 지울 수 없다.
 */
@Singleton
class PushRegistrar @Inject constructor(
    @ApplicationContext context: Context,
    private val api: JourneyApi,
    private val auth: TokenSource,
    private val tokens: PushTokens,
) {
    private val prefs = context.getSharedPreferences("journey_push", Context.MODE_PRIVATE)
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
    private val lock = Mutex()

    /** 푸시를 받을 수 있는 빌드인지 */
    val available: Boolean get() = tokens.available

    /** 서버에 등록한 번호. 등록하기 전에는 null이다. */
    fun deviceId(): String? = prefs.getString(KEY_DEVICE_ID, null)

    /** 로그인한 직후와 앱을 시작할 때 부른다. */
    suspend fun registerCurrent() {
        if (!available || !signedIn()) return
        attempt { tokens.current() }?.let { register(it) }
    }

    /** FCM이 토큰을 바꿨을 때 */
    fun tokenChanged(token: String): Job = scope.launch { register(token) }

    /** 같은 토큰을 이미 등록했으면 건너뛰고, 바뀌었으면 새로 등록한 뒤 앞의 등록을 지운다. */
    @SuppressLint("ApplySharedPref", "UseKtx") // 다음 실시간 연결이 새 번호를 쓰도록 바로 기록한다
    suspend fun register(token: String) = lock.withLock {
        if (!available || !signedIn()) return@withLock
        val previous = deviceId()
        if (previous != null && prefs.getString(KEY_TOKEN, null) == token) return@withLock
        val registered = attempt { api.registerPushDevice(PushDeviceRequest(provider = PushDeviceRequest.Provider.FCM, token = token)) } ?: return@withLock
        prefs.edit().putString(KEY_DEVICE_ID, registered.deviceId).putString(KEY_TOKEN, token).commit()
        if (previous != null && previous != registered.deviceId) attempt { api.deletePushDevice(previous) }
    }

    /**
     * 로그아웃할 때 로그인 토큰을 지우기 전에 부른다.
     * 서버에 연결되지 않아도 휴대폰의 FCM 토큰을 폐기하므로, 서버에 등록이 남더라도 이 휴대폰에 알림이 오지 않는다.
     */
    @SuppressLint("ApplySharedPref", "UseKtx")
    suspend fun unregister() = lock.withLock {
        val device = deviceId()
        prefs.edit().remove(KEY_DEVICE_ID).remove(KEY_TOKEN).commit()
        if (device != null) attempt { api.deletePushDevice(device) }
        if (available) attempt { tokens.delete() }
        Unit
    }

    private suspend fun signedIn() = attempt { auth.current() } != null

    /** 연결 오류로 실패하면 null. 다음에 앱을 시작할 때 다시 등록한다. */
    private suspend fun <T> attempt(block: suspend () -> T): T? = try {
        block()
    } catch (e: CancellationException) {
        throw e
    } catch (_: Exception) {
        null
    }

    private companion object {
        const val KEY_DEVICE_ID = "device_id"
        const val KEY_TOKEN = "fcm_token"
    }
}
