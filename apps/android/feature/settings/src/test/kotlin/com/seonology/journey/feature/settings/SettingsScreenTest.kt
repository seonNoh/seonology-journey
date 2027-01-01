package com.seonology.journey.feature.settings

import androidx.compose.runtime.mutableStateOf
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.assertIsNotEnabled
import androidx.compose.ui.test.assertIsOff
import androidx.compose.ui.test.assertIsOn
import androidx.compose.ui.test.assertIsSelected
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.v2.createComposeRule
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import com.seonology.journey.core.testing.Devices
import com.seonology.journey.core.testing.JourneyTestContent
import org.junit.Assert.assertEquals
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode
import java.time.LocalTime

@RunWith(RobolectricTestRunner::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@Config(sdk = [36], qualifiers = Devices.FOLDED)
class SettingsScreenTest {
    @get:Rule
    val compose = createComposeRule()

    private val calls = mutableListOf<String>()
    private val actions = object : SettingsActions {
        override fun setTheme(mode: ThemeMode) = log("theme $mode")
        override fun setHideAmounts(hide: Boolean) = log("hide $hide")
        override fun setLedgerLock(on: Boolean) = log("lock $on")
        override fun setNotify(kind: String, on: Boolean) = log("notify $kind $on")
        override fun setQuiet(from: LocalTime?, to: LocalTime?) = log("quiet $from $to")
        override fun selectTrip(id: String) = log("trip $id")
        override fun setTargetCalendar(id: String) = log("target $id")
        override fun setCalendarSync(on: Boolean) = log("calendar $on")
        override fun retryJob(id: String) = log("retry $id")
        override fun restoreTrip(id: String) = log("restore $id")
        override fun syncNow() = log("sync")
        override fun askSignOut() = log("ask")
        override fun sendThenSignOut() = log("send")
        override fun signOut() = log("out")
        override fun closeSignOut() = log("close")
    }

    private fun log(call: String) {
        calls += call
    }

    private fun show(state: SettingsState = sampleState(), requested: (PermissionKind) -> Unit = {}, connect: () -> Unit = {}) = compose.setContent {
        JourneyTestContent {
            SettingsScreen(state, samplePermissions, actions, onLanguage = { log("language $it") }, onConnectCalendar = connect, onRequestPermission = requested)
        }
    }

    private fun tap(tag: String) = compose.onNodeWithTag(tag).performScrollTo().performClick()

    @Test
    fun `언어, 화면 모드, 금액 숨김, 알림을 바꾼다`() {
        show()
        compose.onNodeWithTag("language-KOREAN").assertIsSelected()
        tap("language-JAPANESE")
        tap("theme-DARK")
        compose.onNodeWithTag("hide-amounts").assertIsOn()
        tap("hide-amounts")
        compose.onNodeWithTag("notify-departure").performScrollTo().assertIsOn()
        compose.onNodeWithTag("notify-nearby").performScrollTo().assertIsOff()
        tap("notify-nearby")
        tap("quiet")
        assertEquals(listOf("language JAPANESE", "theme DARK", "hide false", "notify nearby true", "quiet null null"), calls)
    }

    @Test
    fun `가계부 잠금을 끈다`() {
        show()
        compose.onNodeWithTag("ledger-lock").performScrollTo().assertIsOn()
        tap("ledger-lock")
        assertEquals(listOf("lock false"), calls)
    }

    @Test
    fun `조용한 시간의 시작을 고친다`() {
        show()
        tap("quiet-from")
        compose.onNodeWithTag("time-save").performClick()
        assertEquals(listOf("quiet 22:00 07:00"), calls)
    }

    @Test
    fun `계정의 설정을 받기 전에는 알림을 바꿀 수 없다`() {
        show(sampleState().copy(notify = null))
        compose.onNodeWithTag("notify-departure").performScrollTo().assertIsNotEnabled()
        compose.onNodeWithText("계정의 설정을 받은 뒤에 바꿀 수 있습니다").assertExists()
    }

    @Test
    fun `쓰기 권한이 없는 캘린더는 고를 수 없다`() {
        show()
        compose.onNodeWithContentDescription("가족 선택").performScrollTo().performClick()
        compose.onNodeWithContentDescription("공휴일 선택").assertDoesNotExist()
        compose.onNode(hasText("읽기 전용", substring = true), useUnmergedTree = true).assertExists()
        tap("calendar-sync")
        assertEquals(listOf("target team", "calendar false"), calls)
    }

    @Test
    fun `캘린더가 연결되지 않았으면 웹에서 연결하게 한다`() {
        var opened = 0
        show(sampleState().copy(calendar = CalendarState.NotConnected), connect = { opened++ })
        tap("calendar-connect")
        assertEquals(1, opened)
        compose.onNodeWithTag("calendar-sync").assertDoesNotExist()
    }

    @Test
    fun `실패한 작업의 이유, 횟수를 보여 주고 다시 시도한다`() {
        show()
        compose.onNode(hasText("외부 서비스에 연결하지 못함 · 6회 시도", substring = true), useUnmergedTree = true).assertExists()
        compose.onNodeWithContentDescription("캘린더 일정 동기화 다시 시도").performScrollTo().performClick()
        assertEquals(listOf("retry job-1"), calls)
    }

    @Test
    fun `휴지통에서 복원하고 지금 동기화한다`() {
        show()
        compose.onNodeWithContentDescription("취소한 여행 복원").performScrollTo().performClick()
        tap("sync-now")
        assertEquals(listOf("restore trip-9", "sync"), calls)
    }

    @Test
    fun `대상 여행을 바꾼다`() {
        show()
        tap("trip-change")
        compose.onNodeWithTag("trip-trip-2").performClick()
        assertEquals(listOf("trip trip-2"), calls)
    }

    @Test
    fun `항상 허용 위치는 쓰임을 알린 뒤에 요청한다`() {
        val requested = mutableListOf<PermissionKind>()
        val permissions = samplePermissions + (PermissionKind.BACKGROUND_LOCATION to PermissionState.Denied)
        compose.setContent { JourneyTestContent { SettingsScreen(sampleState(), permissions, actions, onRequestPermission = { requested += it }) } }
        tap("allow-CAMERA")
        tap("allow-BACKGROUND_LOCATION")
        assertEquals(listOf(PermissionKind.CAMERA), requested)
        compose.onNodeWithTag("confirm-ok").performClick()
        assertEquals(listOf(PermissionKind.CAMERA, PermissionKind.BACKGROUND_LOCATION), requested)
    }

    @Test
    fun `보내지 않은 내용이 있으면 보내거나 버리는 것을 고른다`() {
        val state = mutableStateOf<SignOutState>(SignOutState.Choose(Unsent(changes = 3, uploads = 12, receipts = 2)))
        compose.setContent { JourneyTestContent { SignOutDialog(state.value, actions) } }
        compose.onNodeWithText("변경 3건").assertIsDisplayed()
        compose.onNodeWithText("사진과 동영상 12개").assertIsDisplayed()
        compose.onNodeWithText("영수증 2장").assertIsDisplayed()
        compose.onNodeWithTag("signout-send").performClick()
        compose.onNodeWithTag("signout-discard").performClick()
        compose.onNodeWithTag("signout-cancel").performClick()
        assertEquals(listOf("send", "out", "close"), calls)

        // 보낼 수 있는 것이 없으면 「보낸 뒤 로그아웃」을 보여 주지 않는다.
        state.value = SignOutState.Choose(Unsent(blocked = 1), SendProblem.Blocked)
        compose.onNodeWithTag("signout-send").assertDoesNotExist()
        compose.onNodeWithTag("signout-discard").assertIsDisplayed()
    }

    @Test
    fun `기록 제외 구역과 지난 기록 가져오기를 열고 오늘로 돌아간다`() {
        compose.setContent {
            JourneyTestContent {
                SettingsScreen(
                    sampleState(), samplePermissions, actions, onBack = { log("back") }, onOpenZones = { log("zones") }, onOpenHistory = { log("history") },
                )
            }
        }
        listOf("settings-back", "open-zones", "open-history").forEach(::tap)
        assertEquals(listOf("back", "zones", "history"), calls)
    }

    @Test
    fun `장소 기능이 없으면 장소의 설정을 숨긴다`() {
        show()
        compose.onNodeWithTag("places").assertDoesNotExist()
        compose.onNodeWithTag("settings-back").assertDoesNotExist()
    }

    @Test
    fun `로그아웃 버튼은 바로 지우지 않고 먼저 묻는다`() {
        show()
        tap("sign-out")
        assertEquals(listOf("ask"), calls)
    }
}
