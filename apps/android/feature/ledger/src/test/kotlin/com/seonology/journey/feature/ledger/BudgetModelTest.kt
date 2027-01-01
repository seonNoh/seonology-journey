package com.seonology.journey.feature.ledger

import com.seonology.journey.core.database.CategoryTotal
import com.seonology.journey.core.database.Spending
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Test
import java.time.LocalDate
import java.time.YearMonth

class BudgetModelTest {
    private val fixtures = LedgerFixtures()
    private val period = LedgerPeriods.month(YearMonth.of(2020, 12), 1)
    private val today = LocalDate.of(2020, 12, 10)

    @Test
    fun `월말 예상, 초과 예상일, 하루 권장액을 계산한다`() {
        val status = BudgetModel.status(
            listOf(LedgerFixtures.budget(null, 300_000)), Spending(100_000, 50_000), LedgerFixtures.summary(), PastSpendingPace(), period, today,
        )!!
        assertEquals(50, status.percent)
        assertEquals(120_000L, status.result.remaining) // 300,000 - 150,000 - 남은 정기 지출 30,000
        assertEquals(390_000L, status.result.forecast) // 180,000 + 하루 10,000 x 21일
        assertEquals(22, status.result.overDay)
        assertEquals(5_681L, BudgetModel.allowance(status, 5_000, period, today)) // (120,000 + 5,000) / 22일
        assertNull(BudgetModel.allowance(status, 0, period, LocalDate.of(2021, 1, 1)))
    }

    @Test
    fun `서버의 요약을 받지 못했으면 남은 정기 지출을 0으로 본다`() {
        assertEquals(0L, BudgetModel.fixedLeft(null))
        assertEquals(30_000L, BudgetModel.fixedLeft(LedgerFixtures.summary()))
        assertNull(BudgetModel.status(emptyList(), Spending(1, 0), LedgerFixtures.summary(), PastSpendingPace(), period, today))
    }

    @Test
    fun `이월한 금액은 예산에 더한다`() {
        val line = BudgetModel.lines(listOf(LedgerFixtures.budget("food", 40_000, carried = -5_000)), listOf(CategoryTotal("food", 36_000, 3)), fixtures.book).single()
        assertEquals(35_000L to -1_000L, line.limit to line.left)
    }

    @Test
    fun `상위 분류의 예산에는 하위 분류의 지출도 센다`() {
        val totals = listOf(CategoryTotal("food", 1_000, 1), CategoryTotal("grocery", 2_000, 1), CategoryTotal("move", 500, 1))
        assertEquals(3_000L, BudgetModel.spent("food", totals, fixtures.book))
        assertEquals(2_000L, BudgetModel.spent("grocery", totals, fixtures.book))
        // 내 개인 예산은 공동 지출과 비교하지 않는다.
        assertNull(BudgetModel.lines(listOf(LedgerFixtures.budget("food", 9_000, owner = "a")), totals, fixtures.book).single().left)
    }

    @Test
    fun `지난 3개월의 중앙값으로 채우고 내 개인 예산은 그대로 둔다`() {
        val current = listOf(LedgerFixtures.budget("food", 1, rollover = "both"), LedgerFixtures.budget("move", 7_000, owner = "a")).map(BudgetModel::input)
        fun month(food: Long, move: Long) = listOf(CategoryTotal("food", food, 1), CategoryTotal("move", move, 1))
        val filled = BudgetModel.medians(current, listOf(month(30_000, 1_000), month(50_000, 3_000), emptyList()), fixtures.book)
        assertEquals(
            listOf(Triple(null, null, 42_000L), Triple("food", null, 40_000L), Triple("move", "a", 7_000L)), filled.map { Triple(it.categoryId, it.ownerSub, it.amount.minor) },
        )
        assertEquals("both", filled[1].rollover?.value)
        assertEquals(emptyList<Any>(), BudgetModel.medians(current, listOf(emptyList(), emptyList()), fixtures.book))
    }

    @Test
    fun `하루 중앙값에서 고정비, 여행, 일회성 지출을 뺀다`() {
        val month = LedgerPeriod(LocalDate.of(2020, 11, 1), LocalDate.of(2020, 11, 3))
        val rows = listOf(
            fixtures.row("1", "가", 1_000, on = "2020-11-01"), fixtures.row("2", "나", 3_000, on = "2020-11-02"), fixtures.row("3", "다", 80_000, "rent", "2020-11-02"),
            fixtures.row("4", "라", 9_000, on = "2020-11-03", trip = "t1"), fixtures.row("5", "마", 9_000, on = "2020-11-03").copy(oneOff = true),
            fixtures.row("6", "바", 500, on = "2020-11-02", type = "refund"),
        )
        // 1일 1,000 / 2일 2,500 / 3일 0
        assertEquals(PastSpendingPace(1_000, 1), BudgetModel.pace(rows, listOf(month, LedgerPeriod(LocalDate.of(2020, 10, 1), LocalDate.of(2020, 10, 31))), fixtures.book))
    }

    @Test
    fun `한 줄을 바꿔도 나머지 예산을 그대로 보낸다`() {
        val current = listOf(LedgerFixtures.budget(null, 300_000), LedgerFixtures.budget("food", 40_000)).map(BudgetModel::input)
        val changed = LedgerFixtures.budget("food", 45_000).let(BudgetModel::input)
        assertEquals(listOf(300_000L, 45_000L), BudgetModel.put(current, changed).map { it.amount.minor })
        assertEquals(listOf(300_000L), BudgetModel.remove(current, changed).map { it.amount.minor })
    }
}
