package com.seonology.journey

import android.app.Application
import android.view.Window
import android.view.WindowManager
import androidx.activity.compose.LocalActivity
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.material3.Text
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.assertTextEquals
import androidx.compose.ui.test.junit4.v2.createComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performTextInput
import androidx.navigation3.runtime.NavKey
import com.seonology.journey.core.designsystem.AmountText
import com.seonology.journey.core.designsystem.LocalAmountsHidden
import com.seonology.journey.core.model.Money
import com.seonology.journey.core.testing.Devices
import com.seonology.journey.core.testing.JourneyTestContent
import com.seonology.journey.feature.ledger.ExpenseEntryKey
import com.seonology.journey.feature.ledger.LedgerKey
import com.seonology.journey.feature.ledger.ReceiptCaptureKey
import com.seonology.journey.feature.ledger.TransactionKey
import com.seonology.journey.feature.settings.SettingsKey
import com.seonology.journey.feature.today.TodayKey
import com.seonology.journey.feature.today.review.ReviewKey
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36], application = Application::class, qualifiers = Devices.FOLDED)
class LedgerGuardTest {
    @get:Rule
    val compose = createComposeRule()

    private lateinit var window: Window
    private var asked = 0
    private var key by mutableStateOf<NavKey>(LedgerKey)
    private var enabled by mutableStateOf(true)
    private var unlocked by mutableStateOf(false)
    private var problem by mutableStateOf<UnlockProblem?>(null)

    private val secure: Boolean get() = window.attributes.flags and WindowManager.LayoutParams.FLAG_SECURE != 0

    private fun show() = compose.setContent {
        window = LocalActivity.current!!.window
        val secureWindow = remember { SecureWindow(window) }
        JourneyTestContent {
            val gate = LedgerGate(enabled, unlocked, secureWindow, problem, onUnlock = { asked++ }, onOpenSettings = { asked += 100 })
            androidx.compose.runtime.key(key) {
                LedgerGuard(key, gate) {
                    Column {
                        Text(if (LocalAmountsHidden.current) "가린 금액" else "보이는 금액")
                        AmountText(Money(3_482, Money.JPY))
                        var typed by rememberSaveable { mutableStateOf("") }
                        BasicTextField(typed, { typed = it }, Modifier.testTag("typed"))
                    }
                }
            }
        }
    }

    private fun go(next: NavKey) {
        key = next
        compose.waitForIdle()
    }

    @Test
    fun `잠긴 화면은 내용 대신 안내를 보여 주고 본인 확인을 한 번 요청한다`() {
        show()
        compose.onNodeWithTag("ledger-locked").assertIsDisplayed()
        compose.onNodeWithTag("typed").assertDoesNotExist()
        compose.waitForIdle()
        assertEquals(1, asked)
        compose.onNodeWithText("잠금 해제").performClick()
        assertEquals(2, asked)
        unlocked = true
        compose.onNodeWithText("보이는 금액").assertIsDisplayed()
        compose.onNodeWithTag("ledger-locked").assertDoesNotExist()
    }

    @Test
    fun `촬영과 지출 입력은 잠그지 않고, 오늘과 확인함과 지출 입력은 금액만 가린다`() {
        key = ReceiptCaptureKey()
        show()
        for ((next, hidden) in listOf(ReceiptCaptureKey() to false, ExpenseEntryKey() to true, TodayKey to true, ReviewKey to true, SettingsKey to false)) {
            go(next)
            compose.onNodeWithTag("ledger-locked").assertDoesNotExist()
            compose.onNodeWithText(if (hidden) "가린 금액" else "보이는 금액").assertIsDisplayed()
            assertFalse("$next", secure)
        }
        assertEquals(0, asked)
        unlocked = true
        go(TodayKey)
        compose.onNodeWithText("보이는 금액").assertIsDisplayed()
    }

    @Test
    fun `잠그는 화면에서만 화면 캡처를 막고 벗어나면 해제한다`() {
        show()
        compose.waitForIdle()
        assertTrue("잠긴 동안", secure)
        unlocked = true
        compose.waitForIdle()
        assertTrue("풀린 뒤", secure)
        go(TransactionKey("t"))
        assertTrue("잠그는 화면끼리 옮겨도 유지", secure)
        go(ExpenseEntryKey())
        assertFalse("벗어난 뒤", secure)
        go(LedgerKey)
        assertTrue(secure)
        enabled = false
        compose.waitForIdle()
        assertFalse("잠금을 끈 뒤", secure)
    }

    @Test
    fun `다시 잠겼다가 풀면 입력하던 값이 남아 있다`() {
        unlocked = true
        show()
        compose.onNodeWithTag("typed").performTextInput("저녁")
        unlocked = false
        compose.onNodeWithTag("typed").assertDoesNotExist()
        unlocked = true
        compose.onNodeWithTag("typed").assertTextEquals("저녁")
    }

    @Test
    fun `휴대폰에 화면 잠금이 없으면 설정을 열게 한다`() {
        problem = UnlockProblem.NoScreenLock
        show()
        compose.waitForIdle()
        asked = 0
        compose.onNodeWithText("휴대폰의 화면 잠금을 먼저 설정해 주세요").assertIsDisplayed()
        compose.onNodeWithText("설정 열기").performClick()
        assertEquals(100, asked)
    }
}
