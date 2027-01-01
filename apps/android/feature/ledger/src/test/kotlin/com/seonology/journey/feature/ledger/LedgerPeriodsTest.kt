package com.seonology.journey.feature.ledger

import com.seonology.journey.api.model.Settlement
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Test
import java.time.LocalDate
import java.time.YearMonth

class LedgerPeriodsTest {
    private fun date(text: String) = LocalDate.parse(text)
    private fun period(from: String, to: String) = LedgerPeriod(date(from), date(to))

    @Test
    fun `한 달은 가구 설정의 시작일부터이다`() {
        assertEquals(YearMonth.of(2020, 12), LedgerPeriods.monthOf(date("2021-01-24"), 25))
        assertEquals(YearMonth.of(2021, 1), LedgerPeriods.monthOf(date("2021-01-25"), 25))
        assertEquals(period("2021-01-25", "2021-02-24"), LedgerPeriods.month(YearMonth.of(2021, 1), 25))
        assertEquals(period("2021-02-01", "2021-02-28"), LedgerPeriods.month(YearMonth.of(2021, 2), 1))
    }

    @Test
    fun `일, 주, 년의 기간을 구한다`() {
        val on = date("2020-12-16") // 수요일
        assertEquals(period("2020-12-16", "2020-12-16"), LedgerPeriods.of(LedgerView.DAY, on, 1))
        assertEquals(period("2020-12-13", "2020-12-19"), LedgerPeriods.of(LedgerView.WEEK, on, 1))
        assertEquals(period("2020-01-25", "2021-01-24"), LedgerPeriods.of(LedgerView.YEAR, on, 25))
    }

    @Test
    fun `앞뒤 기간으로 옮긴다`() {
        assertEquals(date("2021-01-25"), LedgerPeriods.shift(LedgerView.MONTH, date("2020-12-31"), 25, 1))
        assertEquals(date("2020-12-09"), LedgerPeriods.shift(LedgerView.WEEK, date("2020-12-16"), 1, -1))
        assertEquals(date("2019-12-01"), LedgerPeriods.shift(LedgerView.YEAR, date("2020-12-16"), 1, -1))
    }

    @Test
    fun `정산은 지난 정산의 다음 날부터 시작한다`() {
        val today = date("2020-12-14")
        fun done(from: String, to: String) = Settlement("s-$to", from, to, "a", "b", 1_000, "2020-12-01T00:00:00Z")
        assertEquals(period("2020-12-01", "2020-12-14"), SettlementRange.default(emptyList(), today, 1))
        assertEquals(period("2020-12-06", "2020-12-14"), SettlementRange.default(listOf(done("2020-10-01", "2020-10-31"), done("2020-11-01", "2020-12-05")), today, 1))
        assertEquals(period("2020-12-01", "2020-12-14"), SettlementRange.default(listOf(done("2020-12-01", "2020-12-14")), today, 1))
    }
}
