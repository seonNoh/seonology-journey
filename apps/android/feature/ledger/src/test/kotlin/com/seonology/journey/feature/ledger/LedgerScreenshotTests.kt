package com.seonology.journey.feature.ledger

import androidx.compose.runtime.Composable
import androidx.compose.ui.test.junit4.v2.createComposeRule
import androidx.compose.ui.test.onRoot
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

/**
 * 화면 하나를 접은 화면과 펼친 화면, 두 언어, 두 화면 모드, 글자 100%와 200%에서 그린다.
 * 한 클래스에 그림을 모으면 CI의 메모리(4GiB)를 넘을 수 있어 화면마다 클래스를 나눈다.
 */
@RunWith(ParameterizedRobolectricTestRunner::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@Config(sdk = [36])
abstract class LedgerScreenshots(private val name: String, private val device: DeviceCase) {
    @get:Rule(order = 0)
    val deviceRule = DeviceRule(device)

    @get:Rule(order = 1)
    val compose = createComposeRule()

    private val zone = TimeZone.getDefault()

    // 기준 시각은 휴대폰의 시간대로 표시한다.
    @Before
    fun fixZone() = TimeZone.setDefault(TimeZone.getTimeZone("Asia/Tokyo"))

    @After
    fun restoreZone() = TimeZone.setDefault(zone)

    @Composable
    internal abstract fun Screen(samples: LedgerSamples)

    @Test
    fun screen() {
        compose.setContent { JourneyTestContent(device.fontScale) { Screen(LedgerSamples(device.japanese)) } }
        compose.onRoot().captureScreen("$name-$device")
        compose.assertNoClippedText()
    }

    companion object {
        fun cases(): List<Array<Any>> = Devices.ALL.map { arrayOf<Any>(it) }
    }
}

class LedgerHomeScreenshotTest(device: DeviceCase) : LedgerScreenshots("ledger-home", device) {
    @Composable
    override fun Screen(samples: LedgerSamples) = LedgerHomeScreen(samples.home)

    companion object {
        @JvmStatic
        @ParameterizedRobolectricTestRunner.Parameters(name = "{0}")
        fun cases() = LedgerScreenshots.cases()
    }
}

class TransactionsScreenshotTest(device: DeviceCase) : LedgerScreenshots("ledger-transactions", device) {
    @Composable
    override fun Screen(samples: LedgerSamples) = TransactionsScreen(samples.transactions)

    companion object {
        @JvmStatic
        @ParameterizedRobolectricTestRunner.Parameters(name = "{0}")
        fun cases() = LedgerScreenshots.cases()
    }
}

class TransactionDetailScreenshotTest(device: DeviceCase) : LedgerScreenshots("ledger-detail", device) {
    @Composable
    override fun Screen(samples: LedgerSamples) = TransactionDetailScreen(samples.detail)

    companion object {
        @JvmStatic
        @ParameterizedRobolectricTestRunner.Parameters(name = "{0}")
        fun cases() = LedgerScreenshots.cases()
    }
}

class ForeignDetailScreenshotTest(device: DeviceCase) : LedgerScreenshots("ledger-detail-foreign", device) {
    @Composable
    override fun Screen(samples: LedgerSamples) = TransactionDetailScreen(samples.foreignDetail)

    companion object {
        @JvmStatic
        @ParameterizedRobolectricTestRunner.Parameters(name = "{0}")
        fun cases() = LedgerScreenshots.cases()
    }
}

class ExpenseEntryScreenshotTest(device: DeviceCase) : LedgerScreenshots("ledger-entry", device) {
    @Composable
    override fun Screen(samples: LedgerSamples) = ExpenseEntryScreen(samples.entry)

    companion object {
        @JvmStatic
        @ParameterizedRobolectricTestRunner.Parameters(name = "{0}")
        fun cases() = LedgerScreenshots.cases()
    }
}

class BudgetsScreenshotTest(device: DeviceCase) : LedgerScreenshots("ledger-budgets", device) {
    @Composable
    override fun Screen(samples: LedgerSamples) = BudgetsScreen(samples.budget)

    companion object {
        @JvmStatic
        @ParameterizedRobolectricTestRunner.Parameters(name = "{0}")
        fun cases() = LedgerScreenshots.cases()
    }
}

class SettlementScreenshotTest(device: DeviceCase) : LedgerScreenshots("ledger-settlement", device) {
    @Composable
    override fun Screen(samples: LedgerSamples) = SettlementScreen(samples.settlement)

    companion object {
        @JvmStatic
        @ParameterizedRobolectricTestRunner.Parameters(name = "{0}")
        fun cases() = LedgerScreenshots.cases()
    }
}

class AccountsScreenshotTest(device: DeviceCase) : LedgerScreenshots("ledger-accounts", device) {
    @Composable
    override fun Screen(samples: LedgerSamples) = AccountsScreen(samples.accounts)

    companion object {
        @JvmStatic
        @ParameterizedRobolectricTestRunner.Parameters(name = "{0}")
        fun cases() = LedgerScreenshots.cases()
    }
}

class RulesScreenshotTest(device: DeviceCase) : LedgerScreenshots("ledger-rules", device) {
    @Composable
    override fun Screen(samples: LedgerSamples) = RulesScreen(samples.rules)

    companion object {
        @JvmStatic
        @ParameterizedRobolectricTestRunner.Parameters(name = "{0}")
        fun cases() = LedgerScreenshots.cases()
    }
}

class PriceHistoryScreenshotTest(device: DeviceCase) : LedgerScreenshots("ledger-prices", device) {
    @Composable
    override fun Screen(samples: LedgerSamples) = PriceHistoryScreen(samples.prices)

    companion object {
        @JvmStatic
        @ParameterizedRobolectricTestRunner.Parameters(name = "{0}")
        fun cases() = LedgerScreenshots.cases()
    }
}

class HouseholdScreenshotTest(device: DeviceCase) : LedgerScreenshots("ledger-household", device) {
    @Composable
    override fun Screen(samples: LedgerSamples) = HouseholdSettingsScreen(samples.household)

    companion object {
        @JvmStatic
        @ParameterizedRobolectricTestRunner.Parameters(name = "{0}")
        fun cases() = LedgerScreenshots.cases()
    }
}
