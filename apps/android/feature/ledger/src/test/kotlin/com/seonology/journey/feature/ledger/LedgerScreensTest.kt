package com.seonology.journey.feature.ledger

import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.assertIsEnabled
import androidx.compose.ui.test.assertIsNotEnabled
import androidx.compose.ui.test.assertTextContains
import androidx.compose.ui.test.junit4.v2.createComposeRule
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import androidx.navigation3.runtime.NavKey
import com.seonology.journey.core.designsystem.LocalAmountsHidden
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
class LedgerScreensTest {
    @get:Rule
    val compose = createComposeRule()

    private val samples = LedgerSamples()

    @Test
    fun `큰 금액을 누르면 금액을 숨긴다`() {
        val hidden = mutableListOf<Boolean>()
        compose.setContent { JourneyTestContent { LedgerHomeScreen(samples.home, onHideAmounts = { hidden += it }) } }
        compose.onNodeWithTag("ledger-spent").performClick()
        assertEquals(listOf(true), hidden)
    }

    @Test
    fun `금액 숨김을 켜면 첫 화면의 모든 금액을 가린다`() {
        compose.setContent { JourneyTestContent { CompositionLocalProvider(LocalAmountsHidden provides true) { LedgerHomeScreen(samples.home) } } }
        for (amount in listOf("152,600", "3,400", "123,000", "129,400")) compose.onAllNodesWithText(amount, substring = true).assertCountEquals(0)
        compose.onNodeWithTag("transaction-1").performScrollTo().assertIsDisplayed()
    }

    @Test
    fun `바로가기와 최근 거래가 화면을 연다`() {
        val opened = mutableListOf<NavKey>()
        compose.setContent { JourneyTestContent { LedgerHomeScreen(samples.home, onNavigate = { opened += it }) } }
        compose.onNodeWithText("지출 입력").performClick()
        compose.onNodeWithTag("ledger-budget").performClick()
        compose.onNodeWithTag("transaction-1").performScrollTo().performClick()
        assertEquals(listOf(ExpenseEntryKey(), BudgetsKey, TransactionKey("1")), opened)
        compose.onNodeWithText("상대의 개인 거래 3건 제외").performScrollTo().assertIsDisplayed()
    }

    @Test
    fun `여러 건을 골라 한 번에 지운다`() {
        val removed = mutableListOf<List<String>>()
        compose.setContent {
            JourneyTestContent { TransactionsScreen(samples.transactions, actions = SelectionActions(onRemove = { rows -> removed += rows.map { it.id } })) }
        }
        compose.onNodeWithTag("select").performClick()
        compose.onNodeWithTag("transaction-1").performClick()
        compose.onNodeWithTag("transaction-2").performClick()
        compose.onNodeWithTag("selection-delete").performClick()
        assertEquals(listOf(listOf("1", "2")), removed)
    }

    @Test
    fun `모르는 계정은 개인 계정으로 쓰고 추정한 엔 금액에 약을 붙인다`() {
        compose.setContent { JourneyTestContent { TransactionDetailScreen(samples.foreignDetail) } }
        compose.onNodeWithTag("edit-account").performScrollTo()
        compose.onNodeWithTag("detail-yen").assertTextContains("약", substring = true)
        assertEquals(true, compose.onAllNodesWithText("개인 계정", substring = true).fetchSemanticsNodes().isNotEmpty())
        compose.onNodeWithTag("rate").performScrollTo().assertIsDisplayed()
    }

    @Test
    fun `충돌한 두 값을 나란히 보여 주고 고른 값을 저장한다`() {
        val chosen = mutableListOf<Boolean>()
        compose.setContent {
            JourneyTestContent { TransactionDetailScreen(samples.detail, problemActions = LedgerProblemActions(onChoose = { _, mine -> chosen += mine })) }
        }
        compose.onNodeWithText("내 값").assertIsDisplayed()
        compose.onNodeWithText("상대의 값").assertIsDisplayed()
        compose.onNodeWithTag("use-theirs").performClick()
        compose.onNodeWithTag("keep-mine").performClick()
        assertEquals(listOf(false, true), chosen)
    }

    @Test
    fun `숫자판으로 넣은 금액을 저장할 수 있다`() {
        var state = samples.entry.copy(form = EntryForm(currency = "JPY", categoryId = "food"), estimate = null)
        var saved = 0
        compose.setContent {
            var form by remember { mutableStateOf(state.form) }
            state = state.copy(form = form)
            JourneyTestContent { ExpenseEntryScreen(state, onChange = { form = it(form) }, onSave = { saved++ }) }
        }
        compose.onNodeWithTag("save").assertIsNotEnabled()
        for (key in listOf("1", "2", "00", "+", "3", "00")) compose.onNodeWithTag("key-$key").performClick()
        compose.onNodeWithTag("amount-sum").assertIsDisplayed()
        compose.onNodeWithTag("save").assertIsEnabled().performClick()
        assertEquals(1, saved)
        assertEquals(1_500L, state.expense()?.money?.minor)
    }

    @Test
    fun `인터넷이 없으면 예산을 고칠 수 없다`() {
        compose.setContent { JourneyTestContent { BudgetsScreen(samples.budget.copy(online = false)) } }
        compose.onNodeWithTag("budget-copy").performScrollTo().assertIsNotEnabled()
        compose.onNodeWithTag("budget-median").assertIsNotEnabled()
        compose.onAllNodesWithText("예산 추가").assertCountEquals(0)
    }

    @Test
    fun `예산이 있는 달을 채울 때는 먼저 묻는다`() {
        val filled = mutableListOf<BudgetFill>()
        compose.setContent { JourneyTestContent { BudgetsScreen(samples.budget, actions = BudgetActions(onFill = { filled += it })) } }
        compose.onNodeWithTag("budget-copy").performScrollTo().performClick()
        assertEquals(emptyList<BudgetFill>(), filled)
        compose.onNodeWithText("바꾸기").performClick()
        assertEquals(listOf(BudgetFill.COPY), filled)
    }
}
