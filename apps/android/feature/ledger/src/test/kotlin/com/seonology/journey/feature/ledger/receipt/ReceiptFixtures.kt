package com.seonology.journey.feature.ledger.receipt

import android.content.Context
import androidx.room3.Room
import androidx.room3.withWriteTransaction
import androidx.sqlite.driver.AndroidSQLiteDriver
import com.seonology.journey.api.model.LedgerScope
import com.seonology.journey.api.model.Receipt
import com.seonology.journey.api.model.ReceiptCheck
import com.seonology.journey.api.model.ReceiptItem
import com.seonology.journey.api.model.ReceiptReviewState
import com.seonology.journey.api.model.ReceiptSuggestion
import com.seonology.journey.core.database.JourneyDatabase
import com.seonology.journey.core.database.OutboxEntry
import com.seonology.journey.core.database.Transactor
import com.seonology.journey.core.model.Uuid7
import com.seonology.journey.core.network.ApiBase
import com.seonology.journey.core.network.ApiJson
import com.seonology.journey.core.network.LedgerApiModule
import com.seonology.journey.core.network.NetworkModule
import com.seonology.journey.core.network.ReceiptStorage
import com.seonology.journey.core.network.TokenSource
import com.seonology.journey.core.sync.ChangesResult
import com.seonology.journey.core.sync.ReceiptScanStore
import com.seonology.journey.core.sync.ReceiptStore
import com.seonology.journey.core.sync.SendResult
import com.seonology.journey.core.sync.SyncApi
import com.seonology.journey.core.sync.SyncEngine
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import mockwebserver3.Dispatcher
import mockwebserver3.MockResponse
import mockwebserver3.MockWebServer
import mockwebserver3.RecordedRequest
import okhttp3.Interceptor
import org.robolectric.RuntimeEnvironment
import java.io.File
import java.io.IOException
import java.time.Instant
import java.time.OffsetDateTime
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicInteger

/**
 * 영수증 전송에 필요한 계약만 흉내 낸 서버. 같은 키로 다시 등록하면 새로 만들지 않고 업로드 주소만 새로 준다.
 * 요청은 `register`, `put 1`, `submit`처럼 기록한다.
 */
class FakeReceiptServer(private val now: () -> Long) : Dispatcher() {
    class Scan(val key: String, val body: String, val pages: List<Int>, var state: String = "uploading", var submitKey: String? = null)

    val scans = linkedMapOf<String, Scan>()
    val log = mutableListOf<String>()
    val files = mutableMapOf<String, ByteArray>()
    val putTokens = mutableListOf<String?>()

    /** 단계 이름으로 정한 오류. 한 번 쓰고 없앤다. */
    val errors = mutableMapOf<String, Int>()
    var duplicate: String? = null
    var urlMinutes = 15L

    /** 이 단계의 요청을 받은 뒤 [release]를 부를 때까지 응답하지 않는다. */
    @Volatile
    var hang: String? = null
    val arrived = CountDownLatch(1)
    private val gate = CountDownLatch(1)
    private val issued = AtomicInteger()

    fun release() = gate.countDown()

    override fun dispatch(request: RecordedRequest): MockResponse {
        val step = step(request)
        synchronized(this) {
            log += step
            errors.remove(step)?.let { return MockResponse(code = it) }
        }
        if (hang == step) {
            hang = null
            arrived.countDown()
            gate.await(10, TimeUnit.SECONDS)
        }
        return synchronized(this) { answer(step, request) }
    }

    private fun answer(step: String, request: RecordedRequest): MockResponse {
        val path = request.url.pathSegments
        return when {
            step == "register" -> register(request)
            step.startsWith("put") -> {
                putTokens += request.headers["Authorization"]
                files["${path[1]}/${path[2]}"] = request.body!!.toByteArray()
                MockResponse()
            }

            step == "submit" -> {
                val scan = scans.getValue(path[path.size - 2])
                scan.state = "queued"
                scan.submitKey = request.headers["Idempotency-Key"]
                MockResponse(body = scanJson(path[path.size - 2], scan.state))
            }

            else -> MockResponse(body = scanJson(path[path.size - 2], "queued"))
        }
    }

    private fun register(request: RecordedRequest): MockResponse {
        val text = request.body!!.utf8()
        val json = ApiJson.parseToJsonElement(text).jsonObject
        val id = json.getValue("id").jsonPrimitive.content
        val key = request.headers["Idempotency-Key"]!!
        val pages = json.getValue("files").jsonArray.map { it.jsonObject.getValue("page").jsonPrimitive.content.toInt() }
        val scan = scans.getOrPut(id) { Scan(key, text, pages) }
        check(scan.key == key && scan.body == text) { "같은 영수증을 다른 키나 본문으로 등록했다" }
        val expires = Instant.ofEpochMilli(now() + TimeUnit.MINUTES.toMillis(urlMinutes))
        val uploads = pages.joinToString(",") {
            """{"page":$it,"target":{"url":"${request.url.resolve("/storage/$id/$it?n=${issued.incrementAndGet()}")}","method":"PUT","headers":{"x-test":"signed"},"expires_at":"$expires"}}"""
        }
        val same = duplicate?.let { "\"$it\"" }.orEmpty()
        return MockResponse(code = 201, body = """{"scan":${scanJson(id, scan.state)},"uploads":[${if (scan.state == "uploading") uploads else ""}],"duplicate_receipt_ids":[$same]}""")
    }

    companion object {
        fun step(method: String, path: List<String>) = when {
            method == "PUT" -> "put ${path[2]}"
            path.last() == "receipt-scans" -> "register"
            else -> path.last()
        }

        private fun step(request: RecordedRequest) = step(request.method, request.url.pathSegments)

        fun scanJson(id: String, state: String, receiptIds: List<String> = emptyList()) =
            """{"id":"$id","source":"camera","owner_sub":"a","visibility":"shared","state":"$state","receipt_ids":[${receiptIds.joinToString(",") { "\"$it\"" }}],"version":1,"created_at":"2027-01-05T03:00:00Z"}"""
    }
}

/** 실제 Room과 실제 HTTP 요청으로 이은 대기열. [restart]는 앱이 꺼졌다가 다시 켜진 것과 같다. */
class ReceiptFixtures {
    val context: Context = RuntimeEnvironment.getApplication()
    val db = Room.inMemoryDatabaseBuilder<JourneyDatabase>(context).setDriver(AndroidSQLiteDriver()).build()
    val transactor = Transactor { block -> db.withWriteTransaction { block() } }
    val dao = db.receiptUploads()

    @Volatile
    var now = System.currentTimeMillis()
    val journey = FakeReceiptServer { now }
    private val web = MockWebServer().apply {
        dispatcher = journey
        start()
    }

    /** 서버는 처리했지만 응답이 오지 않은 단계. 한 번 쓰고 없앤다. */
    @Volatile
    var lost: String? = null

    @Volatile
    var airplane = false
    private val line = Interceptor { chain ->
        if (airplane) throw IOException("airplane mode")
        val step = FakeReceiptServer.step(chain.request().method, chain.request().url.pathSegments)
        val response = chain.proceed(chain.request())
        if (lost == step) {
            lost = null
            response.close()
            throw IOException("connection lost")
        }
        response
    }
    private val tokens = object : TokenSource {
        override suspend fun current() = "secret"
        override suspend fun refresh(rejected: String?): String? = null
    }
    private val base = ApiBase(web.url("/api/v1/").toString())
    val api = LedgerApiModule.ledgerApi(
        NetworkModule.retrofit(NetworkModule.client(tokens, base).newBuilder().addInterceptor(line).build(), base, ApiJson),
    )
    private val storage = ReceiptStorage(NetworkModule.plainClient().newBuilder().addInterceptor(line).build())

    val receiptStore = ReceiptStore(db.receipts())
    val scanStore = ReceiptScanStore(db.receiptScans())

    /** 동기화 요청의 응답. 처음에는 연결이 없는 상태이다. */
    @Volatile
    var reply: (OutboxEntry) -> SendResult = { SendResult.Retry("offline", offline = true) }
    private val remote = object : SyncApi {
        override suspend fun send(entry: OutboxEntry): SendResult = reply(entry)
        override suspend fun changes(cursor: String?): ChangesResult = ChangesResult.Failed
    }
    val engine = SyncEngine(transactor, db.outbox(), db.sync(), remote, setOf(receiptStore, scanStore))
    val files = ReceiptFiles(context)
    val synced = AtomicInteger()

    /** 예약한 작업의 대기 시간. 0이면 바로 시작한다. */
    val starts = mutableListOf<Long>()
    var cancels = 0
    val starter = object : ReceiptUploadStarter {
        override suspend fun start(delayMillis: Long) {
            synchronized(starts) { starts += delayMillis }
        }

        override fun cancel() {
            cancels++
        }
    }
    lateinit var runner: ReceiptUploadRunner
    lateinit var settler: ReceiptSettler
    lateinit var queue: ReceiptQueue

    init {
        restart()
    }

    fun restart(starter: ReceiptUploadStarter = this.starter) {
        runner = ReceiptUploadRunner(dao, transactor, api, storage) { synced.incrementAndGet() }.also { it.clock = { now } }
        settler = ReceiptSettler(dao, db.receiptScans(), db.receipts(), engine, files) { synced.incrementAndGet() }
        queue = ReceiptQueue(
            files, transactor, dao, db.sync(), db.receiptScans(), db.receipts(), engine, api, runner, settler, starter, { synced.incrementAndGet() },
        )
    }

    fun close() {
        journey.release()
        web.close()
        db.close()
        File(context.filesDir, "receipts").deleteRecursively()
    }

    /** 지어낸 내용의 파일로 만든 영수증. 전송은 사진의 내용을 보지 않는다. */
    fun captured(pages: Int = 1, fields: DraftFields = DraftFields(), id: String = Uuid7.next()): CapturedReceipt {
        val stored = (1..pages).map { page ->
            val file = File(files.folder(id).apply { mkdirs() }, "page-$page.jpg").apply { writeText("$id-$page") }
            StoredPage(page, file.path, JPEG, file.length(), ReceiptFiles.sha256(file), 100, 200)
        }
        return CapturedReceipt(id, OffsetDateTime.parse("2027-01-05T12:34:00+09:00"), stored, fields)
    }

    suspend fun send(pages: Int = 1, options: CaptureOptions = CaptureOptions(), fields: DraftFields = DraftFields()): CapturedReceipt =
        captured(pages, fields).also { queue.send(listOf(it), options) }

    suspend fun state(id: String) = dao.find(id)?.state
    fun exists(id: String) = files.folder(id).exists()

    suspend fun recognized(scanId: String, vararg receipts: Receipt, state: String = "done") {
        scanStore.put(scanId, json(FakeReceiptServer.scanJson(scanId, state, receipts.map { it.id })))
        receipts.forEach { store(it) }
    }

    suspend fun store(receipt: Receipt) = receiptStore.put(receipt.id, ApiJson.encodeToJsonElement(Receipt.serializer(), receipt).jsonObject)

    companion object {
        fun json(text: String): JsonObject = ApiJson.parseToJsonElement(text).jsonObject

        fun item(line: Int, name: String, minor: Long, category: String? = "grocery", quantity: String? = null, unitPrice: Long? = null, discount: Long = 0) =
            ReceiptItem(id = "i$line", line = line, nameRaw = name, amountMinor = minor, discountMinor = discount, quantity = quantity, unitPriceMinor = unitPrice, categoryId = category)

        /** 지어낸 영수증. 품목의 합과 합계가 1,000엔으로 같다. */
        fun receipt(
            id: String = "r",
            scanId: String = "s",
            items: List<ReceiptItem> = listOf(item(1, "テスト牛乳", 300), item(2, "テスト洗剤", 700, "living")),
            total: Long? = 1_000,
            transactionId: String? = null,
            reviewState: ReceiptReviewState = ReceiptReviewState.NEEDS_REVIEW,
            visibility: Receipt.Visibility = Receipt.Visibility.SHARED,
            checks: List<ReceiptCheck> = emptyList(),
        ) = Receipt(
            id = id, scanId = scanId, seq = 1, kind = Receipt.Kind.SALE, timeKnown = true, taxes = emptyList(), discounts = emptyList(), payments = emptyList(),
            handwritten = false, cutOff = false, unsure = emptyList(), checks = checks, items = items, images = emptyList(), reviewState = reviewState,
            suggested = ReceiptSuggestion(scope = LedgerScope.SHARED, matches = emptyList(), categoryId = "grocery", accountId = "card"),
            visibility = visibility, ownerSub = "a", version = 3, createdAt = "2027-01-05T03:40:00Z", transactionId = transactionId,
            merchantName = "テストストア", issuedAt = "2027-01-05T12:34:00+09:00", issuedTz = "Asia/Tokyo", issuedOn = "2027-01-05", currency = "JPY", totalMinor = total,
        )
    }
}
