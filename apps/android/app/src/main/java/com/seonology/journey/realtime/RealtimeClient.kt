package com.seonology.journey.realtime

import com.seonology.journey.api.model.CardChangedData
import com.seonology.journey.api.model.LocationPresenceData
import com.seonology.journey.api.model.PartnerPresenceData
import com.seonology.journey.api.poly.ContextAlertData
import com.seonology.journey.api.poly.WsEnvelope
import com.seonology.journey.api.poly.WsEnvelopeSerializer
import com.seonology.journey.data.JourneyRepository
import com.seonology.journey.data.remote.ApiJson
import com.seonology.journey.data.remote.Network
import com.seonology.journey.domain.PresencePolicy
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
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
 */
class RealtimeClient(
    private val scope: CoroutineScope,
    private val client: OkHttpClient,
    private val token: suspend () -> String,
    private val repository: JourneyRepository,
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
    private var loop: Job? = null

    @Synchronized
    fun acquire(holder: String, trip: String) {
        holders += holder
        if (tripId != trip) {
            close()
            tripId = trip
        }
        if (loop?.isActive != true) loop = scope.launch { runLoop() }
    }

    @Synchronized
    fun release(holder: String) {
        holders -= holder
        if (holders.isEmpty()) close()
    }

    @Synchronized
    private fun close() {
        loop?.cancel()
        loop = null
        socket?.close(1000, null)
        socket = null
        _connected.value = false
    }

    /** 정확도 100m 이하 좌표만 보낸다. 보냈으면 true. */
    fun sendLocation(data: LocationPresenceData): Boolean {
        if (!PresencePolicy.shouldSend(data.accuracyM.toFloat())) return false
        val envelope = WsEnvelope.PresenceLocation(data, OffsetDateTime.now().toString())
        return socket?.send(ApiJson.encodeToString(WsEnvelopeSerializer, envelope)) ?: false
    }

    private suspend fun runLoop() {
        var backoffMs = 2_000L
        while (true) {
            val trip = tripId ?: return
            val closed = kotlinx.coroutines.CompletableDeferred<Unit>()
            val accessToken = runCatching { token() }.getOrNull()
            if (accessToken != null) {
                val request = Request.Builder()
                    .url(Network.tripRoomUrl(trip))
                    .header("Sec-WebSocket-Protocol", "bearer, $accessToken")
                    .build()
                socket = client.newWebSocket(
                    request,
                    object : WebSocketListener() {
                        override fun onOpen(webSocket: WebSocket, response: Response) {
                            _connected.value = true
                        }

                        override fun onMessage(webSocket: WebSocket, text: String) {
                            handle(text)
                        }

                        override fun onClosed(webSocket: WebSocket, code: Int, reason: String) {
                            _connected.value = false
                            closed.complete(Unit)
                        }

                        override fun onFailure(webSocket: WebSocket, t: Throwable, response: Response?) {
                            _connected.value = false
                            closed.complete(Unit)
                        }
                    },
                )
                closed.await()
                if (_connected.value) backoffMs = 2_000L
            }
            delay(backoffMs)
            backoffMs = (backoffMs * 2).coerceAtMost(60_000L)
        }
    }

    private fun handle(text: String) {
        val envelope = runCatching { ApiJson.decodeFromString(WsEnvelopeSerializer, text) }.getOrNull() ?: return
        when (envelope) {
            is WsEnvelope.PresencePartner -> _partner.value = envelope.data
            is WsEnvelope.CardChanged -> scope.launch {
                repository.applyCardChange(
                    envelope.data.card,
                    deleted = envelope.data.action == CardChangedData.Action.DELETED,
                )
            }
            is WsEnvelope.ContextAlert -> _alerts.tryEmit(envelope.data)
            is WsEnvelope.MediaUpdated, is WsEnvelope.PresenceLocation -> Unit
        }
    }
}
