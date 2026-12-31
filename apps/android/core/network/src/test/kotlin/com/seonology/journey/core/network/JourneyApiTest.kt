package com.seonology.journey.core.network

import com.seonology.journey.core.model.CardCategory
import com.seonology.journey.core.model.CardStatus
import com.seonology.journey.core.model.TripStatus
import kotlinx.coroutines.flow.toList
import kotlinx.coroutines.runBlocking
import mockwebserver3.Dispatcher
import mockwebserver3.MockResponse
import mockwebserver3.MockWebServer
import mockwebserver3.RecordedRequest
import okhttp3.MultipartBody
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.RequestBody.Companion.toRequestBody
import org.junit.jupiter.api.AfterEach
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertThrows
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.BeforeEach
import org.junit.jupiter.api.Test
import retrofit2.HttpException
import java.io.IOException

class JourneyApiTest {
    private val server = MockWebServer()
    private lateinit var client: OkHttpClient
    private lateinit var api: JourneyApi
    private val total = 250

    @BeforeEach
    fun start() {
        // 서버처럼 limit이 100을 넘으면 400을 돌려주고, 커서로 이어서 준다.
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                val path = request.url.encodedPath
                if (path == "/api/v1/trips/t1/restore") return MockResponse(body = """{"trip":${trip("t1")},"days":[]}""")
                if (path == "/api/v1/trips/t1/vouchers:parse") return MockResponse(code = 400)
                val limit = request.url.queryParameter("limit")!!.toInt()
                if (limit > 100) return MockResponse(code = 400)
                val from = request.url.queryParameter("cursor")?.toInt() ?: 0
                val items = (from until minOf(from + limit, total)).joinToString(",") {
                    if (path.endsWith("/cards")) card("c$it") else if (path.endsWith("/trips")) trip("t$it") else media("m$it")
                }
                val next = (from + limit).takeIf { it < total }?.let { "\"$it\"" }
                return MockResponse(body = """{"items":[$items],"nextCursor":$next}""")
            }
        }
        server.start()
        val base = ApiBase(server.url("/api/v1/").toString())
        client = NetworkModule.client(NoTokens, base)
        api = NetworkModule.journeyApi(NetworkModule.retrofit(client, base, ApiJson))
    }

    @AfterEach
    fun stop() = server.close()

    private object NoTokens : TokenSource {
        override suspend fun current(): String? = "t"
        override suspend fun refresh(rejected: String?): String? = null
    }

    private fun trip(id: String) =
        """{"id":"$id","title":"교토","countries":["JP"],"regions":[],"start_date":"2027-01-10","end_date":"2027-01-12","timezone":"Asia/Tokyo",
            "status":"ongoing","live_share_on":true,"tags":[],"created_by":"s","updated_by":"s","version":1,"created_at":"x","updated_at":"x"}"""

    private fun card(id: String) =
        """{"id":"$id","trip_id":"t1","day_id":null,"category":"visit_candidate","status":"planned","title":"$id","timezone":"Asia/Tokyo","all_day":false,
            "sort_order":1,"geofence_radius_m":350,"calendar_sync_on":true,"alarm_minutes":[],"details":{"category":"visit_candidate"},
            "created_by":"s","updated_by":"s","version":1,"created_at":"x","updated_at":"x"}"""

    private fun media(id: String) =
        """{"id":"$id","uploader_sub":"s","media_type":"photo","sha256_hex":"0","mime_type":"image/jpeg","byte_size":1,"ai_status":"done",
            "ai_tags":[],"is_group_primary":true,"is_favorite":false,"created_at":"x","version":1}"""

    @Test
    fun `100건씩 마지막 쪽까지 모두 받는다`() = runBlocking {
        val items = pages({ it.nextCursor }) { api.listMedia(tripId = "t1", cursor = it) }.toList().flatMap { it.items }
        assertEquals(total, items.map { it.id }.toSet().size)
        val sent = List(server.requestCount) { server.takeRequest().url }
        assertEquals(listOf("100", "100", "100"), sent.map { it.queryParameter("limit") })
        assertEquals(listOf(null, "100", "200"), sent.map { it.queryParameter("cursor") })
    }

    @Test
    fun `100을 넘는 limit은 서버에 보내지 않는다`() {
        val error = assertThrows(PageLimitException::class.java) { runBlocking { api.listMedia(limit = 200) } }
        assertEquals(ApiFailure.Http(400), ApiFailure.from(error))
        assertThrows(PageLimitException::class.java) { runBlocking { api.listCards("t1", limit = 0) } }
        assertEquals(0, server.requestCount)
    }

    @Test
    fun `변경 목록은 500까지 받는다`() {
        fun send(limit: Int) = client.newCall(Request.Builder().url(server.url("/api/v1/sync/changes?limit=$limit")).build()).execute().use { it.code }
        assertThrows(PageLimitException::class.java) { send(501) }
        send(500)
        assertEquals("500", server.takeRequest().url.queryParameter("limit"))
    }

    @Test
    fun `카드의 분류와 상태는 core model의 형식으로 읽는다`() = runBlocking {
        val card = api.listCards("t1", limit = 1).items.single()
        assertEquals(CardCategory.VISIT_CANDIDATE, card.category)
        assertEquals(CardStatus.PLANNED, card.status)
        api.listTrips(TripStatus.ONGOING, limit = 1)
        server.takeRequest()
        assertEquals("ongoing", server.takeRequest().url.queryParameter("status"))
    }

    @Test
    fun `되돌리기는 키를 붙이고 콜론이 든 주소도 그대로 보낸다`() = runBlocking {
        assertEquals("t1", api.restoreTrip("t1").trip.id)
        assertEquals(36, server.takeRequest().headers["Idempotency-Key"]!!.length)
        val part = MultipartBody.Part.createFormData("file", "ticket.pdf", ByteArray(3).toRequestBody())
        val error = assertThrows(HttpException::class.java) { runBlocking { api.parseVoucher("t1", part) } }
        assertEquals(ApiFailure.Http(400), ApiFailure.from(error))
        val request = server.takeRequest()
        assertEquals("/api/v1/trips/t1/vouchers:parse", request.url.encodedPath)
        assertTrue(request.headers["Content-Type"]!!.startsWith("multipart/form-data"))
    }

    @Test
    fun `같은 커서가 반복되면 멈춘다`() {
        assertThrows(IOException::class.java) { runBlocking { pages<String>({ "same" }) { "page" }.toList() } }
    }

    @Test
    fun `WebSocket 주소`() {
        val live = WsUrlBuilder(ApiBase("https://journey-api.seonology.com/api/v1/"))
        assertEquals("wss://journey-api.seonology.com/ws/v1/sync", live.sync())
        assertEquals("wss://journey-api.seonology.com/ws/v1/trips/t1", live.trip("t1"))
        val local = WsUrlBuilder(ApiBase("http://10.0.2.2:8787/api/v1/"))
        assertEquals("ws://10.0.2.2:8787/ws/v1/sync?deviceId=d-1", local.sync("d-1"))
        assertEquals("ws://10.0.2.2:8787/ws/v1/trips/t1?deviceId=d-1", local.trip("t1", "d-1"))
    }
}
