package com.seonology.journey.core.media

import com.seonology.journey.api.model.MediaUploadCreateRequest
import com.seonology.journey.api.model.UploadRole
import com.seonology.journey.core.network.ApiBase
import com.seonology.journey.core.network.JourneyApi
import com.seonology.journey.core.network.NetworkModule
import com.seonology.journey.core.network.PAGE_LIMIT
import com.seonology.journey.core.network.StorageException
import com.seonology.journey.core.network.TokenSource
import kotlinx.coroutines.runBlocking
import mockwebserver3.Dispatcher
import mockwebserver3.MockResponse
import mockwebserver3.MockWebServer
import mockwebserver3.RecordedRequest
import org.junit.jupiter.api.AfterEach
import org.junit.jupiter.api.Assertions.assertArrayEquals
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertThrows
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.BeforeEach
import org.junit.jupiter.api.Test
import org.junit.jupiter.api.io.TempDir
import retrofit2.HttpException
import java.io.File
import java.util.concurrent.CopyOnWriteArrayList

class PresignTransportTest {
    private val server = MockWebServer()
    private val live = LiveServer(server)
    private lateinit var api: JourneyApi
    private lateinit var transport: PresignTransport
    private val bytes = ByteArray(200_000) { (it % 251).toByte() }

    @TempDir
    lateinit var dir: File

    @BeforeEach
    fun start() {
        server.dispatcher = live
        server.start()
        val base = ApiBase(server.url("/api/v1/").toString())
        val tokens = object : TokenSource {
            override suspend fun current() = "token"
            override suspend fun refresh(rejected: String?): String? = null
        }
        api = NetworkModule.journeyApi(NetworkModule.retrofit(NetworkModule.client(tokens, base), base, NetworkModule.json()))
        transport = PresignTransport(api, NetworkModule.plainClient())
    }

    @AfterEach
    fun stop() = server.close()

    private fun job(mime: String = "image/jpeg", tripId: String? = "t1", poster: File? = null) = UploadJob(
        tripId,
        MediaUploadCreateRequest("u1", "m1", UploadRole.ORIGINAL, mime, bytes.size.toLong(), "a".repeat(64), tripId = tripId),
        { bytes.inputStream(it.toInt(), bytes.size - it.toInt()) },
    ) { poster }

    private fun send(job: UploadJob, sent: MutableList<Long> = mutableListOf()): List<Long> {
        runBlocking { transport.send(job) { sent += it } }
        return sent
    }

    private val paths get() = live.log.map { "${it.method} ${it.url.encodedPath}" }

    @Test
    fun `사진은 주소를 받아 올린 뒤 확인하고 uploads는 부르지 않는다`() {
        val sent = send(job())
        assertEquals(listOf("POST /api/v1/trips/t1/media:presign", "PUT /r2/original", "POST /api/v1/trips/t1/media:confirm"), paths)
        assertArrayEquals(bytes, live.stored["original"])
        assertEquals(bytes.size.toLong(), sent.last())
        assertTrue(paths.none { "/uploads" in it })
    }

    @Test
    fun `서명 주소에는 받은 헤더만 붙이고 로그인 토큰을 보내지 않는다`() {
        send(job())
        assertEquals("Bearer token", live.log[0].headers["Authorization"])
        assertNull(live.log[1].headers["Authorization"])
        assertEquals("abc", live.log[1].headers["x-amz-meta-sha256"])
        assertEquals("image/jpeg", live.log[1].headers["Content-Type"])
    }

    @Test
    fun `동영상은 포스터를 먼저 올리고 확인할 때 포스터의 키를 보낸다`() {
        val poster = File(dir, "poster.webp").apply { writeBytes(byteArrayOf(1, 2, 3)) }
        send(job("video/mp4", poster = poster))
        assertEquals(
            listOf("POST /api/v1/trips/t1/media:presign", "PUT /r2/poster", "PUT /r2/original", "POST /api/v1/trips/t1/media:confirm"), paths,
        )
        assertTrue(""""poster":{"mime_type":"image/webp","byte_size":3}""" in live.bodies[0])
        assertArrayEquals(byteArrayOf(1, 2, 3), live.stored["poster"])
        assertTrue(""""poster_object_key":"k/poster.webp"""" in live.bodies.last())
    }

    @Test
    fun `포스터를 만들지 못한 동영상은 포스터 없이 올린다`() {
        send(job("video/mp4"))
        assertEquals(3, paths.size)
        assertFalse("poster" in live.bodies.first())
        assertFalse("poster" in live.bodies.last())
    }

    @Test
    fun `서버에 이미 있는 사진은 보내지 않는다`() {
        live.existing = true
        assertEquals(listOf(bytes.size.toLong()), send(job()))
        assertEquals(listOf("POST /api/v1/trips/t1/media:presign"), paths)
    }

    @Test
    fun `저장소 오류와 API 오류를 구분하고 확인 요청을 보내지 않는다`() {
        live.storageCode = 403
        assertEquals(403, assertThrows(StorageException::class.java) { send(job()) }.code)
        assertEquals(2, paths.size)
        live.presignCode = 400
        assertEquals(400, assertThrows(HttpException::class.java) { send(job()) }.code())
    }

    @Test
    fun `여행이 없는 파일은 보내지 않는다`() {
        assertEquals("no_trip", assertThrows(UploadRejectedException::class.java) { send(job(tripId = null)) }.reason)
        assertTrue(paths.isEmpty())
    }

    @Test
    fun `목록은 100건씩 마지막 쪽까지 받는다`() {
        live.pages = 3
        val saved = mutableListOf<String>()
        runBlocking { MediaUrls(api) { items -> saved += items.map { it.id } }.refresh("t1") }
        assertEquals(listOf("p0", "p1", "p2"), saved)
        assertEquals(listOf(null, "c1", "c2"), live.log.map { it.url.queryParameter("cursor") })
        assertTrue(live.log.all { it.url.queryParameter("limit")!!.toInt() in 1..PAGE_LIMIT })
        assertEquals(100, PAGE_LIMIT)
    }

    @Test
    fun `만료된 동영상 주소를 목록에서 새로 받아 저장한다`() {
        live.pages = 2
        val saved = mutableListOf<String>()
        val url = runBlocking { MediaUrls(api) { items -> saved += items.map { it.id } }.playableUrl(live.item("p1", "https://r2.test/old")) }
        assertEquals("https://r2.test/p1", url)
        assertEquals(listOf("p0", "p1"), saved)
        assertTrue(live.log.all { it.url.queryParameter("mediaType") == "video" && it.url.queryParameter("limit") == "100" })
    }
}

/** 지금 운영하는 서버처럼 `uploads`에는 501을, `limit`이 100을 넘으면 400을 돌려준다. */
private class LiveServer(private val server: MockWebServer) : Dispatcher() {
    val log = CopyOnWriteArrayList<RecordedRequest>()
    val bodies = CopyOnWriteArrayList<String>()
    val stored = java.util.concurrent.ConcurrentHashMap<String, ByteArray>()
    var existing = false
    var presignCode = 200
    var storageCode = 200
    var pages = 1

    fun json(id: String, url: String) =
        """{"id":"$id","trip_id":"t1","is_favorite":false,"uploader_sub":"s","media_type":"video","sha256_hex":"0","mime_type":"video/mp4",
        "byte_size":1,"ai_status":"pending","ai_tags":[],"is_group_primary":true,"created_at":"2027-01-01T00:00:00Z","version":1,"original_url":"$url"}"""

    fun item(id: String, url: String) =
        com.seonology.journey.core.network.ApiJson.decodeFromString(com.seonology.journey.api.model.MediaItem.serializer(), json(id, url))

    override fun dispatch(request: RecordedRequest): MockResponse {
        log += request
        val path = request.url.encodedPath
        val body = request.body?.toByteArray() ?: ByteArray(0)
        if (!path.startsWith("/r2/")) bodies += body.decodeToString()
        return when {
            path.startsWith("/r2/") -> {
                if (storageCode == 200) stored[path.substringAfterLast('/')] = body
                MockResponse(code = storageCode)
            }

            path.endsWith("/media:presign") -> when {
                presignCode != 200 -> MockResponse(code = presignCode)
                existing -> MockResponse(body = """{"media":${json("m0", "x")}}""")
                else -> {
                    val poster = if ("\"poster\"" in body.decodeToString()) {
                        ""","poster_upload":{"object_key":"k/poster.webp","upload_url":"${server.url("/r2/poster")}","headers":{},"expires_at":"x"}"""
                    } else {
                        ""
                    }
                    MockResponse(
                        body = """{"upload":{"media_id":"m9","object_key":"k/original.jpg","upload_url":"${server.url("/r2/original")}",
                        "headers":{"x-amz-meta-sha256":"abc"},"expires_at":"x"$poster}}""",
                    )
                }
            }

            path.endsWith("/media:confirm") -> MockResponse(body = json("m9", "x"))
            path.endsWith("/media") -> {
                if (request.url.queryParameter("limit")!!.toInt() > 100) return MockResponse(code = 400)
                val number = request.url.queryParameter("cursor")?.removePrefix("c")?.toInt() ?: 0
                val next = if (number + 1 < pages) "\"c${number + 1}\"" else "null"
                MockResponse(body = """{"items":[${json("p$number", "https://r2.test/p$number")}],"nextCursor":$next}""")
            }

            else -> MockResponse(code = 501)
        }
    }
}
