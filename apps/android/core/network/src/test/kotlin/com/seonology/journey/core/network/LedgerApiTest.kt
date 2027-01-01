package com.seonology.journey.core.network

import com.seonology.journey.api.model.BudgetInput
import com.seonology.journey.api.model.BudgetReplaceRequest
import com.seonology.journey.api.model.Money
import com.seonology.journey.api.model.ReceiptFileInput
import com.seonology.journey.api.model.ReceiptScanCreateRequest
import com.seonology.journey.api.model.ReceiptSource
import com.seonology.journey.api.model.ReviewKind
import com.seonology.journey.api.model.TransactionBatchRequest
import com.seonology.journey.api.model.TransactionPatchRequest
import com.seonology.journey.api.model.TransactionType
import com.seonology.journey.api.model.VersionedId
import com.seonology.journey.api.model.VersionedRequest
import kotlinx.coroutines.runBlocking
import kotlinx.serialization.json.JsonPrimitive
import mockwebserver3.MockResponse
import mockwebserver3.MockWebServer
import mockwebserver3.RecordedRequest
import org.junit.jupiter.api.AfterEach
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertThrows
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.BeforeEach
import org.junit.jupiter.api.Test
import org.junit.jupiter.api.io.TempDir
import java.io.File
import java.util.UUID

class LedgerApiTest {
    private val server = MockWebServer()
    private lateinit var api: LedgerApi

    @BeforeEach
    fun start() {
        server.start()
        val base = ApiBase(server.url("/api/v1/").toString())
        api = LedgerApiModule.ledgerApi(NetworkModule.retrofit(NetworkModule.client(Tokens, base), base, ApiJson))
    }

    @AfterEach
    fun stop() = server.close()

    private object Tokens : TokenSource {
        override suspend fun current(): String? = "secret"
        override suspend fun refresh(rejected: String?): String? = null
    }

    private fun reply(body: String, code: Int = 200) = server.enqueue(MockResponse(code = code, body = body))
    private fun line(request: RecordedRequest) = "${request.method} ${request.url.encodedPath.removePrefix("/api/v1/")}${request.url.query?.let { "?$it" }.orEmpty()}"

    @Test
    fun `월 요약과 정산과 환율을 정수와 문자열로 읽는다`() = runBlocking {
        reply(
            """{"month":"2027-01","from":"2027-01-01","to":"2027-01-31","income_minor_jpy":300000,"expense_minor_jpy":200000,"fixed_minor_jpy":80000,"variable_minor_jpy":120000,
            "budget_minor_jpy":null,"spent_today_minor_jpy":0,"forecast_minor_jpy":352500,"categories":[{"category_id":"c","spent_minor_jpy":1,"previous_minor_jpy":2,"count":3}],
            "days":[],"people":[],"upcoming":[],"review_count":1,"hidden_count":2}""",
        )
        val summary = api.summary("2027-01")
        assertEquals(352_500L to 2, summary.forecastMinorJpy to summary.hiddenCount)
        assertNull(summary.budgetMinorJpy)
        reply("""{"date":"2027-01-05","base":"JPY","rates":{"KRW":"8.2387","USD":"0.0061511"},"source":"ecb"}""")
        assertEquals("8.2387", api.fxRates("2027-01-05", "JPY", "KRW,USD").rates["KRW"])
        reply("""{"from":"2027-01-01","to":"2027-01-31","from_sub":"b","to_sub":"a","amount_minor_jpy":23000,"people":[],"estimated_count":0}""")
        assertEquals(23_000L, api.previewSettlement("2027-01-01", "2027-01-31").amountMinorJpy)
        assertEquals(
            listOf("GET ledger/summary?month=2027-01", "GET ledger/fx?date=2027-01-05&base=JPY&quotes=KRW,USD", "GET ledger/settlement?from=2027-01-01&to=2027-01-31"),
            List(3) { line(server.takeRequest()) },
        )
    }

    @Test
    fun `목록의 조건은 서버의 값과 이름으로 보낸다`() = runBlocking {
        reply("""{"items":[],"nextCursor":null,"totals":{"expense_minor_jpy":0,"income_minor_jpy":0,"count":0,"hidden_count":4}}""")
        assertEquals(4, api.listTransactions(from = "2027-01-01", type = TransactionType.EXPENSE, minMinorJpy = 100, deleted = true).totals.hiddenCount)
        reply("""{"items":[],"nextCursor":null,"counts":{"receipt":1}}""")
        assertEquals(mapOf("receipt" to 1), api.listReview(kind = ReviewKind.RECEIPT_FAILED, mine = true).counts)
        repeat(6) { reply("""{"items":[],"nextCursor":null}""") }
        api.listAccounts(includeClosed = true)
        api.listCategories()
        api.listMerchants(q = "가게")
        api.listRules()
        api.listBudgets(tripId = "t")
        api.searchReceiptItems("우유")
        assertEquals(
            listOf(
                "GET ledger/transactions?from=2027-01-01&type=expense&min_minor_jpy=100&deleted=true&limit=100", "GET review?kind=receipt_failed&mine=true&limit=100",
                "GET ledger/accounts?include_closed=true&limit=100", "GET ledger/categories?limit=100", "GET ledger/merchants?q=가게&limit=100",
                "GET ledger/rules?limit=100", "GET ledger/budgets?trip_id=t&limit=100", "GET receipt-items?q=우유&limit=100",
            ),
            List(8) { line(server.takeRequest()) },
        )
    }

    @Test
    fun `저장 요청에는 UUIDv7 키를 붙이고 정한 키가 있으면 그대로 쓴다`() = runBlocking {
        reply("""{"succeeded":["a"],"conflicts":[{"id":"b","version":3}],"missing":[]}""")
        val result = api.batchTransactions(TransactionBatchRequest(TransactionBatchRequest.Action.SET_CATEGORY, listOf(VersionedId("a", 1), VersionedId("b", 2)), categoryId = "c"))
        assertEquals(listOf("a") to listOf("b"), result.succeeded to result.conflicts.map { it.id })
        reply("""{"items":[],"nextCursor":null}""")
        api.replaceBudgets(BudgetReplaceRequest(listOf(BudgetInput(Money(300_000, "JPY"))), month = "2027-01-01"))
        reply("""{"scan":${scan("uploading")},"uploads":[{"page":1,"target":{"url":"https://r2/1","method":"PUT","headers":{},"expires_at":"2027-01-05T00:15:00Z"}}],"duplicate_receipt_ids":["r9"]}""", 201)
        val file = ReceiptFileInput(1, ReceiptFileInput.MimeType.IMAGE_SLASH_JPEG, 10, "0".repeat(64))
        assertEquals(listOf("r9"), api.createReceiptScan(ReceiptScanCreateRequest("s1", ReceiptSource.CAMERA, listOf(file)), key = "k1").duplicateReceiptIds)
        reply(scan("queued"), 202)
        api.submitReceiptScan("s1", key = "k2")
        reply(scan("queued"), 202)
        api.retryReceiptScan("s1")

        val batch = server.takeRequest()
        assertEquals("POST ledger/transactions:batch", line(batch))
        assertEquals(7, UUID.fromString(batch.headers["Idempotency-Key"]).version())
        assertEquals("""{"action":"set_category","items":[{"id":"a","version":1},{"id":"b","version":2}],"category_id":"c"}""", batch.body?.utf8())
        val budgets = server.takeRequest()
        assertEquals("PUT ledger/budgets" to """{"budgets":[{"amount":{"minor":300000,"currency":"JPY"}}],"month":"2027-01-01"}""", line(budgets) to budgets.body?.utf8())
        assertEquals(listOf("POST receipt-scans" to "k1", "POST receipt-scans/s1/submit" to "k2"), List(2) { server.takeRequest() }.map { line(it) to it.headers["Idempotency-Key"] })
        assertEquals("POST receipt-scans/s1/retry", line(server.takeRequest()))
    }

    private fun scan(state: String) =
        """{"id":"s1","source":"camera","owner_sub":"a","visibility":"shared","state":"$state","receipt_ids":[],"version":1,"created_at":"2027-01-05T00:00:00Z"}"""

    @Test
    fun `비우는 칸은 patchBody로 만들어야 null로 전송된다`() = runBlocking {
        assertEquals("""{"version":1}""", ApiJson.encodeToString(TransactionPatchRequest(1, note = null)))
        reply("""{"base_currency":"JPY","month_start_day":1,"share_mode":"equal","share_bps":{},"income_gross":false,"version":2}""")
        api.patchHouseholdSettings(patchBody("version" to JsonPrimitive(1), "home" to null))
        assertEquals("""{"version":1,"home":null}""", server.takeRequest().body?.utf8())
    }

    @Test
    fun `나머지 주소도 계약과 같다`() = runBlocking {
        // 응답의 내용은 보지 않는다. 형식이 맞지 않아 실패해도 요청의 주소는 확인할 수 있다.
        val calls: List<suspend () -> Any> = listOf(
            { api.householdSettings() }, { api.transaction("t") }, { api.listSettlements() }, { api.tripLedger("t") }, { api.tripBudgetDraft("t") },
            { api.receiptScan("s") }, { api.deleteReceiptScan("s") }, { api.listReceipts(trip = "t") }, { api.receipt("r") }, { api.rejectReceipt("r", VersionedRequest(4)) },
        )
        repeat(calls.size) { reply("{}") }
        val lines = calls.map { call ->
            runCatching { call() }
            line(server.takeRequest())
        }
        assertEquals(
            listOf(
                "GET household/settings", "GET ledger/transactions/t", "GET ledger/settlements?limit=100", "GET trips/t/ledger", "GET trips/t/budget-draft",
                "GET receipt-scans/s", "DELETE receipt-scans/s", "GET receipts?trip=t&limit=100", "GET receipts/r", "POST receipts/r/reject",
            ),
            lines,
        )
    }

    @Test
    fun `영수증 파일은 토큰 없이 서명 주소로 올리고 만료된 주소는 코드로 알린다`(@TempDir dir: File) = runBlocking {
        val file = File(dir, "1.jpg").apply { writeText("jpeg") }
        val storage = ReceiptStorage(NetworkModule.plainClient())
        val url = server.url("/bucket/1?X-Amz-Signature=x").toString()
        reply("")
        storage.put(url, mapOf("x-amz-meta-sha" to "1"), file, "image/jpeg")
        val request = server.takeRequest()
        assertEquals(listOf("PUT", "jpeg", "image/jpeg", "1"), listOf(request.method, request.body?.utf8(), request.headers["Content-Type"], request.headers["x-amz-meta-sha"]))
        assertNull(request.headers["Authorization"])
        reply("", 403)
        val error = assertThrows(ReceiptStorageException::class.java) { runBlocking { storage.put(url, emptyMap(), file, "image/jpeg") } }
        assertEquals(403, error.code)
        assertTrue("X-Amz" !in error.message.orEmpty())
    }
}
