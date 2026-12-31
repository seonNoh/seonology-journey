package com.seonology.journey.feature.trips

import com.seonology.journey.core.model.TripInfo
import java.time.DayOfWeek
import java.time.LocalDate
import java.time.YearMonth
import java.time.temporal.ChronoUnit
import java.time.temporal.TemporalAdjusters

/** 한 주에 그리는 여행 막대. [first]와 [last]는 0부터 6까지의 칸, [lane]은 위에서부터의 줄이다. */
data class TripBar(
    val tripId: String,
    val first: Int,
    val last: Int,
    val lane: Int,
    /** 여행이 이 주에 시작하거나 끝나는지. 이어지는 쪽의 끝은 둥글게 그리지 않는다. */
    val starts: Boolean,
    val ends: Boolean,
)

data class CalendarWeek(val days: List<LocalDate>, val bars: List<TripBar>) {
    val lanes: Int get() = (bars.maxOfOrNull { it.lane } ?: -1) + 1
}

object CalendarMonth {
    /** [month]의 날짜가 들어 있는 주만. 첫째 주와 마지막 주의 빈칸은 앞뒤 달의 날짜로 채운다. */
    fun weeks(month: YearMonth, trips: List<TripInfo>, firstDay: DayOfWeek = DayOfWeek.SUNDAY): List<CalendarWeek> {
        val start = month.atDay(1).with(TemporalAdjusters.previousOrSame(firstDay))
        return generateSequence(start) { it.plusWeeks(1) }
            .takeWhile { !it.isAfter(month.atEndOfMonth()) }
            .map { first -> CalendarWeek(List(7) { first.plusDays(it.toLong()) }, bars(first, trips)) }
            .toList()
    }

    /** [month]에 하루라도 걸치는 여행. 시작한 순서 */
    fun <T : TripInfo> inMonth(month: YearMonth, trips: List<T>): List<T> = trips
        .filter { trip -> range(trip)?.let { (from, to) -> !from.isAfter(month.atEndOfMonth()) && !to.isBefore(month.atDay(1)) } == true }
        .sortedWith(compareBy({ it.startDate }, { it.id }))

    /** 겹치는 여행은 서로 다른 줄에 놓는다. */
    private fun bars(first: LocalDate, trips: List<TripInfo>): List<TripBar> {
        val last = first.plusDays(6)
        val laneEnds = mutableListOf<Int>()
        return trips.mapNotNull { trip -> range(trip)?.let { trip.id to it } }
            .filter { (_, range) -> !range.first.isAfter(last) && !range.second.isBefore(first) }
            .sortedWith(compareBy({ it.second.first }, { it.first }))
            .map { (id, range) ->
                val from = ChronoUnit.DAYS.between(first, maxOf(range.first, first)).toInt()
                val to = ChronoUnit.DAYS.between(first, minOf(range.second, last)).toInt()
                val free = laneEnds.indexOfFirst { it < from }
                val lane = if (free >= 0) free else laneEnds.size
                if (free >= 0) laneEnds[free] = to else laneEnds += to
                TripBar(id, from, to, lane, starts = !range.first.isBefore(first), ends = !range.second.isAfter(last))
            }
    }

    /** 날짜를 읽을 수 없거나 종료일이 앞서는 여행은 그리지 않는다. */
    private fun range(trip: TripInfo): Pair<LocalDate, LocalDate>? {
        val from = TripForm.date(trip.startDate) ?: return null
        val to = TripForm.date(trip.endDate) ?: return null
        return (from to to).takeUnless { to.isBefore(from) }
    }
}
