package com.seonology.journey

import android.app.Application
import android.content.ComponentName
import android.content.Context
import android.content.Intent
import com.seonology.journey.core.notify.NotificationTarget
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.Robolectric
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config
import org.xmlpull.v1.XmlPullParser

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36], application = Application::class)
class AppShortcutTest {
    private val context: Context = RuntimeEnvironment.getApplication()

    @Test
    fun `바로가기 파일의 네 항목이 모두 앱의 화면을 연다`() {
        val ids = mutableListOf<String>()
        val extras = mutableListOf<String>()
        val targets = mutableSetOf<String>()
        context.resources.getXml(R.xml.shortcuts).use { xml ->
            while (xml.next() != XmlPullParser.END_DOCUMENT) {
                if (xml.eventType != XmlPullParser.START_TAG) continue
                when (xml.name) {
                    "shortcut" -> ids += xml.getAttributeValue(ANDROID, "shortcutId")
                    "intent" -> targets += xml.getAttributeValue(ANDROID, "targetPackage") + "/" + xml.getAttributeValue(ANDROID, "targetClass")
                    "extra" -> {
                        assertEquals(AppShortcut.EXTRA, xml.getAttributeValue(ANDROID, "name"))
                        extras += xml.getAttributeValue(ANDROID, "value")
                    }
                }
            }
        }
        assertEquals(AppShortcut.entries.map { it.id }, ids)
        assertEquals(ids, extras)
        assertEquals(setOf("${context.packageName}/${ShortcutActivity::class.java.name}"), targets)
    }

    @Test
    fun `바로가기는 떠 있는 앱의 화면을 닫지 않고 MainActivity로 넘긴다`() {
        val intent = Intent(context, ShortcutActivity::class.java).putExtra(AppShortcut.EXTRA, "expense")
        val activity = Robolectric.buildActivity(ShortcutActivity::class.java, intent).create().get()
        val next = shadowOf(activity).nextStartedActivity
        assertEquals(MainActivity::class.java.name, next.component?.className)
        assertEquals(AppTarget.Shortcut(AppShortcut.EXPENSE), AppTarget.from(next))
        assertEquals(0, next.flags and Intent.FLAG_ACTIVITY_CLEAR_TASK)
        assertTrue(activity.isFinishing)
        val info = context.packageManager.getActivityInfo(ComponentName(context, ShortcutActivity::class.java), 0)
        assertNotEquals("작업을 나눈다", context.packageName, info.taskAffinity)
    }

    @Test
    fun `바로가기와 알림을 구분하고 앱 아이콘으로 열면 아무 화면도 정하지 않는다`() {
        assertEquals(AppTarget.Shortcut(AppShortcut.RECEIPT), AppTarget.from(Intent().putExtra(AppShortcut.EXTRA, "receipt")))
        assertEquals(AppTarget.Notice(NotificationTarget("schedule", "t")), AppTarget.from(Intent().putExtra("tripId", "t")))
        assertNull(AppTarget.from(Intent(Intent.ACTION_MAIN)))
        assertNull(AppTarget.from(Intent().putExtra(AppShortcut.EXTRA, "unknown")))
        assertNull(AppTarget.from(null))
    }

    private companion object {
        const val ANDROID = "http://schemas.android.com/apk/res/android"
    }
}
