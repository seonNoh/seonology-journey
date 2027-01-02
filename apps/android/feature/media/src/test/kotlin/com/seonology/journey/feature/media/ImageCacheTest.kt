package com.seonology.journey.feature.media

import android.graphics.Bitmap
import coil3.ImageLoader
import coil3.decode.DataSource
import coil3.disk.DiskCache
import coil3.disk.directory
import coil3.network.okhttp.OkHttpNetworkFetcherFactory
import coil3.request.ErrorResult
import coil3.request.SuccessResult
import com.seonology.journey.api.model.MediaItem
import com.seonology.journey.api.model.MediaType
import com.seonology.journey.api.model.MediaVariant
import kotlinx.coroutines.runBlocking
import mockwebserver3.MockResponse
import mockwebserver3.MockWebServer
import okhttp3.OkHttpClient
import okio.Buffer
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.rules.TemporaryFolder
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode

/** 서명 주소가 바뀌거나 만료돼도, 인터넷이 없어도 전에 받은 썸네일이 보이는지 확인한다. */
@RunWith(RobolectricTestRunner::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@Config(sdk = [36])
class ImageCacheTest {
    @get:Rule
    val folder = TemporaryFolder()

    private val context = RuntimeEnvironment.getApplication()

    private fun keys(item: MediaItem, large: Boolean) = imageRequest(context, item, large)?.let { it.memoryCacheKey to it.diskCacheKey }

    /** 앱의 `newImageLoader`와 같은 방식. 새로 만들면 메모리 캐시는 비어 있고 디스크 캐시만 남는다. */
    private fun loader() = ImageLoader.Builder(context).components { add(OkHttpNetworkFetcherFactory(callFactory = { OkHttpClient() })) }
        .diskCache { DiskCache.Builder().directory(folder.root.resolve("images")).maxSizeBytes(10_000_000).build() }.build()

    @Test
    fun `캐시 키는 사진 번호와 종류이고 주소가 바뀌어도 같다`() {
        val morning = photo("m1").copy(thumbSmUrl = signed("sm", "20270101T000000Z", 21_600), thumbLgUrl = signed("lg", "20270101T000000Z", 21_600))
        val evening = morning.copy(thumbSmUrl = signed("sm", "20270101T060000Z", 21_600), thumbLgUrl = signed("lg", "20270101T060000Z", 21_600))
        assertEquals("m1:sm" to "m1:sm", keys(morning, large = false))
        assertEquals("m1:lg" to "m1:lg", keys(morning, large = true))
        for (large in listOf(false, true)) {
            assertEquals(keys(morning, large), keys(evening, large))
            assertTrue(imageRequest(context, morning, large)!!.data != imageRequest(context, evening, large)!!.data)
        }
    }

    @Test
    fun `동영상은 원본 대신 첫 장면을 그림으로 쓴다`() {
        val video = photo("v1", type = MediaType.VIDEO).copy(originalUrl = signed("o"))
        assertNull(keys(video, large = true))
        val posted = video.copy(variants = listOf(variant(MediaVariant.Kind.POSTER, signed("p"))))
        assertEquals("v1:poster", keys(posted, large = false)?.second)
        assertEquals("v1:lg", keys(posted.copy(thumbLgUrl = signed("lg")), large = true)?.second)
        assertEquals("p1:original", keys(photo("p1").copy(originalUrl = signed("o")), large = true)?.second)
    }

    @Test
    fun `인터넷이 없고 주소가 만료돼도 받아 둔 썸네일을 보여 준다`() = runBlocking {
        val png = Buffer().apply { Bitmap.createBitmap(4, 4, Bitmap.Config.ARGB_8888).compress(Bitmap.CompressFormat.PNG, 100, outputStream()) }
        val server = MockWebServer()
        server.start()
        server.enqueue(MockResponse.Builder().code(200).setHeader("Content-Type", "image/png").body(png).build())
        val item = photo("m1").copy(thumbSmUrl = server.url("/sm?X-Amz-Date=20270101T000000Z").toString())
        val online = loader()
        assertEquals(DataSource.NETWORK, (online.execute(imageRequest(context, item, large = false)!!) as SuccessResult).dataSource)
        online.shutdown()
        online.diskCache!!.shutdown()

        val expired = item.copy(thumbSmUrl = server.url("/sm?X-Amz-Date=20270101T060000Z").toString())
        server.close()
        val offline = loader()
        assertEquals(DataSource.DISK, (offline.execute(imageRequest(context, expired, large = false)!!) as SuccessResult).dataSource)
        assertTrue(offline.execute(imageRequest(context, expired.copy(id = "m2"), large = false)!!) is ErrorResult) // 받은 적이 없는 사진
        offline.shutdown()
    }
}
