package com.seonology.journey.feature.ledger

import com.seonology.journey.core.model.Money
import com.seonology.journey.core.sync.LedgerEdits
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonPrimitive
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test
import java.time.LocalDate
import java.time.LocalTime

/** 서버에 보내는 칸. 바꾸지 않은 칸을 보내면 상대의 수정과 거짓 충돌이 생긴다. */
class LedgerChangesTest {
    private val fixtures = LedgerFixtures()
    private val card = fixtures.accounts.first { it.id == "card" }

    @Test
    fun `계정은 바꾼 칸만 보낸다`() {
        val form = AccountForm.of(card)
        assertNull(form.changes(card))
        assertEquals(json("""{"fx_fee_bps":363}"""), form.copy(fee = "3.63").changes(card))
        assertEquals(json("""{"closed_at":"2020-12-14"}"""), form.copy(closed = true).changes(card, LocalDate.of(2020, 12, 14)))
        assertNull(form.copy(mask = "12345").changes(card))
        assertNull(form.copy(closingDay = "32").changes(card))
    }

    @Test
    fun `새 계정에는 종류, 통화, 주인과 처음 잔액을 넣는다`() {
        val fields = AccountForm(name = " 새 통장 ", currency = "KRW", ownerSub = "a", opening = "50000").changes(null, LocalDate.of(2020, 12, 14))!!
        assertEquals("새 통장", fields.string("name"))
        assertEquals(listOf("bank", "KRW", "a", "50000", "2020-12-14"), listOf("kind", "currency", "owner_sub", "opening_minor", "opening_on").map(fields::string))
        assertFalse("closing_day" in fields)
    }

    @Test
    fun `규칙은 만들 때만 대상과 지난 거래 적용을 보낸다`() {
        val rule = LedgerFixtures.rule("r1", "골목", "food")
        assertNull(RuleForm.of(rule).changes(rule))
        assertEquals(json("""{"enabled":false}"""), RuleForm.of(rule).copy(enabled = false).changes(rule))
        val created = RuleForm(value = "골목", categoryId = "food", past = true).changes(null)!!
        assertEquals(listOf("merchant", "contains", "true"), listOf("field", "operator", "apply_to_past").map(created::string))
        assertNull(RuleForm(value = "골목").changes(null))
    }

    @Test
    fun `직접 지정한 비율은 두 사람의 합이 100퍼센트이다`() {
        val row = fixtures.household()
        val form = HouseholdForm.of(row, "a")
        assertNull(form.changes(row, "a", "b"))
        assertEquals(json("""{"month_start_day":25}"""), form.copy(startDay = 25).changes(row, "a", "b"))
        assertEquals(json("""{"share_mode":"custom","share_bps":{"a":6050,"b":3950}}"""), form.copy(mode = "custom", myShare = "60.5").changes(row, "a", "b"))
        // 소득 비례의 비율은 서버가 정한다.
        assertEquals(json("""{"share_mode":"income"}"""), form.copy(mode = "income").changes(row, "a", "b"))
        assertNull(form.copy(mode = "custom", myShare = "101").changes(row, "a", "b"))
    }

    @Test
    fun `지출은 계정과 분류의 번호만 보내고 직접 넣은 엔 금액은 계정 금액으로 보낸다`() {
        val expense = NewExpense(Money(1_200, "JPY"), "card", "food", LocalDate.of(2020, 12, 14), LocalTime.of(12, 10), "Asia/Tokyo", merchant = "골목 식당")
        val body = expense.change(mapOf("a" to 5_000, "b" to 5_000)).body
        assertEquals(listOf("card", "food", "2020-12-14T12:10:00+09:00", "shared"), listOf("account_id", "category_id", "occurred_at", "scope").map(body::string))
        assertFalse("shares" in body || "entries" in body)

        val manual = expense.copy(money = Money(50_000, "TWD"), yen = 2_345).change()
        assertEquals(json("""{"x":[{"account_id":"card","amount_minor":-2345,"original":{"minor":-50000,"currency":"TWD"}}]}""")["x"], manual.body["entries"])
        assertFalse("account_id" in manual.body || "base_minor_jpy" in manual.body || "computed_for" in manual.body)
        assertEquals(JsonPrimitive(2_345L), manual.shown["base_minor_jpy"])
    }

    @Test
    fun `나만 보는 지출은 나누지 않는다`() {
        val expense = NewExpense(Money(1, "JPY"), "secret", "food", LocalDate.of(2020, 12, 14), LocalTime.NOON, "Asia/Tokyo", private = true)
        val created = expense.change(mapOf("a" to 5_000, "b" to 5_000))
        assertEquals("personal" to "private", created.body.string("scope") to created.body.string("visibility"))
        assertEquals(JsonNull, TransactionFields.visibility(private = true)["beneficiary_sub"])
    }

    @Test
    fun `나눈 분류는 splits로 고치고 지출은 양수, 환불은 음수로 보낸다`() {
        val money = Money(1_000, "JPY")
        assertEquals(setOf("category_id"), TransactionFields.category("expense", money, "food", wasSplit = false).keys)
        assertEquals(json("""{"splits":[{"category_id":"food","amount_minor":1000}]}"""), TransactionFields.category("expense", money, "food", wasSplit = true))
        assertEquals(json("""{"splits":[{"category_id":"food","amount_minor":-1000}]}"""), TransactionFields.category("refund", money, "food", wasSplit = true))
    }

    @Test
    fun `상대의 개인 계정으로 낸 거래는 금액과 계정을 고치지 못한다`() {
        val mine = fixtures.transaction(fixtures.row("1", "가", 1_000))
        val unknown = fixtures.transaction(fixtures.row("2", "나", 1_000, account = "hidden-account"))
        assertTrue(setOf(DetailEdit.AMOUNT, DetailEdit.ACCOUNT, DetailEdit.VISIBILITY).all { it in TransactionEdits.editable(mine, fixtures.book, mine = true) })
        val limited = TransactionEdits.editable(unknown, fixtures.book, mine = false)
        assertTrue(DetailEdit.CATEGORY in limited)
        assertTrue(listOf(DetailEdit.AMOUNT, DetailEdit.ACCOUNT, DetailEdit.VISIBILITY).none { it in limited })
    }

    @Test
    fun `이체는 두 계정의 합이 0이다`() {
        val fields = TransactionEdits.transfer(Money(5_000, "JPY"), "bank", "card")
        assertEquals(json("""{"x":[{"account_id":"bank","amount_minor":-5000},{"account_id":"card","amount_minor":5000}]}""")["x"], fields["entries"])
        assertEquals(setOf("total", "entries"), LedgerEdits.updateTransaction("1", fields).fields.keys)
    }

    @Test
    fun `충돌은 값이 다른 칸만 보여 준다`() {
        val mine = json("""{"version":3,"category_id":"food","occurred_at":"2020-12-14T03:10:00Z","note":"점심","splits":[{"category_id":"food","amount_minor":700}]}""")
        val theirs = json(
            """{"version":4,"category_id":"move","occurred_at":"2020-12-14T12:10:00+09:00","note":"점심",
            "splits":[{"id":"s","category_id":"food","amount_minor":700,"base_minor_jpy":700,"currency":"JPY"}]}""",
        )
        assertEquals(listOf(LedgerDiff("category_id", JsonPrimitive("food"), JsonPrimitive("move"))), LedgerProblems.diffs(mine, theirs))
    }
}
