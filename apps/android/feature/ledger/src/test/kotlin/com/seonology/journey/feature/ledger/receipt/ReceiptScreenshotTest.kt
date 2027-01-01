package com.seonology.journey.feature.ledger.receipt

import androidx.compose.runtime.Composable
import androidx.compose.ui.test.junit4.v2.createComposeRule
import androidx.compose.ui.test.onRoot
import com.seonology.journey.api.model.Receipt
import com.seonology.journey.api.model.ReceiptTax
import com.seonology.journey.core.database.CategoryRow
import com.seonology.journey.core.testing.DeviceCase
import com.seonology.journey.core.testing.DeviceRule
import com.seonology.journey.core.testing.Devices
import com.seonology.journey.core.testing.JourneyTestContent
import com.seonology.journey.core.testing.assertNoClippedText
import com.seonology.journey.core.testing.captureScreen
import com.seonology.journey.feature.ledger.receipt.ReceiptFixtures.Companion.item
import com.seonology.journey.feature.ledger.receipt.ReceiptFixtures.Companion.receipt
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.ParameterizedRobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode
import java.time.OffsetDateTime

/** 지어낸 영수증. 사진은 없는 파일이라 빈 칸으로 나온다. */
@RunWith(ParameterizedRobolectricTestRunner::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@Config(sdk = [36])
class ReceiptScreenshotTest(private val device: DeviceCase) {
    @get:Rule(order = 0)
    val deviceRule = DeviceRule(device)

    @get:Rule(order = 1)
    val compose = createComposeRule()

    private val navigation = ReceiptNavigation({}, {}, {}, {}, {})
    private fun category(id: String, ko: String, ja: String) =
        CategoryRow(id = id, parentId = null, code = id, nameKo = ko, nameJa = ja, flow = "expense", costType = "variable", icon = id, sortOrder = 1, archived = false, payload = "{}")

    private val choices = ReceiptChoices(categories = listOf(category("grocery", "장보기", "食料品"), category("living", "생활용품", "日用品")))

    private fun check(name: String, content: @Composable () -> Unit) {
        compose.setContent { JourneyTestContent(device.fontScale, content) }
        compose.onRoot().captureScreen("receipt-$name-$device")
        compose.assertNoClippedText()
    }

    private fun check(name: String, content: ReceiptContent) = check(name) { ReceiptScreen(ReceiptUiState(content, choices), navigation, ReceiptActions()) }

    @Test
    fun matched() {
        val receipt = receipt().copy(taxes = listOf(ReceiptTax(rate = "8", taxMinor = 74, included = true)), taxMode = Receipt.TaxMode.INCLUDED)
        check("matched", ReceiptContent.Loaded(ReceiptView(receipt, ReceiptForm.of(receipt), visits = 3)))
    }

    @Test
    fun mismatched() {
        val receipt = receipt(items = listOf(item(1, "テスト牛乳", 300, quantity = "2", unitPrice = 100), item(2, "テスト洗剤", 650, null)), transactionId = "t")
        check("mismatched", ReceiptContent.Loaded(ReceiptView(receipt, ReceiptForm.of(receipt), waiting = true)))
    }

    @Test
    fun unread() = check("unread", ReceiptContent.Scan(ScanView("s", ScanStatus.READ_FAILED, "IMAGE_UNREADABLE", DraftFields(totalMinor = 3_482, issuedOn = "2027-01-05"))))

    @Test
    fun draft() = check("draft") {
        val fields = DraftFields(3_482, "JPY", "2027-01-05", "03-0000-0000", "T8700110005901")
        val receipt = CapturedReceipt("c", OffsetDateTime.parse("2027-01-05T12:34:00+09:00"), listOf(StoredPage(1, "/none.jpg", JPEG, 1, "")), fields)
        ReceiptDraftScreen(CaptureUiState(listOf(receipt), failed = listOf(FailedReceipt("f", null, "old"))), CaptureActions())
    }

    @Test
    fun camera() = check("camera") {
        ReceiptCameraScreen(ReceiptCameraState(granted = false, taken = 2), {}, {}, {}, {}, {}, {})
    }

    companion object {
        @JvmStatic
        @ParameterizedRobolectricTestRunner.Parameters(name = "{0}")
        fun devices(): List<Array<Any>> = Devices.ALL.map { arrayOf<Any>(it) }
    }
}
