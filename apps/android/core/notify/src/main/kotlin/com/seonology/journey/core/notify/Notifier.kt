package com.seonology.journey.core.notify

import android.annotation.SuppressLint
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.Context
import android.content.Intent
import androidx.core.app.NotificationCompat
import androidx.core.app.NotificationManagerCompat
import dagger.hilt.android.qualifiers.ApplicationContext
import javax.inject.Inject
import javax.inject.Singleton

/**
 * 알림 채널. `departure`, `nearby`, `push`, `sharing`은 1.15.1에서 쓰던 값이다.
 * 바꾸면 사용자가 정한 소리와 진동 설정이 사라진다.
 */
object Channels {
    const val DEPARTURE = "departure"
    const val NEARBY = "nearby"
    const val PUSH = "push"

    /** 확인할 것: 영수증, 결제, 방문 */
    const val REVIEW = "review"

    /** 가계부: 예산, 정기 지출, 카드 대금 */
    const val LEDGER = "ledger"

    /** 추천과 요약: 주말 추천 */
    const val DIGEST = "digest"
    const val UPLOAD = "upload"
    const val SHARING = "sharing"
}

/** 서버가 보내는 푸시의 종류(`data.kind`)와, 그 알림의 채널과 열 화면. 여기에 없는 종류는 여정 소식으로 다룬다. */
enum class PushKind(val value: String, val channel: String, val tab: String) {
    /** 목요일 저녁의 주말 추천 */
    WEEKEND("weekend", Channels.DIGEST, NotificationTarget.TAB_WEEKEND),

    /** 확인할 방문이 있음 */
    VISIT_REVIEW("visit_review", Channels.REVIEW, NotificationTarget.TAB_REVIEW),
    ;

    companion object {
        const val EXTRA = "kind"
        fun of(value: String?): PushKind? = entries.find { it.value == value }
    }
}

/**
 * 알림을 눌렀을 때 열 화면. 푸시의 `tripId`, `cardId`, `placeId`, `kind`와 이름이 같아, 시스템이 표시한 푸시를 눌렀을 때도 같은 이름으로 읽는다.
 */
data class NotificationTarget(val tab: String, val tripId: String? = null, val cardId: String? = null, val placeId: String? = null) {
    companion object {
        const val EXTRA_TAB = "tab"
        const val EXTRA_TRIP = "tripId"
        const val EXTRA_CARD = "cardId"
        const val EXTRA_PLACE = "placeId"

        const val TAB_NEARBY = "nearby"
        const val TAB_SCHEDULE = "schedule"

        /** 확인함과 가계부의 첫 화면 */
        const val TAB_REVIEW = "review"
        const val TAB_LEDGER = "ledger"

        /** 장소. [placeId]가 있으면 그 장소의 상세를 연다. */
        const val TAB_PLACES = "places"

        /** 장소의 이번 주말 */
        const val TAB_WEEKEND = "weekend"

        /** 앱을 연 Intent에서 읽는다. 알림으로 열지 않았으면 null이다. */
        fun from(intent: Intent?): NotificationTarget? {
            if (intent == null) return null
            val trip = intent.getStringExtra(EXTRA_TRIP)
            val place = intent.getStringExtra(EXTRA_PLACE)
            val tab = intent.getStringExtra(EXTRA_TAB) ?: tab(intent.getStringExtra(PushKind.EXTRA), trip, place) ?: return null
            return NotificationTarget(tab, trip, intent.getStringExtra(EXTRA_CARD), place)
        }

        /** 푸시로 받은 값에서 읽는다. 열 화면을 알 수 없으면 null이다. */
        fun from(data: Map<String, String>): NotificationTarget? {
            val trip = data[EXTRA_TRIP]
            val place = data[EXTRA_PLACE]
            return tab(data[PushKind.EXTRA], trip, place)?.let { NotificationTarget(it, trip, data[EXTRA_CARD], place) }
        }

        private fun tab(kind: String?, trip: String?, place: String?): String? =
            PushKind.of(kind)?.tab ?: if (trip != null) TAB_SCHEDULE else if (place != null) TAB_PLACES else null
    }
}

data class JourneyNotification(
    val channel: String,
    /** 같은 번호로 다시 띄우면 앞의 알림을 바꾼다. */
    val id: Int,
    val title: String,
    val body: String,
    val target: NotificationTarget? = null,
    /**
     * 금액을 뺀 내용. 넣으면 잠금 화면에는 이 문구가 나오고, 금액 숨김을 켠 사람에게는 어디서나 이 문구만 나온다.
     * [Channels.REVIEW]와 [Channels.LEDGER]는 넣지 않아도 정해 둔 문구를 쓴다.
     */
    val bodyWithoutAmounts: String? = null,
)

@Singleton
class Notifier @Inject constructor(@ApplicationContext private val context: Context, private val preferences: NotifyPreferencesSource) {
    private val manager = NotificationManagerCompat.from(context)

    /** 앱을 시작할 때와 언어를 바꾼 뒤에 부른다. 이미 있는 채널은 이름만 바뀌고 사용자가 고친 설정은 남는다. */
    fun createChannels() {
        val channels = listOf(
            Triple(Channels.DEPARTURE, R.string.channel_departure, NotificationManager.IMPORTANCE_HIGH),
            Triple(Channels.NEARBY, R.string.channel_nearby, NotificationManager.IMPORTANCE_DEFAULT),
            Triple(Channels.PUSH, R.string.channel_push, NotificationManager.IMPORTANCE_DEFAULT),
            Triple(Channels.REVIEW, R.string.channel_review, NotificationManager.IMPORTANCE_DEFAULT),
            Triple(Channels.LEDGER, R.string.channel_ledger, NotificationManager.IMPORTANCE_DEFAULT),
            Triple(Channels.DIGEST, R.string.channel_digest, NotificationManager.IMPORTANCE_DEFAULT),
            Triple(Channels.UPLOAD, R.string.channel_upload, NotificationManager.IMPORTANCE_LOW),
            Triple(Channels.SHARING, R.string.channel_sharing, NotificationManager.IMPORTANCE_LOW),
        )
        manager.createNotificationChannels(channels.map { (id, name, importance) -> NotificationChannel(id, context.getString(name), importance) })
    }

    /** 알림 권한이 있고 앱의 알림이 켜져 있는지 */
    fun canPost(): Boolean = manager.areNotificationsEnabled()

    /** 앱을 여는 Intent. 시작 화면이 없는 빌드(모듈 시험)에서는 null이다. */
    fun openApp(target: NotificationTarget? = null): PendingIntent? {
        val main = context.packageManager.getLaunchIntentForPackage(context.packageName)?.component ?: return null
        val intent = Intent().setComponent(main).addFlags(Intent.FLAG_ACTIVITY_SINGLE_TOP)
        if (target != null) {
            intent.putExtra(NotificationTarget.EXTRA_TAB, target.tab)
            target.tripId?.let { intent.putExtra(NotificationTarget.EXTRA_TRIP, it) }
            target.cardId?.let { intent.putExtra(NotificationTarget.EXTRA_CARD, it) }
            target.placeId?.let { intent.putExtra(NotificationTarget.EXTRA_PLACE, it) }
        }
        // 붙인 값은 PendingIntent를 구별하지 않으므로 요청 번호로 나눈다.
        return PendingIntent.getActivity(context, target?.hashCode() ?: 0, intent, PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT)
    }

    /** 표시했으면 true. 권한이 없으면 false를 돌려줘 부른 쪽이 다음에 다시 알릴 수 있게 한다. */
    @SuppressLint("MissingPermission")
    suspend fun show(notification: JourneyNotification): Boolean {
        if (!canPost()) return false
        val safe = withoutAmounts(notification)
        val shown = if (safe != null && preferences.current().hideAmounts) safe else notification
        val builder = builder(shown).setContentIntent(openApp(notification.target)).setAutoCancel(true)
        if (safe != null) {
            builder.setVisibility(NotificationCompat.VISIBILITY_PRIVATE).setPublicVersion(builder(safe).build())
        }
        return try {
            manager.notify(notification.id, builder.build())
            true
        } catch (_: SecurityException) {
            false // 확인한 뒤에 사용자가 권한을 거둔 경우
        }
    }

    fun cancelAll() = manager.cancelAll()

    /** 잠금 화면에 보여도 되는 알림. 금액이 나올 수 없는 채널이면 null이다. */
    private fun withoutAmounts(notification: JourneyNotification): JourneyNotification? {
        notification.bodyWithoutAmounts?.let { return notification.copy(body = it) }
        // 금액을 뺀 문구를 받지 못했으면 제목에도 금액이 있을 수 있어 함께 바꾼다.
        val (title, body) = when (notification.channel) {
            Channels.REVIEW -> R.string.channel_review to R.string.review_without_amounts
            Channels.LEDGER -> R.string.channel_ledger to R.string.ledger_without_amounts
            else -> return null
        }
        return notification.copy(title = context.getString(title), body = context.getString(body))
    }

    private fun builder(notification: JourneyNotification) = NotificationCompat.Builder(context, notification.channel)
        .setSmallIcon(R.drawable.ic_stat_journey)
        .setContentTitle(notification.title)
        .setContentText(notification.body)
        .setStyle(NotificationCompat.BigTextStyle().bigText(notification.body))
}
