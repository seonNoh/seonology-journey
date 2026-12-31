package com.seonology.journey.feature.trips

import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test
import java.time.DayOfWeek
import java.time.LocalDate
import java.time.YearMonth

class CalendarMonthTest {
    private val december = YearMonth.of(2020, 12)

    @Test
    fun `그달의 날짜가 있는 주만 그린다`() {
        val weeks = CalendarMonth.weeks(december, emptyList())
        assertEquals(5, weeks.size)
        assertEquals(LocalDate.of(2020, 11, 29), weeks.first().days.first())
        assertEquals(LocalDate.of(2021, 1, 2), weeks.last().days.last())
        assertEquals(4, CalendarMonth.weeks(YearMonth.of(2021, 2), emptyList(), DayOfWeek.MONDAY).size, "월요일에 시작하는 28일")
    }

    @Test
    fun `주를 넘는 여행은 주마다 막대를 나누고 이어지는 쪽을 표시한다`() {
        val weeks = CalendarMonth.weeks(december, listOf(Fixtures.row("a", "2020-12-25", "2020-12-28")))
        assertEquals(TripBar("a", 5, 6, 0, starts = true, ends = false), weeks[3].bars.single())
        assertEquals(TripBar("a", 0, 1, 0, starts = false, ends = true), weeks[4].bars.single())
    }

    @Test
    fun `겹치는 여행은 다른 줄에 두고 빈 줄은 다시 쓴다`() {
        val week = CalendarMonth.weeks(
            december,
            listOf(Fixtures.row("a", "2020-12-07", "2020-12-09"), Fixtures.row("b", "2020-12-09", "2020-12-10"), Fixtures.row("c", "2020-12-10", "2020-12-11")),
        )[1]
        assertEquals(mapOf("a" to 0, "b" to 1, "c" to 0), week.bars.associate { it.tripId to it.lane })
        assertEquals(2, week.lanes)
    }

    @Test
    fun `달에 하루라도 걸치는 여행을 시작한 순서로 찾는다`() {
        val trips = listOf(
            Fixtures.row("next", "2021-01-01", "2021-01-03"), Fixtures.row("end", "2020-12-31", "2021-01-02"),
            Fixtures.row("start", "2020-11-28", "2020-12-01"), Fixtures.row("before", "2020-11-01", "2020-11-30"),
        )
        assertEquals(listOf("start", "end"), CalendarMonth.inMonth(december, trips).map { it.id })
    }

    @Test
    fun `읽을 수 없는 기간은 그리지 않는다`() {
        val broken = listOf(Fixtures.row("a", "2020-12-10", "2020-12-01"), Fixtures.row("b", "날짜", "2020-12-01"))
        assertTrue(CalendarMonth.weeks(december, broken).all { it.bars.isEmpty() })
        assertTrue(CalendarMonth.inMonth(december, broken).isEmpty())
    }
}
