package com.seonology.journey.feature.trips

import com.seonology.journey.api.model.Currency
import com.seonology.journey.api.model.Expense
import com.seonology.journey.api.model.ExpensePage
import com.seonology.journey.api.model.ExpenseTotals
import com.seonology.journey.core.model.Money
import kotlinx.coroutines.test.runTest
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test
import java.io.IOException

class TripExpensesPagingTest {
    private fun expense(id: Int) = Expense("e$id", "t1", "meal", "가게 $id", 100.0, Currency.JPY, "card", "2020-12-24T03:00:00Z", "u", 1)

    private fun page(ids: IntRange, next: String?) = ExpensePage(ids.map(::expense), next, ExpenseTotals(JPY = 25_000.0, KRW = 1_200.0))

    @Test
    fun `마지막 쪽까지 읽어 101번째 뒤의 지출도 보여 준다`() = runTest {
        val cursors = mutableListOf<String?>()
        val loaded = ExpenseLoader.load { cursor ->
            cursors += cursor
            when (cursor) {
                null -> page(1..100, "a")
                "a" -> page(101..200, "b")
                else -> page(201..250, null)
            }
        }
        assertEquals(listOf(null, "a", "b"), cursors)
        assertEquals(250, loaded.items.size)
        assertEquals("e250", loaded.items.last().id)
    }

    @Test
    fun `합계는 쪽마다 더하지 않고 서버가 준 여행 전체의 값을 쓴다`() = runTest {
        val loaded = ExpenseLoader.load { cursor -> if (cursor == null) page(1..100, "a") else page(101..110, null) }
        assertEquals(Money(25_000, "JPY"), loaded.jpy)
        assertEquals(Money(1_200, "KRW"), loaded.krw)
    }

    @Test
    fun `읽는 사이에 밀려 두 번 온 지출은 한 번만 센다`() = runTest {
        val loaded = ExpenseLoader.load { cursor -> if (cursor == null) page(1..100, "a") else page(100..105, null) }
        assertEquals(105, loaded.items.size)
    }

    @Test
    fun `중간에 끊기면 일부만 보여 주지 않는다`() = runTest {
        val result = runCatching { ExpenseLoader.load { cursor -> if (cursor == null) page(1..100, "a") else throw IOException("끊김") } }
        assertTrue(result.exceptionOrNull() is IOException)
    }

    @Test
    fun `소수가 있는 통화는 보조 단위로 바꾼다`() {
        assertEquals(Money(1_234, "JPY"), ExpenseLoader.money(1234.0, "JPY"))
        assertEquals(Money(1_234, "USD"), ExpenseLoader.money(12.34, "USD"))
    }
}
