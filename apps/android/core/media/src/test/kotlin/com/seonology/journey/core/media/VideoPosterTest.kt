package com.seonology.journey.core.media

import android.content.Context
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.graphics.Color
import android.media.MediaMetadataRetriever
import android.net.Uri
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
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
import org.robolectric.shadows.ShadowMediaMetadataRetriever
import org.robolectric.shadows.util.DataSource

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class VideoPosterTest {
    @get:Rule
    val folder = TemporaryFolder()
    private val context: Context = RuntimeEnvironment.getApplication()

    private fun pick(durationMs: Long, vararg light: Pair<Long, Double>): Pair<Long?, List<Long>> {
        val frames = light.toMap()
        val discarded = mutableListOf<Long>()
        return PosterFrames.pick(durationMs, { frames.getValue(it) }, { discarded += it }) { time -> time.takeIf(frames::containsKey) } to discarded
    }

    @Test
    fun `1초 지점을 쓰고 검은 화면이면 다음 장면을 쓴다`() {
        assertEquals(1_000L to emptyList<Long>(), pick(60_000, 1_000L to 120.0, 2_000L to 200.0))
        assertEquals(3_000L to listOf(1_000L, 2_000L), pick(60_000, 1_000L to 0.0, 2_000L to 5.0, 3_000L to 90.0, 5_000L to 200.0))
    }

    @Test
    fun `모두 어두우면 가장 밝은 장면을 쓴다`() {
        assertEquals(2_000L, pick(60_000, 1_000L to 3.0, 2_000L to 9.0, 3_000L to 1.0, 5_000L to 0.0, 8_000L to 2.0).first)
        assertNull(pick(60_000).first)
    }

    @Test
    fun `동영상의 길이를 넘는 시각은 보지 않는다`() {
        assertEquals(listOf(1_000L, 2_000L), PosterFrames.times(2_500))
        assertEquals(listOf(400L, 0L), PosterFrames.times(800))
        assertEquals(listOf(0L), PosterFrames.times(0))
    }

    @Test
    fun `긴 변 2048px의 JPEG를 만든다`() {
        val video = Uri.fromFile(folder.newFile("a.mp4"))
        val source = DataSource.toDataSource(context, video)
        fun frame(color: Int) = Bitmap.createBitmap(3840, 2160, Bitmap.Config.ARGB_8888).apply { eraseColor(color) }
        ShadowMediaMetadataRetriever.addMetadata(source, MediaMetadataRetriever.METADATA_KEY_DURATION, "10000")
        ShadowMediaMetadataRetriever.addFrame(source, 1_000_000, frame(Color.BLACK))
        ShadowMediaMetadataRetriever.addFrame(source, 2_000_000, frame(Color.RED))
        val target = folder.newFile("poster.jpg")

        assertTrue(VideoPoster(context).jpeg(video, target))

        assertEquals(listOf(0xff, 0xd8), target.readBytes().take(2).map { it.toInt() and 0xff })
        val made = BitmapFactory.decodeFile(target.path)
        assertEquals(2048 to 1152, made.width to made.height)
        assertTrue(Color.red(made.getPixel(100, 100)) > 200)
    }

    @Test
    fun `장면을 읽지 못하면 만들지 않는다`() {
        assertFalse(VideoPoster(context).jpeg(Uri.fromFile(folder.newFile("empty.mp4")), folder.newFile("poster.jpg")))
    }
}
