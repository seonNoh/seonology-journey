package com.seonology.journey.core.notify

import com.google.firebase.messaging.FirebaseMessagingService
import com.google.firebase.messaging.RemoteMessage
import com.seonology.journey.core.sync.SyncSignalHandler
import dagger.hilt.android.AndroidEntryPoint
import kotlinx.coroutines.runBlocking
import javax.inject.Inject

/** FCM 수신. `google-services.json` 없이 만든 앱에서는 시스템이 이 서비스를 부르지 않는다. */
@AndroidEntryPoint
class JourneyMessagingService : FirebaseMessagingService() {
    @Inject
    lateinit var messages: PushMessages

    @Inject
    lateinit var registrar: PushRegistrar

    /** FCM의 작업 스레드에서 불린다. 돌아가면 FCM이 서비스를 끝낼 수 있어 알림을 표시할 때까지 기다린다. */
    override fun onMessageReceived(message: RemoteMessage) {
        val notification = message.notification
        runBlocking { messages.received(message.messageId, message.data, notification?.title, notification?.body) }
    }

    @Suppress("OVERRIDE_DEPRECATION") // 서버가 등록 토큰으로 보낸다
    override fun onNewToken(token: String) {
        registrar.tokenChanged(token)
    }
}

/** 받은 메시지를 변경 신호와 알림으로 나눈다. */
class PushMessages @Inject constructor(private val signals: SyncSignalHandler, private val notifier: Notifier) {
    suspend fun received(messageId: String?, data: Map<String, String>, title: String?, body: String?) {
        if (signals.onMessage(data)) return // 변경 신호에는 표시할 내용이 없다
        val shownTitle = title ?: data["title"] ?: return
        val trip = data[NotificationTarget.EXTRA_TRIP]
        notifier.show(
            JourneyNotification(
                channel = Channels.PUSH,
                id = messageId.hashCode(),
                title = shownTitle,
                body = body ?: data["body"].orEmpty(),
                target = trip?.let { NotificationTarget(NotificationTarget.TAB_SCHEDULE, it, data[NotificationTarget.EXTRA_CARD]) },
            ),
        )
    }
}
