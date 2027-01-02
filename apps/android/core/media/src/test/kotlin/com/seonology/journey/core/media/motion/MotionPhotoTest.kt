package com.seonology.journey.core.media.motion

import android.content.Context
import android.net.Uri
import kotlinx.coroutines.runBlocking
import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Rule
import org.junit.Test
import org.junit.rules.TemporaryFolder
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.annotation.Config
import java.io.File
import java.nio.ByteBuffer

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class MotionPhotoTest {
    @get:Rule
    val folder = TemporaryFolder()
    private val context: Context = RuntimeEnvironment.getApplication()

    private fun photo(bytes: ByteArray): Uri = Uri.fromFile(folder.newFile().apply { writeBytes(bytes) })
    private val video: ByteArray = ByteBuffer.allocate(40).putInt(40).put("ftypmp42".toByteArray()).array()

    @Test
    fun `동영상의 시작은 파일의 크기에서 길이를 뺀 위치이다`() {
        assertEquals(MotionClip(700, 300), MotionPhotoXmp.clip(MotionSample.xmp(MotionSample.item("Primary", null), MotionSample.item("MotionPhoto", 300)), 1_000))
        // HDR 사진은 게인맵이 사진과 동영상 사이에 있다.
        assertEquals(MotionClip(700, 300), MotionPhotoXmp.clip(MotionSample.xmp(MotionSample.item("Primary", 0), MotionSample.item("GainMap", 50), MotionSample.item("MotionPhoto", 300)), 1_000))
        assertEquals(MotionClip(680, 300), MotionPhotoXmp.clip(MotionSample.xmp(MotionSample.item("Primary", 0), MotionSample.item("MotionPhoto", 300), MotionSample.item("Other", 20)), 1_000))
    }

    @Test
    fun `값을 하위 요소로 적은 XMP도 읽는다`() {
        val items = arrayOf(
            "<rdf:li rdf:parseType='Resource'><Item:Semantic>Primary</Item:Semantic></rdf:li>",
            "<rdf:li rdf:parseType='Resource'><Item:Semantic>MotionPhoto</Item:Semantic><Item:Length>300</Item:Length></rdf:li>",
        )
        val text = MotionSample.xmp(*items, flag = "").replace("<Container:Directory>", "<Camera:MotionPhoto>1</Camera:MotionPhoto><Container:Directory>")
        assertEquals(MotionClip(700, 300), MotionPhotoXmp.clip(text, 1_000))
    }

    @Test
    fun `모션 포토가 아니거나 길이가 맞지 않으면 null이다`() {
        val items = arrayOf(MotionSample.item("Primary", null), MotionSample.item("MotionPhoto", 300))
        assertNull(MotionPhotoXmp.clip(MotionSample.xmp(*items, flag = ""), 1_000))
        assertNull(MotionPhotoXmp.clip(MotionSample.xmp(*items, flag = """Camera:MotionPhoto="0""""), 1_000))
        assertNull(MotionPhotoXmp.clip(MotionSample.xmp(MotionSample.item("Primary", null)), 1_000))
        assertNull(MotionPhotoXmp.clip(MotionSample.xmp(MotionSample.item("MotionPhoto", null)), 1_000))
        assertNull(MotionPhotoXmp.clip(MotionSample.xmp(*items), 300))
        assertNull(MotionPhotoXmp.clip("<broken", 1_000))
        assertNull(MotionPhotoXmp.clip("<!DOCTYPE x [<!ENTITY a SYSTEM 'file:///etc/hosts'>]>" + MotionSample.xmp(*items), 1_000))
    }

    @Test
    fun `사진 뒤의 동영상만 꺼낸다`() = runBlocking {
        val still = MotionSample.jpeg(MotionSample.xmp(MotionSample.item("Primary", null), MotionSample.item("MotionPhoto", video.size.toLong())))
        val uri = photo(still + video)
        val clip = MotionPhotos(context).find(uri)
        assertEquals(MotionClip(still.size.toLong(), video.size.toLong()), clip)
        val target = File(folder.root, "motion.mp4")
        assertNotNull(clip)
        MotionPhotos(context).copy(uri, clip!!, target)
        assertArrayEquals(video, target.readBytes())
    }

    @Test
    fun `XMP만 남고 동영상이 없으면 null이다`() = runBlocking {
        val still = MotionSample.jpeg(MotionSample.xmp(MotionSample.item("Primary", null), MotionSample.item("MotionPhoto", 40)))
        assertNull(MotionPhotos(context).find(photo(still)))
        assertNull(MotionPhotos(context).find(photo(byteArrayOf(-1, -40, -1, -39))))
    }
}
