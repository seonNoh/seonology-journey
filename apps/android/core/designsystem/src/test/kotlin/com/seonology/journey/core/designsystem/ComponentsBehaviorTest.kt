package com.seonology.journey.core.designsystem

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.ui.test.assertHeightIsAtLeast
import androidx.compose.ui.test.assertHeightIsEqualTo
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.assertIsSelected
import androidx.compose.ui.test.assertWidthIsEqualTo
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.v2.createComposeRule
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.unit.dp
import com.seonology.journey.core.model.Money
import com.seonology.journey.core.testing.Devices
import com.seonology.journey.core.testing.JourneyTestContent
import org.junit.Assert.assertEquals
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode

@RunWith(RobolectricTestRunner::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@Config(sdk = [36], qualifiers = Devices.FOLDED)
class ComponentsBehaviorTest {
    @get:Rule
    val compose = createComposeRule()

    private fun show(content: @Composable () -> Unit) = compose.setContent { JourneyTestContent { Box { content() } } }

    @Test
    fun `아래 막대와 기록 버튼은 문서의 크기이다`() {
        show {
            Column {
                JourneyNavBar(listOf(JourneyNavItem("today", "오늘", JourneyIcons.Today)), "today", onSelect = {})
                CaptureFab(listOf(CaptureAction("photos", "사진 올리기", JourneyIcons.Upload) {}))
            }
        }
        compose.onNodeWithTag("nav-bar").assertWidthIsEqualTo(340.dp).assertHeightIsEqualTo(62.dp)
        compose.onNodeWithText("오늘").assertIsSelected()
        compose.onNodeWithTag("capture-fab").assertWidthIsEqualTo(56.dp).assertHeightIsEqualTo(56.dp)
    }

    @Test
    fun `칩은 44, 한 줄은 48, 두 줄은 76 이상이다`() {
        show {
            Column {
                JourneyChip("전체", selected = true, onClick = {})
                ListRow("한 줄", onClick = {})
                ListRow("두 줄", subtitle = "설명", onClick = {})
            }
        }
        compose.onNodeWithText("전체").assertHeightIsAtLeast(44.dp).assertIsSelected()
        compose.onNodeWithText("한 줄").assertHeightIsAtLeast(48.dp)
        compose.onNodeWithText("두 줄").assertHeightIsAtLeast(76.dp)
    }

    @Test
    fun `기록 버튼을 누르고 동작을 고르면 한 번 실행한다`() {
        var selected = 0
        show { CaptureFab(listOf(CaptureAction("photos", "사진 올리기", JourneyIcons.Upload) { selected++ })) }
        compose.onNodeWithTag("capture-fab").performClick()
        compose.onNodeWithTag("capture-photos").performClick()
        compose.runOnIdle { assertEquals(1, selected) }
        compose.onNodeWithTag("capture-photos").assertDoesNotExist()
    }

    @Test
    fun `금액 숨김을 켜면 숫자를 그리거나 읽지 않는다`() {
        show { CompositionLocalProvider(LocalAmountsHidden provides true) { AmountText(Money(3_482, "JPY"), income = true) } }
        compose.onNodeWithContentDescription("금액 숨김").assertExists()
        compose.onNode(hasText("3,482", substring = true), useUnmergedTree = true).assertDoesNotExist()
    }

    @Test
    fun `추정 금액과 수입을 표시한다`() {
        show {
            Column {
                AmountText(Money(1_000, "JPY"), approximate = true)
                AmountText(Money(2_000, "JPY"), income = true)
            }
        }
        compose.onNodeWithText("약 1,000엔").assertIsDisplayed()
        compose.onNodeWithText("+2,000엔").assertIsDisplayed()
    }

    @Test
    fun `되돌리기를 누르면 true를 돌려준다`() {
        val host = SnackbarHostState()
        var undone: Boolean? = null
        show {
            LaunchedEffect(Unit) { undone = host.showUndo("삭제했습니다", "되돌리기") }
            JourneySnackbarHost(host)
        }
        compose.onNodeWithTag("snackbar-action").performClick()
        compose.runOnIdle { assertEquals(true, undone) }
    }

    @Test
    fun `되돌리기를 누르지 않으면 5초 뒤에 닫힌다`() {
        val host = SnackbarHostState()
        var undone: Boolean? = null
        show {
            LaunchedEffect(Unit) { undone = host.showUndo("삭제했습니다", "되돌리기") }
            JourneySnackbarHost(host)
        }
        compose.onNodeWithText("삭제했습니다").assertExists()
        compose.runOnIdle { assertEquals(null, undone) }
        compose.mainClock.advanceTimeBy(UNDO_MILLIS + 1_000)
        compose.runOnIdle { assertEquals(false, undone) }
        compose.onNodeWithText("삭제했습니다").assertDoesNotExist()
    }

    @Test
    fun `고친 내용이 있는 시트는 확인한 뒤에 닫는다`() {
        var closed = 0
        show { JourneySheet(onDismiss = { closed++ }, title = "일정", dirty = true) { Text("내용") } }
        compose.onNodeWithTag("sheet-close").performClick()
        compose.onNodeWithText("저장하지 않고 닫을까요?").assertExists()
        compose.onNodeWithTag("confirm-cancel").performClick()
        compose.onNodeWithText("내용").assertExists()
        compose.runOnIdle { assertEquals(0, closed) }

        compose.onNodeWithTag("sheet-close").performClick()
        compose.onNodeWithTag("confirm-ok").performClick()
        compose.runOnIdle { assertEquals(1, closed) }
    }

    @Test
    fun `고친 내용이 없는 시트는 바로 닫는다`() {
        var closed = 0
        show { JourneySheet(onDismiss = { closed++ }, title = "일정") { Text("내용") } }
        compose.onNodeWithTag("sheet-close").performClick()
        compose.runOnIdle { assertEquals(1, closed) }
    }
}
