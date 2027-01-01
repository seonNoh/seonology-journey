package com.seonology.journey.feature.ledger

import com.seonology.journey.core.model.Money
import java.math.BigInteger
import java.text.NumberFormat
import java.text.Normalizer
import java.util.Locale

/** 가계부에서 쓰는 통화. 서버의 `currencies`와 같다. */
object Currencies {
    val ALL = listOf("JPY", "KRW", "USD", "EUR", "TWD", "THB", "VND", "HKD", "SGD", "GBP", "AUD")

    /** 유럽중앙은행이 고시하지 않아 환산할 수 없는 통화. 엔 금액을 직접 입력한다. */
    private val NOT_QUOTED = setOf("TWD", "VND")

    val QUOTED = ALL.filter { it != Money.JPY && it !in NOT_QUOTED }

    fun needsYen(currency: String) = currency in NOT_QUOTED

    private val BY_ZONE = mapOf(
        "Asia/Tokyo" to "JPY", "Asia/Seoul" to "KRW", "Asia/Taipei" to "TWD", "Asia/Bangkok" to "THB", "Asia/Ho_Chi_Minh" to "VND", "Asia/Saigon" to "VND",
        "Asia/Hong_Kong" to "HKD", "Asia/Singapore" to "SGD", "Europe/London" to "GBP", "Europe/Paris" to "EUR", "Europe/Berlin" to "EUR",
        "Europe/Madrid" to "EUR", "Europe/Rome" to "EUR", "Europe/Amsterdam" to "EUR", "Europe/Vienna" to "EUR", "America/New_York" to "USD",
        "America/Los_Angeles" to "USD", "America/Chicago" to "USD", "Pacific/Honolulu" to "USD", "Pacific/Guam" to "USD", "Australia/Sydney" to "AUD",
        "Australia/Melbourne" to "AUD",
    )

    fun of(zone: String): String? = BY_ZONE[zone]
}

/**
 * 숫자판의 계산. 입력은 `1200+300`처럼 누른 순서 그대로의 글자이고, 값은 통화의 최소 단위 정수이다.
 * 소수 자리가 있는 통화도 글자를 정수로 바꿔 더하므로 반올림이 생기지 않는다.
 */
object MoneyPad {
    const val PLUS = '+'
    const val MINUS = '-'
    const val POINT = '.'

    /** 한 번에 넣을 수 있는 정수 자리. 더해도 Long을 넘지 않는다. */
    private const val MAX_DIGITS = 12
    private val TERM = Regex("""[+-]?[0-9.]+""")
    private val ALLOWED = Regex("""[0-9]*(\.[0-9]*)?([+-][0-9]*(\.[0-9]*)?)*""")

    /** 누를 수 없는 글자이면 [text]를 그대로 돌려준다. */
    fun press(text: String, key: Char, currency: String): String {
        val term = text.takeLastWhile { it != PLUS && it != MINUS }
        val digits = Money.exponent(currency)
        return when (key) {
            in '0'..'9' -> when {
                POINT in term -> if (term.substringAfter(POINT).length < digits) text + key else text
                term == "0" -> text.dropLast(1) + key
                term.length < MAX_DIGITS -> text + key
                else -> text
            }
            POINT -> if (digits == 0 || POINT in term) text else if (term.isEmpty()) text + "0." else text + key
            PLUS, MINUS -> when {
                text.isEmpty() -> text
                term.isEmpty() -> text.dropLast(1) + key
                else -> text.removeSuffix(".") + key
            }
            else -> text
        }
    }

    fun press(text: String, keys: String, currency: String): String = keys.fold(text) { typed, key -> press(typed, key, currency) }

    /** 계산한 값. 아무것도 넣지 않았거나 범위를 넘으면 null이다. 끝에 남은 기호는 없는 것으로 본다. */
    fun value(text: String, currency: String): Long? {
        val terms = TERM.findAll(text).map { it.value }.filter { term -> term.any(Char::isDigit) }.toList()
        if (terms.isEmpty()) return null
        val sum = terms.fold(BigInteger.ZERO) { total, term -> total + minor(term, Money.exponent(currency)) }
        return if (sum.bitLength() < Long.SIZE_BITS) sum.toLong() else null
    }

    private fun minor(term: String, digits: Int): BigInteger {
        val number = term.trimStart(PLUS, MINUS)
        val whole = number.substringBefore(POINT).ifEmpty { "0" }
        val fraction = number.substringAfter(POINT, "").take(digits).padEnd(digits, '0')
        return BigInteger(whole + fraction).let { if (term.startsWith(MINUS)) it.negate() else it }
    }

    /** 통화를 바꾸면 그 통화에 없는 소수 자리를 지운다. */
    fun fit(text: String, currency: String): String {
        val digits = Money.exponent(currency)
        return Regex("""\.([0-9]*)""").replace(text) { if (digits == 0) "" else "." + it.groupValues[1].take(digits) }
    }

    /** 세 자리마다 쉼표를 넣은 글자. 더하거나 빼는 중이면 식을 그대로 보여 준다. */
    fun display(text: String, locale: Locale = Locale.getDefault()): String {
        val format = NumberFormat.getIntegerInstance(locale)
        return Regex("""([0-9]+)(\.[0-9]*)?""").replace(text) { format.format(BigInteger(it.groupValues[1])) + it.groupValues[2] }
            .replace("$MINUS", " − ").replace("$PLUS", " + ").ifEmpty { "0" }
    }

    /** 저장된 금액을 고칠 때의 처음 글자. 소수점 아래가 0이면 쓰지 않는다. */
    fun of(money: Money): String {
        val digits = Money.exponent(money.currency)
        val value = money.minor.toBigInteger().abs().toString().padStart(digits + 1, '0')
        val fraction = value.takeLast(digits).trimEnd('0')
        return value.dropLast(digits) + if (fraction.isEmpty()) "" else "." + value.takeLast(digits)
    }

    /** 글자판으로 쓴 금액. 전각 숫자와 쉼표를 정리하고, 금액이 아닌 글자가 있으면 null이다. */
    fun typed(text: String, currency: String): String? {
        val plain = Normalizer.normalize(text, Normalizer.Form.NFKC).replace(Regex("""[\s,]"""), "")
        return plain.takeIf { ALLOWED.matches(it) }?.let { fit(it, currency) }
    }

    /** 퍼센트 글자를 1만분의 1 단위 정수로 바꾼다. `3.63`은 363이다. 0에서 100까지만 받는다. */
    fun bps(text: String): Int? {
        val match = Regex("""([0-9]{1,3})(?:\.([0-9]{0,2}))?""").matchEntire(Normalizer.normalize(text, Normalizer.Form.NFKC).trim()) ?: return null
        val value = match.groupValues[1].toInt() * 100 + match.groupValues[2].padEnd(2, '0').toInt()
        return value.takeIf { it <= 10_000 }
    }

    fun percent(bps: Int): String {
        val fraction = (bps % 100).toString().padStart(2, '0').trimEnd('0')
        return "${bps / 100}" + if (fraction.isEmpty()) "" else ".$fraction"
    }
}
