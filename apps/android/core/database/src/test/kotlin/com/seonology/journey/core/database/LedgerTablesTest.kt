package com.seonology.journey.core.database

import androidx.room3.Room
import androidx.sqlite.driver.AndroidSQLiteDriver
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.test.runTest
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.annotation.Config
import java.io.File

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class LedgerTablesTest {
    private val db = Room.inMemoryDatabaseBuilder<JourneyDatabase>(RuntimeEnvironment.getApplication())
        .setDriver(AndroidSQLiteDriver()).build()
    private val dao = db.transactions()

    @After
    fun close() = db.close()

    private val from = "2027-01-01"
    private val to = "2027-01-31"

    private fun row(id: String, jpy: Long, type: String = "expense", on: String = "2027-01-10", trip: String? = null, status: String = "posted") =
        TransactionRow(id, type, status, on, jpy, "상점 $id", null, trip, false, """{"note":"메모 $id"}""", totalMinor = jpy)

    /** 분류별 금액은 서버와 같이 지출이 양수, 환불이 음수이다. */
    private suspend fun save(row: TransactionRow, vararg splits: Pair<String, Long>, account: String = "card") {
        dao.replace(
            row,
            listOf(TransactionEntryRow(row.id, 0, account, -splits.sumOf { it.second }, -splits.sumOf { it.second })),
            splits.mapIndexed { i, (category, minor) -> TransactionSplitRow(row.id, i, category, minor, "JPY", minor) },
        )
    }

    private suspend fun totals() = dao.observeCategoryTotals(from, to).first().associate { it.categoryId to it.spentMinorJpy }

    @Test
    fun `분류별 합계는 나눈 금액으로 더하고 환불을 뺀다`() = runTest {
        save(row("1", 1_000), "food" to 700, "home" to 300)
        save(row("2", 200, "refund"), "food" to -200)
        save(row("3", 9_000, "transfer"))
        save(row("4", 5_000, status = "voided"), "food" to 5_000)
        save(row("5", 100, on = "2026-12-31"), "food" to 100)
        save(row("6", 400).copy(hidden = true), "food" to 400)
        save(row("7", 300_000, "income"), "salary" to -300_000)
        assertEquals(mapOf("food" to 500L, "home" to 300L), totals())
        assertEquals(totals().values.sum(), dao.observeSpent(from, to).first())
        assertEquals(300_000L, dao.observeIncome(from, to).first())
        assertEquals(listOf("2", "1"), dao.observeCategory("food", from, to).first().filter { it.status == "posted" }.map { it.id })
        assertEquals(listOf(DayTotal("2027-01-10", 800)), dao.observeDayTotals(from, to).first())
    }

    @Test
    fun `거래를 고치거나 지우면 나눈 금액도 함께 바뀐다`() = runTest {
        save(row("1", 1_000), "food" to 700, "home" to 300)
        save(row("1", 1_000), "living" to 1_000)
        assertEquals(mapOf("living" to 1_000L), totals())
        assertEquals(1, dao.entries("1").size)
        dao.delete("1")
        assertNull(dao.find("1"))
        assertTrue(dao.entries("1").isEmpty() && dao.splits("1").isEmpty() && totals().isEmpty())
    }

    @Test
    fun `변동 지출에서 고정비, 여행, 일회성 지출을 뺀다`() = runTest {
        fun category(id: String, cost: String) = CategoryRow(id, null, id, id, id, "expense", cost, "x", 1, false, "{}")
        db.categories().save(category("food", "variable"))
        db.categories().save(category("rent", "fixed"))
        save(row("1", 1_000), "food" to 1_000)
        save(row("2", 80_000), "rent" to 80_000)
        save(row("3", 3_000, trip = "trip"), "food" to 3_000)
        save(row("4", 200_000).copy(oneOff = true), "food" to 200_000)
        save(row("5", 50), "unknown" to 50) // 아직 받지 않은 분류
        assertEquals(Spending(variable = 1_050, fixed = 283_000), dao.observeSpending(from, to).first())
        assertEquals(dao.observeSpent(from, to).first(), dao.observeSpending(from, to).first().let { it.variable + it.fixed })
        save(row("6", 5_826, trip = "trip").copy(currency = "KRW", totalMinor = 48_000), "food" to 5_826)
        assertEquals(listOf(CurrencyTotal("KRW", 48_000, 5_826), CurrencyTotal("JPY", 3_000, 3_000)), dao.observeTripTotals("trip").first())
        assertEquals(listOf(CategoryTotal("food", 8_826, 2)), dao.observeTripCategoryTotals("trip").first())
        assertEquals(listOf("6", "3"), dao.observeTrip("trip").first().map { it.id })
    }

    @Test
    fun `계정과 글자로 거래를 찾는다`() = runTest {
        save(row("1", 100), "food" to 100, account = "cash")
        save(row("2", 100), "food" to 100)
        assertEquals(listOf("1"), dao.observeAccount("cash", from, to).first().map { it.id })
        assertEquals(listOf("2"), dao.search("상점 2", 10).first().map { it.id })
        assertEquals(listOf("1"), dao.search("메모 1", 10).first().map { it.id })
        assertTrue(dao.observeNeedsReview().first().isEmpty())
        save(row("3", 100).copy(reviewState = "needs_review"), "food" to 100)
        assertEquals(listOf("3"), dao.observeNeedsReview().first().map { it.id })
    }

    private fun upload(id: String, trip: String? = null, at: Long = 1) =
        ReceiptUploadRow(id, """{"id":"$id","trip_id":"$trip"}""", "create-$id", "submit-$id", trip, createdAt = at)

    private fun page(id: String, page: Int) = ReceiptUploadPageRow(id, page, "/files/receipts/$id/$page.jpg", "image/jpeg", 10, "0".repeat(64))

    @Test
    fun `영수증은 등록, 쪽마다 전송, 제출의 진행을 남기고 이어서 보낸다`() = runTest {
        val uploads = db.receiptUploads()
        uploads.enqueue(upload("r1"), listOf(page("r1", 2), page("r1", 1)))
        uploads.enqueue(upload("r2", at = 2), listOf(page("r2", 1)))
        assertEquals("r1", uploads.next(0)?.id)
        uploads.setTarget("r1", 1, "https://r2.example/1", "{}", 99)
        uploads.markSent("r1", 1)
        assertEquals(listOf(true, false), uploads.pages("r1").map { it.sent })
        uploads.save(upload("r1").copy(state = ReceiptUploadRow.REGISTERED, nextAttemptAt = 500))
        assertEquals("r2", uploads.next(100)?.id)
        assertEquals(500L, uploads.nextAttemptAt(100))
        assertEquals("r1", uploads.next(500)?.id)
        uploads.save(upload("r2", at = 2).copy(state = ReceiptUploadRow.FAILED))
        assertEquals(ReceiptUploadCounts(waiting = 1, failed = 1), uploads.counts().first())
        uploads.save(upload("r1").copy(state = ReceiptUploadRow.SUBMITTED))
        assertEquals(ReceiptUploadCounts(waiting = 0, failed = 1), uploads.counts().first())
        uploads.delete("r1")
        assertTrue(uploads.pages("r1").isEmpty())
        uploads.clear()
        assertTrue(uploads.observeAll().first().isEmpty() && uploads.pages("r2").isEmpty())
    }

    @Test
    fun `아직 보내지 않은 여행의 영수증은 기다리고 여행의 번호가 바뀌면 본문도 바꾼다`() = runTest {
        val uploads = db.receiptUploads()
        uploads.enqueue(upload("r1", "temp"), listOf(page("r1", 1)))
        db.outbox().save(OutboxEntry("op", "trip", "temp", method = "POST", path = "trips", createdAt = 1))
        assertNull(uploads.next(10))
        db.outbox().delete("op")
        uploads.moveTrip("temp", "server")
        assertEquals("server" to """{"id":"r1","trip_id":"server"}""", uploads.next(10)?.let { it.tripId to it.request })
    }

    @Test
    fun `환율은 그날 값, 직전 값, 가장 이른 값 순서로 고른다`() = runTest {
        fun rate(date: String, rate: String, quote: String = "KRW") = FxRateRow("JPY", quote, date, rate, "ecb", 1)
        db.fxRates().save(listOf(rate("2027-01-05", "8.1"), rate("2027-01-08", "8.2"), rate("2027-01-08", "0.0061", "USD")))
        suspend fun find(date: String) = db.fxRates().find("JPY", "KRW", date)?.rate
        assertEquals(listOf("8.2", "8.1", "8.2", "8.1"), listOf(find("2027-01-08"), find("2027-01-07"), find("2027-01-31"), find("2026-12-01")))
        assertNull(db.fxRates().find("KRW", "JPY", "2027-01-08"))
        db.fxRates().save(listOf(rate("2027-01-08", "8.3")))
        assertEquals("8.3", find("2027-01-08"))
        assertEquals("2027-01-08", db.fxRates().observeLatestDate().first())
    }

    @Test
    fun `마지막 서버 요약을 달과 여행별로 보관한다`() = runTest {
        val dao = db.ledgerSnapshots()
        dao.save(LedgerSnapshotRow(LedgerSnapshotRow.MONTH, "2027-01", """{"a":1}""", 100, 5))
        dao.save(LedgerSnapshotRow(LedgerSnapshotRow.TRIP, "2027-01", "{}", 0, 5))
        dao.save(LedgerSnapshotRow(LedgerSnapshotRow.MONTH, "2027-01", """{"a":2}""", 200, 6))
        assertEquals("""{"a":2}""" to 200L, dao.observe("month", "2027-01").first()?.let { it.payload to it.localSpentMinorJpy })
        dao.delete("month", "2027-01")
        assertNull(dao.find("month", "2027-01"))
        assertEquals("{}", dao.find("trip", "2027-01")?.payload)
    }

    @Test
    fun `로그아웃하면 가계부와 영수증도 비운다`() = runTest {
        save(row("1", 100), "food" to 100)
        db.receiptUploads().enqueue(upload("r1"), listOf(page("r1", 1)))
        db.fxRates().save(listOf(FxRateRow("JPY", "KRW", "2027-01-05", "8.1", "ecb", 1)))
        db.ledgerSnapshots().save(LedgerSnapshotRow("month", "2027-01", "{}", 0, 1))
        db.wipe()
        assertTrue(dao.observe(from, to).first().isEmpty() && dao.entries("1").isEmpty() && dao.splits("1").isEmpty())
        assertTrue(db.receiptUploads().observeAll().first().isEmpty() && db.receiptUploads().pages("r1").isEmpty())
        assertNull(db.fxRates().find("JPY", "KRW", "2027-01-05"))
        assertNull(db.ledgerSnapshots().find("month", "2027-01"))
    }

    @Test
    fun `스키마 파일에 3단계의 테이블이 모두 있다`() {
        fun tables(version: Int) = Regex("\"tableName\": \"(\\w+)\"")
            .findAll(File("schemas/com.seonology.journey.core.database.JourneyDatabase/$version.json").readText()).map { it.groupValues[1] }.toSet()
        assertEquals(
            setOf(
                "accounts", "categories", "merchants", "category_rules", "budgets", "household_settings", "receipt_scans", "receipts",
                "transaction_entries", "transaction_splits", "receipt_uploads", "receipt_upload_pages", "fx_rates", "ledger_snapshots",
            ),
            tables(2) - tables(1),
        )
        assertTrue(tables(2).containsAll(tables(1)))
    }
}
