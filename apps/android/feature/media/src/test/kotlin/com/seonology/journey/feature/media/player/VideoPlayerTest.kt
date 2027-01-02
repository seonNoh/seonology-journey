package com.seonology.journey.feature.media.player

import android.os.Looper
import com.seonology.journey.api.model.MediaType
import com.seonology.journey.feature.media.photo
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.runBlocking
import mockwebserver3.Dispatcher
import mockwebserver3.MockResponse
import mockwebserver3.MockWebServer
import mockwebserver3.RecordedRequest
import okhttp3.OkHttpClient
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config
import java.util.concurrent.TimeUnit

/** 재생 위치의 기억과 만료된 주소의 처리. 디코더가 없는 환경이라 화면과 소리는 확인하지 않는다. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class VideoPlayerTest {
    private val cache = PlaybackCache(RuntimeEnvironment.getApplication(), OkHttpClient())
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Main.immediate)
    private val clip = photo("v1", type = MediaType.VIDEO).copy(durationMs = 60_000)
    private val other = clip.copy(id = "v2")
    private val asked = mutableListOf<Pair<String, Boolean>>()
    private var source: suspend (Boolean) -> PlaybackSource? = { CompletableDeferred<PlaybackSource?>().await() }
    private val player = VideoPlayer(scope, { cache.player() }, cache::release) { item, renew ->
        asked += item.id to renew
        source(renew)
    }

    @After
    fun close() {
        player.release()
        scope.cancel()
        runBlocking { cache.clearPlaybackCache() }
    }

    private fun waitFor(status: Playback.Status) {
        repeat(500) {
            shadowOf(Looper.getMainLooper()).idleFor(20, TimeUnit.MILLISECONDS) // 재생기의 내부 시계도 함께 흐른다
            if (player.state.value.status == status) return
            Thread.sleep(20)
        }
        assertEquals(status, player.state.value.status)
    }

    @Test
    fun `검색한 장면부터 재생하고 넘겼다가 돌아오면 이어서 재생한다`() {
        player.play(clip, startMs = 12_000)
        assertEquals(Playback("v1", Playback.Status.LOADING, 12_000, 60_000), player.state.value)
        player.leave()
        assertEquals(Playback(), player.state.value)
        assertEquals(12_000, player.positionOf("v1"))
        player.toggle(other)
        assertEquals(0, player.state.value.positionMs)
        player.toggle(clip) // 다른 동영상을 재생하던 중에 바꿔도 위치가 섞이지 않는다
        assertEquals("v1" to 12_000L, player.state.value.id to player.state.value.positionMs)
        player.seek(clip, 30_000)
        assertEquals(30_000, player.positionOf("v1"))
        assertEquals(0, player.positionOf("v2"))
    }

    @Test
    fun `주소를 받지 못하면 실패로 알리고 다시 누르면 새로 시도한다`() {
        source = { null }
        player.play(clip, startMs = 5_000)
        waitFor(Playback.Status.FAILED)
        player.toggle(clip)
        waitFor(Playback.Status.FAILED)
        assertEquals(listOf("v1" to false, "v1" to false), asked)
        assertEquals(5_000, player.positionOf("v1"))
    }

    @Test
    fun `주소가 만료됐으면 한 번만 새로 받아 같은 위치에서 다시 연다`() {
        val server = MockWebServer()
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest) = MockResponse(code = 403)
        }
        server.start()
        source = { renew -> PlaybackSource(PlaybackSource.PLAYBACK, server.url(if (renew) "/new" else "/old").toString()) }
        player.play(clip, startMs = 7_000)
        waitFor(Playback.Status.FAILED)
        assertEquals(listOf("v1" to false, "v1" to true), asked)
        assertEquals(7_000, player.positionOf("v1"))
        assertEquals("/old", server.takeRequest().url.encodedPath)
        server.close()
        player.release()
        assertNull(player.player.value)
    }
}
