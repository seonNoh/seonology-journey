package com.seonology.journey.feature.settings

import android.Manifest.permission
import androidx.work.WorkInfo
import com.seonology.journey.api.model.CalendarListEntry
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test
import java.util.Locale
import java.util.UUID

class SettingsRulesTest {
    private fun permissions(sdk: Int, vararg granted: String) = Permissions(sdk, notifications = true) { it in granted }

    @Test
    fun `안드로이드 버전에 맞는 사진 권한을 요청한다`() {
        assertEquals(listOf(permission.READ_EXTERNAL_STORAGE, permission.ACCESS_MEDIA_LOCATION), permissions(32).names(PermissionKind.PHOTOS))
        assertEquals(
            listOf(permission.READ_MEDIA_IMAGES, permission.READ_MEDIA_VIDEO, permission.ACCESS_MEDIA_LOCATION),
            permissions(33).names(PermissionKind.PHOTOS),
        )
        assertTrue(permission.READ_MEDIA_VISUAL_USER_SELECTED in permissions(36).names(PermissionKind.PHOTOS))
        assertTrue(permissions(32).names(PermissionKind.NOTIFICATIONS).isEmpty())
        assertEquals(listOf(permission.ACCESS_BACKGROUND_LOCATION), permissions(36).names(PermissionKind.BACKGROUND_LOCATION))
    }

    @Test
    fun `고른 사진만 허용했거나 사진의 위치가 빠지면 일부 허용이다`() {
        val media = arrayOf(permission.READ_MEDIA_IMAGES, permission.READ_MEDIA_VIDEO)
        assertEquals(PermissionState.Denied, permissions(36).state(PermissionKind.PHOTOS))
        assertEquals(PermissionState.Partial, permissions(36, permission.READ_MEDIA_VISUAL_USER_SELECTED).state(PermissionKind.PHOTOS))
        assertEquals(PermissionState.Partial, permissions(36, *media).state(PermissionKind.PHOTOS))
        assertEquals(PermissionState.Granted, permissions(36, *media, permission.ACCESS_MEDIA_LOCATION).state(PermissionKind.PHOTOS))
    }

    @Test
    fun `항상 허용은 정확한 위치를 허용한 뒤에 요청한다`() {
        assertEquals(PermissionState.Partial, permissions(36, permission.ACCESS_COARSE_LOCATION).state(PermissionKind.LOCATION))
        assertEquals(PermissionState.NeedsLocation, permissions(36, permission.ACCESS_COARSE_LOCATION).state(PermissionKind.BACKGROUND_LOCATION))
        assertEquals(PermissionState.Denied, permissions(36, permission.ACCESS_FINE_LOCATION).state(PermissionKind.BACKGROUND_LOCATION))
    }

    @Test
    fun `실행 중이던 동기화가 끝난 순간만 센다`() {
        val runs = FinishedRuns()
        val once = UUID.randomUUID()
        val periodic = UUID.randomUUID()
        assertFalse(runs.next(mapOf(once to WorkInfo.State.SUCCEEDED, periodic to WorkInfo.State.ENQUEUED))) // 앱을 켜기 전에 끝난 작업
        assertFalse(runs.next(mapOf(once to WorkInfo.State.RUNNING, periodic to WorkInfo.State.ENQUEUED)))
        assertTrue(runs.next(mapOf(once to WorkInfo.State.SUCCEEDED, periodic to WorkInfo.State.RUNNING)))
        assertTrue(runs.next(mapOf(once to WorkInfo.State.SUCCEEDED, periodic to WorkInfo.State.ENQUEUED)))
        assertFalse(runs.next(mapOf(once to WorkInfo.State.RUNNING)))
        assertFalse(runs.next(mapOf(once to WorkInfo.State.CANCELLED)))
    }

    @Test
    fun `쓰기 권한이 있거나 권한을 알 수 없는 캘린더만 고를 수 있다`() {
        fun calendar(role: String?) = CalendarListEntry("id", "이름", false, accessRole = role)
        assertTrue(calendar("owner").writable)
        assertTrue(calendar("writer").writable)
        assertTrue(calendar(null).writable)
        assertFalse(calendar("reader").writable)
    }

    @Test
    fun `모르는 작업은 기타로 표시한다`() {
        assertEquals(R.string.job_other, jobLabel("media.unknown"))
        assertEquals(R.string.job_calendar_card, jobLabel("calendar.sync_card"))
    }

    @Test
    fun `언어 이름은 그 언어로 쓴다`() {
        assertEquals("日本語", AppLanguage.JAPANESE.label)
        assertEquals(AppLanguage.JAPANESE, AppLanguage.of(Locale.JAPAN))
        assertEquals(AppLanguage.KOREAN, AppLanguage.of(Locale.US))
    }

    @Test
    fun `1_15_1의 대문자 화면 모드를 읽는다`() {
        assertEquals(ThemeMode.DARK, ThemeMode.of("DARK"))
        assertEquals(ThemeMode.LIGHT, ThemeMode.of("light"))
        assertEquals(null, ThemeMode.of("sepia"))
    }
}
