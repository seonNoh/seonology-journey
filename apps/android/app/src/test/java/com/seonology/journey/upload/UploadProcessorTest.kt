package com.seonology.journey.upload

import com.seonology.journey.data.local.UploadEntity
import com.seonology.journey.data.local.UploadState
import com.seonology.journey.data.remote.Network
import kotlinx.coroutines.test.runTest
import okhttp3.OkHttpClient
import okhttp3.mockwebserver.Dispatcher
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okhttp3.mockwebserver.RecordedRequest
import org.junit.jupiter.api.AfterEach
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertNotNull
import org.junit.jupiter.api.BeforeEach
import org.junit.jupiter.api.Test
import org.junit.jupiter.api.io.TempDir
import java.io.File
import java.security.MessageDigest

class UploadProcessorTest {
    private lateinit var server: MockWebServer
    private val requests = mutableListOf<RecordedRequest>()
    private var presignReturnsExisting = false
    private var presignStatus = 200
    private var posterPutStatus = 200
    private var presignOmitsPosterUpload = false

    @TempDir
    lateinit var dir: File

    private class MemoryStore : UploadStore {
        val items = linkedMapOf<String, UploadEntity>()
        override suspend fun queued() = items.values.filter { it.state == UploadState.QUEUED }
        override suspend fun save(item: UploadEntity) {
            items[item.id] = item
        }
        override suspend fun findFinished(tripId: String, sha256: String, exceptId: String) = items.values.firstOrNull {
            it.tripId == tripId && it.sha256 == sha256 && it.id != exceptId &&
                (it.state == UploadState.DONE || it.state == UploadState.DUPLICATE)
        }
    }

    private val mediaJson = """{"id":"m-new","uploader_sub":"s","media_type":"photo","sha256_hex":"%s","mime_type":"image/jpeg",
        "byte_size":5,"ai_status":"pending","ai_tags":[],"is_group_primary":true,"is_favorite":false,
        "created_at":"2026-12-01T00:00:00Z","version":1}"""

    @BeforeEach
    fun setUp() {
        server = MockWebServer()
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                requests += request
                val path = request.path.orEmpty()
                return when {
                    path.endsWith("/media:presign") -> when {
                        presignStatus != 200 -> MockResponse().setResponseCode(presignStatus)
                        presignReturnsExisting -> MockResponse().setBody("""{"media":${mediaJson.format("a".repeat(64))}}""")
                        !presignOmitsPosterUpload && request.body.clone().readUtf8().contains("\"poster\"") -> MockResponse().setBody(
                            """{"upload":{"media_id":"m-vid","object_key":"trips/t/m-vid.mp4",
                            "upload_url":"${server.url("/r2/put")}","headers":{"Content-Type":"video/mp4"},
                            "expires_at":"2026-12-01T00:10:00Z",
                            "poster_upload":{"object_key":"trips/t/m-vid.poster.webp","upload_url":"${server.url("/r2/poster")}",
                            "headers":{"Content-Type":"image/webp"},"expires_at":"2026-12-01T00:10:00Z"}}}""",
                        )
                        else -> MockResponse().setBody(
                            """{"upload":{"media_id":"m-new","object_key":"trips/t/m-new.jpg",
                            "upload_url":"${server.url("/r2/put")}","headers":{"x-amz-meta-sha256":"abc"},
                            "expires_at":"2026-12-01T00:10:00Z"}}""",
                        )
                    }
                    path.startsWith("/r2/poster") -> MockResponse().setResponseCode(posterPutStatus)
                    path.startsWith("/r2/put") -> MockResponse().setResponseCode(200)
                    path.endsWith("/media:confirm") -> MockResponse().setBody(mediaJson.format("b".repeat(64)))
                    else -> MockResponse().setResponseCode(404)
                }
            }
        }
        server.start()
    }

    @AfterEach
    fun tearDown() = server.shutdown()

    private fun processor(store: UploadStore, posters: PosterMaker = PosterMaker { _, _ -> false }) = UploadProcessor(
        store,
        Network.api(OkHttpClient(), server.url("/").toString()),
        OkHttpClient(),
        posters,
    )

    /** 호출 횟수를 세고 고정 바이트를 포스터로 쓰는 가짜 생성기. [results] 를 주면 시도마다 그 순서로 성공·실패한다. */
    private class CountingPoster(private val ok: Boolean = true, private val results: List<Boolean>? = null) : PosterMaker {
        var calls = 0
        override fun make(video: File, target: File): Boolean {
            val made = results?.getOrNull(calls) ?: ok
            calls++
            if (made) target.writeBytes(byteArrayOf(0x52, 0x49, 0x46, 0x46, 9, 9))
            return made
        }
    }

    /** WebP 품질을 모두 낮춰도 2MiB 를 넘긴 경우: 파일은 남겼지만 제한을 넘는다. */
    private class OversizePoster : PosterMaker {
        override fun make(video: File, target: File): Boolean {
            target.writeBytes(ByteArray((UploadProcessor.MAX_POSTER_BYTES + 1).toInt()))
            return true
        }
    }

    /** poster 없이 presign·PUT·confirm 했는지 본다. */
    private fun assertUploadedWithoutPoster(store: MemoryStore, file: File) {
        assertEquals(
            listOf("/api/v1/trips/t/media:presign", "/r2/put", "/api/v1/trips/t/media:confirm"),
            requests.map { it.path },
        )
        val presign = requests[0].body.readUtf8()
        assert(presign.contains(""""media_type":"video"""")) { presign }
        assert(!presign.contains("poster")) { presign }
        assertEquals(64L, requests[1].bodySize)
        val confirm = requests[2].body.readUtf8()
        assert(!confirm.contains("poster_object_key")) { confirm }
        assertEquals(UploadState.DONE, store.items["v1"]!!.state)
        assertEquals("m-new", store.items["v1"]!!.mediaId)
        assertEquals(false, UploadProcessor.posterFile(store.items["v1"]!!, file).exists())
    }

    private fun video(id: String, file: File) = entity(id, file).copy(mimeType = "video/mp4", mediaType = "video")

    private fun entity(id: String, file: File) = UploadEntity(
        id = id, tripId = "t", localPath = file.absolutePath, mimeType = "image/jpeg", mediaType = "photo",
        byteSize = file.length(), sha256 = null, state = UploadState.QUEUED, attempts = 0, lastError = null,
        mediaId = null, createdAt = 0,
    )

    private fun photo(name: String, bytes: ByteArray = byteArrayOf(1, 2, 3, 4, 5)) =
        File(dir, name).apply { writeBytes(bytes) }

    @Test
    fun `presign PUT confirm 순서로 올리고 해시를 보낸다`() = runTest {
        val file = photo("a.jpg")
        val store = MemoryStore().apply { save(entity("u1", file)) }
        assertEquals(UploadOutcome.DONE, processor(store).processAll())

        val expected = MessageDigest.getInstance("SHA-256").digest(file.readBytes()).joinToString("") { "%02x".format(it) }
        assertEquals(listOf("/api/v1/trips/t/media:presign", "/r2/put", "/api/v1/trips/t/media:confirm"), requests.map { it.path })
        val presignBody = requests[0].body.readUtf8()
        assert(presignBody.contains(""""sha256_hex":"$expected"""")) { presignBody }
        assertEquals("PUT", requests[1].method)
        assertEquals("abc", requests[1].getHeader("x-amz-meta-sha256"))
        assertEquals(null, requests[1].getHeader("Authorization"))
        assert(requests[2].body.readUtf8().contains(""""object_key":"trips/t/m-new.jpg""""))

        val saved = store.items["u1"]!!
        assertEquals(UploadState.DONE, saved.state)
        assertEquals("m-new", saved.mediaId)
        assertEquals(expected, saved.sha256)
    }

    @Test
    fun `서버가 기존 항목을 돌려주면 PUT 없이 끝낸다`() = runTest {
        presignReturnsExisting = true
        val store = MemoryStore().apply { save(entity("u1", photo("a.jpg"))) }
        processor(store).processAll()
        assertEquals(listOf("/api/v1/trips/t/media:presign"), requests.map { it.path })
        assertEquals(UploadState.DUPLICATE, store.items["u1"]!!.state)
    }

    @Test
    fun `같은 여정에 같은 해시로 끝난 항목이 있으면 서버에 묻지 않는다`() = runTest {
        val store = MemoryStore()
        store.save(entity("u1", photo("a.jpg")))
        processor(store).processAll()
        requests.clear()
        store.save(entity("u2", photo("b.jpg"))) // 같은 내용
        processor(store).processAll()
        assertEquals(emptyList<String>(), requests.map { it.path })
        assertEquals(UploadState.DUPLICATE, store.items["u2"]!!.state)
        assertNotNull(store.items["u2"]!!.mediaId)
    }

    @Test
    fun `서버 오류는 대기열에 남기고 다시 시도한다`() = runTest {
        presignStatus = 503
        val store = MemoryStore().apply { save(entity("u1", photo("a.jpg"))) }
        assertEquals(UploadOutcome.RETRY, processor(store).processAll())
        assertEquals(UploadState.QUEUED, store.items["u1"]!!.state)
        assertEquals(1, store.items["u1"]!!.attempts)
    }

    @Test
    fun `네트워크가 끊기면 대기열에 남긴다`() = runTest {
        val store = MemoryStore().apply { save(entity("u1", photo("a.jpg"))) }
        server.shutdown()
        assertEquals(UploadOutcome.RETRY, processor(store).processAll())
        assertEquals(UploadState.QUEUED, store.items["u1"]!!.state)
    }

    @Test
    fun `검증 실패(4xx)는 실패로 표시한다`() = runTest {
        presignStatus = 400
        val store = MemoryStore().apply { save(entity("u1", photo("a.jpg"))) }
        assertEquals(UploadOutcome.DONE, processor(store).processAll())
        assertEquals(UploadState.FAILED, store.items["u1"]!!.state)
    }

    @Test
    fun `동영상은 포스터를 presign 에 알리고 포스터와 원본을 올린 뒤 confirm 에 포스터 키를 보낸다`() = runTest {
        val file = photo("v.mp4", ByteArray(64) { it.toByte() })
        val store = MemoryStore().apply { save(video("v1", file)) }
        val posters = CountingPoster()
        assertEquals(UploadOutcome.DONE, processor(store, posters).processAll())

        assertEquals(
            listOf("/api/v1/trips/t/media:presign", "/r2/poster", "/r2/put", "/api/v1/trips/t/media:confirm"),
            requests.map { it.path },
        )
        val presign = requests[0].body.readUtf8()
        assert(presign.contains(""""poster":{"mime_type":"image/webp","byte_size":6}""")) { presign }
        assertEquals("image/webp", requests[1].getHeader("Content-Type"))
        assertEquals(6L, requests[1].bodySize)
        assertEquals(null, requests[1].getHeader("Authorization"))
        assertEquals(64L, requests[2].bodySize)
        val confirm = requests[3].body.readUtf8()
        assert(confirm.contains(""""poster_object_key":"trips/t/m-vid.poster.webp"""")) { confirm }
        assertEquals(UploadState.DONE, store.items["v1"]!!.state)
        assertEquals(1, posters.calls)
        // 끝나면 포스터 임시 파일을 지운다.
        assertEquals(false, UploadProcessor.posterFile(store.items["v1"]!!, file).exists())
    }

    @Test
    fun `포스터 업로드가 실패하면 대기열에 남기고 다음 시도에서 같은 포스터를 다시 쓴다`() = runTest {
        val file = photo("v.mp4", ByteArray(64) { it.toByte() })
        val store = MemoryStore().apply { save(video("v1", file)) }
        val posters = CountingPoster()
        posterPutStatus = 503
        assertEquals(UploadOutcome.RETRY, processor(store, posters).processAll())
        assertEquals(UploadState.QUEUED, store.items["v1"]!!.state)
        assert(UploadProcessor.posterFile(store.items["v1"]!!, file).exists())

        posterPutStatus = 200
        requests.clear()
        assertEquals(UploadOutcome.DONE, processor(store, posters).processAll())
        assertEquals(
            listOf("/api/v1/trips/t/media:presign", "/r2/poster", "/r2/put", "/api/v1/trips/t/media:confirm"),
            requests.map { it.path },
        )
        assertEquals(1, posters.calls)
        assertEquals(UploadState.DONE, store.items["v1"]!!.state)
    }

    @Test
    fun `프레임을 얻지 못한 동영상은 poster 없이 presign 하고 confirm 한다`() = runTest {
        val file = photo("v.mp4", ByteArray(64) { it.toByte() })
        val store = MemoryStore().apply { save(video("v1", file)) }
        val posters = CountingPoster(ok = false)
        assertEquals(UploadOutcome.DONE, processor(store, posters).processAll())
        assertUploadedWithoutPoster(store, file)
        assertEquals(1, posters.calls)
    }

    @Test
    fun `포스터가 2MiB 를 넘으면 poster 없이 올리고 큰 포스터 파일은 지운다`() = runTest {
        val file = photo("v.mp4", ByteArray(64) { it.toByte() })
        val store = MemoryStore().apply { save(video("v1", file)) }
        assertEquals(UploadOutcome.DONE, processor(store, OversizePoster()).processAll())
        assertUploadedWithoutPoster(store, file)
    }

    @Test
    fun `대기열 재시도에서도 포스터를 다시 만들어 보고 못 만들면 poster 없이 올린다`() = runTest {
        val file = photo("v.mp4", ByteArray(64) { it.toByte() })
        val store = MemoryStore().apply { save(video("v1", file)) }
        val posters = CountingPoster(ok = false)
        presignStatus = 503
        assertEquals(UploadOutcome.RETRY, processor(store, posters).processAll())
        assertEquals(UploadState.QUEUED, store.items["v1"]!!.state)
        assert(!requests[0].body.readUtf8().contains("poster"))

        presignStatus = 200
        requests.clear()
        assertEquals(UploadOutcome.DONE, processor(store, posters).processAll())
        assertUploadedWithoutPoster(store, file)
        assertEquals(2, posters.calls)
    }

    @Test
    fun `재시도에서 포스터를 만들면 그때는 포스터와 함께 올린다`() = runTest {
        val file = photo("v.mp4", ByteArray(64) { it.toByte() })
        val store = MemoryStore().apply { save(video("v1", file)) }
        val posters = CountingPoster(results = listOf(false, true))
        presignStatus = 503
        assertEquals(UploadOutcome.RETRY, processor(store, posters).processAll())

        presignStatus = 200
        requests.clear()
        assertEquals(UploadOutcome.DONE, processor(store, posters).processAll())
        assertEquals(
            listOf("/api/v1/trips/t/media:presign", "/r2/poster", "/r2/put", "/api/v1/trips/t/media:confirm"),
            requests.map { it.path },
        )
        assert(requests[3].body.readUtf8().contains(""""poster_object_key":"trips/t/m-vid.poster.webp""""))
    }

    @Test
    fun `포스터를 알렸는데 poster_upload 가 없으면 poster 없이 confirm 한다`() = runTest {
        presignOmitsPosterUpload = true
        val file = photo("v.mp4", ByteArray(64) { it.toByte() })
        val store = MemoryStore().apply { save(video("v1", file)) }
        assertEquals(UploadOutcome.DONE, processor(store, CountingPoster()).processAll())
        assertEquals(
            listOf("/api/v1/trips/t/media:presign", "/r2/put", "/api/v1/trips/t/media:confirm"),
            requests.map { it.path },
        )
        assert(requests[0].body.readUtf8().contains(""""poster":{"""))
        assert(!requests[2].body.readUtf8().contains("poster_object_key"))
        assertEquals(UploadState.DONE, store.items["v1"]!!.state)
        assertEquals(false, UploadProcessor.posterFile(store.items["v1"]!!, file).exists())
    }

    @Test
    fun `사진은 poster 필드를 보내지 않는다`() = runTest {
        val store = MemoryStore().apply { save(entity("u1", photo("a.jpg"))) }
        processor(store).processAll()
        val presign = requests[0].body.readUtf8()
        assert(!presign.contains("poster")) { presign }
        assert(!requests.last().body.readUtf8().contains("poster_object_key"))
    }
}
