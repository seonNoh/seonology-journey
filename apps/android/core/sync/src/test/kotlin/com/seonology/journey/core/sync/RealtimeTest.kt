package com.seonology.journey.core.sync

import com.seonology.journey.api.model.LocationPresenceData
import com.seonology.journey.api.poly.ContextAlertData
import com.seonology.journey.core.network.ApiBase
import com.seonology.journey.core.network.NetworkModule
import com.seonology.journey.core.network.TokenSource
import com.seonology.journey.core.network.WsUrlBuilder
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.async
import kotlinx.coroutines.cancel
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withTimeout
import mockwebserver3.Dispatcher
import mockwebserver3.MockResponse
import mockwebserver3.MockWebServer
import mockwebserver3.RecordedRequest
import okhttp3.Response
import okhttp3.WebSocket
import okhttp3.WebSocketListener
import org.junit.jupiter.api.AfterEach
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.BeforeEach
import org.junit.jupiter.api.Test
import java.util.concurrent.CopyOnWriteArrayList
import java.util.concurrent.atomic.AtomicInteger

class RealtimeTest {
    private val server = MockWebServer()
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)

    /** 서버가 받은 접속: 주소와 `Sec-WebSocket-Protocol` */
    private val connections = CopyOnWriteArrayList<Pair<String, String?>>()
    private val received = CopyOnWriteArrayList<Pair<String, String>>()
    private val sockets = CopyOnWriteArrayList<WebSocket>()
    private val expireFirst = AtomicInteger()
    private val unauthorizedFirst = AtomicInteger()
    private var knownDevice: String? = null
    private val synced = AtomicInteger()
    private val tokens = Tokens()

    private class Tokens : TokenSource {
        var number = 1
        val rejected = CopyOnWriteArrayList<String?>()
        override suspend fun current() = "token-$number"
        override suspend fun refresh(rejected: String?): String {
            this.rejected += rejected
            number++
            return "token-$number"
        }
    }

    @BeforeEach
    fun start() {
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                val target = request.url.encodedPath + request.url.encodedQuery?.let { "?$it" }.orEmpty()
                connections += target to request.headers["Sec-WebSocket-Protocol"]
                if (unauthorizedFirst.getAndDecrement() > 0) return MockResponse(code = 401)
                request.url.queryParameter("deviceId")?.let { if (it != knownDevice) return MockResponse(code = 404) }
                val expire = expireFirst.getAndDecrement() > 0
                return MockResponse.Builder().setHeader("Sec-WebSocket-Protocol", "bearer").webSocketUpgrade(
                    object : WebSocketListener() {
                        override fun onOpen(webSocket: WebSocket, response: Response) {
                            sockets += webSocket
                            if (expire) webSocket.close(4401, "token expired")
                        }

                        override fun onMessage(webSocket: WebSocket, text: String) {
                            received += target to text
                        }

                        override fun onClosing(webSocket: WebSocket, code: Int, reason: String) {
                            webSocket.close(1000, null)
                        }
                    },
                ).build()
            }
        }
        server.start()
    }

    @AfterEach
    fun stop() {
        scope.cancel()
        server.close()
    }

    private val client = NetworkModule.plainClient()
    private val urls by lazy { WsUrlBuilder(ApiBase(server.url("/api/v1/").toString())) }
    private fun syncSocket(device: String? = null) = SyncSocket(scope, client, tokens, urls, { device }, { synced.incrementAndGet() })
    private fun trips() = RealtimeTripClient(scope, client, tokens, urls, null) { synced.incrementAndGet() }

    private suspend fun waitUntil(what: String, condition: () -> Boolean) = try {
        withTimeout(5_000) { while (!condition()) delay(10) }
    } catch (e: Exception) {
        throw AssertionError("기다린 조건이 오지 않음: $what", e)
    }

    private fun location(accuracy: Double = 15.0) = LocationPresenceData(lat = 35.0, lng = 139.0, accuracyM = accuracy, recordedAt = "2026-12-01T00:00:00Z")

    @Test
    fun `연결되면 한 번, 변경 신호를 받을 때마다 한 번 동기화한다`() = runBlocking {
        knownDevice = "d-1"
        val socket = syncSocket("d-1")
        socket.start()
        socket.start()
        waitUntil("연결") { synced.get() == 1 && sockets.size == 1 }
        assertEquals(listOf("/ws/v1/sync?deviceId=d-1" to "bearer, token-1"), connections.toList())
        sockets.single().send("""{"type":"sync.changed","data":{"seq":12}}""")
        waitUntil("신호") { synced.get() == 2 }
        sockets.single().send("""{"type":"unknown"}""")
        sockets.single().send("not json")
        sockets.single().send("""{"type":"sync.changed","data":{"seq":13}}""")
        waitUntil("신호") { synced.get() == 3 }
        socket.stop()
        waitUntil("끊김") { !socket.connected.value }
        delay(1_300)
        assertEquals(1, connections.size) // 다시 붙지 않는다
    }

    @Test
    fun `토큰이 만료되면 거절된 토큰을 갱신하고 기다리지 않고 다시 붙는다`() = runBlocking {
        expireFirst.set(1)
        val started = System.nanoTime()
        val socket = syncSocket()
        socket.start()
        waitUntil("두 번째 연결") { connections.size == 2 && synced.get() == 2 }
        assertTrue((System.nanoTime() - started) / 1_000_000 < 900, "재접속 대기 1초를 거치지 않아야 함")
        assertEquals(listOf("bearer, token-1", "bearer, token-2"), connections.map { it.second })
        assertEquals(listOf<String?>("token-1"), tokens.rejected.toList())
        socket.stop()
    }

    @Test
    fun `접속이 401로 거절돼도 갱신하고 새 토큰도 거절되면 간격을 둔다`() = runBlocking {
        unauthorizedFirst.set(100)
        val socket = syncSocket()
        socket.start()
        delay(700)
        assertEquals(2, connections.size)
        unauthorizedFirst.set(0)
        waitUntil("다시 연결") { synced.get() == 1 }
        socket.stop()
    }

    @Test
    fun `서버에서 지워진 기기 번호는 빼고 다시 붙는다`() = runBlocking {
        val socket = syncSocket("stale")
        socket.start()
        waitUntil("연결") { synced.get() == 1 }
        assertEquals(listOf("/ws/v1/sync?deviceId=stale", "/ws/v1/sync"), connections.map { it.first })
        socket.stop()
    }

    @Test
    fun `공유를 시작한 여행의 연결이 열려 있을 때만 위치를 보낸다`() = runBlocking {
        val trips = trips()
        trips.acquire("share", "A")
        waitUntil("A 연결") { trips.openTripId == "A" }
        assertTrue(trips.sendLocation("A", liveShareOn = true, data = location()))
        assertFalse(trips.sendLocation("A", liveShareOn = false, data = location()))
        assertFalse(trips.sendLocation("A", liveShareOn = true, data = location(150.0)))
        assertFalse(trips.sendLocation("B", liveShareOn = true, data = location()))
        waitUntil("A 수신") { received.size == 1 }
        assertTrue("presence.location" in received.single().second)

        // 화면이 B로 바뀌면 A로 시작한 공유의 위치는 보내지 않는다.
        trips.acquire("screen", "B")
        assertFalse(trips.sendLocation("A", liveShareOn = true, data = location()))
        waitUntil("B 연결") { trips.openTripId == "B" }
        assertFalse(trips.sendLocation("A", liveShareOn = true, data = location()))
        delay(200)
        assertEquals(listOf("/ws/v1/trips/A"), received.map { it.first })
        trips.shutdown()
    }

    @Test
    fun `상대 위치와 현장 알림을 전하고 카드와 사진의 변경은 동기화로 받는다`() = runBlocking {
        val trips = trips()
        trips.acquire("screen", "A")
        waitUntil("연결") { trips.openTripId == "A" && sockets.size == 1 }
        val alert = async { withTimeout(5_000) { trips.alerts.first() } }
        delay(100)
        val sentAt = """"sentAt":"2026-12-01T00:00:00Z""""
        sockets.single().send("""{"type":"presence.partner","data":{"username":"$USERNAME","online":true,"location":null,"updated_at":"x"},$sentAt}""")
        waitUntil("상대") { trips.partner.value?.online == true }
        sockets.single().send("""{"type":"context.alert","data":{"nearby_card":{"card":$CARD,"distance_m":120.0}},$sentAt}""")
        assertTrue(alert.await() is ContextAlertData.Nearby)
        sockets.single().send("""{"type":"card.changed","data":{"action":"updated","card":$CARD,"version":2,"actor":"$USERNAME"},$sentAt}""")
        waitUntil("카드 변경") { synced.get() == 1 }
        sockets.single().send("""{"type":"media.updated","data":{"media_id":"m","card_id":null,"ai_status":"done"},$sentAt}""")
        waitUntil("사진 변경") { synced.get() == 2 }
        trips.shutdown()
        assertNull(trips.partner.value)
    }

    @Test
    fun `여행 연결도 토큰이 만료되면 바로 다시 붙고 모두 놓으면 끊는다`() = runBlocking {
        expireFirst.set(1)
        val trips = trips()
        trips.acquire("screen", "A")
        trips.acquire("share", "A")
        waitUntil("두 번째 연결") { connections.size == 2 && trips.openTripId == "A" }
        assertEquals("bearer, token-2", connections[1].second)
        trips.release("screen")
        assertEquals("A", trips.openTripId)
        trips.release("share")
        assertNull(trips.openTripId)
        assertFalse(trips.connected.value)
        delay(1_300)
        assertEquals(2, connections.size)
    }

    @Test
    fun `FCM 변경 신호는 동기화를 시작하고 다른 메시지는 넘긴다`() {
        val handler = SyncSignalHandler { synced.incrementAndGet() }
        assertTrue(handler.onMessage(mapOf("type" to "sync.changed", "seq" to "12")))
        assertFalse(handler.onMessage(mapOf("title" to "출발")))
        assertEquals(1, synced.get())
    }

    private companion object {
        const val USERNAME = "seon"
        const val CARD = """{"id":"c","trip_id":"A","category":"etc","status":"planned","title":"카드","timezone":"Asia/Tokyo","all_day":false,"sort_order":1,
            "geofence_radius_m":350,"calendar_sync_on":true,"alarm_minutes":[],"details":{"category":"etc"},"created_by":"s","updated_by":"s","version":2,
            "created_at":"x","updated_at":"x"}"""
    }
}
