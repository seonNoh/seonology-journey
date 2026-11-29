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
                        else -> MockResponse().setBody(
                            """{"upload":{"media_id":"m-new","object_key":"trips/t/m-new.jpg",
                            "upload_url":"${server.url("/r2/put")}","headers":{"x-amz-meta-sha256":"abc"},
                            "expires_at":"2026-12-01T00:10:00Z"}}""",
                        )
                    }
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

    private fun processor(store: UploadStore) = UploadProcessor(
        store,
        Network.api(OkHttpClient(), server.url("/").toString()),
        OkHttpClient(),
    )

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
}
