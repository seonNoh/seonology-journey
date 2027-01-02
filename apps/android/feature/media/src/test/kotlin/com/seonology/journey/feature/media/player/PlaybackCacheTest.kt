package com.seonology.journey.feature.media.player

import android.net.Uri
import androidx.media3.datasource.DataSpec
import com.seonology.journey.api.model.MediaType
import com.seonology.journey.api.model.MediaVariant
import com.seonology.journey.api.model.OriginalState
import com.seonology.journey.feature.media.photo
import com.seonology.journey.feature.media.signed
import com.seonology.journey.feature.media.variant
import kotlinx.coroutines.runBlocking
import mockwebserver3.MockResponse
import mockwebserver3.MockWebServer
import okhttp3.OkHttpClient
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertThrows
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.annotation.Config
import java.io.File
import java.io.IOException

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class PlaybackCacheTest {
    private val context = RuntimeEnvironment.getApplication()
    private val cache = PlaybackCache(context, OkHttpClient())
    private val dir = File(context.cacheDir, "playback")
    private val body = "동영상 내용".repeat(1_000)

    @After
    fun clear() = runBlocking { cache.clearPlaybackCache() }

    /** 재생기가 읽는 것과 같은 요청 */
    private fun read(source: PlaybackSource, id: String): String {
        val item = source.mediaItem(id).localConfiguration!!
        val data = cache.dataSources().createDataSource()
        try {
            data.open(DataSpec.Builder().setUri(item.uri).setKey(item.customCacheKey).build())
            val out = java.io.ByteArrayOutputStream()
            val buffer = ByteArray(8_192)
            while (true) out.write(buffer, 0, data.read(buffer, 0, buffer.size).takeIf { it >= 0 } ?: break)
            return out.toString()
        } finally {
            data.close()
        }
    }

    @Test
    fun `재생본의 키는 사진 번호와 playback이고 주소가 바뀌어도 같다`() {
        val video = photo("v1", type = MediaType.VIDEO).copy(originalUrl = signed("o"))
        fun playback(url: String) = video.copy(variants = listOf(variant(MediaVariant.Kind.PREVIEW, signed("s")), variant(MediaVariant.Kind.PLAYBACK, url)))
        val morning = playback(signed("p")).playbackSource()!!
        val evening = playback(signed("p", "20270101T060000Z")).playbackSource()!!
        assertEquals("v1:playback", morning.mediaItem("v1").localConfiguration?.customCacheKey)
        assertEquals("v1:playback", evening.mediaItem("v1").localConfiguration?.customCacheKey)
        assertEquals(Uri.parse(evening.url), evening.mediaItem("v1").localConfiguration?.uri)
        assertEquals("v1:preview", playback("").previewSource()?.mediaItem("v1")?.localConfiguration?.customCacheKey)
        // 재생본이 없으면 원본을 쓰되, 나중에 생길 재생본과 섞이지 않게 키를 나눈다
        assertEquals("v1:original", playback("").playbackSource()?.mediaItem("v1")?.localConfiguration?.customCacheKey)
        assertEquals("v1:original", video.playbackSource()?.mediaItem("v1")?.localConfiguration?.customCacheKey) // 상태가 없으면 저장된 것으로 본다
        assertNull(video.copy(originalState = OriginalState.PENDING).playbackSource())
        assertNull(video.copy(originalState = OriginalState.SKIPPED).playbackSource())
    }

    @Test
    fun `받은 동영상은 주소가 만료되고 인터넷이 없어도 읽고 로그아웃하면 지운다`() {
        assertEquals(1L shl 30, PlaybackCache.MAX_BYTES)
        val server = MockWebServer()
        server.start()
        server.enqueue(MockResponse(body = body))
        assertEquals(body, read(PlaybackSource(PlaybackSource.PLAYBACK, server.url("/p?X-Amz-Date=1").toString()), "v1"))
        assertEquals(setOf("v1:playback"), cache.cache().keys)
        val expired = PlaybackSource(PlaybackSource.PLAYBACK, server.url("/p?X-Amz-Date=2").toString())
        assertNull(server.takeRequest().headers["Authorization"])
        server.close()
        assertEquals(body, read(expired, "v1"))

        val before = cache.cache()
        runBlocking { cache.clearPlaybackCache() }
        assertFalse(dir.exists())
        assertThrows(IOException::class.java) { read(expired, "v1") }
        // 다시 로그인하면 빈 캐시로 시작한다
        assertTrue(cache.cache() !== before)
        assertEquals(emptySet<String>(), cache.cache().keys)
        runBlocking { repeat(2) { cache.clearPlaybackCache() } }
    }

    @Test
    fun `격자에서는 모두 보이는 첫 동영상만 미리 본다`() {
        val clip = photo("v1", type = MediaType.VIDEO).copy(variants = listOf(variant(MediaVariant.Kind.PREVIEW, "https://x/1")))
        val tiles = listOf(
            VisibleTile(clip.copy(id = "cut"), -10, 90), VisibleTile(photo("p"), 100, 200), VisibleTile(photo("v0", type = MediaType.VIDEO), 100, 200),
            VisibleTile(clip, 200, 300), VisibleTile(clip.copy(id = "v2"), 200, 300),
        )
        assertEquals("v1", previewTarget(tiles, 0, 300)?.id)
        assertNull(previewTarget(tiles, 0, 299))
    }
}
