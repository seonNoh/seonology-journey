package com.seonology.journey.core.media

import com.seonology.journey.api.model.MediaUploadCreateRequest
import com.seonology.journey.api.model.UploadRole
import com.seonology.journey.core.network.ApiBase
import com.seonology.journey.core.network.NetworkModule
import com.seonology.journey.core.network.TokenSource
import com.seonology.journey.core.network.UploadApi
import kotlinx.coroutines.runBlocking
import mockwebserver3.Dispatcher
import mockwebserver3.MockResponse
import mockwebserver3.MockWebServer
import mockwebserver3.RecordedRequest
import okhttp3.Headers.Companion.headersOf
import org.junit.jupiter.api.AfterEach
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertThrows
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.BeforeEach
import org.junit.jupiter.api.Test
import java.util.concurrent.CopyOnWriteArrayList

class UploadTransportTest {
    private val server = MockWebServer()
    private val calls = CopyOnWriteArrayList<String>()
    private val bodies = CopyOnWriteArrayList<String>()
    private var unavailable = false
    private var originalMedia = "m1"
    private var duplicate = false
    private lateinit var transport: MediaTransport
    private val assigned = mutableListOf<AssignedMedia>()

    @BeforeEach
    fun start() {
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest) = answer(request)
        }
        server.start()
        val base = ApiBase(server.url("/api/v1/").toString())
        val tokens = object : TokenSource {
            override suspend fun current() = "token"
            override suspend fun refresh(rejected: String?): String? = null
        }
        val retrofit = NetworkModule.retrofit(NetworkModule.client(tokens, base), base, NetworkModule.json())
        val plain = NetworkModule.plainClient()
        transport = MediaTransport(Uploader(retrofit.create(UploadApi::class.java), plain), PresignTransport(NetworkModule.journeyApi(retrofit), plain))
    }

    @AfterEach
    fun stop() = server.close()

    private fun answer(request: RecordedRequest): MockResponse {
        val path = request.url.encodedPath
        val body = request.body?.utf8().orEmpty()
        calls += "${request.method} ${path.removePrefix("/api/v1/")}"
        if (!path.startsWith("/r2/")) bodies += body
        if (path.startsWith("/r2/")) {
            assertNull(request.headers["Authorization"]) // 서명 주소에는 로그인 토큰을 붙이지 않는다
            return MockResponse(headers = headersOf("ETag", "\"e\""))
        }
        if ("/uploads" in path && unavailable) return MockResponse(code = 501)
        return when {
            path.endsWith("/uploads") -> {
                val original = "\"role\":\"original\"" in body
                val id = Regex("\"media_id\":\"([^\"]+)\"").find(body)!!.groupValues[1].let { if (original) originalMedia else it }
                val done = original && duplicate || "\"original_skipped\":true" in body
                val existing = if (original && duplicate) ""","existing_media_id":"$originalMedia"""" else ""
                val target = if (done) "" else ""","target":{"url":"${server.url("/r2/file")}","method":"PUT","headers":{},"expires_at":"x"}"""
                MockResponse(
                    body = """{"id":"u","media_id":"$id","role":"${if (original) "original" else "playback"}","status":"${if (done) "done" else "open"}",
                    "part_count":1,"uploaded_parts":[],"expires_at":"x"$target$existing}""",
                )
            }

            path.endsWith("/complete") -> MockResponse(
                body = """{"media":${media("m-done")},"variants":[],"original_state":"stored","is_motion_photo":false,"processing_status":"pending",
                "transaction_ids":[],"burst":[]}""",
            )

            path.endsWith("/media:presign") ->
                MockResponse(body = """{"upload":{"media_id":"m9","object_key":"k","upload_url":"${server.url("/r2/old")}","headers":{},"expires_at":"x"}}""")
            path.endsWith("/media:confirm") -> MockResponse(body = media("m9"))
            else -> MockResponse(code = 404)
        }
    }

    private fun media(id: String) = """{"id":"$id","is_favorite":false,"uploader_sub":"s","media_type":"photo","sha256_hex":"0","mime_type":"image/jpeg",
        "byte_size":3,"ai_status":"pending","ai_tags":[],"is_group_primary":false,"created_at":"x","version":1}"""

    private fun request(mime: String = "image/jpeg", size: Long = 3, role: UploadRole = UploadRole.ORIGINAL, media: String = "m1", skipped: Boolean? = null) =
        MediaUploadCreateRequest("u1", media, role, mime, size, "a".repeat(64), tripId = "t1", originalSkipped = skipped)

    private fun send(request: MediaUploadCreateRequest, original: MediaUploadCreateRequest? = null) = runBlocking {
        transport.send(UploadJob("t1", request, { byteArrayOf(1, 2, 3).inputStream() }, original, { assigned += it })) { }
    }

    @Test
    fun `크기 제한을 넘거나 허용하지 않는 형식은 서버에 묻지 않고 거절한다`() {
        val gib = 1024L * 1024 * 1024
        fun reason(mime: String, size: Long) = assertThrows(UploadRejectedException::class.java) { send(request(mime, size)) }.reason
        assertEquals("too_large", reason("video/mp4", 4 * gib + 1))
        assertEquals("too_large", reason("image/heic", 200L * 1024 * 1024 + 1))
        assertEquals("unsupported_type", reason("application/pdf", 3))
        assertEquals("unsupported_type", reason("image/gif", 3))
        assertEquals("file_empty", reason("image/jpeg", 0))
        assertTrue(calls.isEmpty())
        assertNull(UploadLimits.problem("video/mp4", 4 * gib))
        listOf("image/webp", "image/heic", "image/heif", "image/avif").forEach { assertNull(UploadLimits.problem(it, 200L * 1024 * 1024)) }
    }

    @Test
    fun `사진은 uploads로 올리고 presign을 쓰지 않는다`() {
        send(request())
        assertEquals(listOf("POST uploads", "PUT /r2/file", "POST uploads/u/complete"), calls.toList())
        assertEquals("m-done", assigned.last().mediaId)
    }

    @Test
    fun `재생본보다 원본을 먼저 등록하고 받은 번호로 보낸다`() {
        originalMedia = "m-failed"
        send(request("video/mp4", role = UploadRole.PLAYBACK), original = request("video/mp4", size = 900))
        assertEquals(listOf("POST uploads", "POST uploads", "PUT /r2/file", "POST uploads/u/complete"), calls.toList())
        assertTrue("\"role\":\"original\"" in bodies[0])
        assertTrue("\"role\":\"playback\"" in bodies[1] && "\"media_id\":\"m-failed\"" in bodies[1])
        assertEquals(AssignedMedia("m-failed"), assigned.first())
    }

    @Test
    fun `원본이 이미 있으면 그 사실을 알린다`() {
        duplicate = true
        originalMedia = "m-existing"
        send(request("video/mp4", role = UploadRole.PLAYBACK), original = request("video/mp4", size = 900))
        assertEquals(AssignedMedia("m-existing", originalStored = true), assigned.first())
    }

    @Test
    fun `보관하지 않는 원본은 정보만 등록한다`() {
        send(request("video/mp4", size = 900, skipped = true))
        assertEquals(listOf("POST uploads"), calls.toList())
    }

    @Test
    fun `501이면 옛 서버가 받는 원본만 이전 방식으로 보낸다`() {
        unavailable = true
        send(request())
        assertEquals(listOf("POST uploads", "POST trips/t1/media:presign", "PUT /r2/old", "POST trips/t1/media:confirm"), calls.toList())
        assertEquals(AssignedMedia("m9"), assigned.single())
        calls.clear()
        listOf(
            request("image/heic"), request("video/mp4", size = 50L * 1024 * 1024 + 1), request("video/mp4", role = UploadRole.PLAYBACK),
            request("video/mp4", skipped = true),
        ).forEach { assertThrows(UploadUnavailableException::class.java) { send(it) } }
        assertEquals(List(4) { "POST uploads" }, calls.toList())
    }
}
