package com.seonology.journey.push

import android.content.Context
import com.google.firebase.FirebaseApp
import com.google.firebase.messaging.FirebaseMessaging
import com.google.firebase.messaging.FirebaseMessagingService
import com.google.firebase.messaging.RemoteMessage
import com.seonology.journey.BuildConfig
import com.seonology.journey.notify.Notifier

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

    override fun onNewToken(token: String) {
        PushState.saveToken(this, token)
    }
}

object PushState {
    private const val PREFS = "journey_push"
    private const val KEY_TOKEN = "fcm_token"

    /** 푸시를 쓸 수 있는지. 빌드에 FCM 설정이 있고 FirebaseApp 이 올라왔을 때만 true. */
    fun available(context: Context): Boolean =
        BuildConfig.PUSH_ENABLED && FirebaseApp.getApps(context).isNotEmpty()

    fun saveToken(context: Context, token: String) {
        context.getSharedPreferences(PREFS, Context.MODE_PRIVATE).edit().putString(KEY_TOKEN, token).apply()
    }

    fun token(context: Context): String? =
        context.getSharedPreferences(PREFS, Context.MODE_PRIVATE).getString(KEY_TOKEN, null)

    /** 토큰을 받아 기기에 둔다. 서버 등록 API 는 아직 openapi.yaml 에 없다. */
    fun refresh(context: Context) {
        if (!available(context)) return
        FirebaseMessaging.getInstance().token.addOnSuccessListener { saveToken(context, it) }
    }
}
