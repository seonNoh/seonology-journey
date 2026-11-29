package com.seonology.journey.realtime

import com.seonology.journey.api.model.LocationPresenceData
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.delay
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withTimeout
import okhttp3.OkHttpClient
import okhttp3.Response
import okhttp3.WebSocket
import okhttp3.WebSocketListener
import okhttp3.mockwebserver.Dispatcher
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okhttp3.mockwebserver.RecordedRequest
import org.junit.jupiter.api.AfterEach
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.BeforeEach
import org.junit.jupiter.api.Test
import java.util.Collections
import java.util.concurrent.atomic.AtomicInteger

class RealtimeClientTest {
    private lateinit var server: MockWebServer
    private lateinit var scope: CoroutineScope

    /** 서버가 받은 연결: 경로와 Sec-WebSocket-Protocol 값. */
    private val connections = Collections.synchronizedList(mutableListOf<Pair<String, String?>>())

    /** 서버가 받은 메시지: 방 경로와 본문. */
    private val received = Collections.synchronizedList(mutableListOf<Pair<String, String>>())

    /** 이 횟수만큼 연결 직후 4401 로 닫는다. */
    private val expireFirst = AtomicInteger(0)

    @BeforeEach
    fun setUp() {
        server = MockWebServer()
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                val path = request.path.orEmpty()
                connections += path to request.getHeader("Sec-WebSocket-Protocol")
                val expire = expireFirst.getAndDecrement() > 0
                return MockResponse()
                    .setHeader("Sec-WebSocket-Protocol", "bearer")
                    .withWebSocketUpgrade(
                        object : WebSocketListener() {
                            override fun onOpen(webSocket: WebSocket, response: Response) {
                                if (expire) webSocket.close(RealtimeClient.CLOSE_TOKEN_EXPIRED, "token expired")
                            }

                            override fun onMessage(webSocket: WebSocket, text: String) {
                                received += path to text
                            }

                            override fun onClosing(webSocket: WebSocket, code: Int, reason: String) {
                                webSocket.close(code, null)
                            }
                        },
                    )
            }
        }
        server.start()
        scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
    }

    @AfterEach
    fun tearDown() {
        scope.cancel()
        server.shutdown()
    }

    private fun client(token: suspend (String?) -> String = { "t1" }) = RealtimeClient(
        scope = scope,
        client = OkHttpClient(),
        token = token,
        roomUrl = { trip -> server.url("/ws/v1/trips/$trip").toString().replaceFirst("http", "ws") },
        onCardChanged = { _, _ -> },
    )

    private fun location(accuracy: Double = 15.0) =
        LocationPresenceData(lat = 35.68, lng = 139.76, accuracyM = accuracy, recordedAt = "2026-12-01T00:00:00Z")

    private suspend fun waitUntil(what: String, condition: () -> Boolean) {
        try {
            withTimeout(5_000) { while (!condition()) delay(20) }
        } catch (e: Exception) {
            throw AssertionError("기다린 조건이 오지 않았다: $what", e)
        }
    }

    @Test
    fun `공유를 시작한 여정의 방이 열려 있을 때만 위치를 보낸다`() = runBlocking {
        val rt = client()
        rt.acquire("share-service", "A")
        waitUntil("A 방 연결") { rt.openTripId == "A" }

        assertTrue(rt.sendLocation("A", liveShareOn = true, data = location()))
        assertFalse(rt.sendLocation("A", liveShareOn = false, data = location()), "live_share_on 꺼짐")
        assertFalse(rt.sendLocation("A", liveShareOn = true, data = location(150.0)), "정확도 100m 초과")
        assertFalse(rt.sendLocation("B", liveShareOn = true, data = location()), "다른 여정")
        waitUntil("A 방 수신") { received.size == 1 }
        assertEquals("/ws/v1/trips/A", received.single().first)
        assertTrue(received.single().second.contains("presence.location"))

        // 화면이 여정 B 로 바꾸면 같은 소켓이 B 방으로 옮겨 간다. A 로 시작한 공유의 좌표는 막는다.
        rt.acquire("foreground", "B")
        assertFalse(rt.sendLocation("A", liveShareOn = true, data = location()), "전환 직후(아직 B 연결 전)")
        waitUntil("B 방 연결") { rt.openTripId == "B" }
        assertFalse(rt.sendLocation("A", liveShareOn = true, data = location()), "B 방에 A 좌표")
        delay(300)
        assertEquals(listOf("/ws/v1/trips/A"), received.map { it.first })
        rt.shutdown()
    }

    @Test
    fun `연결이 끊기면 열린 방이 없으므로 보내지 않는다`() = runBlocking {
        val rt = client()
        rt.acquire("share-service", "A")
        waitUntil("A 방 연결") { rt.openTripId == "A" }
        rt.release("share-service")
        assertEquals(null, rt.openTripId)
        assertFalse(rt.sendLocation("A", liveShareOn = true, data = location()))
    }

    @Test
    fun `4401 로 닫히면 거절된 토큰을 넘겨 갱신하고 곧바로 다시 붙는다`() = runBlocking {
        expireFirst.set(1)
        val rejectedSeen = Collections.synchronizedList(mutableListOf<String?>())
        var issued = 0
        val rt = client { rejected ->
            rejectedSeen += rejected
            issued++
            "token-$issued"
        }
        val started = System.nanoTime()
        rt.acquire("foreground", "A")
        waitUntil("두 번째 연결") { connections.size >= 2 && rt.openTripId == "A" }
        val elapsedMs = (System.nanoTime() - started) / 1_000_000

        assertEquals("bearer, token-1", connections[0].second)
        assertEquals("bearer, token-2", connections[1].second)
        assertEquals(listOf(null, "token-1"), rejectedSeen.toList())
        // 일반 재연결 대기(2초)를 거치지 않는다.
        assertTrue(elapsedMs < 1_500, "재연결까지 ${elapsedMs}ms")
        rt.shutdown()
    }

    @Test
    fun `로그아웃 정리는 모든 보유자를 놓고 연결을 닫는다`() = runBlocking {
        val rt = client()
        rt.acquire("foreground", "A")
        rt.acquire("share-service", "A")
        waitUntil("A 방 연결") { rt.openTripId == "A" }
        rt.shutdown()
        assertFalse(rt.connected.value)
        assertEquals(null, rt.partner.value)
        assertFalse(rt.sendLocation("A", liveShareOn = true, data = location()))
        delay(2_500)
        // 다시 붙지 않는다.
        assertEquals(1, connections.size)
    }
}
