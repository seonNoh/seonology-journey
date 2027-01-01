package com.seonology.journey

import com.seonology.journey.feature.ledger.AccountsKey
import com.seonology.journey.feature.ledger.BudgetsKey
import com.seonology.journey.feature.ledger.ExpenseEntryKey
import com.seonology.journey.feature.ledger.HouseholdSettingsKey
import com.seonology.journey.feature.ledger.LedgerKey
import com.seonology.journey.feature.ledger.PriceHistoryKey
import com.seonology.journey.feature.ledger.ReceiptCaptureKey
import com.seonology.journey.feature.ledger.ReceiptKey
import com.seonology.journey.feature.ledger.RulesKey
import com.seonology.journey.feature.ledger.SettlementKey
import com.seonology.journey.feature.ledger.TransactionKey
import com.seonology.journey.feature.media.GalleryKey
import com.seonology.journey.feature.settings.SettingsKey
import com.seonology.journey.feature.today.TodayKey
import com.seonology.journey.feature.today.review.ReviewKey
import com.seonology.journey.feature.trips.TripExpensesKey
import com.seonology.journey.feature.trips.TripPlanKey
import com.seonology.journey.feature.trips.TripsKey
import kotlinx.coroutines.flow.MutableStateFlow
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class LedgerLockTest {
    private var now = 1_000L
    private val enabled = MutableStateFlow(true)
    private val lock = LedgerLockController(enabled) { now }

    private fun away(millis: Long) {
        lock.hidden()
        now += millis
        lock.shown()
    }

    @Test
    fun `앱의 프로세스가 시작되면 잠겨 있다`() = assertTrue(lock.locked)

    @Test
    fun `앱을 벗어나고 4분 59초에는 열려 있고 5분이면 잠긴다`() {
        lock.unlock()
        away(299_999)
        assertFalse(lock.locked)
        away(300_000)
        assertTrue(lock.locked)
    }

    @Test
    fun `벗어난 시간은 더하지 않고 그때마다 새로 잰다`() {
        lock.unlock()
        repeat(3) { away(200_000) }
        assertFalse(lock.locked)
    }

    @Test
    fun `앱을 보고 있는 동안에는 시간이 지나도 잠그지 않는다`() {
        lock.unlock()
        now += 3_600_000
        lock.shown()
        assertFalse(lock.locked)
    }

    @Test
    fun `숨겨졌다는 신호가 여러 번 와도 처음 시각부터 잰다`() {
        lock.unlock()
        lock.hidden()
        now += 200_000
        lock.hidden()
        now += 100_000
        lock.shown()
        assertTrue(lock.locked)
    }

    @Test
    fun `설정을 끄면 잠그지 않고, 로그아웃하면 다시 잠근다`() {
        enabled.value = false
        assertFalse(lock.locked)
        enabled.value = true
        lock.unlock()
        lock.lock()
        assertTrue(lock.locked)
    }

    @Test
    fun `가계부, 거래, 영수증, 여행 지출만 잠근다`() {
        val locked = listOf(
            LedgerKey, TransactionKey("t"), BudgetsKey, SettlementKey, AccountsKey, RulesKey, PriceHistoryKey, HouseholdSettingsKey,
            ReceiptKey("r"), TripExpensesKey("trip"),
        )
        val open = listOf(
            ReceiptCaptureKey(), ReceiptCaptureKey("trip"), ExpenseEntryKey(), ExpenseEntryKey("trip"), TodayKey, ReviewKey,
            TripsKey, TripPlanKey("trip"), GalleryKey(), SettingsKey,
        )
        assertEquals(locked, (locked + open).filter { it.lockable })
        assertEquals(listOf(ExpenseEntryKey(), ExpenseEntryKey("trip"), TodayKey, ReviewKey), (locked + open).filter { it.hidesAmountsWhileLocked })
    }
}
