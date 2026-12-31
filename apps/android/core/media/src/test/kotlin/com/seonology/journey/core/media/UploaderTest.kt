package com.seonology.journey.core.media

import com.seonology.journey.api.model.MediaUploadCreateRequest
import com.seonology.journey.api.model.UploadRole
import kotlinx.coroutines.runBlocking
import kotlinx.serialization.json.Json
import mockwebserver3.Dispatcher
import mockwebserver3.MockResponse
import mockwebserver3.MockWebServer
import mockwebserver3.RecordedRequest
import okhttp3.Headers.Companion.headersOf
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.OkHttpClient
import org.junit.jupiter.api.AfterEach
import org.junit.jupiter.api.Assertions.assertArrayEquals
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertThrows
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.BeforeEach
import org.junit.jupiter.api.Test
import retrofit2.Retrofit
import retrofit2.converter.kotlinx.serialization.asConverterFactory
import java.io.IOException
import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.CopyOnWriteArrayList

class UploaderTest {
    private val server = MockWebServer()
    private val r2 = FakeR2(server)
    private lateinit var uploader: Uploader
    private val bytes = ByteArray(25) { it.toByte() }
    private val request = MediaUploadCreateRequest("u1", "m1", UploadRole.ORIGINAL, "image/jpeg", 25, "0".repeat(64))

    @BeforeEach
    fun start() {
        server.dispatcher = r2
        server.start()
        val client = OkHttpClient()
        val json = Json { ignoreUnknownKeys = true }
        val api = Retrofit.Builder().baseUrl(server.url("/api/v1/")).client(client)
            .addConverterFactory(json.asConverterFactory("application/json".toMediaType())).build().create(UploadApi::class.java)
        uploader = Uploader(api, client)
    }

    @AfterEach
    fun stop() = server.close()

    private fun upload(sent: MutableList<Long> = mutableListOf()) =
        runBlocking { uploader.upload(request, { bytes.inputStream(it.toInt(), bytes.size - it.toInt()) }) { sent += it } }

    @Test
    fun `조각으로 나눠 올리고 번호순으로 완료한다`() {
        val sent = mutableListOf<Long>()
        upload(sent)
        assertArrayEquals(bytes, r2.joined())
        assertEquals("""{"parts":[{"number":1,"etag":"\"e1\""},{"number":2,"etag":"\"e2\""},{"number":3,"etag":"\"e3\""}]}""", r2.completed)
        assertEquals(25L, sent.last())
    }

    @Test
    fun `끊긴 뒤 다시 부르면 남은 조각만 보낸다`() {
        r2.failOnce += 3
        assertThrows(IOException::class.java) { upload() }
        val first = r2.puts.toList()
        r2.puts.clear()
        upload()
        assertTrue(3 in first)
        assertEquals((1..3).filter { it !in r2.partsBeforeRetry }, r2.puts.sorted())
        assertArrayEquals(bytes, r2.joined())
    }

    @Test
    fun `주소가 만료되면 그 조각의 주소만 다시 받는다`() {
        r2.expireOnce += 2
        upload()
        assertEquals(listOf(listOf(1, 2, 3), listOf(2)), r2.signed)
        assertArrayEquals(bytes, r2.joined())
    }

    @Test
    fun `이미 있는 사진은 보내지 않는다`() {
        r2.existing = true
        upload()
        assertTrue(r2.puts.isEmpty() && r2.completed == null)
    }
}

/** 조각 크기 10바이트인 가짜 서버와 저장소 */
private class FakeR2(private val server: MockWebServer) : Dispatcher() {
    val parts = ConcurrentHashMap<Int, ByteArray>()
    val puts = CopyOnWriteArrayList<Int>()
    val signed = CopyOnWriteArrayList<List<Int>>()
    val failOnce = CopyOnWriteArrayList<Int>()
    val expireOnce = CopyOnWriteArrayList<Int>()
    var partsBeforeRetry: Set<Int> = emptySet()
    var completed: String? = null
    var existing = false

    fun joined() = parts.toSortedMap().values.fold(ByteArray(0)) { a, b -> a + b }

    override fun dispatch(request: RecordedRequest): MockResponse {
        val path = request.url.encodedPath
        val body = request.body?.toByteArray() ?: ByteArray(0)
        return when {
            path.startsWith("/r2/") -> {
                val number = path.substringAfterLast('/').toInt()
                puts += number
                when {
                    failOnce.remove(number) -> MockResponse(code = 500)
                    expireOnce.remove(number) -> MockResponse(code = 403)
                    else -> {
                        parts[number] = body
                        MockResponse(headers = headersOf("ETag", "\"e$number\""))
                    }
                }
            }

            path.endsWith("/uploads") -> {
                partsBeforeRetry = parts.keys.toSet()
                val uploaded = parts.keys.sorted().joinToString { """{"number":$it,"etag":"\"e$it\"","byte_size":10}""" }
                val duplicate = if (existing) ""","existing_media_id":"m0"""" else ""
                MockResponse(body = """{"id":"u1","media_id":"m1","role":"original","status":"open","part_size":10,"part_count":3,"uploaded_parts":[$uploaded],"expires_at":"x"$duplicate}""")
            }

            path.endsWith(":sign") -> {
                val numbers = Regex("\\d+").findAll(body.decodeToString()).map { it.value.toInt() }.toList()
                signed += numbers
                MockResponse(
                    body = numbers.joinToString(prefix = """{"parts":[""", postfix = "]}") {
                        """{"number":$it,"target":{"url":"${server.url("/r2/$it")}","method":"PUT","headers":{"X-Test":"1"},"expires_at":"x"}}"""
                    },
                )
            }

            else -> {
                completed = body.decodeToString()
                MockResponse(code = 200, body = MEDIA)
            }
        }
    }
}

private const val MEDIA = """{"media":{"id":"m1","is_favorite":false,"uploader_sub":"s","media_type":"photo","sha256_hex":"0","mime_type":"image/jpeg","byte_size":25,
"ai_status":"pending","ai_tags":[],"is_group_primary":false,"created_at":"x","version":1},"variants":[],"original_state":"stored","is_motion_photo":false,
"processing_status":"pending","transaction_ids":[],"burst":[]}"""
