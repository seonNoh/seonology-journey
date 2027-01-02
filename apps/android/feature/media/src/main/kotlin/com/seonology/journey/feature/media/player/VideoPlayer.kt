package com.seonology.journey.feature.media.player

import androidx.annotation.OptIn
import androidx.media3.common.PlaybackException
import androidx.media3.common.Player
import androidx.media3.common.util.UnstableApi
import androidx.media3.exoplayer.ExoPlayer
import com.seonology.journey.api.model.MediaItem
import com.seonology.journey.api.model.MediaVariant
import com.seonology.journey.api.model.OriginalState
import com.seonology.journey.feature.media.original
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch

/** 화면이 그리는 재생 상태. [id]는 재생하는 동영상이며, 아직 재생하지 않았으면 null이다. */
data class Playback(val id: String? = null, val status: Status = Status.IDLE, val positionMs: Long = 0, val durationMs: Long = 0) {
    enum class Status { IDLE, LOADING, PLAYING, PAUSED, ENDED, FAILED }

    /** 눌렀을 때 멈추는 상태 */
    val active get() = status == Status.PLAYING || status == Status.LOADING
}

/** 재생본을 먼저 쓰고, 없으면 원본을 쓴다. 둘 다 없으면 null이다. */
internal fun MediaItem.playbackSource(): PlaybackSource? = variant(MediaVariant.Kind.PLAYBACK)?.let { PlaybackSource(PlaybackSource.PLAYBACK, it) }
    ?: originalUrl?.takeIf { it.isNotBlank() && original == OriginalState.STORED }?.let { PlaybackSource(PlaybackSource.ORIGINAL, it) }

/** 격자에서 소리 없이 보여 주는 3초짜리 동영상 */
internal fun MediaItem.previewSource(): PlaybackSource? = variant(MediaVariant.Kind.PREVIEW)?.let { PlaybackSource(PlaybackSource.PREVIEW, it) }

private fun MediaItem.variant(kind: MediaVariant.Kind) = variants?.find { it.kind == kind }?.url?.takeIf { it.isNotBlank() }

/**
 * 크게 보기의 재생기. 동영상마다 멈춘 위치를 기억하므로 넘겼다가 돌아오거나 화면을 접고 펼쳐도 이어진다.
 * 주 스레드에서만 쓴다.
 */
@OptIn(UnstableApi::class)
internal class VideoPlayer(
    private val scope: CoroutineScope,
    private val create: () -> ExoPlayer,
    private val destroy: (ExoPlayer) -> Unit,
    /** 재생할 주소. `renew`이면 저장된 주소를 쓰지 않고 새로 받는다. */
    private val source: suspend (item: MediaItem, renew: Boolean) -> PlaybackSource?,
) {
    private val _state = MutableStateFlow(Playback())
    val state: StateFlow<Playback> = _state.asStateFlow()

    private val _player = MutableStateFlow<ExoPlayer?>(null)

    /** 화면에 붙일 재생기. 처음 재생할 때 만든다. */
    val player: StateFlow<ExoPlayer?> = _player.asStateFlow()

    private val positions = mutableMapOf<String, Long>()
    private var item: MediaItem? = null
    private var opening: Job? = null
    private var ticking: Job? = null

    /** 만료된 주소를 새로 받아 다시 시도하는 것은 재생을 시작할 때마다 한 번이다. */
    private var renewed = false

    private val listener = object : Player.Listener {
        override fun onEvents(player: Player, events: Player.Events) = publish()

        override fun onPlayerError(error: PlaybackException) {
            val failed = item ?: return
            if (renewed || error.errorCode !in NETWORK_ERRORS) return fail()
            renewed = true
            open(failed, _state.value.positionMs, renew = true)
        }
    }

    /** [startMs]가 null이면 멈춘 위치에서 이어서 재생한다. */
    fun play(item: MediaItem, startMs: Long? = null) {
        remember()
        renewed = false
        open(item, startMs ?: positions[item.id]?.takeIf { it > 0 } ?: 0, renew = false)
    }

    fun toggle(item: MediaItem) {
        val player = _player.value
        when {
            player == null || _state.value.id != item.id || _state.value.status == Playback.Status.FAILED -> play(item)
            _state.value.status == Playback.Status.ENDED -> play(item, 0)
            player.playWhenReady -> player.pause()
            else -> player.play()
        }
    }

    /** 재생하기 전에 옮기면 그 위치부터 재생한다. */
    fun seek(item: MediaItem, ms: Long) {
        val player = _player.value
        if (player == null || _state.value.id != item.id || opening?.isActive == true) return play(item, ms)
        player.seekTo(ms)
        publish()
    }

    fun pause() {
        _player.value?.pause()
    }

    /** 다른 사진으로 넘어갔다. 위치를 기억하고 멈춘다. */
    fun leave() {
        remember()
        opening?.cancel()
        item = null
        _player.value?.run {
            stop()
            clearMediaItems()
        }
        ticking?.cancel()
        _state.value = Playback()
    }

    /** 그 동영상을 멈춘 위치. 재생한 적이 없으면 0이다. */
    fun positionOf(id: String): Long = if (_state.value.id == id) _state.value.positionMs else positions[id] ?: 0

    fun release() {
        opening?.cancel()
        ticking?.cancel()
        _player.value?.let {
            it.removeListener(listener)
            destroy(it)
        }
        _player.value = null
    }

    private fun open(next: MediaItem, startMs: Long, renew: Boolean) {
        opening?.cancel()
        item = next
        _state.value = Playback(next.id, Playback.Status.LOADING, startMs, next.durationMs?.toLong() ?: 0)
        opening = scope.launch {
            val found = source(next, renew)
            val player = _player.value ?: create().also {
                it.addListener(listener)
                _player.value = it
            }
            if (found == null) return@launch fail()
            player.setMediaItem(found.mediaItem(next.id), startMs)
            player.prepare()
            player.play()
        }
    }

    private fun fail() = _state.update { it.copy(status = Playback.Status.FAILED) }

    private fun remember() {
        val now = _state.value
        val id = now.id ?: return
        positions[id] = if (now.status == Playback.Status.ENDED) 0 else now.positionMs
    }

    private fun publish() {
        val player = _player.value ?: return
        val current = item ?: return
        if (player.currentMediaItem?.mediaId != current.id) return // 주소를 받는 동안 앞 동영상의 상태가 섞이지 않게 한다
        val status = when {
            player.playerError != null -> return
            player.playbackState == Player.STATE_ENDED -> Playback.Status.ENDED
            !player.playWhenReady -> Playback.Status.PAUSED
            player.playbackState == Player.STATE_READY -> Playback.Status.PLAYING
            else -> Playback.Status.LOADING
        }
        val length = player.duration.takeIf { it > 0 } ?: current.durationMs?.toLong() ?: 0
        _state.value = Playback(current.id, status, player.currentPosition.coerceAtLeast(0), length)
        if (status == Playback.Status.PLAYING) tick() else ticking?.cancel()
    }

    private fun tick() {
        if (ticking?.isActive == true) return
        ticking = scope.launch {
            while (true) {
                delay(TICK_MS)
                publish()
            }
        }
    }

    private companion object {
        const val TICK_MS = 250L

        /** 403처럼 서버가 거절했거나 연결이 끊긴 오류. 풀 수 없는 형식은 다시 받아도 재생되지 않는다. */
        val NETWORK_ERRORS = PlaybackException.ERROR_CODE_IO_UNSPECIFIED until PlaybackException.ERROR_CODE_PARSING_CONTAINER_MALFORMED
    }
}
