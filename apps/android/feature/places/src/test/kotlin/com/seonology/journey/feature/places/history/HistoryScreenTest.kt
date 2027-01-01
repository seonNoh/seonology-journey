package com.seonology.journey.feature.places.history

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.assertIsEnabled
import androidx.compose.ui.test.assertIsNotEnabled
import androidx.compose.ui.test.assertIsOff
import androidx.compose.ui.test.assertIsOn
import androidx.compose.ui.test.junit4.v2.createComposeRule
import androidx.compose.ui.test.onAllNodesWithTag
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import com.seonology.journey.core.media.history.PhotoAccess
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
class HistoryScreenTest {
    @get:Rule
    val compose = createComposeRule()

    private val calls = mutableListOf<String>()
    private var state by mutableStateOf(HistoryUiState(access = PhotoAccess.ALL))

    private fun show(first: HistoryUiState) {
        state = first
        val actions = HistoryActions(
            onStart = { calls += "start" }, onPhotos = { calls += "photos" }, onCancel = { calls += "cancel" }, onToggle = { calls += "visit $it" },
            onToggleYear = { calls += "year $it" }, onConfirm = { calls += "confirm" }, onDiscardFailed = { calls += "discard" },
        )
        compose.setContent { JourneyTestContent { HistoryScreen(state, actions, onBack = { calls += "back" }) } }
    }

    private fun preview(selected: Set<Int> = emptySet()) = HistoryStep.Preview(HistoryFound(historySamples(), 1_240, 30), selected)

    @Test
    fun `첫 화면은 권한에 따라 다른 안내를 보여 준다`() {
        show(HistoryUiState(access = PhotoAccess.DENIED))
        compose.onNodeWithText("사진 권한 허용").performClick()
        state = HistoryUiState(access = PhotoAccess.NO_LOCATION)
        compose.onNodeWithText("사진의 위치를 읽을 수 없어", substring = true).assertExists()
        state = HistoryUiState(access = PhotoAccess.SELECTED)
        compose.onNodeWithText("선택한 사진의 시각과 위치만", substring = true).assertExists()
        compose.onNodeWithText("사진에서 찾기").performClick()
        assertEquals(listOf("start", "start"), calls)
    }

    @Test
    fun `읽는 중에는 진행률을 보여 주고 취소할 수 있다`() {
        show(HistoryUiState(HistoryStep.Reading(40, 120), PhotoAccess.ALL))
        compose.onNodeWithText("40 / 120장", useUnmergedTree = true).assertExists()
        compose.onNodeWithTag("history-cancel").performClick()
        assertEquals(listOf("cancel"), calls)
    }

    @Test
    fun `연도를 펼쳐 방문을 고르고 고른 수만큼 저장한다`() {
        show(HistoryUiState(preview(), PhotoAccess.ALL))
        compose.onNodeWithTag("history-confirm").assertIsNotEnabled()
        compose.onAllNodesWithTag("history-visit-0").assertCountEquals(0)
        compose.onNodeWithTag("history-year-2020").performClick()
        compose.onNodeWithTag("history-visit-0").assertIsOff().performClick()
        compose.onNodeWithTag("history-all-2020").performClick()
        state = state.copy(step = preview(setOf(0)))
        compose.onNodeWithTag("history-visit-0").assertIsOn()
        compose.onNodeWithText("방문 2건 · 1건 선택").assertExists()
        compose.onNodeWithText("방문 1건 저장").assertIsEnabled().performClick()
        assertEquals(listOf("visit 0", "year 2020", "confirm"), calls)
    }

    @Test
    fun `일부 사진만 허용했으면 범위를 알리고 더 고르게 한다`() {
        show(HistoryUiState(preview(), PhotoAccess.SELECTED))
        compose.onNodeWithTag("history-selected").performClick()
        state = state.copy(access = PhotoAccess.ALL)
        compose.onAllNodesWithTag("history-selected").assertCountEquals(0)
        assertEquals(listOf("photos"), calls)
    }

    @Test
    fun `전송 상태와 결과를 보여 주고 거절된 방문은 지울 수 있다`() {
        show(HistoryUiState(access = PhotoAccess.ALL, waiting = 12, failed = 3, sent = SentVisits(40, 2, 1)))
        compose.onNodeWithText("보내는 중인 방문 12건", useUnmergedTree = true).assertExists()
        compose.onNodeWithText("이미 있는 방문 2건 · 기록 제외 구역 1건", useUnmergedTree = true).assertExists()
        compose.onNodeWithTag("history-discard").performClick()
        assertEquals(listOf("discard"), calls)
    }
}
