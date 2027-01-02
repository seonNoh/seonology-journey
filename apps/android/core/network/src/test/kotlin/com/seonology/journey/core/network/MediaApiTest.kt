package com.seonology.journey.core.network

import com.seonology.journey.api.model.BatchConflict
import com.seonology.journey.api.model.DownloadCreateRequest
import com.seonology.journey.api.model.MediaBatchRequest
import com.seonology.journey.api.model.MediaUploadCreateRequest
import com.seonology.journey.api.model.OriginalState
import com.seonology.journey.api.model.PartSignRequest
import com.seonology.journey.api.model.ProcessingStatus
import com.seonology.journey.api.model.ShareLinkCreateRequest
import com.seonology.journey.api.model.UploadCompleteRequest
import com.seonology.journey.api.model.UploadRole
import com.seonology.journey.api.model.VersionedId
import kotlinx.coroutines.runBlocking
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.jsonObject
import mockwebserver3.MockResponse
import mockwebserver3.MockWebServer
import mockwebserver3.RecordedRequest
import okhttp3.Request
import org.junit.jupiter.api.AfterEach
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.BeforeEach
import org.junit.jupiter.api.Test
import java.util.UUID

/** 사진, 앨범, 공유, 이동 경로, 업로드의 요청. 좌표는 모두 지어낸 값이다. */
class MediaApiTest {
    private val server = MockWebServer()
    private lateinit var api: MediaApi
    private lateinit var uploads: UploadApi
    private lateinit var journey: JourneyApi

    @BeforeEach
    fun start() {
        server.start()
        val base = ApiBase(server.url("/api/v1/").toString())
        val retrofit = NetworkModule.retrofit(NetworkModule.client(Tokens, base), base, ApiJson)
        api = MediaApiModule.mediaApi(retrofit)
        uploads = UploadApiModule.uploadApi(retrofit)
        journey = retrofit.create(JourneyApi::class.java)
    }

    @AfterEach
    fun stop() = server.close()

    private object Tokens : TokenSource {
        override suspend fun current(): String? = "secret"
        override suspend fun refresh(rejected: String?): String? = null
    }

    private fun reply(body: String, code: Int = 200) = server.enqueue(MockResponse(code = code, body = body))
    private fun line(request: RecordedRequest) = "${request.method} ${request.url.encodedPath.removePrefix("/api/v1/")}${request.url.query?.let { "?$it" }.orEmpty()}"

    /** 응답의 내용은 보지 않는다. 형식이 맞지 않아 실패해도 요청은 확인할 수 있다. */
    private suspend fun sent(call: suspend () -> Any): RecordedRequest {
        reply("{}")
        runCatching { call() }
        return server.takeRequest()
    }

    @Test
    fun `주소와 조건이 계약과 같고 모든 목록은 100개까지 요청한다`() = runBlocking {
        val calls: List<suspend () -> Any> = listOf(
            { api.media("m") }, { api.mediaDates(tripId = "t", mediaType = "video", favorite = true, from = "2027-01-01", to = "2027-01-31") },
            { api.mediaMap(mapBox(west = 20.5, south = 10.5, east = 21.5, north = 11.5), zoom = 9, trip = "t") }, { api.listCleanup(trip = "t", cursor = "c") },
            { api.listAlbums(trip = "t") }, { api.listShares() }, { api.revokeShare("s") }, { api.listTracks("t", cursor = "c") },
            { journey.listMedia(albumId = "a", visitId = "v", from = "2027-01-01", to = "2027-01-31", deleted = true, needsPlayback = true) },
        )
        val lines = calls.map { line(sent(it)) }
        assertEquals(
            listOf(
                "GET media/m", "GET media/dates?tripId=t&mediaType=video&favorite=true&from=2027-01-01&to=2027-01-31",
                "GET media/map?bbox=20.5,10.5,21.5,11.5&zoom=9&trip=t", "GET media/cleanup?trip=t&cursor=c&limit=100",
                "GET albums?trip=t&limit=100", "GET shares?limit=100", "DELETE shares/s", "GET trips/t/tracks?cursor=c&limit=100",
            ),
            lines.dropLast(1),
        )
        val list = lines.last().substringAfter("GET media?").split("&").toSet()
        assertEquals(setOf("albumId=a", "visitId=v", "from=2027-01-01", "to=2027-01-31", "deleted=true", "needs_playback=true"), list.filterNot { it.startsWith("limit=") }.toSet())
        assertTrue(lines.mapNotNull { Regex("limit=(\\d+)").find(it)?.groupValues?.get(1)?.toInt() }.all { it <= 100 })
    }

    @Test
    fun `여러 장을 바꾸는 요청의 주소와 일부만 처리한 응답`() = runBlocking {
        reply("""{"succeeded":["a"],"conflicts":[{"id":"b","version":4},{"id":"c","version":2,"conflict_reason":"duplicate"}],"missing":["d"]}""")
        val result = api.batchMedia(MediaBatchRequest(MediaBatchRequest.Action.SET_TRIP, listOf(VersionedId("a", 1)), tripId = "t"))
        assertEquals(listOf(null, BatchConflict.ConflictReason.DUPLICATE), result.conflicts.map { it.conflictReason })
        assertEquals(listOf("a") to listOf("d"), result.succeeded to result.missing)
        val request = server.takeRequest()
        assertEquals("POST media:batch", line(request))
        assertEquals("""{"action":"set_trip","items":[{"id":"a","version":1}],"trip_id":"t"}""", request.body?.utf8())
        assertEquals(7, UUID.fromString(request.headers["Idempotency-Key"]).version())
    }

    @Test
    fun `이동 경로는 저장한 본문과 키를 그대로 다시 보낸다`() = runBlocking {
        val body = """{"tracks":[{"id":"k","polyline":"_p~iF~ps|U"}]}"""
        repeat(2) {
            reply("", 204)
            assertTrue(api.uploadTracks("t", Json.parseToJsonElement(body).jsonObject, "batch").isSuccessful)
        }
        repeat(2) { server.takeRequest().let { assertEquals(Triple("POST trips/t/tracks", "batch", body), Triple(line(it), it.headers["Idempotency-Key"], it.body?.utf8())) } }
    }

    @Test
    fun `공유 링크와 내려받기, 사진의 상세를 읽는다`() = runBlocking {
        reply("""{"id":"s","kind":"album","album_id":"a","title":"앨범","include_plan":false,"allow_original":false,"url":"https://example.com/s/x","expires_at":"2027-02-01T00:00:00Z","view_count":0,"created_at":"2027-01-01T00:00:00Z"}""", 201)
        assertEquals("https://example.com/s/x", api.createShare(ShareLinkCreateRequest("s", ShareLinkCreateRequest.Kind.ALBUM, "앨범", albumId = "a")).url)
        reply("""{"items":[{"url":"https://example.com/z","file_name":"a.zip","item_count":3,"byte_size":5000000000,"expires_at":"2027-01-01T01:00:00Z"}],"skipped_count":2}""")
        val download = api.createDownload(DownloadCreateRequest(albumId = "a"))
        assertEquals(5_000_000_000L to 2, download.items.single().byteSize to download.skippedCount)
        reply(
            """{"media":{"id":"m","uploader_sub":"me","media_type":"video","sha256_hex":"${"a".repeat(64)}","mime_type":"video/mp4","byte_size":1,"ai_status":"done","ai_tags":[],"is_group_primary":false,
                "is_favorite":false,"created_at":"2027-01-01T00:00:00Z","version":1,"duration_ms":61000,"original_state":"stored","processing_status":"ready"},
                "variants":[],"original_state":"stored","is_motion_photo":false,"processing_status":"ready","transaction_ids":["tx"],"burst":[],"backed_up_at":"2027-01-02T00:00:00Z","scenes":[{"ms":1500}]}""",
        )
        val detail = api.media("m")
        assertEquals(listOf(61_000, OriginalState.STORED, ProcessingStatus.READY, 1_500), listOf(detail.media.durationMs, detail.originalState, detail.processingStatus, detail.scenes?.single()?.ms))
        assertEquals(listOf("POST shares", "POST downloads", "GET media/m"), List(3) { line(server.takeRequest()) })
    }

    @Test
    fun `업로드 주소는 콜론을 그대로 보내고 멱등 키를 붙이지 않는다`() = runBlocking {
        val create = MediaUploadCreateRequest("u", "m", UploadRole.ORIGINAL, "image/jpeg", 1, "a".repeat(64))
        val requests = listOf<suspend () -> Any>(
            { uploads.create(create) }, { uploads.get("u") }, { uploads.sign("u", PartSignRequest(listOf(1, 2))) }, { uploads.complete("u", UploadCompleteRequest()) }, { uploads.abort("u") },
        ).map { sent(it) }
        assertEquals(listOf("POST uploads", "GET uploads/u", "POST uploads/u/parts:sign", "POST uploads/u/complete", "DELETE uploads/u"), requests.map(::line))
        assertTrue(requests.all { it.headers["Idempotency-Key"] == null && it.headers["Authorization"] == "Bearer secret" })
    }

    @Test
    fun `서명 주소로 보내는 요청에는 로그인 토큰을 붙이지 않는다`() {
        reply("")
        val storage = NetworkModule.plainClient()
        storage.newCall(Request.Builder().url(server.url("/bucket/object?X-Amz-Signature=x")).build()).execute().close()
        assertNull(server.takeRequest().headers["Authorization"])
    }

    @Test
    fun `저장소의 오류를 만료, 잠시 뒤 다시, 영구로 나눈다`() {
        val kinds = listOf(400, 401, 403, 404, 408, 411, 412, 429, 500, 503).associateWith { code ->
            val error = StorageException(code)
            assertEquals(1, listOf(error.expired, error.temporary, error.permanent).count { it })
            when { error.expired -> "expired"; error.temporary -> "temporary"; else -> "permanent" }
        }
        assertEquals(setOf(403), kinds.filterValues { it == "expired" }.keys)
        assertEquals(setOf(408, 429, 500, 503), kinds.filterValues { it == "temporary" }.keys)
        assertEquals("storage_503", StorageException(503).message)
        assertFalse("application/pdf" in MEDIA_UPLOAD_TYPES)
    }
}
