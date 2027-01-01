package com.seonology.journey.feature.settings

import android.content.Context
import com.seonology.journey.core.sync.Change
import com.seonology.journey.core.sync.Entities
import com.seonology.journey.core.sync.SendResult
import com.seonology.journey.core.sync.SyncTrigger
import com.seonology.journey.core.sync.UserSettingsStore
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.runBlocking
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import java.time.LocalTime

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class UserPreferencesTest {
    private val f = Fixtures()
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
    private val prefs = f.context.getSharedPreferences("journey_ui", Context.MODE_PRIVATE)
    private val store = UserSettingsStore(f.db.userSettings())
    private fun preferences() = UserPreferences(f.context, f.db.userSettings(), f.db.outbox(), f.engine, SyncTrigger { f.syncs++ }, scope)
    private suspend fun waiting() = f.db.outbox().observeWaiting().first()

    @After
    fun close() {
        scope.cancel()
        f.db.close()
    }

    @Test
    fun `화면 모드를 휴대폰과 계정에 함께 저장한다`() = runBlocking {
        store.put("me", Fixtures.settings())
        val preferences = preferences()
        preferences.setTheme(ThemeMode.DARK)
        waitUntil("어두운 화면") { preferences.theme.value == ThemeMode.DARK }
        assertEquals("dark", prefs.getString("theme_mode", null))
        f.engine.run()
        assertEquals("""{"theme":"dark"}""", f.server.sent.single().body)
        assertEquals("me/settings", f.server.sent.single().path)
        assertTrue(f.syncs > 0)
        // 앱을 다시 켜면 DB를 읽기 전에도 같은 모드이다.
        assertEquals(ThemeMode.DARK, preferences().theme.value)
    }

    @Test
    fun `1_15_1의 화면 모드를 계정으로 한 번 옮긴다`() = runBlocking {
        prefs.edit().putString("theme_mode", "LIGHT").commit()
        val preferences = preferences()
        assertEquals(ThemeMode.LIGHT, preferences.theme.value)
        store.put("me", Fixtures.settings())
        // 휴대폰의 값은 대기열에 넣은 뒤 DB의 변경을 한 번 더 받아서 새 형식으로 바뀐다.
        waitUntil("옮긴 값") { waiting() == 1 && preferences.theme.value == ThemeMode.LIGHT && prefs.getString("theme_mode", null) == "light" }
        f.engine.run()

        // 그 뒤 웹에서 기기 설정으로 바꾸면 그대로 따른다.
        store.put("me", Fixtures.settings("system", version = 5))
        waitUntil("웹에서 바꾼 값") { preferences.theme.value == ThemeMode.SYSTEM }
        assertEquals(0, waiting())
    }

    @Test
    fun `계정에서 이미 고른 화면 모드는 1_15_1의 값으로 덮지 않는다`() = runBlocking {
        prefs.edit().putString("theme_mode", "LIGHT").commit()
        val preferences = preferences()
        store.put("me", Fixtures.settings("dark"))
        waitUntil("계정의 값") { preferences.theme.value == ThemeMode.DARK }
        assertEquals(0, waiting())
    }

    @Test
    fun `설정을 받기 전에 고친 값은 모아 두었다가 보낸다`() = runBlocking {
        val preferences = preferences()
        preferences.setTheme(ThemeMode.DARK)
        preferences.setHideAmounts(true)
        waitUntil("금액 숨김") { preferences.hideAmounts.value && preferences.theme.value == ThemeMode.DARK }
        assertEquals(0, waiting())
        store.put("me", Fixtures.settings())
        waitUntil("보낼 요청") { waiting() == 1 }
        f.engine.run()
        assertEquals(json("""{"theme":"dark","hide_amounts":true}"""), json(f.server.sent.single().body!!))
    }

    @Test
    fun `가계부 잠금은 받기 전에 켠 값도 남고 계정에 저장된다`() = runBlocking {
        val preferences = preferences()
        assertEquals(false, preferences.ledgerLock.value)
        preferences.setLedgerLock(true)
        waitUntil("잠금") { preferences.ledgerLock.value }
        assertTrue("앱을 다시 켜면 DB를 읽기 전에도 잠근 상태이다", prefs.getBoolean("ledger_lock", false))
        store.put("me", Fixtures.settings())
        waitUntil("보낼 요청") { waiting() == 1 && preferences.ledgerLock.value }
        f.engine.run()
        assertEquals(json("""{"ledger_lock":true}"""), json(f.server.sent.single().body!!))
    }

    @Test
    fun `알림 종류를 바꿀 때 다른 종류의 값을 함께 보낸다`() = runBlocking {
        val preferences = preferences()
        preferences.setNotify("nearby", false)
        assertEquals(0, waiting()) // 받기 전에는 바꿀 수 없다
        assertNull(preferences.notify.value)

        store.put("me", Fixtures.settings(notify = """{"departure":false,"digest":true}"""))
        waitUntil("알림 설정") { preferences.notify.value != null }
        preferences.setNotify("nearby", false)
        preferences.setQuiet(LocalTime.of(22, 0), LocalTime.of(7, 5))
        f.engine.run()
        val expected = """{"notify":{"departure":false,"digest":true,"nearby":false},"quiet_from":"22:00","quiet_to":"07:05"}"""
        assertEquals(json(expected), json(f.server.sent.single().body!!))
        waitUntil("조용한 시간") { preferences.notify.value?.quiet == true }
        preferences.setQuiet(null, null)
        waitUntil("조용한 시간 끔") { preferences.notify.value?.quiet == false }
    }

    @Test
    fun `두 기기에서 함께 고치면 나중에 누른 값을 다시 보낸다`() = runBlocking {
        store.put("me", Fixtures.settings())
        val preferences = preferences()
        f.server.answer = {
            if (it.baseVersion == 2) SendResult.Ok(Fixtures.settings("dark", version = 3)) else SendResult.Conflict(Fixtures.settings("light", version = 2))
        }
        preferences.setTheme(ThemeMode.DARK)
        // 다시 보낼 요청은 다른 스레드에서 만든다. 첫 실행이 끝나기 전에 만들면 그 실행에서 함께 보낸다.
        waitUntil("내 값") {
            f.engine.run()
            f.db.outbox().observeProblems().first().isEmpty() && waiting() == 0 && preferences.theme.value == ThemeMode.DARK
        }
        assertEquals(listOf(1, 2), f.server.sent.map { it.baseVersion })
    }

    @Test
    fun `설정을 읽는 동안 고른 화면 모드는 한 번만 보낸다`() = runBlocking {
        repeat(40) {
            prefs.edit().clear().commit()
            val own = Fixtures()
            val work = CoroutineScope(SupervisorJob() + Dispatchers.IO)
            UserSettingsStore(own.db.userSettings()).put("me", Fixtures.settings())
            val preferences = UserPreferences(own.context, own.db.userSettings(), own.db.outbox(), own.engine, SyncTrigger { own.syncs++ }, work)
            preferences.setTheme(ThemeMode.DARK)
            own.engine.run()
            waitUntil("이관 확인") { prefs.getBoolean("theme_moved", false) }
            delay(20)
            own.engine.run()
            work.cancel()
            own.db.close()
            assertEquals("${it}번째", 1, own.server.sent.size)
            assertEquals("${it}번째", "dark", prefs.getString("theme_mode", null))
        }
    }

    @Test
    fun `서버가 거절한 설정은 버리고 앞의 값으로 돌아간다`() = runBlocking {
        store.put("me", Fixtures.settings())
        val preferences = preferences()
        f.server.answer = { SendResult.Rejected("http_400") }
        preferences.setTheme(ThemeMode.DARK)
        f.engine.run()
        waitUntil("앞의 값") { preferences.theme.value == ThemeMode.SYSTEM && f.db.outbox().observeProblems().first().isEmpty() }
    }

    @Test
    fun `다른 기기에서 바꾼 값을 받으면 반영한다`() = runBlocking {
        store.put("me", Fixtures.settings())
        val preferences = preferences()
        f.server.changes = Fixtures.changed(Change(Entities.USER_SETTINGS, "me", Fixtures.settings("dark", version = 2)))
        f.engine.run()
        waitUntil("받은 값") { preferences.theme.value == ThemeMode.DARK }
        assertEquals(0, waiting())
    }
}
