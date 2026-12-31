package com.seonology.journey.core.capture

import android.app.Notification
import android.content.ComponentName
import android.service.notification.NotificationListenerService
import android.service.notification.StatusBarNotification
import dagger.hilt.android.AndroidEntryPoint
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.launch
import java.time.Instant
import javax.inject.Inject

data class PaymentNotice(val key: String, val packageName: String, val title: String, val body: String, val postedAt: Instant)

/** 고른 앱의 목록과 저장은 `:feature:ledger`가 맡는다. */
interface PaymentNoticeStore {
    /** 사용자가 설정에서 고른 앱인지. 메인 스레드에서 부르므로 메모리에 있는 값으로 답한다. */
    fun isAllowed(packageName: String): Boolean
    suspend fun save(notice: PaymentNotice)
    fun onConnectionChanged(connected: Boolean)
}

/** 네트워크를 쓰지 않고 휴대폰에만 저장한다. 전송은 동기화가 맡는다. */
@AndroidEntryPoint
class PaymentListener : NotificationListenerService() {
    @Inject
    lateinit var store: PaymentNoticeStore
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)

    override fun onListenerConnected() = store.onConnectionChanged(true)

    override fun onListenerDisconnected() {
        store.onConnectionChanged(false)
        requestRebind(ComponentName(this, PaymentListener::class.java))
    }

    override fun onNotificationPosted(sbn: StatusBarNotification) {
        if (!store.isAllowed(sbn.packageName)) return
        val extras = sbn.notification.extras
        val body = extras.getCharSequence(Notification.EXTRA_BIG_TEXT) ?: extras.getCharSequence(Notification.EXTRA_TEXT)
        val notice = PaymentNotice(
            sbn.key, sbn.packageName, extras.getCharSequence(Notification.EXTRA_TITLE)?.toString().orEmpty(),
            body?.toString().orEmpty(), Instant.ofEpochMilli(sbn.postTime),
        )
        scope.launch { store.save(notice) }
    }

    override fun onDestroy() {
        scope.cancel()
        super.onDestroy()
    }
}
