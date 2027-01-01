package com.seonology.journey.feature.ledger

import com.seonology.journey.core.database.MerchantRow
import com.seonology.journey.core.model.Money
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test
import java.time.Instant

class EntryDefaultsTest {
    private val fixtures = LedgerFixtures()
    private val book = fixtures.book
    private val during: Instant = Instant.parse("2020-12-14T03:00:00Z")
    private val after: Instant = Instant.parse("2020-12-20T03:00:00Z")

    private fun past(merchant: String, category: String, account: String = "card", currency: String = "JPY") =
        PastSpending(merchant, null, category, account, currency, null)

    private fun state(form: EntryForm = EntryForm(), at: Instant = during, zone: String = "Asia/Tokyo", past: List<PastSpending> = emptyList(), opened: String? = null) =
        ExpenseEntryState(book, form, opened, at, zone, past)

    @Test
    fun `분류는 사람이 만든 규칙, 배운 규칙, 가게의 기본 분류, 지난 지출의 순서로 고른다`() {
        val user = LedgerFixtures.rule("r1", "골목", "tax", priority = 200)
        val learned = LedgerFixtures.rule("r2", "골목", "move", source = "learned", priority = 1)
        val merchant = MerchantRow("m1", "골목 식당", null, "골목식당", null, "grocery", "{}")
        val spent = listOf(past("다른 가게", "rent"), past("골목 식당", "food"))
        assertEquals("tax", EntryDefaults.category("골목 식당", merchant, listOf(learned, user), spent, book))
        assertEquals("move", EntryDefaults.category("골목 식당", merchant, listOf(learned, user.copy(enabled = false)), spent, book))
        assertEquals("grocery", EntryDefaults.category("골목 식당", merchant, emptyList(), spent, book))
        assertEquals("food", EntryDefaults.category("골목 식당", null, emptyList(), spent, book))
        assertEquals("rent", EntryDefaults.category("", null, emptyList(), spent, book))
        // 보관한 분류와 수입 분류는 고르지 않는다.
        assertNull(EntryDefaults.category("골목 식당", null, listOf(user.copy(categoryId = "old")), listOf(past("골목 식당", "salary")), book))
    }

    @Test
    fun `여행 중이면 여행과 여행지의 통화로 시작한다`() {
        assertEquals("t1" to "JPY", state(zone = "Asia/Seoul").let { it.trip?.id to it.currency })
        assertEquals(null to "KRW", state(at = after, zone = "Asia/Seoul").let { it.trip?.id to it.currency })
        // 여행에서 열었으면 끝난 여행이어도 그 여행이다. 시간대는 휴대폰의 것을 쓴다.
        val later = state(at = after, zone = "Asia/Seoul", opened = "t1")
        assertEquals("t1" to "Asia/Seoul", later.trip?.id to later.zone)
        assertNull(state(EntryForm(tripChosen = true)).trip)
    }

    @Test
    fun `여행 중에 낸 고정비는 여행에 넣지 않는다`() {
        assertNull(state(EntryForm(categoryId = "rent")).trip)
        assertEquals("t1", state(EntryForm(categoryId = "rent", tripChosen = true, tripId = "t1")).trip?.id)
    }

    @Test
    fun `계정은 같은 가게, 같은 통화의 순서로 고르고 상대의 계정도 고를 수 있다`() {
        val spent = listOf(past("다른 가게", "food", "bank"), past("골목 식당", "food", "card"))
        assertEquals("card", EntryDefaults.account("골목 식당", "JPY", spent, book.payable))
        assertEquals("bank", EntryDefaults.account("", "JPY", spent, book.payable))
        assertEquals("won", EntryDefaults.account("", "KRW", spent, book.payable))
        assertTrue(book.payable.any { it.id == "hers" })
    }

    @Test
    fun `나만 보는 계정으로 내면 비공개가 기본이고 직접 끌 수 있다`() {
        assertTrue(state(EntryForm(accountId = "secret")).private)
        assertFalse(state(EntryForm(accountId = "secret", private = false)).private)
        assertFalse(state(EntryForm(accountId = "card")).private)
    }

    @Test
    fun `환율이 없는 통화는 엔 계정과 엔 금액이 있어야 저장한다`() {
        val form = EntryForm(amount = "500", currency = "TWD", categoryId = "food", accountId = "won")
        val missing = state(form)
        assertTrue(missing.accounts.all { it.currency == Money.JPY })
        assertEquals(R.string.ledger_problem_yen, missing.problem)
        assertEquals(2_345L, state(form.copy(yen = "2345")).expense()?.yen)
    }

    @Test
    fun `저장할 수 없는 까닭을 하나씩 알린다`() {
        assertEquals(R.string.ledger_problem_amount, state(EntryForm(amount = "0")).problem)
        assertEquals(R.string.ledger_problem_category, state(EntryForm(amount = "100")).problem)
        assertNull(state(EntryForm(amount = "100", categoryId = "food")).problem)
    }
}
