package com.seonology.journey.core.media.convert

import android.content.Context
import android.media.MediaMetadataRetriever
import android.net.Uri
import android.os.Looper
import androidx.media3.common.Metadata
import androidx.media3.container.MdtaMetadataEntry
import androidx.media3.container.Mp4LocationData
import androidx.media3.container.Mp4OrientationData
import androidx.media3.container.Mp4TimestampData
import androidx.media3.container.XmpData
import androidx.media3.transformer.ExportResult
import com.seonology.journey.core.media.VideoConverter
import com.seonology.journey.core.media.convert.TestClip.indexOf
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.async
import kotlinx.coroutines.runBlocking
import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertThrows
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.rules.TemporaryFolder
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config
import org.robolectric.shadows.ShadowMediaMetadataRetriever
import org.robolectric.shadows.util.DataSource
import java.io.File
import java.io.IOException
import java.time.Duration

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class LocationRemovalTest {
    @get:Rule
    val folder = TemporaryFolder()
    private val context: Context = RuntimeEnvironment.getApplication()

    private fun clip(name: String, bytes: ByteArray) = TestClip.file(folder.root, name, bytes)

    /** 코덱을 쓰지 않는 재포장은 JVM에서도 Media3의 실제 코드로 실행된다. */
    private fun remux(source: File, target: File): ExportResult {
        val sdr = VideoTraits("video/avc", hdr = false, width = 32, height = 32, bitrate = 10_000)
        val converter = VideoConverter(context).apply { stallMillis = 180_000 } // 처음에는 클래스를 읽느라 오래 걸린다
        val result = CoroutineScope(Dispatchers.Default).async { converter.playback(Uri.fromFile(source), sdr, target) }
        val limit = System.nanoTime() + 180_000_000_000
        while (!result.isCompleted) {
            check(System.nanoTime() < limit) { "재포장이 끝나지 않음" }
            shadowOf(Looper.getMainLooper()).idleFor(Duration.ofMillis(10)) // Media3의 스레드가 기다리는 시계도 함께 간다
            Thread.sleep(5)
        }
        return runBlocking { result.await() }
    }

    @Test
    fun `위치와 위치가 든 이름표를 모두 뺀다`() {
        val fps = MdtaMetadataEntry(MdtaMetadataEntry.KEY_ANDROID_CAPTURE_FPS, ByteArray(4), MdtaMetadataEntry.TYPE_INDICATOR_FLOAT32)
        fun text(key: String) = MdtaMetadataEntry(key, TestClip.PLACE.toByteArray(), MdtaMetadataEntry.TYPE_INDICATOR_STRING)
        val kept = setOf<Metadata.Entry>(Mp4OrientationData(90), Mp4TimestampData(1, 1), fps)
        val entries = (
            kept + Mp4LocationData(12.3456f, 98.7654f) + text("com.apple.quicktime.location.ISO6709") +
                text("com.apple.quicktime.location.name") + text("com.example.place") + XmpData("exif:GPSLatitude".toByteArray())
            ).toMutableSet()
        LocationFilter.updateMetadataEntries(entries)
        assertEquals(kept, entries)
    }

    @Test
    fun `안드로이드 카메라의 위치를 빼고 영상은 그대로 옮긴다`() {
        val original = TestClip.withInMovie(TestClip.xyz())
        val source = clip("camera.mp4", original)
        val target = File(folder.root, "out.mp4")
        assertTrue(Mp4Location.exists(source))

        val result = remux(source, target)

        assertEquals(ExportResult.CONVERSION_PROCESS_TRANSMUXED, result.videoConversionProcess)
        assertEquals(ExportResult.CONVERSION_PROCESS_TRANSMUXED, result.audioConversionProcess)
        assertEquals(5, result.videoFrameCount)
        assertFalse(Mp4Location.exists(target))
        assertEquals(-1, target.readBytes().indexOf("12.34"))
        assertEquals(-1, target.readBytes().indexOf("\u00a9xyz"))
        assertArrayEquals("원본은 바뀌지 않는다", original, source.readBytes())
    }

    @Test
    fun `iPhone의 위치도 뺀다`() {
        val source = clip("iphone.mov", TestClip.withInMovie(TestClip.apple()))
        val target = File(folder.root, "out.mp4")
        assertTrue(Mp4Location.exists(source))
        remux(source, target)
        assertFalse(Mp4Location.exists(target))
        assertEquals(-1, target.readBytes().indexOf("12.34"))
    }

    @Test
    fun `여러 곳에 적힌 위치를 찾는다`() {
        fun located(vararg extra: ByteArray) = Mp4Location.exists(clip("a.mp4", TestClip.withInMovie(*extra)))
        assertFalse(located())
        assertFalse(located(TestClip.box("udta", TestClip.ints(0))))
        assertTrue(located(TestClip.box("udta", TestClip.box("loci", ByteArray(20)))))
        assertTrue(located(TestClip.box("trak", TestClip.xyz())))
        val table = TestClip.box("stsd", TestClip.ints(0, 1), TestClip.box("gpmd", ByteArray(8)))
        assertTrue(located(TestClip.box("trak", TestClip.box("mdia", TestClip.box("minf", TestClip.box("stbl", table))))))
        val xmp = TestClip.box("uuid", ByteArray(16), "<x exif:GPSLatitude='12,20N'/>".toByteArray())
        assertTrue(Mp4Location.exists(clip("b.mp4", TestClip.plain + xmp)))
    }

    @Test
    fun `구조를 읽지 못하면 위치가 있는 것으로 본다`() {
        val broken = clip("broken.mp4", TestClip.plain.copyOf(TestClip.plain.size - 10))
        assertThrows(IOException::class.java) { Mp4Location.exists(broken) }
        assertFalse(Mp4LocationCheck().isClean(broken))
        assertFalse(Mp4LocationCheck().isClean(clip("text.mp4", "not a video".toByteArray())))
    }

    @Test
    fun `휴대폰이 위치를 읽어 내면 깨끗하지 않다`() {
        val file = clip("a.mp4", TestClip.plain)
        val source = DataSource.toDataSource(file.path)
        ShadowMediaMetadataRetriever.addMetadata(source, MediaMetadataRetriever.METADATA_KEY_DURATION, "1000")
        assertTrue(Mp4LocationCheck().isClean(file))
        ShadowMediaMetadataRetriever.addMetadata(source, MediaMetadataRetriever.METADATA_KEY_LOCATION, TestClip.PLACE)
        assertFalse(Mp4LocationCheck().isClean(file))
    }
}
