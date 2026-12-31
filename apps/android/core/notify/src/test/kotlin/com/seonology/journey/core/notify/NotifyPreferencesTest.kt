package com.seonology.journey.core.notify

import com.seonology.journey.core.database.UserSettingsDao
import com.seonology.journey.core.database.UserSettingsRow
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.flowOf
import kotlinx.coroutines.test.runTest
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test
import java.time.LocalTime

/** 설정 한 줄만 돌려주는 DAO */
internal class FakeSettings(private val payload: String?) : UserSettingsDao {
    override suspend fun save(row: UserSettingsRow) = Unit
    override suspend fun find(id: String): UserSettingsRow? = null
    override suspend fun delete(id: String) = Unit
    override fun observe(): Flow<UserSettingsRow?> = flowOf(payload?.let { UserSettingsRow("me", "ko", "system", it) })
}

internal fun settingsJson(hide: Boolean = false, notify: String = "{}", from: String? = null, to: String? = null) = """
    {"locale":"ko","theme":"system","hide_amounts":$hide,"ledger_lock":false,"notify":$notify,"capture_packages":[],"nearby_enabled":false,
     "track_mode":"off","version":1,"quiet_from":${from?.let { "\"$it\"" }},"quiet_to":${to?.let { "\"$it\"" }}}
"""

class NotifyPreferencesTest {
    private suspend fun read(payload: String?) = NotifyPreferencesSource(FakeSettings(payload)).current()

    @Test
    fun `자정을 넘는 조용한 시간을 구분한다`() = runTest {
        val night = read(settingsJson(from = "22:00", to = "07:00"))
        assertTrue(night.quiet(LocalTime.of(22, 0)))
        assertTrue(night.quiet(LocalTime.of(3, 30)))
        assertFalse(night.quiet(LocalTime.of(7, 0)))
        assertFalse(night.quiet(LocalTime.of(21, 59)))

        val nap = read(settingsJson(from = "13:00", to = "14:00"))
        assertTrue(nap.quiet(LocalTime.of(13, 0)))
        assertFalse(nap.quiet(LocalTime.of(14, 0)))
    }

    @Test
    fun `꺼 둔 종류만 막고 값이 없는 종류는 켜진 것으로 본다`() = runTest {
        val preferences = read(settingsJson(notify = """{"nearby":false}"""))
        assertFalse(preferences.enabled(NotifyPreferences.NEARBY))
        assertTrue(preferences.enabled(NotifyPreferences.DEPARTURE))
    }

    @Test
    fun `설정을 받기 전이거나 읽을 수 없으면 기본값이다`() = runTest {
        assertEquals(NotifyPreferences(), read(null))
        assertEquals(NotifyPreferences(), read("""{"locale":"ko"}"""))
    }
}
