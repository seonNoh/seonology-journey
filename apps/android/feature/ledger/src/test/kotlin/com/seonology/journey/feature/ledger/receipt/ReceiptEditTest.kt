package com.seonology.journey.feature.ledger.receipt

import com.seonology.journey.api.model.LedgerScope
import com.seonology.journey.api.model.Money
import com.seonology.journey.api.model.PricePoint
import com.seonology.journey.api.model.Receipt
import com.seonology.journey.api.model.ReceiptCheck
import com.seonology.journey.api.model.ReceiptDiscount
import com.seonology.journey.core.network.ApiJson
import com.seonology.journey.feature.ledger.receipt.ReceiptFixtures.Companion.item
import com.seonology.journey.feature.ledger.receipt.ReceiptFixtures.Companion.receipt
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonObject
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

class ReceiptEditTest {
    private val edit = ReceiptEdit.of(receipt())
    private val choice = ConfirmChoice.of(receipt())
    private fun body(receipt: Receipt, mode: SaveMode, share: Long? = null, choice: ConfirmChoice = this.choice) = ReceiptConfirm.body(receipt, choice, share, mode)

    @Test
    fun `품목을 나누면 금액과 할인의 합이 그대로이고 앞줄이 1 크다`() {
        val split = ReceiptEdit.of(receipt(items = listOf(item(1, "a", 301, quantity = "1", unitPrice = 301, discount = 3)), total = 298)).split("i1")
        assertEquals(listOf(151L to 2L, 150L to 1L), split.lines.map { it.amountMinor to it.discountMinor })
        assertEquals(298L, split.itemsNet)
        assertEquals(listOf("i1", null), split.lines.map { it.id })
        assertTrue(split.lines.all { it.quantity == null && it.unitPriceMinor == null })
        assertEquals(2, split.lines.map { it.key }.toSet().size)
        assertEquals(CheckStatus.OK, ReceiptChecks.check(receipt(items = listOf(item(1, "a", 301)), total = 298), split).status)
    }

    @Test
    fun `바뀐 칸만 보내고 비운 칸은 null로 보낸다`() {
        assertTrue(edit.changes(receipt()).isEmpty())
        assertEquals(setOf("merchant_name"), edit.copy(merchantName = " ").changes(receipt()).keys)
        assertEquals(JsonNull, edit.copy(merchantName = " ").changes(receipt())["merchant_name"])
        val changed = edit.line("i1") { it.copy(categoryId = "living", ours = false) }
        val items = changed.changes(receipt())["items"]!!.jsonArray.map { it.jsonObject }
        assertEquals(listOf("i1", "i2"), items.map { (it["id"] as JsonPrimitive).content })
        assertEquals(JsonPrimitive("living"), items.first()["category_id"])
        assertTrue(edit.line("i1") { it.copy(ours = false) }.changes(receipt()).isEmpty()) // 우리 부담은 확정할 때 보낸다
        assertTrue(changed.changes(receipt(), items = false).isEmpty())
    }

    @Test
    fun `통화를 바꾸면 인쇄된 숫자를 지킨다`() {
        val dollars = edit.withCurrency("USD")
        assertEquals(100_000L, dollars.totalMinor)
        assertEquals(edit.totalMinor, dollars.withCurrency("JPY").totalMinor)
        assertEquals(1_234L, MinorText.parse("12.34", "USD"))
        assertEquals(3_482L, MinorText.parse("３,４８２", "JPY"))
        assertNull(MinorText.parse("12.34", "JPY"))
        assertNull(MinorText.parse("1e3", "JPY"))
        assertEquals("12.34", MinorText.format(1_234, "USD"))
    }

    @Test
    fun `품목의 합이 합계와 다르면 차이를 알린다`() {
        assertEquals(CheckResult(CheckStatus.OK, 0, emptySet(), emptySet()), ReceiptChecks.check(receipt(), edit))
        val less = ReceiptChecks.check(receipt(), edit.remove("i1"))
        assertEquals(CheckStatus.OFF, less.status)
        assertEquals(-300L, less.gap)
        assertEquals(CheckStatus.OK, ReceiptChecks.check(receipt(), edit.remove("i1").add("b", 300)).status)
        assertEquals(CheckStatus.UNKNOWN, ReceiptChecks.check(receipt(items = emptyList()), edit.copy(lines = emptyList())).status)
        assertEquals(CheckStatus.OFF, ReceiptChecks.check(receipt(), edit.copy(totalMinor = null)).status)
    }

    @Test
    fun `외세, 내세, 전체 할인을 넣어 계산한다`() {
        val excluded = receipt(total = 1_100).copy(taxMinor = 100, taxMode = Receipt.TaxMode.EXCLUDED)
        assertEquals(CheckStatus.OK, ReceiptChecks.check(excluded, ReceiptEdit.of(excluded)).status)
        val unknown = excluded.copy(taxMode = Receipt.TaxMode.UNKNOWN, totalMinor = 1_000)
        assertEquals(CheckStatus.OK, ReceiptChecks.check(unknown, ReceiptEdit.of(unknown)).status)
        val discounted = receipt(total = 900).copy(discounts = listOf(ReceiptDiscount(name = "クーポン", amountMinor = 100)))
        assertEquals(CheckStatus.OK, ReceiptChecks.check(discounted, ReceiptEdit.of(discounted)).status)
    }

    @Test
    fun `수량과 단가가 금액과 맞지 않는 품목을 고른다`() {
        val receipt = receipt(items = listOf(item(1, "a", 300, quantity = "2", unitPrice = 150), item(2, "b", 700, quantity = "3", unitPrice = 200), item(3, "c", 0, quantity = "0.35", unitPrice = 900)))
        val result = ReceiptChecks.check(receipt, ReceiptEdit.of(receipt))
        assertEquals(setOf("i2"), result.badLines)
        assertEquals(setOf(ReceiptCheck.Code.ITEMS), result.failed)
    }

    @Test
    fun `서버의 검산이 실패했으면 화면에서도 실패이고, 합계를 고치면 다시 계산한다`() {
        val receipt = receipt(checks = listOf(ReceiptCheck(ReceiptCheck.Code.PAYMENTS, passed = false, expectedMinor = 1_000, actualMinor = 1_050)))
        assertEquals(setOf(ReceiptCheck.Code.PAYMENTS), ReceiptChecks.check(receipt, ReceiptEdit.of(receipt)).failed)
        assertFalse(ReceiptCheck.Code.PAYMENTS in ReceiptChecks.check(receipt, ReceiptEdit.of(receipt).copy(totalMinor = 1_050)).failed)
    }

    @Test
    fun `지난번 가격과 개당 가격을 비교한다`() {
        val item = item(1, "a", 300, quantity = "2").copy(lastPrice = PricePoint(boughtOn = "2026-12-01", unitPrice = Money(140, "JPY"), receiptId = "old"))
        val line = ReceiptEdit.of(receipt(items = listOf(item))).lines.single()
        assertEquals(10L, ReceiptChecks.priceChange(line, item, "JPY"))
        assertNull(ReceiptChecks.priceChange(line, item, "KRW"))
        assertNull(ReceiptChecks.priceChange(line.copy(quantity = "0.5"), item, "JPY"))
    }

    @Test
    fun `저장하기는 품목으로 나누고 합계만 저장은 나누지 않는다`() {
        val items = body(receipt(), SaveMode.ITEMS)
        assertEquals(JsonPrimitive(true), items["split_by_item"])
        assertEquals(JsonPrimitive("card"), items["account_id"])
        assertNull(items["category_id"]) // 모든 품목에 분류가 있다
        assertNull(items["transaction_id"])
        val total = body(receipt(), SaveMode.TOTAL_ONLY)
        assertEquals(JsonPrimitive(false), total["split_by_item"])
        assertEquals(JsonPrimitive("grocery"), total["category_id"])
        assertEquals(JsonPrimitive("grocery"), body(receipt(items = listOf(item(1, "a", 1_000, category = null))), SaveMode.ITEMS)["category_id"])
    }

    @Test
    fun `연결된 영수증은 거래의 번호를 보내고, 거래 분리만 번호 없이 보낸다`() {
        val linked = receipt(transactionId = "t")
        for (mode in listOf(SaveMode.ITEMS, SaveMode.TOTAL_ONLY)) assertEquals(JsonPrimitive("t"), body(linked, mode)["transaction_id"])
        val detached = body(linked, SaveMode.DETACH)
        assertFalse("transaction_id" in detached)
        assertEquals(JsonPrimitive("card"), detached["account_id"])
        assertEquals(JsonPrimitive("m"), body(receipt(), SaveMode.ITEMS, choice = choice.copy(matchId = "m"))["transaction_id"])
    }

    @Test
    fun `우리 부담은 고른 품목의 비율로 계산하고 새 거래에만 보낸다`() {
        val lines = edit.line("i2") { it.copy(ours = false) }.lines
        assertEquals(300L, ReceiptConfirm.shareOf(1_000, lines))
        assertEquals(330L, ReceiptConfirm.shareOf(1_100, lines)) // 외세 100을 비율로 나눈다
        assertNull(ReceiptConfirm.shareOf(1_000, edit.lines))
        assertEquals(JsonPrimitive(300), body(receipt(), SaveMode.ITEMS, share = 300)["our_share_minor"])
        assertFalse("our_share_minor" in body(receipt(transactionId = "t"), SaveMode.ITEMS, share = 300))
        val mine = body(receipt(visibility = Receipt.Visibility.PRIVATE), SaveMode.ITEMS, share = 300)
        assertFalse("our_share_minor" in mine)
        assertEquals(JsonPrimitive(LedgerScope.PERSONAL.value), mine["scope"])
    }

    @Test
    fun `보내지 못한 품목 수정이 든 자료도 읽는다`() {
        val split = edit.split("i1")
        val saved = ApiJson.encodeToJsonElement(Receipt.serializer(), receipt()).jsonObject + split.changes(receipt())
        val read = decodeReceipt(JsonObject(saved).toString())!!
        assertEquals(listOf(150L, 150L, 700L), read.items.map { it.amountMinor })
        assertEquals(listOf(1, 2, 3), read.items.map { it.line })
        assertEquals(listOf("i1", null, "i2"), ReceiptEdit.of(read).lines.map { it.id })
        assertNull(decodeReceipt("{}"))
    }

    @Test
    fun `읽기 어려웠던 칸을 화면의 칸으로 바꾼다`() {
        assertEquals(UnsureFields(merchant = true, total = true, lines = setOf(0, 3)), UnsureFields.of(listOf("merchant_name", "total", "items[0].amount", "items[3]")))
        assertEquals(UnsureFields(date = true, items = true), UnsureFields.of(listOf("issued_on", "items")))
    }

    @Test
    fun `원본의 줄 위치는 줄 번호와 품목 수의 비율이다`() {
        val top = (1..4).map { OriginalPosition.scrollTop(it, 4, 4_000, 400) }
        assertEquals(top.sorted(), top)
        assertTrue(top.first() >= 0 && top.last() <= 3_600)
    }
}
