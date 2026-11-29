package com.seonology.journey.realtime

import com.seonology.journey.api.model.CardChangedData
import com.seonology.journey.api.model.LocationPresenceData
import com.seonology.journey.api.model.PartnerPresenceData
import com.seonology.journey.api.model.PlanCard
import com.seonology.journey.api.poly.ContextAlertData
import com.seonology.journey.api.poly.WsEnvelope
import com.seonology.journey.api.poly.WsEnvelopeSerializer
import com.seonology.journey.data.remote.ApiJson
import com.seonology.journey.domain.PresencePolicy
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.SharedFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asSharedFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.launch
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.Response
import okhttp3.WebSocket
import okhttp3.WebSocketListener
import java.time.OffsetDateTime

/**
 * 여정 실시간 방(`/ws/v1/trips/{tripId}`, 설계서 7.2).
 * 화면(포그라운드)과 위치 공유 서비스가 각각 붙잡고, 둘 다 놓으면 연결을 끊는다.
 *
 * - [token]: Access Token 을 돌려준다. 인자로 거절된 토큰을 주면 그 토큰을 버리고 갱신한 토큰을 돌려준다.
 * - 서버가 토큰 만료로 4401 을 보내고 닫으면 기다리지 않고 갱신한 토큰으로 다시 붙는다.
 */
class RealtimeClient(
    private val scope: CoroutineScope,
    private val client: OkHttpClient,
    private val token: suspend (rejected: String?) -> String,
    private val roomUrl: (tripId: String) -> String,
    private val onCardChanged: suspend (card: PlanCard, deleted: Boolean) -> Unit,
) {
    private val _partner = MutableStateFlow<PartnerPresenceData?>(null)
    val partner: StateFlow<PartnerPresenceData?> = _partner.asStateFlow()

    private val _connected = MutableStateFlow(false)
    val connected: StateFlow<Boolean> = _connected.asStateFlow()

    private val _alerts = MutableSharedFlow<ContextAlertData>(extraBufferCapacity = 8)
    val alerts: SharedFlow<ContextAlertData> = _alerts.asSharedFlow()

    private val holders = mutableSetOf<String>()
    private var tripId: String? = null
    private var socket: WebSocket? = null

    /** 지금 열려 있는 소켓이 붙은 여정. 열리기 전·닫힌 뒤에는 null. */
    private var openTrip: String? = null
    private var loop: Job? = null

    /** 지금 열린 소켓이 붙은 여정(시험·화면 표시용). */
    val openTripId: String? @Synchronized get() = openTrip

    @Synchronized
    fun acquire(holder: String, trip: String) {
        holders += holder
        if (tripId != trip) {
            close()
            tripId = trip
            _partner.value = null
        }
        if (loop?.isActive != true) loop = scope.launch { runLoop() }
    }

    @Synchronized
    fun release(holder: String) {
        holders -= holder
        if (holders.isEmpty()) close()
    }

    /** 로그아웃: 모든 보유자를 놓고 연결과 상대 위치를 지운다. */
    @Synchronized
    fun shutdown() {
        holders.clear()
        close()
        tripId = null
        _partner.value = null
    }

    @Synchronized
    private fun close() {
        loop?.cancel()
        loop = null
        socket?.close(1000, null)
        socket = null
        openTrip = null
        _connected.value = false
    }

    /**
     * 공유를 시작한 여정 [shareTrip] 의 좌표를 보낸다. 지금 열린 소켓이 그 여정 방이고
     * [liveShareOn] 이 켜져 있으며 정확도 100m 이하일 때만 보낸다. 보냈으면 true.
     */
    @Synchronized
    fun sendLocation(shareTrip: String, liveShareOn: Boolean, data: LocationPresenceData): Boolean {
        if (!PresencePolicy.allow(openTrip, shareTrip, liveShareOn, data.accuracyM.toFloat())) return false
        val envelope = WsEnvelope.PresenceLocation(data, OffsetDateTime.now().toString())
        return socket?.send(ApiJson.encodeToString(WsEnvelopeSerializer, envelope)) ?: false
    }

    @Synchronized
    private fun onOpened(ws: WebSocket, trip: String) {
        if (socket === ws && tripId == trip) {
            openTrip = trip
            _connected.value = true
        }
    }

    @Synchronized
    private fun onEnded(ws: WebSocket) {
        if (socket === ws) {
            openTrip = null
            _connected.value = false
        }
    }

    /** 이 반복이 아직 현재 연결 반복이고 여정이 그대로일 때만 소켓을 붙인다. 아니면 소켓을 버린다. */
    @Synchronized
    private fun attach(trip: String, ws: WebSocket, owner: Job?): Boolean {
        if (loop !== owner || tripId != trip) {
            ws.cancel()
            return false
        }
        socket = ws
        return true
    }

    private suspend fun runLoop() {
        val owner = currentCoroutineContext()[Job]
        var backoffMs = BACKOFF_START_MS
        var rejected: String? = null
        while (true) {
            val trip = synchronized(this) { tripId } ?: return
            val ended = CompletableDeferred<Int?>()
            val accessToken = runCatching { token(rejected) }.getOrNull()
            rejected = null
            var opened = false
            if (accessToken != null) {
                val request = Request.Builder()
                    .url(roomUrl(trip))
                    .header("Sec-WebSocket-Protocol", "bearer, $accessToken")
                    .build()
                val ws = client.newWebSocket(
                    request,
                    object : WebSocketListener() {
                        override fun onOpen(webSocket: WebSocket, response: Response) {
                            opened = true
                            onOpened(webSocket, trip)
                        }

                        override fun onMessage(webSocket: WebSocket, text: String) {
                            handle(text)
                        }

                        override fun onClosing(webSocket: WebSocket, code: Int, reason: String) {
                            onEnded(webSocket)
                            webSocket.close(code, null)
                            ended.complete(code)
                        }

                        override fun onClosed(webSocket: WebSocket, code: Int, reason: String) {
                            onEnded(webSocket)
                            ended.complete(code)
                        }

                        override fun onFailure(webSocket: WebSocket, t: Throwable, response: Response?) {
                            onEnded(webSocket)
                            ended.complete(null)
                        }
                    },
                )
                if (!attach(trip, ws, owner)) return
                val code = ended.await()
                if (code == CLOSE_TOKEN_EXPIRED) {
                    // 접속에 쓴 토큰이 만료됐다. 그 토큰을 버리고 갱신한 토큰으로 바로 다시 붙는다.
                    rejected = accessToken
                    backoffMs = BACKOFF_START_MS
                    continue
                }
                if (opened) backoffMs = BACKOFF_START_MS
            }
            delay(backoffMs)
            backoffMs = (backoffMs * 2).coerceAtMost(BACKOFF_MAX_MS)
        }
    }

    private fun handle(text: String) {
        val envelope = runCatching { ApiJson.decodeFromString(WsEnvelopeSerializer, text) }.getOrNull() ?: return
        when (envelope) {
            is WsEnvelope.PresencePartner -> _partner.value = envelope.data
            is WsEnvelope.CardChanged -> scope.launch {
                onCardChanged(envelope.data.card, envelope.data.action == CardChangedData.Action.DELETED)
            }
            is WsEnvelope.ContextAlert -> _alerts.tryEmit(envelope.data)
            is WsEnvelope.MediaUpdated, is WsEnvelope.PresenceLocation -> Unit
        }
    }

    companion object {
        /** 서버가 접속 토큰의 exp 시각에 연결을 닫을 때 쓰는 종료 코드(openapi.yaml x-websocket.closeCodes). */
        const val CLOSE_TOKEN_EXPIRED = 4401
        private const val BACKOFF_START_MS = 2_000L
        private const val BACKOFF_MAX_MS = 60_000L
    }
}
