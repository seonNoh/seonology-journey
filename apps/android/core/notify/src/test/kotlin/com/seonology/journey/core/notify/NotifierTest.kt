package com.seonology.journey.core.notify

import android.app.Notification
import android.app.NotificationManager
import android.content.ComponentName
import android.content.Context
import android.content.Intent
import android.content.IntentFilter
import com.seonology.journey.core.sync.SyncSignalHandler
import kotlinx.coroutines.runBlocking
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36], qualifiers = "ko")
class NotifierTest {
    private val context: Context = RuntimeEnvironment.getApplication()
    private val manager = context.getSystemService(NotificationManager::class.java)

    private fun notifier(settings: String? = null) = Notifier(context, NotifyPreferencesSource(FakeSettings(settings)))
    private fun shown(): List<Notification> = shadowOf(manager).allNotifications
    private fun Notification.text() = extras.getCharSequence(Notification.EXTRA_TEXT).toString()
    private fun Notification.title() = extras.getCharSequence(Notification.EXTRA_TITLE).toString()

    @Test
    fun `1_15_1의 채널 네 개를 유지하고 확인할 것, 가계부, 추천과 요약, 사진 전송을 더한다`() {
        notifier().createChannels()
        assertEquals(
            mapOf(
                "departure" to NotificationManager.IMPORTANCE_HIGH,
                "nearby" to NotificationManager.IMPORTANCE_DEFAULT,
                "push" to NotificationManager.IMPORTANCE_DEFAULT,
                "review" to NotificationManager.IMPORTANCE_DEFAULT,
                "ledger" to NotificationManager.IMPORTANCE_DEFAULT,
                "digest" to NotificationManager.IMPORTANCE_DEFAULT,
                "upload" to NotificationManager.IMPORTANCE_LOW,
                "sharing" to NotificationManager.IMPORTANCE_LOW,
            ),
            manager.notificationChannels.associate { it.id to it.importance },
        )
        assertEquals("출발 알림", manager.getNotificationChannel("departure").name)
    }

    @Test
    @Config(sdk = [36], qualifiers = "ja")
    fun `일본어 화면에서는 채널 이름도 일본어이다`() {
        notifier().createChannels()
        assertEquals("出発の通知", manager.getNotificationChannel("departure").name)
    }

    @Test
    fun `잠금 화면에는 금액을 뺀 문구를 넣는다`() = runBlocking {
        val spent = JourneyNotification(Channels.PUSH, 1, "저녁 식사", "3,482엔을 썼습니다", bodyWithoutAmounts = "지출을 기록했습니다")
        assertTrue(notifier(settingsJson(hide = false)).show(spent))
        val open = shown().single()
        assertEquals("3,482엔을 썼습니다", open.text())
        assertEquals("지출을 기록했습니다", open.publicVersion.text())
        assertEquals(Notification.VISIBILITY_PRIVATE, open.visibility)
    }

    @Test
    fun `금액 숨김을 켜면 펼친 알림에도 금액이 없다`() = runBlocking {
        val spent = JourneyNotification(Channels.PUSH, 1, "저녁 식사", "3,482엔을 썼습니다", bodyWithoutAmounts = "지출을 기록했습니다")
        assertTrue(notifier(settingsJson(hide = true)).show(spent))
        val hidden = shown().single()
        assertEquals("지출을 기록했습니다", hidden.text())
        assertFalse(hidden.extras.toString().contains("3,482"))
    }

    @Test
    fun `확인할 것과 가계부는 금액을 뺀 문구를 받지 못해도 잠금 화면에 금액을 보이지 않는다`() = runBlocking {
        val notifier = notifier(settingsJson(hide = false))
        listOf(Channels.REVIEW, Channels.LEDGER).forEachIndexed { id, channel ->
            assertTrue(notifier.show(JourneyNotification(channel, id, "3,482엔 결제", "저녁 식사 3,482엔")))
        }
        assertEquals(2, shown().size)
        for (open in shown()) {
            assertEquals("저녁 식사 3,482엔", open.text())
            assertFalse(open.channelId, "${open.publicVersion.title()} ${open.publicVersion.text()}".contains("3,482"))
            assertEquals(Notification.VISIBILITY_PRIVATE, open.visibility)
        }
    }

    @Test
    fun `금액 숨김을 켜면 가계부 알림의 제목에도 금액이 없다`() = runBlocking {
        assertTrue(notifier(settingsJson(hide = true)).show(JourneyNotification(Channels.LEDGER, 1, "3,482엔 결제", "저녁 식사 3,482엔")))
        val hidden = shown().single()
        assertEquals("가계부", hidden.title())
        assertFalse(hidden.extras.toString().contains("3,482"))
    }

    @Test
    fun `금액이 없는 알림에는 잠금 화면용 문구를 따로 만들지 않는다`() = runBlocking {
        notifier().show(JourneyNotification(Channels.NEARBY, 1, "시장", "350m"))
        assertNull(shown().single().publicVersion)
    }

    @Test
    fun `알림을 끄면 표시하지 않고 false를 돌려준다`() = runBlocking {
        shadowOf(manager).setNotificationsEnabled(false)
        assertFalse(notifier().show(JourneyNotification(Channels.NEARBY, 1, "시장", "350m")))
        assertTrue(shown().isEmpty())
    }

    @Test
    fun `알림을 누르면 앱의 첫 화면에 여행과 일정을 넘긴다`() {
        val main = ComponentName(context, "com.seonology.journey.MainActivity")
        val packages = shadowOf(context.packageManager)
        packages.addActivityIfNotPresent(main)
        packages.addIntentFilterForActivity(main, IntentFilter(Intent.ACTION_MAIN).apply { addCategory(Intent.CATEGORY_LAUNCHER) })

        val target = NotificationTarget(NotificationTarget.TAB_NEARBY, "trip-1", "card-1")
        val intent = shadowOf(notifier().openApp(target)).savedIntent
        assertEquals(main, intent.component)
        assertEquals(target, NotificationTarget.from(intent))
        assertNull(NotificationTarget.from(Intent()))
        // 시스템이 직접 표시한 푸시를 눌렀을 때는 서버가 보낸 값만 들어 있다.
        assertEquals(
            NotificationTarget(NotificationTarget.TAB_SCHEDULE, "trip-1", "card-1"),
            NotificationTarget.from(Intent().putExtra("tripId", "trip-1").putExtra("cardId", "card-1")),
        )
        val place = NotificationTarget(NotificationTarget.TAB_PLACES, placeId = "place-1")
        assertEquals(place, NotificationTarget.from(shadowOf(notifier().openApp(place)).savedIntent))
        assertEquals(place, NotificationTarget.from(Intent().putExtra("placeId", "place-1")))
        assertEquals(NotificationTarget(NotificationTarget.TAB_WEEKEND), NotificationTarget.from(Intent().putExtra("kind", "weekend")))
        assertEquals(NotificationTarget(NotificationTarget.TAB_REVIEW), NotificationTarget.from(Intent().putExtra("kind", "visit_review")))
    }

    @Test
    fun `변경 신호를 받으면 알림 없이 동기화한다`() = runBlocking {
        var synced = 0
        val messages = PushMessages(SyncSignalHandler { synced++ }, notifier())
        messages.received("m-1", mapOf("type" to "sync.changed", "seq" to "12", "title" to "무시할 제목"), null, null)
        assertEquals(1, synced)
        assertTrue(shown().isEmpty())
    }

    @Test
    fun `변경 신호가 아니면 알림을 표시하고, 제목이 없으면 무시한다`() = runBlocking {
        var synced = 0
        val messages = PushMessages(SyncSignalHandler { synced++ }, notifier())
        messages.received("m-1", mapOf("type" to "context.alert", "tripId" to "trip-1"), "공항행 열차", "출발 시간이 가까워졌습니다.")
        messages.received("m-2", mapOf("title" to "제목", "body" to "내용"), null, null)
        messages.received("m-3", mapOf("type" to "context.alert"), null, "내용만 있음")
        assertEquals(0, synced)
        assertEquals(setOf("공항행 열차", "제목"), shown().map { it.title() }.toSet())
        assertTrue(shown().all { it.channelId == Channels.PUSH })
    }

    @Test
    fun `주말 추천과 방문 확인은 정해진 채널로 표시하고, 모르는 종류는 여정 소식으로 표시한다`() = runBlocking {
        val messages = PushMessages(SyncSignalHandler { }, notifier())
        messages.received("m-1", mapOf("kind" to "weekend", "saturday" to "2027-01-09", "nights" to "0"), "이번 주말 나들이", "가 볼 만한 지역 3곳")
        messages.received("m-2", mapOf("kind" to "visit_review"), "확인할 방문", "2곳")
        messages.received("m-3", mapOf("kind" to "new_kind"), "새 소식", "내용")
        assertEquals(
            mapOf("이번 주말 나들이" to Channels.DIGEST, "확인할 방문" to Channels.REVIEW, "새 소식" to Channels.PUSH),
            shown().associate { it.title() to it.channelId },
        )
    }
}
