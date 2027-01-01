package com.seonology.journey.feature.trips

import com.seonology.journey.api.model.TripLedgerSummary
import com.seonology.journey.core.database.BudgetRow
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Test

class TripExpensesTest {
    private fun budget(minor: Long, currency: String = "JPY", category: String? = null) =
        BudgetRow("b-$category-$currency", "trip", null, "t1", category, null, minor, currency, "none", 0, "{}")

    private fun summary(budget: Long?, reserved: Long) = decode<TripLedgerSummary>(
        """{"trip_id":"t1","budgets":[],"spent":[],"spent_minor_jpy":999999,"reserved_minor_jpy":$reserved,"days_left":2,"categories":[],"days":[],"people":[],
        "per_day_minor_jpy":0,"past_trip_count":0${if (budget == null) "" else ""","budget_minor_jpy":$budget"""}}""",
    )!!

    @Test
    fun `남은 돈은 예산에서 휴대폰의 합계와 결제 전 예약금을 뺀 값이다`() {
        val budget = TripBudget.of(listOf(budget(100_000), budget(30_000, category = "food")), spent = 40_000, summary(budget = 100_000, reserved = 25_000))!!
        assertEquals(35_000L, budget.left)
        assertEquals(65, budget.percent)
    }

    @Test
    fun `현지 통화의 예산은 서버가 환산한 값을 쓴다`() {
        assertEquals(158_000L, TripBudget.of(listOf(budget(100_000), budget(550_000, "KRW")), 0, summary(158_000, 0))?.limit)
        assertNull(TripBudget.of(listOf(budget(550_000, "KRW")), 0, null))
    }

    @Test
    fun `서버의 요약을 받지 못했으면 예약금을 0으로 본다`() {
        assertEquals(60_000L, TripBudget.of(listOf(budget(100_000)), 40_000, null)?.left)
        assertNull(TripBudget.of(emptyList(), 40_000, null))
    }

    @Test
    fun `예산을 넘으면 막대는 100퍼센트이고 남은 돈은 음수이다`() {
        val budget = TripBudget.of(listOf(budget(10_000)), 12_000, null)!!
        assertEquals(100 to -2_000L, budget.percent to budget.left)
    }
}
