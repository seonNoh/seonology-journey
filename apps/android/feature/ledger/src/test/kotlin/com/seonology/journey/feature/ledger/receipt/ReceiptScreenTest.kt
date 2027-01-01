package com.seonology.journey.feature.ledger.receipt

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.assertIsEnabled
import androidx.compose.ui.test.assertIsNotEnabled
import androidx.compose.ui.test.assertTextContains
import androidx.compose.ui.test.assertTextEquals
import androidx.compose.ui.test.filterToOne
import androidx.compose.ui.test.hasAnyAncestor
import androidx.compose.ui.test.isDialog
import androidx.compose.ui.test.junit4.v2.createComposeRule
import androidx.compose.ui.test.onAllNodesWithTag
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onFirst
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import androidx.compose.ui.test.performTextReplacement
import com.seonology.journey.api.model.Receipt
import com.seonology.journey.core.testing.Devices
import com.seonology.journey.core.testing.JourneyTestContent
import com.seonology.journey.feature.ledger.receipt.ReceiptFixtures.Companion.item
import com.seonology.journey.feature.ledger.receipt.ReceiptFixtures.Companion.receipt
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode
import java.time.OffsetDateTime

@RunWith(RobolectricTestRunner::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@Config(sdk = [36], qualifiers = Devices.FOLDED)
class ReceiptScreenTest {
    @get:Rule
    val compose = createComposeRule()

    private val calls = mutableListOf<String>()
    private val navigation = ReceiptNavigation({ calls += "back" }, { calls += "transaction $it" }, { calls += "receipt $it" }, { calls += "capture" }, { calls += "manual" })
    private var form by mutableStateOf<ReceiptForm?>(null)

    private fun show(receipt: Receipt, duplicate: Receipt? = null, visits: Int? = null) {
        form = ReceiptForm.of(receipt)
        val actions = ReceiptActions(
            onEdit = { change -> form = form!!.let { it.copy(edit = change(it.edit)) } },
            onChoose = { change -> form = form!!.let { it.copy(choice = change(it.choice)) } },
            onSave = { calls += "save $it" }, onExclude = { calls += "exclude" },
        )
        compose.setContent {
            JourneyTestContent { ReceiptScreen(ReceiptUiState(ReceiptContent.Loaded(ReceiptView(receipt, form!!, visits, duplicate))), navigation, actions, mySub = "a") }
        }
    }

    private fun show(scan: ScanView) = compose.setContent {
        val actions = ReceiptActions(onRetryScan = { calls += "retry" }, onResend = { calls += "resend" }, onDiscardScan = { calls += "discard" })
        JourneyTestContent { ReceiptScreen(ReceiptUiState(ReceiptContent.Scan(scan)), navigation, actions) }
    }

    private fun show(state: CaptureUiState, actions: CaptureActions = CaptureActions()) =
        compose.setContent { JourneyTestContent { ReceiptDraftScreen(state, actions) } }

    private fun press(tag: String) = compose.onNodeWithTag(tag).performScrollTo().performClick()
    private fun captured(fields: DraftFields, id: String = "c") =
        CapturedReceipt(id, OffsetDateTime.parse("2027-01-05T12:34:00+09:00"), listOf(StoredPage(1, "/none.jpg", JPEG, 1, "")), fields)

    @Test
    fun `맞는 영수증은 검산 일치를 보이고 세 가지 방법으로 처리한다`() {
        show(receipt(), visits = 1)
        compose.onNodeWithText("검산 일치").assertExists()
        compose.onNodeWithText("첫 방문", substring = true).assertExists()
        compose.onAllNodesWithTag("check-notice").assertCountEquals(0)
        compose.onAllNodesWithTag("receipt-detach").assertCountEquals(0) // 나눌 거래가 없다
        compose.onNodeWithTag("receipt-save").performClick()
        press("receipt-save-total")
        press("receipt-exclude")
        assertEquals(listOf("save ITEMS", "save TOTAL_ONLY", "exclude"), calls)
    }

    @Test
    fun `맞지 않는 품목에 확인 필요를 표시하고, 고치면 없어진다`() {
        show(receipt(items = listOf(item(1, "a", 300, quantity = "2", unitPrice = 100), item(2, "b", 700))))
        compose.onNodeWithText("계산 불일치").assertExists()
        compose.onAllNodesWithTag("suspect").assertCountEquals(1)
        compose.onAllNodesWithTag("item-row").onFirst().performScrollTo().performClick()
        compose.onNodeWithText("단가").performScrollTo().performTextReplacement("150")
        compose.onNodeWithText("검산 일치").assertExists()
        compose.onAllNodesWithTag("suspect").assertCountEquals(0)
    }

    @Test
    fun `품목을 나누면 두 줄이 되고 합계는 그대로이다`() {
        show(receipt())
        compose.onAllNodesWithTag("item-row").onFirst().performScrollTo().performClick()
        press("item-split")
        compose.onAllNodesWithTag("item-row").assertCountEquals(3)
        assertEquals(1_000L, form!!.edit.itemsNet)
        compose.onNodeWithText("검산 일치").assertExists()
    }

    @Test
    fun `우리 부담에서 뺀 품목만큼 우리 부담이 줄어든다`() {
        show(receipt())
        compose.onAllNodesWithTag("item-row").onFirst().performScrollTo().performClick()
        press("item-ours")
        compose.onNodeWithTag("receipt-share").performScrollTo().assertTextContains("700")
    }

    @Test
    fun `합계를 비우면 저장할 수 없고 이유를 알린다`() {
        show(receipt())
        compose.onNodeWithTag("receipt-total").performScrollTo().performTextReplacement("")
        compose.onNodeWithTag("receipt-save").assertIsNotEnabled()
        compose.onNodeWithText("합계를 입력해 주세요").assertExists()
    }

    @Test
    fun `거래 분리는 한 번 더 묻는다`() {
        show(receipt(transactionId = "t"))
        press("receipt-transaction")
        press("receipt-detach")
        assertEquals(listOf("transaction t"), calls)
        compose.onAllNodesWithText("거래 분리").filterToOne(hasAnyAncestor(isDialog())).performClick()
        assertEquals("save DETACH", calls.last())
    }

    @Test
    fun `중복 후보를 나란히 보이고 같은 영수증이면 제외한다`() {
        show(receipt().copy(duplicateOf = "old"), duplicate = receipt(id = "old"))
        compose.onNodeWithTag("receipt-duplicate").assertExists()
        compose.onNodeWithText("먼저 등록한 영수증").assertExists()
        press("duplicate-same")
        assertEquals(listOf("exclude"), calls)
    }

    @Test
    fun `읽지 못한 묶음은 다시 읽거나 직접 입력한다`() {
        show(ScanView("s", ScanStatus.READ_FAILED, failureCode = "IMAGE_UNREADABLE", draft = DraftFields(totalMinor = 3_482)))
        compose.onNodeWithText("사진이 흐리거나 어둡습니다").assertExists()
        compose.onAllNodesWithTag("provisional").assertCountEquals(1)
        listOf("scan-retry", "scan-manual", "scan-discard").forEach(::press)
        assertEquals(listOf("retry", "manual", "discard"), calls)
    }

    @Test
    fun `이미 있는 파일이면 그래도 보내거나 먼저 등록한 영수증을 연다`() {
        show(ScanView("s", ScanStatus.SEND_FAILED, duplicateOf = "old"))
        compose.onNodeWithTag("scan-resend").assertTextEquals("그래도 보내기")
        press("scan-resend")
        compose.onNodeWithText("먼저 등록한 영수증 보기").performScrollTo().performClick()
        assertEquals(listOf("resend", "receipt old"), calls)
    }

    @Test
    fun `촬영 직후 읽은 칸에 임시를 붙이고, 글자를 읽는 중에도 저장할 수 있다`() {
        val fields = DraftFields(3_482, "JPY", "2027-01-05", "03-0000-0000", edited = setOf(DraftField.TOTAL))
        show(CaptureUiState(listOf(captured(fields)), reading = setOf("c")), CaptureActions(onSave = { calls += "save" }))
        compose.onAllNodesWithTag("provisional").assertCountEquals(2) // 고친 합계에는 붙이지 않는다
        compose.onNodeWithText("글자를 읽는 중").assertExists()
        compose.onNodeWithTag("draft-save").assertIsEnabled().performClick()
        assertEquals(listOf("save"), calls)
    }

    @Test
    fun `이어서 찍기와 계속 찍기를 나누고, 촬영한 것이 있으면 닫기 전에 묻는다`() {
        val actions = CaptureActions(onShoot = { calls += "shoot $it" }, onJoin = { calls += "join $it" }, onDiscard = { calls += "discard" })
        show(CaptureUiState(listOf(captured(DraftFields(), "c1"), captured(DraftFields(), "c2"))), actions)
        compose.onAllNodesWithTag("draft-continue").assertCountEquals(1) // 마지막 영수증에만 잇는다
        press("draft-continue")
        press("draft-join")
        compose.onNodeWithTag("draft-more").performClick()
        compose.onNodeWithTag("draft-close").performClick()
        assertEquals(listOf("shoot true", "join c2", "shoot false"), calls)
        compose.onNodeWithText("저장 안 하고 닫기").performClick()
        assertEquals("discard", calls.last())
    }

    @Test
    fun `카메라 권한이 없으면 설정을 열거나 갤러리에서 고른다`() {
        compose.setContent {
            JourneyTestContent {
                ReceiptCameraScreen(
                    ReceiptCameraState(granted = false, blocked = true), onShutter = { calls += "shutter" }, onContinued = {}, onGallery = { calls += "gallery" },
                    onAllow = { calls += "allow" }, onDone = {}, onClose = {},
                )
            }
        }
        compose.onNodeWithTag("camera-shutter").assertIsNotEnabled()
        compose.onNodeWithText("설정 열기").performClick()
        compose.onNodeWithTag("camera-gallery").performClick()
        assertEquals(listOf("allow", "gallery"), calls)
        assertTrue(compose.onAllNodesWithTag("camera-done").fetchSemanticsNodes().isEmpty())
    }
}
