package com.seonology.journey.core.sync

import com.seonology.journey.api.model.LocationPresenceData
import com.seonology.journey.api.model.PartnerPresenceData
import com.seonology.journey.api.poly.ContextAlertData
import com.seonology.journey.api.poly.WsEnvelope
import com.seonology.journey.api.poly.WsEnvelopeSerializer
import com.seonology.journey.core.model.PresencePolicy
import com.seonology.journey.core.network.ApiJson
import com.seonology.journey.core.network.PlainClient
import com.seonology.journey.core.network.TokenSource
import com.seonology.journey.core.network.WsUrlBuilder
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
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
import java.io.IOException
import java.time.OffsetDateTime
import java.util.Optional
import java.util.concurrent.TimeUnit
import javax.inject.Inject
import javax.inject.Singleton
import kotlin.jvm.optionals.getOrNull

/** 끊기면 다시 붙는 WebSocket. [keep]을 부른 코루틴을 취소하면 연결을 닫는다. */
internal class ReconnectingSocket(private val client: OkHttpClient, private val tokens: TokenSource) {
    interface Listener {
        fun onOpen(socket: WebSocket) = Unit
        fun onText(text: String)
        fun onEnd() = Unit
    }

    /**
     * [url]은 접속할 때마다 다시 만든다. 인자가 false이면 `deviceId`를 빼야 한다. 서버에서 지워진 등록 번호를 보내면 접속이 거절된다.
     */
    suspend fun keep(url: (withDevice: Boolean) -> String, listener: Listener): Nothing {
        var wait = BACKOFF_START_MS
        var rejected: String? = null
        var renewedAt: Long? = null
        var withDevice = true
        while (true) {
            val token = try {
                rejected?.let { tokens.refresh(it) } ?: tokens.current()
            } catch (_: IOException) {
                null
            }
            rejected = null
            if (token != null) {
                val end = connect(url(withDevice), token, listener)
                if (end.opened) wait = BACKOFF_START_MS
                if (end.code == CLOSE_TOKEN_EXPIRED || end.code == 401) {
                    // 접속에 쓴 토큰이 만료됐다. 새 토큰으로 바로 다시 붙는다. 새 토큰도 곧바로 거절되면 기다렸다가 붙는다.
                    rejected = token
                    val now = System.nanoTime()
                    val again = renewedAt?.let { now - it < TimeUnit.SECONDS.toNanos(10) } ?: false
                    renewedAt = now
                    if (!again) continue
                } else if (end.code == 400 || end.code == 404) {
                    withDevice = false
                }
            }
            delay(wait)
            wait = (wait * 2).coerceAtMost(BACKOFF_MAX_MS)
        }
    }

    /** [code]는 닫을 때의 코드, 접속이 거절됐으면 HTTP 상태, 연결이 끊겼으면 null이다. */
    private class End(val opened: Boolean, val code: Int?)

    private suspend fun connect(url: String, token: String, listener: Listener): End {
        val ended = CompletableDeferred<End>()
        val socket = client.newWebSocket(
            Request.Builder().url(url).header("Sec-WebSocket-Protocol", "bearer, $token").build(),
            object : WebSocketListener() {
                @Volatile
                private var opened = false

                override fun onOpen(webSocket: WebSocket, response: Response) {
                    opened = true
                    listener.onOpen(webSocket)
                }

                override fun onMessage(webSocket: WebSocket, text: String) = listener.onText(text)

                override fun onClosing(webSocket: WebSocket, code: Int, reason: String) {
                    webSocket.close(1000, null)
                    ended.complete(End(opened, code))
                }

                override fun onClosed(webSocket: WebSocket, code: Int, reason: String) {
                    ended.complete(End(opened, code))
                }

                override fun onFailure(webSocket: WebSocket, t: Throwable, response: Response?) {
                    ended.complete(End(opened, response?.code))
                }
            },
        )
        try {
            return ended.await()
        } finally {
            listener.onEnd()
            if (!socket.close(1000, null)) socket.cancel()
        }
    }

    companion object {
        /** 서버가 접속 토큰의 만료 시각에 연결을 닫을 때 쓰는 코드 */
        const val CLOSE_TOKEN_EXPIRED = 4401
        const val BACKOFF_START_MS = 1_000L
        const val BACKOFF_MAX_MS = 30_000L
    }
}

/**
 * 앱이 화면에 보이는 동안 상대의 변경을 바로 받는다(`/ws/v1/sync`). 신호에는 내용이 없고, 받으면 동기화를 시작한다.
 * 연결이 끊긴 동안의 변경을 놓치지 않도록 연결될 때마다 한 번 동기화한다.
 */
@Singleton
class SyncSocket internal constructor(
    private val scope: CoroutineScope,
    client: OkHttpClient,
    tokens: TokenSource,
    private val urls: WsUrlBuilder,
    private val device: PushDevice?,
    private val trigger: SyncTrigger,
) {
    @Inject
    constructor(@PlainClient client: OkHttpClient, tokens: TokenSource, urls: WsUrlBuilder, device: Optional<PushDevice>, trigger: SyncTrigger) :
        this(CoroutineScope(SupervisorJob() + Dispatchers.IO), client, tokens, urls, device.getOrNull(), trigger)

    private val socket = ReconnectingSocket(client, tokens)
    private var loop: Job? = null

    private val _connected = MutableStateFlow(false)
    val connected: StateFlow<Boolean> = _connected.asStateFlow()

    /** 앱이 화면에 나올 때 부른다. */
    @Synchronized
    fun start() {
        if (loop?.isActive == true) return
        loop = scope.launch {
            socket.keep(
                { withDevice -> urls.sync(device?.id()?.takeIf { withDevice }) },
                object : ReconnectingSocket.Listener {
                    override fun onOpen(socket: WebSocket) {
                        _connected.value = true
                        trigger.request()
                    }

                    override fun onText(text: String) {
                        val type = runCatching { parse(text).text("type") }.getOrNull()
                        if (type == SyncSignalHandler.SYNC_CHANGED) trigger.request()
                    }

                    override fun onEnd() {
                        _connected.value = false
                    }
                },
            )
        }
    }

    /** 앱이 화면에서 사라지거나 로그아웃할 때 부른다. */
    @Synchronized
    fun stop() {
        loop?.cancel()
        loop = null
    }
}

/**
 * 여행 하나의 실시간 연결(`/ws/v1/trips/{tripId}`). 상대 위치와 현장 알림은 여기로만 온다.
 * 화면과 위치 공유 서비스가 각각 붙잡고, 둘 다 놓으면 연결을 끊는다.
 */
@Singleton
class RealtimeTripClient internal constructor(
    private val scope: CoroutineScope,
    client: OkHttpClient,
    tokens: TokenSource,
    private val urls: WsUrlBuilder,
    private val device: PushDevice?,
    private val trigger: SyncTrigger,
) {
    @Inject
    constructor(@PlainClient client: OkHttpClient, tokens: TokenSource, urls: WsUrlBuilder, device: Optional<PushDevice>, trigger: SyncTrigger) :
        this(CoroutineScope(SupervisorJob() + Dispatchers.IO), client, tokens, urls, device.getOrNull(), trigger)

    private val reconnecting = ReconnectingSocket(client, tokens)
    private val holders = mutableSetOf<String>()
    private var tripId: String? = null
    private var room: Room? = null

    private val _partner = MutableStateFlow<PartnerPresenceData?>(null)
    val partner: StateFlow<PartnerPresenceData?> = _partner.asStateFlow()

    private val _connected = MutableStateFlow(false)
    val connected: StateFlow<Boolean> = _connected.asStateFlow()

    /** 출발 시각이 가깝거나 방문 후보의 근처에 들어갔을 때 */
    private val _alerts = MutableSharedFlow<ContextAlertData>(extraBufferCapacity = 8)
    val alerts: SharedFlow<ContextAlertData> = _alerts.asSharedFlow()

    /** 지금 열려 있는 연결의 여행. 열리기 전과 닫힌 뒤에는 null이다. */
    val openTripId: String? @Synchronized get() = room?.takeIf { it.socket != null }?.trip

    @Synchronized
    fun acquire(holder: String, trip: String) {
        holders += holder
        if (tripId != trip) {
            close()
            tripId = trip
            _partner.value = null
        }
        if (room == null) room = Room(trip)
    }

    @Synchronized
    fun release(holder: String) {
        holders -= holder
        if (holders.isEmpty()) close()
    }

    /** 로그아웃할 때 부른다. 모두 놓고 상대 위치를 지운다. */
    @Synchronized
    fun shutdown() {
        holders.clear()
        close()
        tripId = null
        _partner.value = null
    }

    private fun close() {
        room?.job?.cancel()
        room = null
        _connected.value = false
    }

    /**
     * 공유를 시작한 여행 [shareTrip]의 위치를 보낸다. 지금 열린 연결이 그 여행의 것이고 [liveShareOn]이 켜져 있으며
     * 정확도가 100m 이하일 때만 보낸다. 보냈으면 true
     */
    @Synchronized
    fun sendLocation(shareTrip: String, liveShareOn: Boolean, data: LocationPresenceData): Boolean {
        if (!PresencePolicy.allow(openTripId, shareTrip, liveShareOn, data.accuracyM.toFloat())) return false
        val envelope = WsEnvelope.PresenceLocation(data, OffsetDateTime.now().toString())
        return room?.socket?.send(ApiJson.encodeToString(WsEnvelopeSerializer, envelope)) ?: false
    }

    /** 여행을 바꾼 뒤 늦게 온 이전 연결의 결과가 새 연결의 상태를 바꾸지 않도록, 연결마다 하나씩 만든다. */
    private inner class Room(val trip: String) : ReconnectingSocket.Listener {
        var socket: WebSocket? = null
        val job = scope.launch { reconnecting.keep({ withDevice -> urls.trip(trip, device?.id()?.takeIf { withDevice }) }, this@Room) }

        private fun ifCurrent(block: () -> Unit) = synchronized(this@RealtimeTripClient) { if (room === this) block() }

        override fun onOpen(socket: WebSocket) = ifCurrent {
            this.socket = socket
            _connected.value = true
        }

        override fun onEnd() = ifCurrent {
            socket = null
            _connected.value = false
        }

        override fun onText(text: String) {
            val envelope = runCatching { ApiJson.decodeFromString(WsEnvelopeSerializer, text) }.getOrNull() ?: return
            ifCurrent {
                when (envelope) {
                    is WsEnvelope.PresencePartner -> _partner.value = envelope.data
                    is WsEnvelope.ContextAlert -> _alerts.tryEmit(envelope.data)
                    is WsEnvelope.CardChanged, is WsEnvelope.MediaUpdated -> trigger.request() // 내용은 동기화로 받는다
                    is WsEnvelope.PresenceLocation -> Unit
                }
            }
        }
    }
}
