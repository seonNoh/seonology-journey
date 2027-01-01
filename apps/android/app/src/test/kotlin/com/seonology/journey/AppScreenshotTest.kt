package com.seonology.journey

import android.app.Application
import android.net.Uri
import androidx.activity.compose.LocalActivity
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.ui.Modifier
import androidx.compose.ui.test.junit4.v2.createComposeRule
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.unit.dp
import com.seonology.journey.core.designsystem.CaptureAction
import com.seonology.journey.core.designsystem.JourneyIcons
import com.seonology.journey.core.designsystem.ListRow
import com.seonology.journey.core.designsystem.LocalFloatingSpace
import com.seonology.journey.core.testing.DeviceCase
import com.seonology.journey.core.testing.DeviceRule
import com.seonology.journey.core.testing.Devices
import com.seonology.journey.core.testing.JourneyTestContent
import com.seonology.journey.core.testing.assertNoClippedText
import com.seonology.journey.core.testing.captureScreen
import com.seonology.journey.feature.ledger.LedgerKey
import com.seonology.journey.feature.settings.SettingsKey
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.ParameterizedRobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode

/** 로그인 화면, 메뉴, 잠긴 가계부, 공유 받기를 [Devices.ALL]의 모든 조합으로 찍는다. 목록은 끝까지 내려, 떠 있는 메뉴가 마지막 줄을 가리지 않는지 본다. */
@RunWith(ParameterizedRobolectricTestRunner::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@Config(sdk = [36], application = Application::class)
class AppScreenshotTest(private val device: DeviceCase) {
    @get:Rule(order = 0)
    val deviceRule = DeviceRule(device)

    @get:Rule(order = 1)
    val compose = createComposeRule()

    @Test
    fun login() {
        compose.setContent { JourneyTestContent(device.fontScale) { LoginScreen(LoginState(problem = LoginProblem.CONNECT_FAILED), onLogin = {}, onClose = {}) } }
        compose.onRoot().captureScreen("login-$device")
        compose.assertNoClippedText()
    }

    @Test
    fun frame() {
        val actions = listOf(CaptureAction("camera", "", JourneyIcons.Camera) {})
        val row = if (device.japanese) "予定" else "일정"
        compose.setContent {
            JourneyTestContent(device.fontScale) {
                AppFrame(AppTab.TRIPS, onSelect = {}, actions) { space ->
                    ScreenFrame(SettingsKey, space, AppNotice(online = false, reauth = true, waiting = 2, problems = 1), onLogin = {}) {
                        Column(Modifier.fillMaxSize().verticalScroll(rememberScrollState(Int.MAX_VALUE)).padding(16.dp).padding(bottom = LocalFloatingSpace.current)) {
                            repeat(20) { ListRow("$row ${it + 1}", icon = JourneyIcons.Calendar) }
                        }
                    }
                }
            }
        }
        compose.onRoot().captureScreen("frame-$device")
        compose.assertNoClippedText()
    }

    @Test
    fun locked() {
        compose.setContent {
            JourneyTestContent(device.fontScale) {
                val window = LocalActivity.current!!.window
                AppFrame(AppTab.LEDGER, onSelect = {}, emptyList()) { space ->
                    ScreenFrame(LedgerKey, space, AppNotice(), onLogin = {}, gate = LedgerGate(enabled = true, unlocked = false, window = SecureWindow(window))) {}
                }
            }
        }
        compose.onRoot().captureScreen("locked-$device")
        compose.assertNoClippedText()
    }

    @Test
    fun share() {
        fun uri(name: String) = Uri.parse("content://share/$name")
        // 사진의 미리보기는 비동기로 그려지므로 문서와 동영상만 넣는다.
        val state = ShareState(
            listOf(
                ShareItem(uri("receipt"), ShareKind.PDF, "receipt-2027-01-01.pdf", ShareKind.RECEIPT),
                ShareItem(uri("booking"), ShareKind.PDF, "booking.pdf", ShareKind.BOOKING),
                ShareItem(uri("video"), "video/mp4", "VID_0001.mp4", ShareKind.PHOTO),
            ),
            tripTitle = if (device.japanese) "冬の温泉旅行" else "겨울 온천 여행",
        )
        compose.setContent { JourneyTestContent(device.fontScale) { ShareScreen(state, onChoose = { _, _ -> }, onSave = {}, onClose = {}) } }
        compose.onRoot().captureScreen("share-$device")
        compose.assertNoClippedText()
    }

    companion object {
        @JvmStatic
        @ParameterizedRobolectricTestRunner.Parameters(name = "{0}")
        fun devices(): List<Array<Any>> = Devices.ALL.map { arrayOf<Any>(it) }
    }
}
