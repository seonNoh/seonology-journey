package com.seonology.journey.feature.ledger

import com.seonology.journey.api.model.BudgetInput
import com.seonology.journey.api.model.BudgetRollover
import com.seonology.journey.api.model.LedgerSummary
import com.seonology.journey.core.database.BudgetRow
import com.seonology.journey.core.database.CategoryTotal
import com.seonology.journey.core.database.Spending
import com.seonology.journey.core.database.TransactionRow
import com.seonology.journey.core.model.BudgetResult
import com.seonology.journey.core.model.LedgerCalc
import com.seonology.journey.core.model.Money
import java.math.BigInteger
import java.time.LocalDate
import com.seonology.journey.api.model.Money as ApiMoney
import com.seonology.journey.core.model.BudgetInput as CalcInput

/** 지난 3개월의 하루 변동 지출. 지출이 없는 날은 0으로 센다. */
data class PastSpendingPace(val daily: Long = 0, val months: Int = 0)

/** 한 분류의 예산과 쓴 돈. [spent]가 null이면 내 개인 예산처럼 공동 지출과 비교하지 않는 줄이다. */
data class BudgetLine(val budget: BudgetRow, val spent: Long?) {
    /** 배정액에 지난달에서 넘어온 금액을 더한 값 */
    val limit: Long get() = Math.addExact(budget.amountMinor, budget.carriedMinor)
    val left: Long? get() = spent?.let { Math.subtractExact(limit, it) }
}

/** 이번 달의 예산. 쓴 돈은 휴대폰의 합계이고, 남은 정기 지출과 예약금은 서버가 마지막으로 알려 준 값이다. */
data class BudgetStatus(val limit: Long, val spent: Long, val result: BudgetResult) {
    /** 쓴 비율. 소수점 아래는 버린다. */
    val percent: Int get() = BudgetModel.percent(spent, limit)
}

object BudgetModel {
    fun percent(part: Long, whole: Long): Int =
        if (whole <= 0 || part <= 0) 0 else (part.toBigInteger() * HUNDRED / whole.toBigInteger()).min(BigInteger.valueOf(999)).toInt()

    private val HUNDRED: BigInteger = BigInteger.valueOf(100)

    /** 공동의 전체 예산. 분류를 정하지 않은 줄이다. */
    fun whole(rows: List<BudgetRow>): BudgetRow? = rows.find { it.categoryId == null && it.ownerSub == null }

    /** 분류별 줄. 상위 분류의 예산에는 하위 분류의 지출도 들어간다. */
    fun lines(rows: List<BudgetRow>, totals: List<CategoryTotal>, book: LedgerBook): List<BudgetLine> = rows.filter { it != whole(rows) }.map { row ->
        val comparable = row.ownerSub == null && row.currency == Money.JPY && row.categoryId != null
        BudgetLine(row, if (comparable) spent(row.categoryId!!, totals, book) else null)
    }

    fun spent(categoryId: String, totals: List<CategoryTotal>, book: LedgerBook): Long {
        val family = book.family(categoryId)
        return totals.filter { it.categoryId in family }.sumOf { it.spentMinorJpy }
    }

    /**
     * 남은 정기 지출과 예약금. 서버의 남은 돈은 `예산 - 쓴 돈 - 남은 정기 지출`이므로 거꾸로 구한다.
     * 예산이 없을 때는 다가오는 정기 지출을 더한다. 카드 대금은 이미 쓴 날에 지출로 셌으므로 넣지 않는다.
     */
    fun fixedLeft(summary: LedgerSummary?): Long {
        if (summary == null) return 0
        val budget = summary.budgetMinorJpy
        val remaining = summary.remainingMinorJpy
        if (budget != null && remaining != null) return maxOf(0, budget - summary.expenseMinorJpy - remaining)
        return summary.upcoming.filter { it.kind.value == "recurring" && it.dueOn <= summary.to }.sumOf { it.baseMinorJpy }
    }

    /** 전체 예산이 없거나 이번 기간이 아니면 null이다. */
    fun status(rows: List<BudgetRow>, spending: Spending, summary: LedgerSummary?, past: PastSpendingPace, period: LedgerPeriod, today: LocalDate): BudgetStatus? {
        val whole = whole(rows)
        val limit = when {
            whole != null && whole.currency == Money.JPY -> Math.addExact(whole.amountMinor, whole.carriedMinor)
            whole != null -> summary?.budgetMinorJpy // 다른 통화의 예산은 서버가 환산한 값만 쓴다
            else -> null
        } ?: return null
        val day = when {
            today < period.from -> 1
            today > period.to -> period.days
            else -> LedgerPeriod(period.from, today).days
        }
        val result = LedgerCalc.computeBudget(
            CalcInput(
                budget = limit, days = period.days, day = day, variable = maxOf(0, spending.variable),
                // 환불이 더 많은 달에도 쓴 돈의 합은 그대로이다.
                fixed = spending.fixed + minOf(0, spending.variable),
                fixedLeft = fixedLeft(summary), pastDaily = past.daily, months = past.months,
            ),
        )
        return BudgetStatus(limit, Math.addExact(spending.variable, spending.fixed), result)
    }

    /** 하루 권장액. 어제까지의 남은 돈을 오늘을 포함한 남은 날로 나눈다. 지난달이면 null이다. */
    fun allowance(status: BudgetStatus, spentToday: Long, period: LedgerPeriod, today: LocalDate): Long? {
        if (today !in period) return null
        val left = LedgerPeriod(today, period.to).days
        return maxOf(0, Math.addExact(status.result.remaining, spentToday)) / left
    }

    /** [rows]는 [months]의 거래이다. 일회성 지출, 여행 지출, 고정비는 뺀다. 자료가 없는 앞의 달은 세지 않는다. */
    fun pace(rows: List<TransactionRow>, months: List<LedgerPeriod>, book: LedgerBook): PastSpendingPace {
        val spending = rows.filter { (it.type == "expense" || it.type == "refund") && it.status != "voided" }
        val used = months.filter { period -> spending.any { it.bookedOn in "${period.from}".."${period.to}" } }
        if (used.isEmpty()) return PastSpendingPace()
        val byDay = spending.filter { !it.oneOff && it.tripId == null && book.category(it.categoryId)?.costType != "fixed" }
            .groupBy { it.bookedOn }.mapValues { (_, day) -> day.sumOf { signed(it) } }
        val daily = used.flatMap { period -> (0 until period.days).map { byDay["${period.from.plusDays(it.toLong())}"] ?: 0 } }
        return PastSpendingPace(maxOf(0, median(daily)), used.size)
    }

    /** 가운데 값. 두 값의 평균은 반올림한다. */
    fun median(values: List<Long>): Long {
        if (values.isEmpty()) return 0
        val sorted = values.sorted()
        val middle = sorted.size / 2
        if (sorted.size % 2 == 1) return sorted[middle]
        val sum = Math.addExact(sorted[middle - 1], sorted[middle])
        return Math.floorDiv(Math.addExact(sum, 1), 2L)
    }

    /** 저장 요청은 그달의 예산 전체를 바꾸므로 고치지 않은 줄도 그대로 보낸다. */
    fun input(row: BudgetRow) = BudgetInput(
        amount = ApiMoney(row.amountMinor, row.currency), categoryId = row.categoryId, ownerSub = row.ownerSub,
        rollover = BudgetRollover.entries.find { it.value == row.rollover } ?: BudgetRollover.NONE,
    )

    fun put(list: List<BudgetInput>, next: BudgetInput): List<BudgetInput> =
        if (list.any { it.sameTarget(next) }) list.map { if (it.sameTarget(next)) next else it } else list + next

    fun remove(list: List<BudgetInput>, target: BudgetInput): List<BudgetInput> = list.filterNot { it.sameTarget(target) }

    fun BudgetInput.sameTarget(other: BudgetInput) = categoryId == other.categoryId && ownerSub == other.ownerSub

    /**
     * 지난 3개월의 중앙값으로 만든 예산. [months]는 달마다의 분류별 지출이고 기록이 없는 달은 빼고 센다.
     * 분류별 예산이 있으면 그 분류만, 없으면 지출이 있던 모든 분류를 채운다. 내 개인 예산은 그대로 둔다.
     */
    fun medians(current: List<BudgetInput>, months: List<List<CategoryTotal>>, book: LedgerBook): List<BudgetInput> {
        val used = months.filter { it.isNotEmpty() }
        if (used.isEmpty()) return emptyList()
        val shared = current.filter { it.ownerSub == null }
        val targets = shared.mapNotNull { it.categoryId }.ifEmpty { used.flatten().map { it.categoryId }.distinct() }
        fun line(categoryId: String?, values: List<Long>): BudgetInput? {
            val old = shared.find { it.categoryId == categoryId }
            val minor = median(values)
            if (minor <= 0) return old
            return BudgetInput(ApiMoney(minor, Money.JPY), categoryId, null, old?.rollover ?: BudgetRollover.NONE)
        }
        return listOfNotNull(line(null, used.map { month -> month.sumOf { it.spentMinorJpy } })) +
            targets.mapNotNull { id -> line(id, used.map { spent(id, it, book) }) } +
            current.filter { it.ownerSub != null }
    }
}

/** 이 거래로 쓴 엔 금액. 환불은 음수이고 이체, 수입, 취소한 거래는 0이다. */
internal fun signed(row: TransactionRow): Long = when {
    row.status == "voided" -> 0
    row.type == "expense" -> row.baseMinorJpy
    row.type == "refund" -> -row.baseMinorJpy
    else -> 0
}
