package com.seonology.journey.core.model

import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.boolean
import kotlinx.serialization.json.int
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.long
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertThrows
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.DynamicTest
import org.junit.jupiter.api.DynamicTest.dynamicTest
import org.junit.jupiter.api.Test
import org.junit.jupiter.api.TestFactory
import java.math.BigDecimal
import java.math.RoundingMode

/** 서버와 같은 예시(`spec/vectors/ledger.json`의 사본)와 경계 값을 확인한다. */
class LedgerCalcTest {
    private val vectors = Json.parseToJsonElement(javaClass.getResource("/ledger.json")!!.readText()).jsonObject

    private fun cases(group: String, check: (JsonObject) -> Unit): List<DynamicTest> =
        vectors.getValue(group).jsonArray.mapIndexed { i, case -> dynamicTest("$group[$i]") { check(case.jsonObject) } }

    private fun JsonObject.primitive(key: String): JsonPrimitive = getValue(key).jsonPrimitive
    private fun JsonObject.text(key: String) = primitive(key).content
    private fun JsonObject.long(key: String) = primitive(key).long
    private fun JsonObject.int(key: String) = primitive(key).int
    private fun JsonObject.flag(key: String) = primitive(key).boolean
    private fun JsonObject.decimal(key: String) = BigDecimal(text(key))
    private fun JsonObject.optional(key: String) = primitive(key).takeUnless { it is JsonNull }
    private fun JsonObject.bps(key: String) = getValue(key).jsonObject.mapValues { it.value.jsonPrimitive.int }
    private fun JsonObject.amounts(key: String) = getValue(key).jsonObject.mapValues { it.value.jsonPrimitive.long }

    @TestFactory
    fun tax() = cases("tax") { assertEquals(it.flag("ok"), LedgerCalc.taxOk(it.long("base"), it.long("tax"), it.long("rate"), it.flag("included"))) }

    @TestFactory
    fun jpCorporateNo() = cases("jp_corporate_no") { assertEquals(it.flag("ok"), LedgerCalc.jpCorporateNoOk(it.text("no"))) }

    @TestFactory
    fun krBusinessNo() = cases("kr_business_no") { assertEquals(it.flag("ok"), LedgerCalc.krBusinessNoOk(it.text("no"))) }

    @TestFactory
    fun merchantNorm() = cases("merchant_norm") { assertEquals(it.text("out"), LedgerCalc.normalizeMerchant(it.text("in"))) }

    @TestFactory
    fun similarity() = cases("similarity") {
        val actual = LedgerCalc.similarity(it.text("a"), it.text("b")).setScale(3, RoundingMode.HALF_UP)
        assertEquals(0, it.decimal("value").compareTo(actual)) { "$actual" }
    }

    @TestFactory
    fun match() = cases("match") {
        assertEquals(it.int("score"), LedgerCalc.matchScore(it.optional("minutes")?.long, it.flag("same_day"), it.flag("last4"), it.decimal("name")))
    }

    @TestFactory
    fun budget() = cases("budget") { case ->
        val given = case.getValue("in").jsonObject
        val expected = case.getValue("out").jsonObject
        assertEquals(
            BudgetResult(
                expected.long("remaining"), expected.long("pace_per_day"), expected.long("forecast"), expected.long("over"),
                expected.optional("over_day")?.int, expected.optional("allowance_next_day")?.long,
            ),
            LedgerCalc.computeBudget(
                BudgetInput(
                    given.long("budget"), given.int("days"), given.int("day"), given.long("variable"), given.long("fixed"),
                    given.long("fixed_left"), given.long("past_daily"), given.int("months"),
                ),
            ),
        )
    }

    @TestFactory
    fun shares() = cases("shares") { assertEquals(it.amounts("owed"), LedgerCalc.computeShares(it.long("total"), it.bps("bps"), it.text("payer"))) }

    @TestFactory
    fun settlement() = cases("settlement") { case ->
        val shared = case.getValue("shared").jsonArray.map { it.jsonArray }.map { (payer, total, bps) ->
            SharedPayment(payer.jsonPrimitive.content, total.jsonPrimitive.long, bps.jsonObject.mapValues { it.value.jsonPrimitive.int })
        }
        val personal = case.getValue("personal").jsonArray.map { it.jsonArray }.map { (payer, person, total) ->
            PersonalPayment(payer.jsonPrimitive.content, person.jsonPrimitive.content, total.jsonPrimitive.long)
        }
        val expected = case.getValue("out").jsonObject
        val result = LedgerCalc.computeSettlement(shared, personal)
        assertEquals(expected.amounts("net"), result.net)
        assertEquals(expected.text("from") to expected.long("amount"), result.from to result.amount)
        // 정산을 마치면 남는 돈이 없다.
        val done = LedgerCalc.computeSettlement(shared, personal, listOf(SettledTransfer(result.from!!, result.to!!, result.amount)))
        assertEquals(Triple(null, null, 0L), Triple(done.from, done.to, done.amount))
    }

    @TestFactory
    fun fx() = cases("fx") {
        assertEquals(it.long("jpy"), LedgerCalc.convertToJpy(it.long("minor"), it.int("exponent"), it.decimal("rate"), it.int("fee_bps")))
    }

    @Test
    fun `예시 43개를 모두 확인한다`() {
        val counts = vectors.mapValues { it.value.jsonArray.size }
        assertEquals(
            mapOf(
                "tax" to 13, "jp_corporate_no" to 4, "kr_business_no" to 4, "merchant_norm" to 4, "similarity" to 3,
                "match" to 5, "budget" to 3, "shares" to 3, "settlement" to 1, "fx" to 3,
            ),
            counts,
        )
        assertEquals(43, counts.values.sum())
    }

    @Test
    fun `1엔의 외화 가격으로도 한 번만 반올림해 환산한다`() {
        assertEquals(5_826, LedgerCalc.convertToJpyInverse(48_000, 0, BigDecimal("8.2387"))) // 48,000 / 8.2387 = 5,826.16
        assertEquals(1, LedgerCalc.convertToJpyInverse(1, 0, BigDecimal("2"))) // 정확히 0.5엔은 올린다
        assertEquals(6_038, LedgerCalc.convertToJpyInverse(48_000, 0, BigDecimal("8.2387"), feeBps = 363))
    }

    @Test
    fun `환불은 원래 지출과 크기가 같고 부호만 반대이다`() {
        val half = mapOf("A" to 5_000, "B" to 5_000)
        assertEquals(mapOf("A" to -501L, "B" to -500L), LedgerCalc.computeShares(-1_001, half, "A"))
        assertEquals(-6_038, LedgerCalc.convertToJpy(-48_000, 0, BigDecimal("0.12137837"), 363))
        assertEquals(-1, LedgerCalc.convertToJpyInverse(-1, 0, BigDecimal("2")))
        assertEquals(-3_019, LedgerCalc.proportion(-24_000, 6_038, 48_000))
        assertThrows(IllegalArgumentException::class.java) { LedgerCalc.computeShares(100, mapOf("A" to 5_000), "A") }
        assertThrows(IllegalArgumentException::class.java) { LedgerCalc.computeShares(100, mapOf("A" to 10_000), "C") }
    }

    @Test
    fun `나눈 금액은 더하면 항상 전체와 같고 나머지는 가장 큰 쪽이 가진다`() {
        assertEquals(listOf(333L, 668L), LedgerCalc.distribute(1_001, listOf(1, 2)))
        assertEquals(listOf(-333L, -668L), LedgerCalc.distribute(-1_001, listOf(1, 2)))
        assertEquals(listOf(333L, 668L), LedgerCalc.distribute(1_001, listOf(-1, -2)))
        assertEquals(listOf(5L, 0L), LedgerCalc.distribute(5, listOf(0, 0)))
        assertEquals(emptyList<Long>(), LedgerCalc.distribute(5, emptyList()))
        // 곱이 Long의 범위를 넘어도 정확하다.
        assertEquals(listOf(3_000_000_000_000_000_000), LedgerCalc.distribute(3_000_000_000_000_000_000, listOf(4_000_000_000_000_000_000)))
    }

    @Test
    fun `범위를 넘는 금액은 잘못된 값 대신 오류를 낸다`() {
        assertThrows(ArithmeticException::class.java) { LedgerCalc.convertToJpy(Long.MAX_VALUE, 0, BigDecimal("2")) }
        assertThrows(ArithmeticException::class.java) { Money(Long.MAX_VALUE, "JPY") + Money(1, "JPY") }
        assertThrows(IllegalArgumentException::class.java) { Money(1, "JPY") - Money(1, "KRW") }
    }

    @Test
    fun `금액은 로그에 남지 않는다`() {
        assertFalse("3482" in Money(3_482, "JPY").toString())
        assertEquals(Money(-3_482, "JPY"), -Money(3_482, "JPY"))
        assertTrue(Money(1, "JPY") != Money(2, "JPY"))
    }

    @Test
    fun `예산을 이미 넘겼으면 초과 예상일은 오늘이고 권장액은 0이다`() {
        val result = LedgerCalc.computeBudget(BudgetInput(100_000, 30, 10, 120_000, 0, 0, 0, 0))
        assertEquals(-20_000, result.remaining)
        assertEquals(10, result.overDay)
        assertEquals(0, result.allowanceNextDay)
        assertEquals(null, LedgerCalc.computeBudget(BudgetInput(100_000, 30, 30, 0, 0, 0, 0, 0)).allowanceNextDay)
    }
}
