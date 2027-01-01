package com.seonology.journey.feature.ledger

import androidx.room3.Room
import androidx.room3.withWriteTransaction
import androidx.sqlite.driver.AndroidSQLiteDriver
import com.seonology.journey.core.database.FxRateRow
import com.seonology.journey.core.database.JourneyDatabase
import com.seonology.journey.core.database.LedgerSnapshotRow
import com.seonology.journey.core.database.OutboxEntry
import com.seonology.journey.core.database.Transactor
import com.seonology.journey.core.database.UserSettingsRow
import com.seonology.journey.core.model.Money
import com.seonology.journey.core.network.ApiJson
import com.seonology.journey.core.network.LedgerApi
import com.seonology.journey.core.sync.ChangesResult
import com.seonology.journey.core.sync.HouseholdSettingsStore
import com.seonology.journey.core.sync.JpyConverter
import com.seonology.journey.core.sync.LedgerAccountStore
import com.seonology.journey.core.sync.LedgerEdits
import com.seonology.journey.core.sync.SendResult
import com.seonology.journey.core.sync.SyncApi
import com.seonology.journey.core.sync.SyncEngine
import com.seonology.journey.core.sync.SyncTrigger
import com.seonology.journey.core.sync.TransactionStore
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.cancel
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withTimeout
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.annotation.Config
import java.lang.reflect.Proxy
import java.time.LocalDate
import java.time.LocalTime
import java.time.YearMonth

/** 비행기 모드. 실제 Room과 앱의 저장 엔진을 쓰고, 서버에 보내는 요청은 모두 실패한다. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class OfflineLedgerTest {
    private val db = Room.inMemoryDatabaseBuilder<JourneyDatabase>(RuntimeEnvironment.getApplication()).setDriver(AndroidSQLiteDriver()).build()
    private val fixtures = LedgerFixtures()
    private val today = LocalDate.of(2020, 12, 14)
    private val month = YearMonth.of(2020, 12)
    private val scope = CoroutineScope(Dispatchers.Default)
    private var requests = 0

    private val offline = object : SyncApi {
        override suspend fun send(entry: OutboxEntry): SendResult = SendResult.Retry("offline", offline = true)
        override suspend fun changes(cursor: String?): ChangesResult = error("오프라인")
    }
    private val ledgerApi = Proxy.newProxyInstance(LedgerApi::class.java.classLoader, arrayOf(LedgerApi::class.java)) { _, method, _ -> error(method.name) } as LedgerApi
    private val converter = JpyConverter(db.fxRates())
    private val engine = SyncEngine(
        Transactor { block -> db.withWriteTransaction { block() } }, db.outbox(), db.sync(), offline,
        setOf(TransactionStore(db.transactions(), db.accounts(), converter), LedgerAccountStore(db.accounts()), HouseholdSettingsStore(db.householdSettings())),
    )
    private val data = LedgerData(
        db.userSettings(), db.categories(), db.accounts(), db.householdSettings(), db.trips(), db.transactions(), db.ledgerSnapshots(), db.fxRates(), db.budgets(),
        ledgerApi, engine, SyncTrigger { requests++ },
    )

    @Before
    fun seed() = runBlocking {
        db.userSettings().save(UserSettingsRow("a", "ko", "system", "{}"))
        fixtures.categories.forEach { db.categories().save(it) }
        fixtures.accounts.forEach { db.accounts().save(it) }
        db.householdSettings().save(fixtures.household)
        db.trips().save(fixtures.trip)
    }

    @After
    fun stop() {
        scope.cancel()
        db.close()
    }

    private fun expense(minor: Long, currency: String = "JPY", account: String = "card", category: String = "food") =
        NewExpense(Money(minor, currency), account, category, today, LocalTime.of(12, 10), "Asia/Tokyo", merchant = "골목 식당")

    private suspend fun save(expense: NewExpense): String = expense.change(data.book.first().shareBps).also { data.save(it) }.id
    private suspend fun figures() = data.month(month, data.book.first(), today).first()
    private suspend fun totals() = figures().categories.associate { it.categoryId to it.spentMinorJpy }

    @Test
    fun `비행기 모드에서 저장한 지출이 월 합계와 분류 합계에 바로 들어간다`() = runBlocking {
        val id = save(expense(1_200))
        save(expense(800, category = "move"))
        assertEquals(2_000L to 2_000L, figures().let { it.spent to it.spentToday })
        assertEquals(mapOf("food" to 1_200L, "move" to 800L), totals())
        assertEquals(listOf("card" to -1_200L), db.transactions().entries(id).map { it.accountId to it.baseMinorJpy })
        assertEquals(listOf("food" to 1_200L), db.transactions().splits(id).map { it.categoryId to it.baseMinorJpy })
        // 가구의 비율로 나눈 부담액도 바로 보인다.
        val saved = fixtures.transaction(db.transactions().find(id)!!)
        assertEquals(listOf(600L, 600L), saved.shares.map { it.owedMinorJpy })

        val waiting = db.outbox().forEntity(id).single()
        assertEquals("POST" to "골목 식당", waiting.method to json(waiting.body).string("merchant_name"))
        assertFalse("shares" in json(waiting.body))
        assertEquals(2, db.outbox().observeWaiting().first())
        assertEquals(2, requests)
    }

    @Test
    fun `받아 둔 환율로 원화를 환산하고 환율이 없으면 0엔 추정으로 저장한다`() = runBlocking {
        val before = db.transactions().find(save(expense(12_300, "KRW", "won")))!!
        assertEquals(0L to true, before.baseMinorJpy to (before.currency == "KRW"))

        db.fxRates().save(listOf(FxRateRow("JPY", "KRW", "2020-12-11", "9.5", "ecb", 0)))
        assertEquals(1_295L, converter.toJpy(Money(12_300, "KRW"), "$today")) // 12,300 / 9.5 = 1,294.7
        val after = db.transactions().find(save(expense(12_300, "KRW", "won")))!!
        assertEquals(1_295L to 12_300L, after.baseMinorJpy to after.totalMinor)
        assertEquals(1_295L, figures().spent)

        // 엔 카드로 내면 해외 수수료 2.2%가 붙는다. 1,294.7 x 1.022 = 1,323.2
        assertEquals(1_323L, db.transactions().find(save(expense(12_300, "KRW")))!!.baseMinorJpy)
    }

    @Test
    fun `환율이 없는 통화는 직접 넣은 엔 금액이 합계에 들어간다`() = runBlocking {
        val id = save(expense(50_000, "TWD").copy(yen = 2_345))
        val row = db.transactions().find(id)!!
        assertEquals(listOf(2_345L, 50_000L, "TWD"), listOf(row.baseMinorJpy, row.totalMinor, row.currency))
        assertEquals(mapOf("food" to 2_345L), totals())
        val entry = db.transactions().entries(id).single()
        assertEquals(listOf(-2_345L, -2_345L, -50_000L, "TWD"), listOf(entry.amountMinor, entry.baseMinorJpy, entry.originalMinor, entry.originalCurrency))
        assertTrue(json(db.outbox().forEntity(id).single().body).keys.none { it == "computed_for" || it == "base_minor_jpy" })
    }

    @Test
    fun `오프라인에서 분류를 나누면 분류 합계가 바로 바뀐다`() = runBlocking {
        val id = save(expense(1_000))
        data.save(LedgerEdits.updateTransaction(id, TransactionFields.splits("expense", listOf(SplitPart("food", 700), SplitPart("move", 300)))))
        assertEquals(mapOf("food" to 700L, "move" to 300L), totals())
        assertEquals(1_000L, figures().spent)
    }

    @Test
    fun `여행 지출은 여행 합계에 들어가고 하루 변동 지출에서는 빠진다`() = runBlocking {
        save(expense(1_000).copy(tripId = "t1"))
        assertEquals(1_000L, db.transactions().observeTripTotals("t1").first().single().baseMinorJpy)
        assertEquals(0L to 1_000L, figures().spending.let { it.variable to it.fixed })
    }

    @Test
    fun `되돌리면 거래가 남고 이어서 지우면 앞의 거래는 바로 지운다`() = runBlocking {
        val (first, second) = save(expense(1_000)) to save(expense(2_000))
        val trash = LedgerTrash(data, scope)
        trash.remove(setOf(first), "골목 식당")
        assertEquals(setOf(first), trash.hidden.value)
        trash.undo(trash.current.value!!.key)
        assertEquals(emptySet<String>(), trash.hidden.value)
        assertEquals(3_000L, figures().spent)

        trash.remove(setOf(first), null)
        trash.remove(setOf(second), null)
        withTimeout(5_000) { while (db.transactions().find(first) != null) delay(20) }
        assertEquals(2_000L, figures().spent) // 두 번째 거래는 아직 되돌릴 수 있다
        assertNull(db.outbox().forEntity(first).firstOrNull()) // 보낸 적이 없는 거래는 요청도 남기지 않는다
    }

    @Test
    fun `서버의 요약에서는 제외 건수와 기준 시각만 쓴다`() = runBlocking {
        save(expense(1_200))
        db.ledgerSnapshots().save(LedgerSnapshotRow(LedgerSnapshotRow.MONTH, "$month", ApiJson.encodeToString(LedgerFixtures.summary(expense = 999_999)), 0, 1_607_900_000_000))
        val figures = figures()
        assertEquals(3 to 1_607_900_000_000, figures.snapshot?.summary?.hiddenCount to figures.snapshot?.fetchedAt)
        assertEquals(1_200L, figures.spent)
    }

    @Test
    fun `예산 저장은 오프라인에서 실패하고 지금의 예산을 바꾸지 않는다`() = runBlocking {
        db.budgets().save(LedgerFixtures.budget("food", 40_000))
        assertTrue(data.replaceBudgets(month, emptyList()).isFailure)
        assertEquals(listOf(40_000L), data.budgetRows(month).map { it.amountMinor })
        assertFalse(data.refreshMonth(month, 1))
    }
}
