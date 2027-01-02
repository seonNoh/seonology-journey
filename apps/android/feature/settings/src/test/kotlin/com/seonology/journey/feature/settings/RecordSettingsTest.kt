package com.seonology.journey.feature.settings

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.test.assertIsNotEnabled
import androidx.compose.ui.test.assertIsNotSelected
import androidx.compose.ui.test.assertIsOff
import androidx.compose.ui.test.assertIsOn
import androidx.compose.ui.test.assertIsSelected
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.v2.createComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import com.seonology.journey.api.model.UserSettings.TrackMode
import com.seonology.journey.core.media.OriginalPolicy
import com.seonology.journey.core.media.UploadPreferences
import com.seonology.journey.core.testing.Devices
import com.seonology.journey.core.testing.JourneyTestContent
import org.junit.Assert.assertEquals
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode

/** 자동 올리기와 이동 경로의 설정. 권한이 모자라면 바로 켜지 않고 먼저 요청하는지 확인한다. */
@RunWith(RobolectricTestRunner::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@Config(sdk = [36], qualifiers = Devices.FOLDED)
class RecordSettingsTest {
    @get:Rule
    val compose = createComposeRule()

    private val calls = mutableListOf<String>()
    private var state by mutableStateOf(sampleState())
    private var permissions by mutableStateOf(PermissionKind.entries.associateWith { PermissionState.Granted })

    private val actions = object : SettingsActions {
        override fun setAutoUpload(on: Boolean) = log("auto $on")
        override fun setPhotosWifiOnly(on: Boolean) = log("wifi $on")
        override fun setOriginals(policy: OriginalPolicy) = log("originals $policy")
        override fun setTrackMode(mode: TrackMode) = log("track $mode")
    }

    private fun log(call: String) {
        calls += call
    }

    private fun show() = compose.setContent {
        JourneyTestContent {
            SettingsScreen(
                state, permissions, actions, onRequestPermission = { log("request $it") },
                onRequestAutoUpload = { log("request auto") }, onRequestTrack = { log("request track $it") },
            )
        }
    }

    private fun tap(tag: String) = compose.onNodeWithTag(tag).performScrollTo().performClick()

    private fun allow(kind: PermissionKind, state: PermissionState) {
        permissions = permissions + (kind to state)
    }

    private fun assertText(text: String) = compose.onNode(hasText(text, substring = true), useUnmergedTree = true).assertExists()

    @Test
    fun `처음에는 자동 올리기가 꺼져 있고 원본을 모두 보관한다`() {
        assertEquals(UploadPreferences(auto = false, photosWifiOnly = false, originals = OriginalPolicy.ALL), SettingsState().uploads)
        state = SettingsState()
        show()
        compose.onNodeWithTag("uploads-auto").performScrollTo().assertIsOff()
        compose.onNodeWithTag("uploads-wifi").performScrollTo().assertIsOff()
        compose.onNodeWithTag("originals-ALL").performScrollTo().assertIsSelected()
    }

    @Test
    fun `권한이 있으면 바로 켜고 끈다`() {
        show()
        tap("uploads-auto")
        state = state.copy(uploads = UploadPreferences(auto = true))
        compose.onNodeWithTag("uploads-auto").assertIsOn()
        tap("uploads-auto")
        assertEquals(listOf("auto true", "auto false"), calls)
    }

    @Test
    fun `모든 사진을 허용하지 않았으면 쓰임을 알린 뒤에 요청한다`() {
        for (lacking in listOf(PermissionState.Denied, PermissionState.Partial)) {
            calls.clear()
            allow(PermissionKind.PHOTOS, lacking)
            if (lacking == PermissionState.Denied) show() else compose.waitForIdle()
            assertText("켜려면 모든 사진과 사진의 위치를 허용해야 합니다")
            tap("uploads-auto")
            assertEquals("묻기 전에는 켜지도 요청하지도 않는다", emptyList<String>(), calls)
            compose.onNodeWithTag("confirm-ok").performClick()
            assertEquals(listOf("request auto"), calls)
            compose.onNodeWithTag("confirm-ok").assertDoesNotExist()
        }
    }

    @Test
    fun `켠 뒤에 권한을 거두면 멈췄다고 알리고, 끄는 데에는 권한이 필요 없다`() {
        allow(PermissionKind.PHOTOS, PermissionState.Partial)
        state = state.copy(uploads = UploadPreferences(auto = true))
        show()
        assertText("모든 사진을 볼 수 없어 멈췄습니다")
        tap("uploads-auto")
        assertEquals(listOf("auto false"), calls)
    }

    @Test
    fun `와이파이 제한과 원본 보관 방식을 바꾼다`() {
        show()
        tap("uploads-wifi")
        tap("originals-FAVORITES")
        tap("originals-PLAYBACK")
        assertEquals(listOf("wifi true", "originals FAVORITES", "originals PLAYBACK"), calls)
        state = state.copy(uploads = UploadPreferences(photosWifiOnly = true, originals = OriginalPolicy.PLAYBACK))
        compose.onNodeWithTag("uploads-wifi").assertIsOn()
        compose.onNodeWithTag("originals-PLAYBACK").assertIsSelected()
        compose.onNodeWithTag("originals-ALL").assertIsNotSelected()
        assertText("지우면 되돌릴 수 없습니다")
    }

    @Test
    fun `계정의 설정을 받기 전에는 기록 방식을 바꿀 수 없다`() {
        state = state.copy(track = TrackState())
        show()
        for (mode in TrackMode.entries) compose.onNodeWithTag("track-mode-$mode").performScrollTo().assertIsNotEnabled().assertIsNotSelected()
    }

    @Test
    fun `위치를 허용했으면 기록 방식을 바로 바꾼다`() {
        state = state.copy(track = TrackState(TrackMode.OFF))
        show()
        compose.onNodeWithTag("track-mode-OFF").performScrollTo().assertIsSelected()
        tap("track-mode-BALANCED")
        tap("track-mode-PRECISE")
        assertEquals(listOf("track BALANCED", "track PRECISE"), calls)
        compose.onNodeWithTag("track-background").assertDoesNotExist()
    }

    @Test
    fun `정확한 위치가 없으면 켜기 전에 요청하고, 끄는 것은 바로 한다`() {
        allow(PermissionKind.LOCATION, PermissionState.Partial)
        state = state.copy(track = TrackState(TrackMode.BALANCED))
        show()
        tap("track-mode-PRECISE")
        tap("track-allow-location")
        tap("track-mode-OFF")
        assertEquals(listOf("request track PRECISE", "request track BALANCED", "track OFF"), calls)
    }

    @Test
    fun `기록 중인 여행을 보여 주고 항상 허용은 쓰임을 알린 뒤에 요청한다`() {
        allow(PermissionKind.BACKGROUND_LOCATION, PermissionState.Denied)
        state = state.copy(track = TrackState(TrackMode.BALANCED, "trip-1"))
        show()
        compose.onNodeWithTag("track-recording").performScrollTo()
        compose.onNodeWithTag("track-background").performScrollTo()
        tap("track-allow-background")
        assertEquals(emptyList<String>(), calls)
        compose.onNodeWithTag("confirm-ok").performClick()
        assertEquals(listOf("request BACKGROUND_LOCATION"), calls)
        state = state.copy(track = TrackState(TrackMode.OFF))
        compose.onNodeWithTag("track-recording").assertDoesNotExist()
        compose.onNodeWithTag("track-background").assertDoesNotExist()
    }
}
