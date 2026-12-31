package com.seonology.journey.core.network

import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import mockwebserver3.Dispatcher
import mockwebserver3.MockResponse
import mockwebserver3.MockWebServer
import mockwebserver3.RecordedRequest
import okhttp3.OkHttpClient
import okhttp3.Request
import org.junit.jupiter.api.AfterEach
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertThrows
import org.junit.jupiter.api.BeforeEach
import org.junit.jupiter.api.Test
import java.io.IOException
import java.util.concurrent.Executors
import java.util.concurrent.TimeUnit

/** 실제 구현처럼 잠금 안에서 거절된 토큰이 아직 현재 토큰일 때만 갱신한다. */
private class LockedTokens(private var token: String?, private val next: String?) : TokenSource {
    private val lock = Mutex()
    var refreshed = 0

    override suspend fun current() = token

    var rejected: String? = null

    override suspend fun rejected(token: String) {
        rejected = token
    }

    override suspend fun refresh(rejected: String?): String? = lock.withLock {
        if (token == rejected) {
            refreshed++
            token = next
        }
        token
    }
}

class NetworkTest {
    private val server = MockWebServer()
    private val seen = java.util.Collections.synchronizedList(mutableListOf<RecordedRequest>())

    @BeforeEach
    fun start() {
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                seen += request
                return MockResponse(code = if (request.headers["Authorization"] == "Bearer new") 200 else 401)
            }
        }
        server.start()
    }

    @AfterEach
    fun stop() = server.close()

    private fun client(tokens: TokenSource): OkHttpClient = NetworkModule.client(tokens, ApiBase(server.url("/api/v1/").toString()))

    private fun OkHttpClient.status(path: String): Int = newCall(Request.Builder().url(server.url(path)).build()).execute().use { it.code }

    @Test
    fun `여러 요청이 함께 401을 받아도 한 번만 갱신한다`() {
        val tokens = LockedTokens("old", "new")
        val client = client(tokens)
        val pool = Executors.newFixedThreadPool(5)
        val codes = (1..5).map { pool.submit<Int> { client.status("/api/v1/today") } }.map { it.get(20, TimeUnit.SECONDS) }
        pool.shutdown()
        assertEquals(List(5) { 200 }, codes)
        assertEquals(1, tokens.refreshed)
    }

    @Test
    fun `갱신할 수 없으면 401을 돌려주고 반복하지 않는다`() {
        val tokens = LockedTokens("old", null)
        assertEquals(401, client(tokens).status("/api/v1/today"))
        assertEquals(1, seen.size)
    }

    @Test
    fun `새 토큰도 거절되면 멈춘다`() {
        val tokens = LockedTokens("old", "still-old")
        assertEquals(401, client(tokens).status("/api/v1/today"))
        assertEquals(2, seen.size)
        assertEquals("still-old", tokens.rejected)
    }

    @Test
    fun `인증 서버에 연결하지 못하면 401이 아니라 연결 오류로 끝난다`() {
        val tokens = object : TokenSource {
            override suspend fun current() = "old"
            override suspend fun refresh(rejected: String?): String? = throw IOException("offline")
        }
        assertThrows(IOException::class.java) { client(tokens).status("/api/v1/today") }
    }

    @Test
    fun `서명 주소에는 토큰을 보내지 않는다`() {
        val tokens = LockedTokens("old", "new")
        assertEquals(401, client(tokens).status("/bucket/original.jpg?X-Amz-Signature=x"))
        assertNull(seen.single().headers["Authorization"])
        assertEquals(0, tokens.refreshed)
    }
}
