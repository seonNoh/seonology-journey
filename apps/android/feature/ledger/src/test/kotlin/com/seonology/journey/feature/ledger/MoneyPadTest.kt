package com.seonology.journey.feature.ledger

import com.seonology.journey.core.model.Money
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Test
import java.util.Locale

class MoneyPadTest {
    @Test
    fun `누른 순서대로 더하고 뺀다`() {
        assertEquals("1200+300-50", MoneyPad.press("", "1200+300-50", "JPY"))
        assertEquals(1_450L, MoneyPad.value("1200+300-50", "JPY"))
        assertEquals(1_200L, MoneyPad.value("1200+", "JPY"))
        assertEquals("1200-", MoneyPad.press("1200+", "-", "JPY"))
        assertNull(MoneyPad.value("", "JPY"))
    }

    @Test
    fun `소수가 없는 통화에는 소수점을 넣지 않는다`() {
        assertEquals("125", MoneyPad.press("", "12.5", "KRW"))
        assertEquals("12.34", MoneyPad.press("", "12.345", "USD"))
        assertEquals("0.5", MoneyPad.press("", ".5", "USD"))
        assertEquals("7", MoneyPad.press("", "007", "JPY"))
    }

    @Test
    fun `소수로 표현할 수 없는 금액도 정확하게 더한다`() {
        assertEquals(30L, MoneyPad.value("0.1+0.2", "USD"))
        assertEquals(1_00000_00000_01L, MoneyPad.value("10000000000.01", "USD"))
    }

    @Test
    fun `범위를 넘는 금액은 받지 않는다`() {
        assertEquals("1".repeat(12), MoneyPad.press("", "1".repeat(20), "JPY"))
        assertNull(MoneyPad.value("9".repeat(30), "JPY"))
    }

    @Test
    fun `통화를 바꾸면 없는 소수 자리를 지운다`() {
        assertEquals("12", MoneyPad.fit("12.34", "JPY"))
        assertEquals("12.34+5.6", MoneyPad.fit("12.34+5.6", "USD"))
    }

    @Test
    fun `저장된 금액을 입력 형식으로 바꾼다`() {
        assertEquals("1234", MoneyPad.of(Money(1_234, "JPY")))
        assertEquals("12.30", MoneyPad.of(Money(1_230, "USD")))
        assertEquals("12", MoneyPad.of(Money(1_200, "USD")))
        assertEquals("0.05", MoneyPad.of(Money(-5, "USD")))
        assertEquals("1,200 + 300", MoneyPad.display("1200+300", Locale.KOREA))
    }

    @Test
    fun `글자판으로 쓴 전각 숫자와 쉼표를 정리한다`() {
        assertEquals("1234", MoneyPad.typed("１,２３４", "JPY"))
        assertNull(MoneyPad.typed("12엔", "JPY"))
    }

    @Test
    fun `퍼센트는 만분율 정수로 바꾼다`() {
        assertEquals(363, MoneyPad.bps("3.63"))
        assertEquals(6_050, MoneyPad.bps("60.5"))
        assertEquals(10_000, MoneyPad.bps("100"))
        assertNull(MoneyPad.bps("100.01"))
        assertNull(MoneyPad.bps(""))
        assertEquals("60.5", MoneyPad.percent(6_050))
        assertEquals("0.05", MoneyPad.percent(5))
    }

    @Test
    fun `단위 가격의 글자를 정수 금액으로 읽는다`() {
        assertEquals(PerUnit(Money(24, "JPY"), "100ml"), PerUnit.parse("24 JPY/100ml"))
        assertEquals(PerUnit(Money(150, "USD"), "ea"), PerUnit.parse("1.5 USD/ea"))
        assertNull(PerUnit.parse("100ml당 24엔"))
    }
}
