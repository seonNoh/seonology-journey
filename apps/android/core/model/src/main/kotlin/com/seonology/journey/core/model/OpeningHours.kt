package com.seonology.journey.core.model

import java.time.DayOfWeek
import java.time.LocalDate
import java.time.LocalDateTime
import java.util.Locale

/**
 * OSM `opening_hours`에서 자주 쓰는 형식으로 지금 영업 중인지 구한다. 서버의 `application/discover/hours.go`와 같은 형식을 읽는다.
 *
 * 요일(`Mo-Fr`, `Tu[1,3]`), 달과 날짜(`Apr-Oct`, `Dec 29-Jan 03`), 시각(`09:00-17:00`, `18:00-26:00`, `17:00+`), `24/7`, `off`를 읽는다.
 * 해, 주 번호, 일출과 일몰, 따옴표 설명, `||`가 있으면 읽지 않는다.
 */
object OpeningHours {
    /**
     * 영업 중이면 true, 닫힌 것이 확실하면 false, 모르면 null이다. [at]은 현지 시각이다.
     * 공휴일 달력이 없으므로, 공휴일(`PH`, `SH`)의 영업시간이 따로 적힌 곳은 닫힌 것으로 계산돼도 null을 돌려준다.
     */
    fun isOpen(text: String?, at: LocalDateTime): Boolean? {
        val rules = text?.let(::parse) ?: return null
        var unsure = false
        for (before in 1L downTo 0L) {
            val day = at.toLocalDate().minusDays(before)
            for (span in spans(rules, day)) {
                val start = day.atStartOfDay().plusMinutes(span.start.toLong())
                if (at < start) continue
                if (at < day.atStartOfDay().plusMinutes(span.end.toLong())) return true
                // 마감이 정해지지 않은 곳은 다음 날 새벽 5시까지 열려 있을 수 있다.
                if (span.openEnd && at < day.plusDays(1).atTime(5, 0)) unsure = true
            }
        }
        return if (unsure || rules.any { it.holiday && !it.off }) null else false
    }

    private class Rule(
        val dates: List<IntRange>,
        val days: List<Days>,
        val holiday: Boolean,
        val spans: List<Span>,
        val off: Boolean,
        /** 쉼표로 이은 규칙. 앞 규칙의 시각을 지우지 않고 더한다. */
        val follow: Boolean,
    ) {
        fun matches(day: LocalDate): Boolean {
            if (holiday && days.isEmpty()) return false // 공휴일에만 적용하는 규칙
            val date = day.monthValue * 100 + day.dayOfMonth
            return (dates.isEmpty() || dates.any { if (it.first <= it.last) date in it else date >= it.first || date <= it.last }) &&
                (days.isEmpty() || days.any { day in it })
        }
    }

    /** [nth]는 그 달의 몇 번째 요일인지이다. 음수는 끝에서부터 센다. */
    private class Days(val from: Int, val to: Int, val nth: List<Int>) {
        operator fun contains(day: LocalDate): Boolean {
            if ((day.dayOfWeek.ordinal - from + 7) % 7 > (to - from + 7) % 7) return false
            return nth.isEmpty() || (day.dayOfMonth - 1) / 7 + 1 in nth || -((day.lengthOfMonth() - day.dayOfMonth) / 7 + 1) in nth
        }
    }

    /** 그날 자정부터의 분. 자정을 넘기면 [end]가 1440보다 크다. */
    private class Span(val start: Int, val end: Int, val openEnd: Boolean)

    private const val DAY_MINUTES = 24 * 60
    private val WHOLE_DAY = listOf(Span(0, DAY_MINUTES, false))
    private val WEEKDAYS = DayOfWeek.entries.map { it.name.take(2).lowercase(Locale.ROOT) }
    private val MONTHS = listOf("jan", "feb", "mar", "apr", "may", "jun", "jul", "aug", "sep", "oct", "nov", "dec")

    /** 그날 시작하는 영업 시간. 뒤의 규칙이 앞의 규칙을 대신한다. */
    private fun spans(rules: List<Rule>, day: LocalDate): List<Span> = rules.filter { it.matches(day) }.fold(emptyList()) { spans, rule ->
        when {
            rule.off -> emptyList()
            rule.follow -> spans + rule.spans
            else -> rule.spans
        }
    }

    /** 모르는 형식이 하나라도 있으면 null이다. */
    private fun parse(text: String): List<Rule>? {
        if ("||" in text) return null
        val rules = mutableListOf<Rule>()
        try {
            for (part in text.lowercase(Locale.ROOT).replace(Regex("[–—~]"), "-").split(';')) {
                val reader = Reader(part.trim())
                var follow = false
                while (!reader.done) {
                    rules += reader.rule(follow)
                    follow = true
                    reader.space()
                    if (!reader.done) reader.expect(reader.take(","))
                    reader.space()
                }
            }
        } catch (_: Unreadable) {
            return null
        }
        return rules.ifEmpty { null }
    }

    private class Unreadable : Exception() {
        override fun fillInStackTrace(): Throwable = this
    }

    /** 앞에서부터 글자를 읽는다. 선택 항목을 읽지 못하면 위치를 되돌리고, 꼭 있어야 하는 것이 없으면 [Unreadable]을 던진다. */
    private class Reader(private val text: String) {
        private var at = 0
        val done: Boolean get() = at >= text.length
        private val next: Char? get() = text.getOrNull(at)

        fun expect(found: Boolean) {
            if (!found) throw Unreadable()
        }

        private fun <T : Any> need(value: T?): T = value ?: throw Unreadable()

        fun space() {
            while (next?.isWhitespace() == true) at++
        }

        fun take(prefix: String): Boolean = text.startsWith(prefix, at).also { if (it) at += prefix.length }

        /** 공백 뒤에 [prefix]가 있으면 그 뒤의 공백까지 읽는다. */
        private fun separator(prefix: String): Boolean {
            val before = at
            space()
            if (take(prefix)) {
                space()
                return true
            }
            at = before
            return false
        }

        /** 목록에 있는 낱말의 순서. `monday`처럼 더 긴 낱말이면 읽지 않는다. */
        private fun word(names: List<String>): Int? {
            val index = names.indexOfFirst { text.startsWith(it, at) && text.getOrNull(at + it.length)?.let { c -> c in 'a'..'z' } != true }
            if (index < 0) return null
            at += names[index].length
            return index
        }

        private fun number(): Int? {
            val digits = text.drop(at).takeWhile { it in '0'..'9' }
            if (digits.length !in 1..2) return null
            at += digits.length
            return digits.toInt()
        }

        fun rule(follow: Boolean): Rule {
            if (take("24/7")) return Rule(emptyList(), emptyList(), false, WHOLE_DAY, off = false, follow)
            val dates = dates()
            space()
            if (dates.isNotEmpty() && take(":")) space()
            val (days, holiday) = days()
            space()
            if ((holiday || days.isNotEmpty()) && take(":")) space()
            if (word(listOf("off", "closed")) != null) return Rule(dates, days, holiday, emptyList(), off = true, follow)
            val spans = times()
            val open = word(listOf("open")) != null
            // 시각이 없으면 하루 종일이다. 「Mo-Fr」처럼 조건만 있어도 연다는 뜻이다.
            expect(spans.isNotEmpty() || open || holiday || dates.isNotEmpty() || days.isNotEmpty())
            return Rule(dates, days, holiday, spans.ifEmpty { WHOLE_DAY }, off = false, follow)
        }

        private fun dates(): List<IntRange> {
            val list = mutableListOf<IntRange>()
            while (true) {
                val month = word(MONTHS)
                if (month == null) {
                    expect(list.isEmpty())
                    return list
                }
                val day = dayOfMonth()
                val from = (month + 1) * 100 + (day ?: 1)
                var to = (month + 1) * 100 + (day ?: 31)
                if (separator("-")) {
                    val last = word(MONTHS)
                    to = if (last != null) {
                        (last + 1) * 100 + (dayOfMonth() ?: 31)
                    } else {
                        expect(day != null)
                        (month + 1) * 100 + need(dayOfMonth())
                    }
                }
                list += from..to
                if (!separator(",")) return list
            }
        }

        /** 「Mar 10:00-17:00」의 10은 날짜로 읽지 않는다. */
        private fun dayOfMonth(): Int? {
            val before = at
            space()
            val day = number()
            if (day != null && day in 1..31 && next != ':') return day
            at = before
            return null
        }

        private fun days(): Pair<List<Days>, Boolean> {
            val list = mutableListOf<Days>()
            var holiday = false
            while (true) {
                if (word(listOf("ph", "sh")) != null) {
                    holiday = true
                } else {
                    val from = word(WEEKDAYS) ?: return list to holiday
                    list += when {
                        take("[") -> Days(from, from, nth())
                        separator("-") -> Days(from, need(word(WEEKDAYS)), emptyList())
                        else -> Days(from, from, emptyList())
                    }
                }
                if (!separator(",")) return list to holiday
            }
        }

        private fun nth(): List<Int> {
            val list = mutableListOf<Int>()
            while (true) {
                val sign = if (take("-")) -1 else 1
                val value = need(number()?.takeIf { it in 1..5 })
                list += sign * value
                if (sign > 0 && take("-")) {
                    val last = need(number()?.takeIf { it in value + 1..5 })
                    list += value + 1..last
                }
                if (take("]")) return list
                expect(take(","))
            }
        }

        private fun times(): List<Span> {
            val list = mutableListOf<Span>()
            while (true) {
                val before = at
                val start = clock()
                if (start == null) {
                    // 쉼표 뒤가 시각이 아니면 이어지는 다음 규칙이다. 쉼표 앞으로 되돌린다.
                    at = if (list.isEmpty()) before else text.lastIndexOf(',', before)
                    return list
                }
                list += when {
                    take("+") -> Span(start, start, openEnd = true)
                    separator("-") -> {
                        val end = need(clock())
                        Span(start, if (end <= start) end + DAY_MINUTES else end, take("+"))
                    }
                    else -> throw Unreadable()
                }
                space()
                if (!take(",")) return list
                space()
            }
        }

        /** 숫자로 시작하지 않으면 null. 숫자로 시작했는데 시각이 아니면 읽을 수 없는 형식이다. */
        private fun clock(): Int? {
            if (next?.let { it in '0'..'9' } != true) return null
            val hour = need(number()?.takeIf { it <= 48 })
            expect(take(":"))
            return hour * 60 + need(number()?.takeIf { it < 60 })
        }
    }
}
