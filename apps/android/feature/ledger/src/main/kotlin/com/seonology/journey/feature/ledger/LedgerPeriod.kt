package com.seonology.journey.feature.ledger

import java.time.DayOfWeek
import java.time.LocalDate
import java.time.YearMonth
import java.time.temporal.ChronoUnit
import java.time.temporal.TemporalAdjusters

/** 거래 목록의 기간 단위 */
enum class LedgerView { DAY, WEEK, MONTH, YEAR }

/** 양 끝을 포함하는 기간 */
data class LedgerPeriod(val from: LocalDate, val to: LocalDate) {
    val days: Int get() = ChronoUnit.DAYS.between(from, to).toInt() + 1

    operator fun contains(date: LocalDate) = date in from..to
}

/** 가계부의 한 달은 가구 설정의 시작일부터이다. 시작일이 25일이면 1월 24일은 12월분이다. */
object LedgerPeriods {
    fun monthOf(date: LocalDate, startDay: Int): YearMonth =
        YearMonth.from(date).let { if (date.dayOfMonth >= start(startDay)) it else it.minusMonths(1) }

    fun month(month: YearMonth, startDay: Int): LedgerPeriod =
        LedgerPeriod(month.atDay(start(startDay)), month.plusMonths(1).atDay(start(startDay)).minusDays(1))

    /** [on]이 들어 있는 기간. 한 주는 웹과 같이 일요일부터이다. */
    fun of(view: LedgerView, on: LocalDate, startDay: Int): LedgerPeriod = when (view) {
        LedgerView.DAY -> LedgerPeriod(on, on)
        LedgerView.WEEK -> on.with(TemporalAdjusters.previousOrSame(DayOfWeek.SUNDAY)).let { LedgerPeriod(it, it.plusDays(6)) }
        LedgerView.MONTH -> month(monthOf(on, startDay), startDay)
        LedgerView.YEAR -> monthOf(on, startDay).year.let {
            LedgerPeriod(month(YearMonth.of(it, 1), startDay).from, month(YearMonth.of(it, 12), startDay).to)
        }
    }

    /** [count]만큼 앞이나 뒤에 있는 기간의 날짜 */
    fun shift(view: LedgerView, on: LocalDate, startDay: Int, count: Long): LocalDate = when (view) {
        LedgerView.DAY -> on.plusDays(count)
        LedgerView.WEEK -> on.plusWeeks(count)
        LedgerView.MONTH -> month(monthOf(on, startDay).plusMonths(count), startDay).from
        LedgerView.YEAR -> month(monthOf(on, startDay).plusYears(count), startDay).from
    }

    /** 서버는 1일부터 28일까지만 받는다. */
    private fun start(day: Int) = day.coerceIn(1, 28)
}
