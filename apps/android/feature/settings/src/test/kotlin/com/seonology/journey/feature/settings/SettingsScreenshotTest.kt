package com.seonology.journey.feature.settings

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.ui.Modifier
import androidx.compose.ui.test.isDialog
import androidx.compose.ui.test.junit4.v2.createComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performScrollTo
import androidx.compose.ui.unit.dp
import com.seonology.journey.core.testing.DeviceCase
import com.seonology.journey.core.testing.DeviceRule
import com.seonology.journey.core.testing.Devices
import com.seonology.journey.core.testing.JourneyTestContent
import com.seonology.journey.core.testing.assertNoClippedText
import com.seonology.journey.core.testing.captureScreen
import org.junit.After
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.ParameterizedRobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode
import java.util.TimeZone

/** 설정, 권한 안내, 로그아웃 확인을 [Devices.ALL]의 모든 조합으로 찍는다. */
@RunWith(ParameterizedRobolectricTestRunner::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@Config(sdk = [36])
class SettingsScreenshotTest(private val device: DeviceCase) {
    @get:Rule(order = 0)
    val deviceRule = DeviceRule(device)

    @get:Rule(order = 1)
    val compose = createComposeRule()

    private val zone = TimeZone.getDefault()

    /** 시각이 들어가는 그림이 실행하는 곳의 시간대에 따라 달라지지 않게 한다. */
    @Before
    fun tokyo() = TimeZone.setDefault(TimeZone.getTimeZone("Asia/Tokyo"))

    @After
    fun restore() = TimeZone.setDefault(zone)

    @Test
    fun settings() {
        compose.setContent { JourneyTestContent(device.fontScale) { SettingsScreen(sampleState(device), samplePermissions, object : SettingsActions {}, onBack = {}.takeIf { !device.unfolded }, onOpenZones = {}, onOpenHistory = {}) } }
        compose.onRoot().captureScreen("settings-$device")
        compose.assertNoClippedText()
        compose.onNodeWithTag("jobs").performScrollTo()
        compose.onRoot().captureScreen("settings-below-$device")
    }

    @Test
    fun uploadsAndTrack() {
        val state = sampleState(device)
        val permissions = samplePermissions + mapOf(PermissionKind.LOCATION to PermissionState.Granted, PermissionKind.BACKGROUND_LOCATION to PermissionState.Denied)
        compose.setContent {
            JourneyTestContent(device.fontScale) {
                Column(Modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(16.dp), verticalArrangement = Arrangement.spacedBy(24.dp)) {
                    UploadSection(state.uploads, photos = false, object : SettingsActions {}) {}
                    TrackSection(state.track, state.trips, permissions, onAllowAlways = {}) {}
                }
            }
        }
        compose.onRoot().captureScreen("settings-record-$device")
        compose.assertNoClippedText()
        if (device.fontScale > 1f) { // 100%에서는 한 화면에 모두 보인다
            compose.onNodeWithTag("track-background").performScrollTo()
            compose.onRoot().captureScreen("settings-record-below-$device")
        }
    }

    @Test
    fun permissions() {
        compose.setContent {
            JourneyTestContent(device.fontScale) {
                Box(Modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(16.dp)) { PermissionSection(samplePermissions) {} }
            }
        }
        compose.onRoot().captureScreen("permissions-$device")
        compose.assertNoClippedText()
    }

    @Test
    fun signOut() {
        val state = SignOutState.Choose(Unsent(changes = 3, uploads = 12, blocked = 1, receipts = 2, visits = 40), SendProblem.Offline)
        compose.setContent { JourneyTestContent(device.fontScale) { SignOutDialog(state, object : SettingsActions {}) } }
        compose.onNode(isDialog()).captureScreen("signout-$device")
        compose.assertNoClippedText()
    }

    companion object {
        @JvmStatic
        @ParameterizedRobolectricTestRunner.Parameters(name = "{0}")
        fun devices(): List<Array<Any>> = Devices.ALL.map { arrayOf<Any>(it) }
    }
}
