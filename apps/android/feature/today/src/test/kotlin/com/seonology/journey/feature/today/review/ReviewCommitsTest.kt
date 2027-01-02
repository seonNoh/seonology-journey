package com.seonology.journey.feature.today.review

import androidx.room3.Room
import androidx.room3.withWriteTransaction
import androidx.sqlite.driver.AndroidSQLiteDriver
import com.seonology.journey.api.model.BatchConflict
import com.seonology.journey.api.model.BatchResult
import com.seonology.journey.api.model.ReceiptScan
import com.seonology.journey.api.model.Transaction
import com.seonology.journey.api.model.TransactionBatchRequest
import com.seonology.journey.core.database.JourneyDatabase
import com.seonology.journey.core.database.OutboxEntry
import com.seonology.journey.core.database.Transactor
import com.seonology.journey.core.designsystem.UNDO_MILLIS
import com.seonology.journey.core.network.ApiJson
import com.seonology.journey.core.network.LedgerApi
import com.seonology.journey.core.network.patchBody
import com.seonology.journey.core.sync.ChangesResult
import com.seonology.journey.core.sync.JpyConverter
import com.seonology.journey.core.sync.LedgerEdits
import com.seonology.journey.core.sync.PlaceStore
import com.seonology.journey.core.sync.ReceiptScanStore
import com.seonology.journey.core.sync.ReceiptStore
import com.seonology.journey.core.sync.SendResult
import com.seonology.journey.core.sync.SyncApi
import com.seonology.journey.core.sync.SyncEngine
import com.seonology.journey.core.sync.TransactionStore
import com.seonology.journey.core.sync.VisitStore
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.test.advanceTimeBy
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.jsonObject
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.annotation.Config
import java.io.IOException
import java.lang.reflect.Proxy

/** 실제 Room과 실제 전송 대기열에 저장하고, 서버의 응답만 흉내 낸다. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class ReviewCommitsTest {
    private val fixtures = ReviewFixtures
    private val db = Room.inMemoryDatabaseBuilder<JourneyDatabase>(RuntimeEnvironment.getApplication()).setDriver(AndroidSQLiteDriver()).build()
    private val receiptStore = ReceiptStore(db.receipts())
    private val scanStore = ReceiptScanStore(db.receiptScans())
    private val transactionStore = TransactionStore(db.transactions(), db.accounts(), JpyConverter(db.fxRates()))
    private val placeStore = PlaceStore(db.places())
    private val visitStore = VisitStore(db.visits(), db.places(), db.userSettings())
    private val offline = object : SyncApi {
        override suspend fun send(entry: OutboxEntry): SendResult = SendResult.Retry("offline", offline = true)
        override suspend fun changes(cursor: String?): ChangesResult = ChangesResult.Failed
    }
    private val engine = SyncEngine(
        Transactor { block -> db.withWriteTransaction { block() } }, db.outbox(), db.sync(), offline, setOf(receiptStore, scanStore, transactionStore, placeStore, visitStore),
    )
    private val api = FakeLedgerApi()
    private var synced = 0
    private val commits = ReviewCommits(engine, { synced++ }, db.outbox(), db.receipts(), db.receiptScans(), db.transactions(), db.visits(), placeStore, api)

    @Before
    fun fill() = runBlocking {
        receiptStore.put(fixtures.RECEIPT, json(fixtures.receipt()))
        scanStore.put(fixtures.SCAN, json(fixtures.scan()))
        transactionStore.put(fixtures.PAID, json(fixtures.transaction()))
        visitStore.put(fixtures.VISIT, json(fixtures.visit()))
    }

    @After
    fun close() = db.close()

    private fun json(text: String): JsonObject = ApiJson.parseToJsonElement(text).jsonObject
    private suspend fun entry(type: ReviewType) = ReviewModel.entries(
        ReviewSource(
            db.receipts().observeNeedsReview().first(), db.receiptScans().observeOpen().first(), db.transactions().observeNeedsReview().first(),
            fixtures.categories, me = fixtures.ME, visits = db.visits().observeSuggested().first(),
        ),
    ).single { it.type == type }

    private suspend fun waiting(id: String) = db.outbox().forEntity(id)

    private suspend fun problem(block: suspend () -> Unit): ReviewProblem? = try {
        block()
        null
    } catch (e: Exception) {
        ReviewProblem.of(e)
    }

    @Test
    fun `영수증을 확정하면 버전과 함께 대기열에 들어가고 확인함에서 빠진다`() = runBlocking {
        commits.confirm(entry(ReviewType.RECEIPT), ReviewChoice(), byItem = true)
        val sent = waiting(fixtures.RECEIPT).single()
        assertEquals("receipts/${fixtures.RECEIPT}/confirm", sent.path)
        assertEquals(3, sent.baseVersion)
        assertEquals(JsonPrimitive(true), json(sent.body!!)["split_by_item"])
        assertTrue(db.receipts().observeNeedsReview().first().isEmpty())
        assertEquals(1, synced)
    }

    @Test
    fun `합계만 저장하면 품목으로 나누지 않는다`() = runBlocking {
        commits.confirm(entry(ReviewType.RECEIPT), ReviewChoice(), byItem = false)
        assertEquals(JsonPrimitive(false), json(waiting(fixtures.RECEIPT).single().body!!)["split_by_item"])
    }

    @Test
    fun `제외는 종류에 맞는 요청을 보낸다`() = runBlocking {
        commits.reject(entry(ReviewType.RECEIPT))
        commits.reject(entry(ReviewType.FAILED))
        commits.reject(entry(ReviewType.TRANSACTION))
        assertEquals("POST receipts/${fixtures.RECEIPT}/reject", waiting(fixtures.RECEIPT).single().let { "${it.method} ${it.path}" })
        assertEquals("DELETE receipt-scans/${fixtures.SCAN}", waiting(fixtures.SCAN).single().let { "${it.method} ${it.path}" })
        assertEquals("DELETE ledger/transactions/${fixtures.PAID}", waiting(fixtures.PAID).single().let { "${it.method} ${it.path}" })
    }

    @OptIn(ExperimentalCoroutinesApi::class)
    @Test
    fun `5초 안에 되돌리면 대기열에 아무것도 없고 확인함에 남는다`() = runTest {
        val queue = ReviewQueue(backgroundScope)
        val entry = entry(ReviewType.RECEIPT)
        queue.act(ReviewAction.CONFIRM, entry) { commits.confirm(entry, ReviewChoice(), byItem = true) }
        val _ = queue.undo(queue.current.value!!.number)
        advanceTimeBy(UNDO_MILLIS * 2)
        assertTrue(waiting(fixtures.RECEIPT).isEmpty())
        assertEquals("needs_review", db.receipts().find(fixtures.RECEIPT)?.reviewState)
    }

    @Test
    fun `카드를 본 뒤에 바뀐 영수증은 확정하지 않는다`() = runBlocking {
        val seen = entry(ReviewType.RECEIPT)
        receiptStore.put(fixtures.RECEIPT, json(fixtures.receipt(version = 4, total = 9000)))
        assertEquals(ReviewProblem.CHANGED, problem { commits.confirm(seen, ReviewChoice(), byItem = true) })
        assertTrue(waiting(fixtures.RECEIPT).isEmpty())
    }

    @Test
    fun `보내지 않은 수정이 있으면 그 수정부터 보낸다`() = runBlocking {
        engine.save(LedgerEdits.updateReceipt(fixtures.RECEIPT, patchBody("total_minor" to JsonPrimitive(1300))))
        assertEquals(ReviewProblem.UNSENT, problem { commits.confirm(entry(ReviewType.RECEIPT), ReviewChoice(), byItem = true) })
        assertEquals("PATCH", waiting(fixtures.RECEIPT).single().method)
        assertEquals(1, synced)
    }

    @Test
    fun `품목을 고치고 아직 보내지 않은 영수증도 읽고, 확정하면 수정부터 보내게 한다`() = runBlocking {
        // 영수증 화면에서 품목을 고치면 `items`에 `line`이 없고, 나눈 품목에는 `id`도 없다.
        val items = ApiJson.parseToJsonElement(
            """[{"id":"019c0000-0000-7000-8000-000000000101","name_raw":"품목 1","amount_minor":700,"discount_minor":0,"category_id":"${fixtures.GROCERY}"},
                {"name_raw":"나눈 품목","amount_minor":300,"discount_minor":0,"category_id":null},{"name_raw":"나눈 품목","amount_minor":200,"discount_minor":0}]""",
        )
        engine.save(LedgerEdits.updateReceipt(fixtures.RECEIPT, patchBody("items" to items)))
        val shown = entry(ReviewType.RECEIPT)
        assertEquals(3, shown.version)
        assertEquals(3, shown.itemCount)
        assertEquals("https://files.example/1", shown.image?.data)
        assertEquals(ReviewProblem.UNSENT, problem { commits.confirm(shown, ReviewChoice(), byItem = true) })
        assertEquals(ReviewProblem.UNSENT, problem { commits.reject(shown) })
        assertEquals("PATCH", waiting(fixtures.RECEIPT).single().method)
    }

    @Test
    fun `상대에게 물으면 확인할 사람이 바뀌고 내 목록에서 빠진다`() = runBlocking {
        commits.ask(entry(ReviewType.TRANSACTION))
        assertEquals(JsonPrimitive(fixtures.PARTNER), json(waiting(fixtures.PAID).single().body!!)["reviewer_sub"])
        val left = ReviewModel.entries(ReviewSource(transactions = db.transactions().observeNeedsReview().first(), me = fixtures.ME))
        assertTrue(left.isEmpty())
    }

    @Test
    fun `거래는 분류를 바꾼 뒤 새 버전으로 확정한다`() = runBlocking {
        api.transactions += listOf(6 to "needs_review", 7 to "confirmed")
        commits.confirm(entry(ReviewType.TRANSACTION), ReviewChoice(categoryId = fixtures.GROCERY), byItem = true)
        assertEquals(listOf("set_category" to 5, "confirm" to 6), api.batches.map { it.action.value to it.items.single().version })
        assertEquals(fixtures.GROCERY, api.batches.first().categoryId)
        assertEquals("confirmed", db.transactions().find(fixtures.PAID)?.reviewState)
        assertTrue(waiting(fixtures.PAID).isEmpty())
    }

    @Test
    fun `상대가 먼저 고친 거래와 인터넷이 없는 경우를 구분한다`() = runBlocking {
        api.result = { BatchResult(emptyList(), listOf(BatchConflict(it, 9)), emptyList()) }
        assertEquals(ReviewProblem.CHANGED, problem { commits.confirm(entry(ReviewType.TRANSACTION), ReviewChoice(), byItem = true) })
        api.result = { throw IOException("offline") }
        assertEquals(ReviewProblem.OFFLINE, problem { commits.confirm(entry(ReviewType.TRANSACTION), ReviewChoice(), byItem = true) })
        assertEquals("needs_review", db.transactions().find(fixtures.PAID)?.reviewState)
    }

    @Test
    fun `다시 읽으면 실패 목록에서 빠진다`() = runBlocking {
        commits.retry(entry(ReviewType.FAILED))
        assertEquals("queued", db.receiptScans().find(fixtures.SCAN)?.state)
    }

    @Test
    fun `방문을 확정하면 고른 장소의 이름이 바로 보이고 확인함에서 빠진다`() = runBlocking {
        val seen = entry(ReviewType.VISIT)
        commits.confirm(seen, ReviewChoice(place = seen.visit!!.places.last()), byItem = true)
        val sent = waiting(fixtures.VISIT).single()
        assertEquals("PATCH visits/${fixtures.VISIT}" to 2, "${sent.method} ${sent.path}" to sent.baseVersion)
        assertEquals("""{"state":"confirmed","place_id":"${fixtures.OTHER_PLACE}"}""", sent.body)
        assertEquals(listOf("confirmed", fixtures.OTHER_PLACE, "鯨茶房"), db.visits().find(fixtures.VISIT)!!.let { listOf(it.state, it.placeId, it.placeName) })
        assertEquals("고래 다방", db.places().find(fixtures.OTHER_PLACE)?.nameKo)
        assertTrue(db.visits().observeSuggested().first().isEmpty())
        assertEquals(1, synced)
    }

    @Test
    fun `방문이 아니면 지우지 않고 제외로 남긴다`() = runBlocking {
        commits.reject(entry(ReviewType.VISIT))
        assertEquals("""{"state":"rejected"}""", waiting(fixtures.VISIT).single().body)
        assertEquals("rejected", db.visits().find(fixtures.VISIT)?.state)
    }

    @Test
    fun `상대가 먼저 처리한 방문과 장소를 고르지 않은 방문은 확정하지 않는다`() = runBlocking {
        val seen = entry(ReviewType.VISIT)
        assertEquals(ReviewProblem.FAILED, problem { commits.confirm(seen.copy(visit = seen.visit!!.copy(places = emptyList())), ReviewChoice(), byItem = true) })
        visitStore.put(fixtures.VISIT, json(fixtures.visit(version = 3)))
        assertEquals(ReviewProblem.CHANGED, problem { commits.confirm(seen, ReviewChoice(), byItem = true) })
        visitStore.put(fixtures.VISIT, json(fixtures.visit(state = "confirmed")))
        assertEquals(ReviewProblem.CHANGED, problem { commits.reject(seen) })
        assertTrue(waiting(fixtures.VISIT).isEmpty())
    }

    @OptIn(ExperimentalCoroutinesApi::class)
    @Test
    fun `방문의 확정도 5초 안에 되돌릴 수 있다`() = runTest {
        val queue = ReviewQueue(backgroundScope)
        val entry = entry(ReviewType.VISIT)
        queue.act(ReviewAction.CONFIRM, entry) { commits.confirm(entry, ReviewChoice(), byItem = true) }
        assertEquals(entry.key, queue.undo(queue.current.value!!.number))
        advanceTimeBy(UNDO_MILLIS * 2)
        assertEquals("suggested", db.visits().find(fixtures.VISIT)?.state)
        assertTrue(waiting(fixtures.VISIT).isEmpty())
    }

    /** 쓰는 요청만 답하고 나머지는 부르면 실패한다. */
    private inner class FakeLedgerApi : LedgerApi by unused {
        val batches = mutableListOf<TransactionBatchRequest>()
        val transactions = mutableListOf<Pair<Int, String>>()
        var result: (String) -> BatchResult = { BatchResult(listOf(it), emptyList(), emptyList()) }

        override suspend fun batchTransactions(body: TransactionBatchRequest, key: String): BatchResult {
            batches += body
            return result(body.items.single().id)
        }

        override suspend fun transaction(id: String): Transaction {
            val (version, state) = transactions.removeAt(0)
            return ApiJson.decodeFromString(ReviewFixtures.transaction(version).replace("\"review_state\":\"needs_review\"", "\"review_state\":\"$state\""))
        }

        override suspend fun retryReceiptScan(id: String, key: String): ReceiptScan = ApiJson.decodeFromString(ReviewFixtures.scan("queued"))
    }

    private companion object {
        val unused = Proxy.newProxyInstance(LedgerApi::class.java.classLoader, arrayOf(LedgerApi::class.java)) { _, method, _ -> error(method.name) } as LedgerApi
    }
}
