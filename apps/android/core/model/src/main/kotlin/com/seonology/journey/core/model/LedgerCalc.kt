package com.seonology.journey.core.model

import java.math.BigDecimal
import java.math.BigInteger
import java.math.RoundingMode
import java.text.Normalizer
import java.util.Locale

/*
 * 인터넷 없이 하는 가계부 계산. 서버와 같은 예시(`ledger.json`)로 시험한다.
 * 금액은 정수와 분수로만 계산하고 마지막에 한 번 반올림한다. 부동소수점 형식은 쓰지 않는다.
 */

/** 분수. 분모는 항상 양수이다. */
private class Fraction(numerator: BigInteger, denominator: BigInteger = BigInteger.ONE) {
    val num: BigInteger = if (denominator.signum() < 0) numerator.negate() else numerator
    val den: BigInteger = denominator.abs().also { require(it.signum() != 0) { "분모가 0" } }

    operator fun plus(o: Fraction) = Fraction(num * o.den + o.num * den, den * o.den)
    operator fun times(o: Fraction) = Fraction(num * o.num, den * o.den)
    operator fun div(o: Fraction) = Fraction(num * o.den, den * o.num)

    fun floor(): BigInteger = num.divideAndRemainder(den).let { (q, r) -> if (r.signum() < 0) q - BigInteger.ONE else q }
    fun ceil(): BigInteger = Fraction(num.negate(), den).floor().negate()
    fun roundHalfUp(): BigInteger = Fraction(num + num + den, den + den).floor()

    companion object {
        fun of(value: Long) = Fraction(value.toBigInteger())
        fun of(value: BigDecimal): Fraction =
            if (value.scale() > 0) Fraction(value.unscaledValue(), BigInteger.TEN.pow(value.scale())) else Fraction(value.toBigIntegerExact())
    }
}

/** [days]일 가운데 [day]일까지 지난 기간의 예산. 뜻은 설계 문서의 「예산」과 같다. */
data class BudgetInput(
    val budget: Long, // B. 배정액 + 이월액
    val days: Int, // D
    val day: Int, // d. 1부터
    val variable: Long, // V. 일회성 큰 지출과 여행 지출을 뺀 변동 지출
    val fixed: Long, // 나머지 지출. variable과 더하면 이번 기간에 쓴 돈 S이다
    val fixedLeft: Long, // F. 아직 나가지 않은 정기 지출과 예약금
    val pastDaily: Long, // 최근 3개월의 하루 중앙값
    val months: Int, // 자료가 있는 달 수
)

data class BudgetResult(
    val remaining: Long,
    val pacePerDay: Long,
    val forecast: Long,
    val over: Long,
    val overDay: Int?,
    val allowanceNextDay: Long?, // 마지막 날이면 null
)

/** 개인 계정에서 낸 공동 지출 */
data class SharedPayment(val payer: String, val total: Long, val bps: Map<String, Int>)

/** 개인 계정에서 낸 개인 지출. [payer]와 [beneficiary]가 다르면 대신 낸 돈이다. */
data class PersonalPayment(val payer: String, val beneficiary: String, val total: Long)

/** 이미 끝난 정산의 이체 */
data class SettledTransfer(val from: String, val to: String, val amount: Long)

/** [net]이 양수인 사람이 받는다. 모두 더하면 0이다. 주고받을 돈이 없으면 [from]과 [to]가 null이다. */
data class SettlementResult(val net: Map<String, Long>, val from: String?, val to: String?, val amount: Long)

object LedgerCalc {
    /** 세액 검사. 가게마다 버림, 올림, 반올림이 달라 1 미만의 차이를 모두 허용한다. [rate]는 인쇄된 세율(%)이다. */
    fun taxOk(base: Long, tax: Long, rate: Long, included: Boolean): Boolean {
        val divisor = BigInteger.valueOf(if (included) Math.addExact(100, rate) else 100)
        val difference = base.toBigInteger() * rate.toBigInteger() - tax.toBigInteger() * divisor
        return difference.abs() < divisor
    }

    /** 일본 법인번호 13자리의 검증 숫자. 등록번호의 `T`는 떼고 넘긴다. 개인사업자의 번호는 맞지 않을 수 있다. */
    fun jpCorporateNoOk(no: String): Boolean {
        if (no.length != 13 || !no.all { it in '0'..'9' }) return false
        val sum = no.drop(1).reversed().withIndex().sumOf { (i, c) -> (c - '0') * (if (i % 2 == 0) 1 else 2) }
        return no[0] - '0' == 9 - sum % 9
    }

    /** 한국 사업자등록번호 10자리의 검증 숫자. 붙임표는 떼고 넘긴다. */
    fun krBusinessNoOk(no: String): Boolean {
        if (no.length != 10 || !no.all { it in '0'..'9' }) return false
        val sum = KR_WEIGHTS.withIndex().sumOf { (i, weight) -> (no[i] - '0') * weight } + (no[8] - '0') * 5 / 10
        return (10 - sum % 10) % 10 == no[9] - '0'
    }

    private val KR_WEIGHTS = listOf(1, 3, 7, 1, 3, 7, 1, 3, 5)

    private val COMPANY = Regex("""株式会社|有限会社|合同会社|\(株\)|\(有\)|주식회사|유한회사|\(주\)""")
    private val SYMBOLS = Regex("""[\s\p{Z}・･.,'"()\-_/\u2010-\u2015\u2212]+""")

    /** 비교용 가게 이름. 회사 형태, 공백, 기호를 지운다. 「ー」는 글자이므로 지우지 않는다. */
    fun normalizeMerchant(name: String): String =
        Normalizer.normalize(name, Normalizer.Form.NFKC).replace(COMPANY, "").replace(SYMBOLS, "").lowercase(Locale.ROOT)

    private fun trigrams(text: String): Set<String> {
        val points = "  $text ".codePoints().toArray()
        return (0..points.size - 3).mapTo(mutableSetOf()) { String(points, it, 3) }
    }

    /** 두 가게 이름의 세 글자 묶음이 겹치는 비율. 0에서 1 사이이다. */
    fun similarity(a: String, b: String): BigDecimal {
        val x = trigrams(normalizeMerchant(a))
        val y = trigrams(normalizeMerchant(b))
        return BigDecimal((x intersect y).size).divide(BigDecimal((x union y).size), SIMILARITY_SCALE, RoundingMode.HALF_UP)
    }

    private const val SIMILARITY_SCALE = 10

    /**
     * 금액과 통화가 같은 두 기록의 연결 점수. 80점 이상이면 자동 연결, 60점 이상이면 후보이다.
     * [minutes]는 시각의 차이이며 한쪽에 시각이 없으면 null이다. 끝 4자리가 서로 다르면 부르기 전에 후보에서 뺀다.
     */
    fun matchScore(minutes: Long?, sameDay: Boolean, last4: Boolean, name: BigDecimal): Int {
        val time = when {
            minutes != null && minutes <= 5 -> 25
            minutes != null && minutes <= 10 -> 15
            sameDay -> 5
            else -> 0
        }
        // 예시를 만든 build_ledger.py의 round()와 같이 0.5는 짝수 쪽으로 반올림한다.
        return 50 + time + (if (last4) 15 else 0) + (name * BigDecimal.TEN).setScale(0, RoundingMode.HALF_EVEN).intValueExact()
    }

    fun computeBudget(input: BudgetInput): BudgetResult = with(input) {
        require(days > 0 && day in 1..days) { "기간: $day/$days" }
        val weight = if (months < 1) Fraction.of(1) else Fraction(day.toBigInteger(), days.toBigInteger())
        val rest = Fraction.of(1) + Fraction(weight.num.negate(), weight.den)
        val pace = weight * Fraction(variable.toBigInteger(), day.toBigInteger()) + rest * Fraction.of(pastDaily)
        val spent = Math.addExact(variable, fixed)
        val committed = Math.addExact(spent, fixedLeft)
        val remaining = Math.subtractExact(budget, committed)
        val left = days - day
        val forecast = Fraction.of(committed) + pace * Fraction.of(left.toLong())
        val over = (forecast + Fraction.of(-budget)).roundHalfUp().max(BigInteger.ZERO).longValueExact()
        BudgetResult(
            remaining = remaining,
            pacePerDay = pace.roundHalfUp().longValueExact(),
            forecast = forecast.roundHalfUp().longValueExact(),
            over = over,
            overDay = when {
                over == 0L -> null
                remaining > 0 -> (Fraction.of(remaining) / pace).ceil().add(day.toBigInteger()).min(days.toBigInteger()).intValueExact()
                else -> day
            },
            allowanceNextDay = if (left > 0) maxOf(0, remaining) / left else null,
        )
    }

    /**
     * 사람마다 부담할 금액. 나누어떨어지지 않는 나머지는 낸 사람이 부담한다. [bps]의 합은 10,000이다.
     * 음수인 환불은 절댓값으로 나눈 뒤 부호를 붙인다. 원래 지출과 몫이 같아진다.
     */
    fun computeShares(total: Long, bps: Map<String, Int>, payer: String): Map<String, Long> {
        require(payer in bps) { "낸 사람의 비율이 없음" }
        require(bps.values.all { it >= 0 } && bps.values.sum() == FULL) { "비율의 합: ${bps.values.sum()}" }
        if (total < 0) return computeShares(Math.negateExact(total), bps, payer).mapValues { -it.value }
        val owed = bps.mapValuesTo(linkedMapOf()) { (_, share) ->
            Fraction(total.toBigInteger() * share.toBigInteger(), FULL.toBigInteger()).floor().longValueExact()
        }
        owed[payer] = owed.getValue(payer) + (total - owed.values.sum())
        return owed
    }

    /** 두 사람이 주고받을 돈. 공동 계정에서 낸 지출은 넣지 않는다. */
    fun computeSettlement(
        shared: List<SharedPayment>,
        personal: List<PersonalPayment>,
        settled: List<SettledTransfer> = emptyList(),
    ): SettlementResult {
        val net = sortedMapOf<String, Long>()
        fun add(person: String, amount: Long) {
            net[person] = Math.addExact(net[person] ?: 0, amount)
        }
        for (payment in shared) {
            add(payment.payer, payment.total)
            computeShares(payment.total, payment.bps, payment.payer).forEach { (person, owed) -> add(person, -owed) }
        }
        for (payment in personal) {
            add(payment.payer, payment.total)
            add(payment.beneficiary, -payment.total)
        }
        for (transfer in settled) {
            add(transfer.from, transfer.amount)
            add(transfer.to, -transfer.amount)
        }
        require(net.size <= 2) { "두 사람의 정산만 계산한다" }
        check(net.values.sum() == 0L) { "차액의 합이 0이 아님" }
        val from = net.entries.find { it.value < 0 }?.key
        return SettlementResult(net.toMap(), from, net.entries.find { it.value > 0 }?.key, from?.let { -net.getValue(it) } ?: 0)
    }

    /**
     * 외화를 엔으로 바꾼다. [rate]는 그 통화 1단위의 엔 가격, [feeBps]는 카드의 해외 수수료(3.63%는 363)이다.
     * [exponent]는 그 통화의 소수 자리이다(`Money.exponent`). 음수는 절댓값으로 계산한 뒤 부호를 붙인다.
     */
    fun convertToJpy(minor: Long, exponent: Int, rate: BigDecimal, feeBps: Int = 0): Long =
        symmetric(minor) { units(it, exponent) * Fraction.of(rate) * fee(feeBps) }

    /** [perJpy]가 1엔의 외화 가격일 때(`GET ledger/fx?base=JPY`). 역수를 따로 반올림하지 않는다. */
    fun convertToJpyInverse(minor: Long, exponent: Int, perJpy: BigDecimal, feeBps: Int = 0): Long =
        symmetric(minor) { units(it, exponent) / Fraction.of(perJpy) * fee(feeBps) }

    private inline fun symmetric(minor: Long, value: (Long) -> Fraction): Long {
        val amount = value(if (minor < 0) Math.negateExact(minor) else minor).roundHalfUp().longValueExact()
        return if (minor < 0) -amount else amount
    }

    private fun units(minor: Long, exponent: Int) = Fraction(minor.toBigInteger(), BigInteger.TEN.pow(exponent))
    private fun fee(bps: Int) = Fraction((FULL + bps).toBigInteger(), FULL.toBigInteger())

    /** [part]:[whole] = 결과:[amount]. 금액을 고친 외화 거래의 엔 금액을 같은 환율로 다시 구할 때 쓴다. */
    fun proportion(amount: Long, part: Long, whole: Long): Long =
        symmetric(amount) { Fraction(it.toBigInteger() * part.toBigInteger(), whole.toBigInteger()) }

    /**
     * [total]을 [weights]의 비율로 나눈다. 결과를 더하면 항상 [total]이다.
     * 나머지는 가장 큰 몫에 더한다. 비율의 합이 0이면 첫 줄에 모두 넣는다.
     */
    fun distribute(total: Long, weights: List<Long>): List<Long> {
        if (weights.isEmpty()) return emptyList()
        val sum = weights.fold(BigInteger.ZERO) { acc, weight -> acc + weight.toBigInteger() }
        val parts = weights.mapTo(mutableListOf()) { weight ->
            // 나눗셈은 0에 가까운 쪽으로 버린다. 음수인 환불도 지출과 크기가 같다.
            if (sum.signum() == 0) 0L else (total.toBigInteger() * weight.toBigInteger() / sum).longValueExact()
        }
        val largest = weights.indices.maxBy { weights[it].toBigInteger().abs() }.takeIf { sum.signum() != 0 } ?: 0
        parts[largest] = Math.addExact(parts[largest], total - parts.sum())
        return parts
    }

    private const val FULL = 10_000
}
