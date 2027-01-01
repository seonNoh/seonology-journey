package com.seonology.journey.feature.ledger.receipt

import kotlinx.serialization.json.JsonPrimitive
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

/** 영수증은 모두 지어낸 것이다. */
class ReceiptDraftFieldsTest {
    @Test
    fun `일본 영수증에서 합계, 날짜, 전화번호, 등록번호를 읽는다`() {
        val text = "テストストア 南店\nTEL 03-0000-0000\n登録番号 T8700110005901\n2027年1月5日 12:34\n合計 ¥3,482"
        val read = ReceiptTextFields.read(RecognizedText(japanese = text))
        assertEquals(DraftFields(3_482, "JPY", "2027-01-05", "03-0000-0000", "T8700110005901"), read)
        assertTrue(DraftField.entries.filter { it != DraftField.MERCHANT }.all { read.isProvisional(it) })
        assertFalse(read.isProvisional(DraftField.MERCHANT))
    }

    @Test
    fun `한국 영수증은 원으로 읽는다`() {
        assertEquals("KRW", ReceiptTextFields.read(RecognizedText(korean = "시험 상점\n124-81-00998\n합계 48,000")).currency)
        assertEquals("KRW", ReceiptTextFields.read(RecognizedText(japanese = "ス", korean = "시험 상점\n합계 48,000")).currency)
        assertEquals("USD", ReceiptTextFields.read(RecognizedText(), fallbackCurrency = "USD").currency)
    }

    @Test
    fun `전화번호만 고르고 팩스, 사업자등록번호, 긴 번호는 건너뛴다`() {
        assertEquals("0120-000-0000", ReceiptTextFields.phone("電話 0120-000-0000"))
        assertEquals("02-000-0000", ReceiptTextFields.phone("FAX 02-111-1111\n전화 ０２－０００－００００"))
        assertNull(ReceiptTextFields.phone("124-81-00998"))
        assertNull(ReceiptTextFields.phone("0123-0000-0000-0000"))
        assertNull(ReceiptTextFields.phone("2027-01-0005"))
    }

    @Test
    fun `같은 높이의 조각을 왼쪽부터 한 줄로 잇는다`() {
        val pieces = listOf(TextPiece("¥3,482", 300, 102, 122), TextPiece("合計", 10, 100, 120), TextPiece("小計", 10, 60, 80), TextPiece("¥3,224", 300, 61, 81))
        assertEquals("小計 ¥3,224\n合計 ¥3,482", ReceiptRows.join(pieces))
    }

    @Test
    fun `고친 칸은 뒤에 읽은 값으로 바뀌지 않고 읽지 못한 칸은 그대로 남는다`() {
        val edited = DraftFields(phone = "03-0000-0000").edit(DraftField.TOTAL) { copy(totalMinor = 999) }.edit(DraftField.MERCHANT) { copy(merchantName = "") }
        val filled = edited.fill(DraftFields(totalMinor = 3_482, currency = "KRW", issuedOn = "2027-01-05", merchantName = "テスト"))
        assertEquals(999L, filled.totalMinor)
        assertEquals("JPY", filled.currency)
        assertEquals("", filled.merchantName)
        assertEquals("2027-01-05", filled.issuedOn)
        assertEquals("03-0000-0000", filled.phone)
        assertFalse(filled.isProvisional(DraftField.TOTAL))
        assertTrue(filled.isProvisional(DraftField.DATE))
        assertEquals(filled, DraftFields.from(filled.toJson()))
    }

    @Test
    fun `서버의 결과와 다른 고친 칸만 보낸다`() {
        val receipt = ReceiptFixtures.receipt()
        fun changes(fields: DraftFields) = fields.changesFor(receipt).toMap()
        assertTrue(changes(DraftFields(totalMinor = 5, issuedOn = "2026-12-31", phone = "03-0000-0000", merchantName = "x")).isEmpty()) // 임시 값
        assertTrue(changes(DraftFields().edit(DraftField.TOTAL) { copy(totalMinor = 1_000) }).isEmpty())
        assertTrue(changes(DraftFields().edit(DraftField.MERCHANT) { copy(merchantName = " ") }).isEmpty())
        assertEquals(mapOf("total_minor" to JsonPrimitive(999)), changes(DraftFields().edit(DraftField.TOTAL) { copy(totalMinor = 999) }))
        // 날짜를 고쳐도 인쇄된 시각은 지킨다.
        val moved = changes(DraftFields().edit(DraftField.DATE) { copy(issuedOn = "2027-01-04") })
        assertEquals("2027-01-04", (moved["issued_on"] as JsonPrimitive).content)
        assertTrue((moved["issued_at"] as JsonPrimitive).content.startsWith("2027-01-04T12:34"))
    }

    @Test
    fun `다른 형식의 임시 값은 빈 값으로 읽고, 로그에 금액을 남기지 않는다`() {
        assertEquals(DraftFields(), DraftFields.from(ReceiptFixtures.json("""{"total_minor":"x"}""")))
        assertEquals(DraftFields(), DraftFields.from(null))
        assertFalse(DraftFields(totalMinor = 3_482).toString().contains("3482"))
    }
}
