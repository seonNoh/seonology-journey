package com.seonology.journey.core.media.auto

import android.media.MediaMetadataRetriever
import androidx.core.net.toUri
import androidx.exifinterface.media.ExifInterface
import com.seonology.journey.core.media.GeoPoint
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.annotation.Config
import org.robolectric.shadows.ShadowMediaMetadataRetriever
import org.robolectric.shadows.util.DataSource
import java.io.File
import java.time.Instant
import java.util.Base64

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class MediaFactsTest {
    private val context = RuntimeEnvironment.getApplication()
    private val inspector = DeviceMediaInspector(context)

    /** 1×1 JPEG */
    private val jpeg = "/9j/4AAQSkZJRgABAQEASABIAAD/2wBDAP//////////////////////////////////////////////////////////////////////////////////////" +
        "wAALCAABAAEBAREA/8QAFAABAAAAAAAAAAAAAAAAAAAAA//EABQQAQAAAAAAAAAAAAAAAAAAAAD/2gAIAQEAAD8AN//Z"

    private fun photo(lat: Double, lng: Double): MediaFacts {
        val file = File(context.cacheDir, "photo.jpg").apply { writeBytes(Base64.getDecoder().decode(jpeg)) }
        ExifInterface(file).apply {
            setLatLong(lat, lng)
            setAttribute(ExifInterface.TAG_MAKE, "Maker")
            setAttribute(ExifInterface.TAG_MODEL, "Model")
            saveAttributes()
        }
        return inspector.read(file.toUri(), "image/jpeg")
    }

    @Test
    fun `사진의 위치와 카메라를 읽고 좌표 0은 위치 없음으로 본다`() {
        val facts = photo(35.5, 139.25)
        assertEquals(GeoPoint(35.5, 139.25), facts.location)
        assertEquals("Maker Model", facts.camera)
        assertNull(photo(0.0, 0.0).location)
    }

    @Test
    fun `동영상은 컨테이너의 위치와 시각을 읽는다`() {
        val uri = "content://media/external_primary/video/media/1".toUri()
        val source = DataSource.toDataSource(context, android.provider.MediaStore.setRequireOriginal(uri))
        mapOf(
            MediaMetadataRetriever.METADATA_KEY_LOCATION to "+35.5000+139.2500/", MediaMetadataRetriever.METADATA_KEY_DATE to "20270504T030000.000Z",
            MediaMetadataRetriever.METADATA_KEY_VIDEO_WIDTH to "1920", MediaMetadataRetriever.METADATA_KEY_VIDEO_HEIGHT to "1080",
            MediaMetadataRetriever.METADATA_KEY_VIDEO_ROTATION to "90", MediaMetadataRetriever.METADATA_KEY_DURATION to "5000",
        ).forEach { (key, value) -> ShadowMediaMetadataRetriever.addMetadata(source, key, value) }
        assertEquals(
            MediaFacts(Instant.parse("2027-05-04T03:00:00Z"), GeoPoint(35.5, 139.25), 1080, 1920, 5000, null), inspector.read(uri, "video/mp4"),
        )
    }

    @Test
    fun `동영상의 위치와 시각 형식을 읽고 쓸 수 없는 값은 버린다`() {
        assertEquals(GeoPoint(-33.5, -70.25), DeviceMediaInspector.videoLocation("-33.5000-070.2500+012.3/"))
        listOf("+00.0000+000.0000/", "+95.0000+139.0000/", "", "없음", null).forEach { assertNull(it, DeviceMediaInspector.videoLocation(it)) }
        assertEquals(Instant.parse("2027-05-04T03:00:00Z"), DeviceMediaInspector.videoDate("20270504T030000Z"))
        listOf("19040101T000000.000Z", "19700101T000000.000Z", "2027", null).forEach { assertNull(it, DeviceMediaInspector.videoDate(it)) }
    }

    @Test
    fun `읽을 수 없는 파일은 빈 값이다`() = assertEquals(MediaFacts(), inspector.read(File(context.cacheDir, "none.jpg").toUri(), "image/jpeg"))
}
