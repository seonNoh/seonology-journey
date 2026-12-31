package com.seonology.journey.core.designsystem

import com.seonology.journey.core.model.Money
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Test
import java.util.Locale

class MoneyFormatTest {
    @Test
    fun `언어에 맞춰 통화를 표시한다`() {
        assertEquals("3,482엔", Money(3_482, "JPY").format(Locale.KOREA))
        assertEquals("3,482円", Money(3_482, "JPY").format(Locale.JAPAN))
        assertEquals("48,000ウォン", Money(48_000, "KRW").format(Locale.JAPAN))
        assertEquals("-12.50 USD", Money(-1_250, "USD").format(Locale.KOREA))
    }
}
