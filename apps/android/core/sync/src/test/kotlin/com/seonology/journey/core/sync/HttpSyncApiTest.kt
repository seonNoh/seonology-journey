package com.seonology.journey.core.sync

import com.seonology.journey.core.database.OutboxEntry
import com.seonology.journey.core.network.TokenAuthenticator
import com.seonology.journey.core.network.TokenSource
import kotlinx.coroutines.runBlocking
import mockwebserver3.MockResponse
import mockwebserver3.MockWebServer
import okhttp3.OkHttpClient
import org.junit.jupiter.api.AfterEach
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.BeforeEach
import org.junit.jupiter.api.Test

class HttpSyncApiTest {
    private val server = MockWebServer()
    private val tokens = FakeTokens()
    private lateinit var api: HttpSyncApi
    private val trips = mapOf("c1" to "t9", "k1" to "t9", "m1" to "t9")

    @BeforeEach
    fun start() {
        server.start()
        val client = OkHttpClient.Builder().authenticator(TokenAuthenticator(tokens))
            .addInterceptor { it.proceed(it.request().newBuilder().header("Authorization", "Bearer ${tokens.token}").build()) }.build()
        api = HttpSyncApi(client, server.url("/api/v1/")) { _, id -> trips[id] }
    }

    @AfterEach
    fun stop() = server.close()

    private val entry = OutboxEntry(
        opId = "018f-key", entity = "transaction", entityId = "t1", method = "PATCH", path = "ledger/transactions/t1",
        resource = "ledger/transactions/t1", baseVersion = 3, body = """{"memo":"창가"}""", createdAt = 1,
    )

    private fun reply(code: Int, body: String = "") = server.enqueue(MockResponse(code = code, body = body))

    @Test
    fun `키와 버전을 함께 보낸다`() = runBlocking {
        reply(200, """{"id":"t1","version":4}""")
        assertTrue(api.send(entry) is SendResult.Ok)
        val request = server.takeRequest()
        assertEquals("/api/v1/ledger/transactions/t1", request.url.encodedPath)
        assertEquals("018f-key", request.headers["Idempotency-Key"])
        assertEquals("""{"memo":"창가","version":3}""", request.body?.utf8())
    }

    @Test
    fun `콜론이 든 주소도 그대로 보낸다`() = runBlocking {
        reply(200, "{}")
        api.send(entry.copy(path = "visits:batch"))
        assertEquals("/api/v1/visits:batch", server.takeRequest().url.encodedPath)
    }

    @Test
    fun `401이면 토큰을 한 번 갱신해 같은 키로 다시 보낸다`() = runBlocking {
        reply(401)
        reply(200, """{"id":"t1","version":4}""")
        assertTrue(api.send(entry) is SendResult.Ok)
        assertEquals(listOf("Bearer old", "Bearer new"), List(2) { server.takeRequest().headers["Authorization"] })
        assertEquals(1, tokens.refreshed)
    }

    @Test
    fun `갱신하지 못하면 로그인 안내로 끝난다`() = runBlocking {
        tokens.next = null
        reply(401)
        assertEquals(SendResult.SignedOut, api.send(entry))
        assertEquals(1, server.requestCount)
    }

    @Test
    fun `409면 최신 값을 읽어 온다`() = runBlocking {
        reply(409, """{"error":{"code":"VERSION_CONFLICT"}}""")
        reply(200, """{"id":"t1","version":7}""")
        val result = api.send(entry) as SendResult.Conflict
        assertEquals("7", result.current.getValue("version").toString())
        server.takeRequest()
        assertEquals("GET", server.takeRequest().method)
    }

    @Test
    fun `변경 목록을 읽고 삭제를 구분한다`() = runBlocking {
        reply(200, """{"changes":[{"entity":"plan_card","id":"a","op":"upsert","version":2,"data":{"id":"a","version":2}},{"entity":"plan_card","id":"b","op":"delete","data":null}],"nextCursor":"c9","hasMore":false}""")
        val page = api.changes("c1") as ChangesResult.Page
        assertEquals("c1", server.takeRequest().url.queryParameter("cursor"))
        assertEquals(listOf("a" to false, "b" to true), page.changes.map { it.id to (it.payload == null) })
        reply(410)
        assertEquals(ChangesResult.Expired, api.changes("c1"))
    }

    private fun edit(entity: String, id: String, path: String) =
        entry.copy(entity = entity, entityId = id, path = path, resource = path)

    private fun sent() = List(server.requestCount) { server.takeRequest() }.map { "${it.method} ${it.url.encodedPath}${it.url.encodedQuery?.let { q -> "?$q" }.orEmpty()}" }

    @Test
    fun `충돌한 카드는 한 건을 읽지 않고 여행의 목록에서 다음 쪽까지 찾는다`() = runBlocking {
        reply(409)
        reply(200, """{"items":[{"id":"c0","version":1}],"nextCursor":"p2"}""")
        reply(200, """{"items":[{"id":"c1","version":7}],"nextCursor":null}""")
        val result = api.send(edit("plan_card", "c1", "cards/c1")) as SendResult.Conflict
        assertEquals("7", result.current.getValue("version").toString())
        assertEquals(
            listOf("PATCH /api/v1/cards/c1", "GET /api/v1/trips/t9/cards?limit=100", "GET /api/v1/trips/t9/cards?limit=100&cursor=p2"),
            sent(),
        )
    }

    @Test
    fun `충돌한 준비물과 사진도 목록에서 찾는다`() = runBlocking {
        reply(409)
        reply(200, """{"items":[{"id":"k1","version":2}],"nextCursor":null}""")
        assertTrue(api.send(edit("checklist", "k1", "checklists/k1")) is SendResult.Conflict)
        reply(409)
        reply(200, """{"items":[{"id":"m1","version":2}],"nextCursor":null}""")
        assertTrue(api.send(edit("media", "m1", "media/m1")) is SendResult.Conflict)
        assertEquals(
            listOf(
                "PATCH /api/v1/checklists/k1", "GET /api/v1/trips/t9/checklists?limit=100",
                "PATCH /api/v1/media/m1", "GET /api/v1/media?tripId=t9&limit=100",
            ),
            sent(),
        )
    }

    @Test
    fun `목록에도 없는 항목은 다시 보내지 않는다`() = runBlocking {
        reply(409)
        reply(200, """{"items":[],"nextCursor":null}""")
        assertEquals(SendResult.Rejected("missing"), api.send(edit("plan_card", "c1", "cards/c1")))
        reply(409)
        reply(404) // 여행이 휴지통에 있음
        assertEquals(SendResult.Rejected("missing"), api.send(edit("plan_card", "c1", "cards/c1")))
    }

    @Test
    fun `목록을 읽다가 생긴 오류도 종류에 맞게 나눈다`() = runBlocking {
        tokens.next = null
        for ((code, expected) in listOf(503 to SendResult.Retry("http_503"), 429 to SendResult.Retry("http_429"), 501 to SendResult.Rejected("http_501"), 401 to SendResult.SignedOut)) {
            reply(409)
            reply(code)
            assertEquals(expected, api.send(edit("plan_card", "c1", "cards/c1")))
        }
        reply(409)
        reply(405, "Method Not Allowed")
        assertEquals(SendResult.Rejected("Method Not Allowed"), api.send(edit("trip_day", "d1", "trips/t9/days/d1")))
    }

    @Test
    fun `서버에 없는 기능과 입력 오류는 다시 보내지 않는다`() = runBlocking {
        reply(501, """{"error":{"code":"NOT_IMPLEMENTED"}}""")
        assertEquals(SendResult.Rejected("http_501"), api.send(entry))
        for (code in listOf(400, 403, 405, 413, 422)) {
            reply(code, "$code")
            assertEquals(SendResult.Rejected("$code"), api.send(entry))
        }
        for (code in listOf(429, 500, 502, 503)) {
            reply(code)
            assertEquals(SendResult.Retry("http_$code"), api.send(entry))
        }
    }

    @Test
    fun `여행의 응답에서는 여행을 꺼내고 일차를 함께 준다`() = runBlocking {
        val detail = """{"trip":{"id":"s1","version":1},"days":[{"id":"d1","trip_id":"s1","version":1}]}"""
        reply(201, detail)
        val created = api.send(entry.copy(entity = "trip", method = "POST", path = "trips", resource = null, baseVersion = null)) as SendResult.Ok
        assertEquals("\"s1\"", created.body!!.getValue("id").toString())
        assertEquals(listOf("trip_day" to "d1"), created.related.map { it.entity to it.id })
        reply(409)
        reply(200, detail)
        val conflict = api.send(edit("trip", "s1", "trips/s1")) as SendResult.Conflict
        assertEquals("1", conflict.current.getValue("version").toString())
        assertEquals(1, conflict.related.size)
    }

    @Test
    fun `읽을 수 없는 커서는 처음부터 다시 받고 커서 없는 400은 반복하지 않는다`() = runBlocking {
        reply(400)
        assertEquals(ChangesResult.Expired, api.changes("broken"))
        reply(400)
        assertEquals(ChangesResult.Failed, api.changes(null))
    }

    @Test
    fun `서버가 아닌 곳에서 온 응답은 연결 오류로 본다`() = runBlocking {
        reply(200, "<html>Wi-Fi 로그인</html>")
        assertEquals(SendResult.Retry("malformed", offline = true), api.send(entry))
        reply(200, "<html>Wi-Fi 로그인</html>")
        assertEquals(ChangesResult.Failed, api.changes("c1"))
        reply(200, "{}")
        assertEquals(ChangesResult.Failed, api.changes("c1"))
    }
}

private class FakeTokens : TokenSource {
    var token = "old"
    var next: String? = "new"
    var refreshed = 0
    override suspend fun current() = token
    override suspend fun refresh(rejected: String?) = next?.also {
        token = it
        refreshed++
    }
}
