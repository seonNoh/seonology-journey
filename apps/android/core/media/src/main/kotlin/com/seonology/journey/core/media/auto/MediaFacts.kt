package com.seonology.journey.core.media.auto

import android.content.Context
import android.media.MediaMetadataRetriever
import android.net.Uri
import androidx.exifinterface.media.ExifInterface
import com.seonology.journey.core.media.GeoPoint
import com.seonology.journey.core.media.openOriginal
import com.seonology.journey.core.media.originalUri
import dagger.hilt.android.qualifiers.ApplicationContext
import java.io.IOException
import java.time.Instant
import java.time.ZoneOffset
import java.time.format.DateTimeFormatter
import java.time.format.DateTimeParseException
import javax.inject.Inject

/** 파일에서 읽은 촬영 정보. 읽지 못한 값은 null이다. */
data class MediaFacts(
    val takenAt: Instant? = null,
    val location: GeoPoint? = null,
    val width: Int? = null,
    val height: Int? = null,
    val durationMs: Int? = null,
    val camera: String? = null,
) {
    /** 데이터 클래스의 기본 문자열에는 좌표가 들어 있다. */
    override fun toString() = "MediaFacts($takenAt)"
}

fun interface MediaInspector {
    fun read(uri: Uri, mimeType: String): MediaFacts
}

/** 사진은 EXIF, 동영상은 컨테이너의 정보를 읽는다. `ExifInterface`는 동영상의 위치를 읽지 못한다. */
class DeviceMediaInspector @Inject constructor(@param:ApplicationContext private val context: Context) : MediaInspector {
    override fun read(uri: Uri, mimeType: String): MediaFacts = try {
        if (mimeType.startsWith("video/")) video(uri) else photo(uri)
    } catch (_: IOException) {
        MediaFacts()
    } catch (_: RuntimeException) { // 손상된 파일, 거둔 권한
        MediaFacts()
    }

    private fun photo(uri: Uri): MediaFacts = context.openOriginal(uri).use { stream ->
        val exif = ExifInterface(stream)
        val turned = exif.rotationDegrees % 180 != 0
        val width = exif.getAttributeInt(ExifInterface.TAG_IMAGE_WIDTH, 0).takeIf { it > 0 }
        val height = exif.getAttributeInt(ExifInterface.TAG_IMAGE_LENGTH, 0).takeIf { it > 0 }
        MediaFacts(
            location = exif.latLong?.let { validLocation(it[0], it[1]) },
            width = if (turned) height else width, height = if (turned) width else height,
            camera = listOfNotNull(exif.getAttribute(ExifInterface.TAG_MAKE), exif.getAttribute(ExifInterface.TAG_MODEL))
                .joinToString(" ") { it.trim { c -> c.isWhitespace() || c == '\u0000' } }.trim().ifEmpty { null },
        )
    }

    private fun video(uri: Uri): MediaFacts {
        val retriever = MediaMetadataRetriever()
        return try {
            retriever.setDataSource(context, originalUri(uri))
            fun text(key: Int) = retriever.extractMetadata(key)
            fun number(key: Int) = text(key)?.toIntOrNull()?.takeIf { it > 0 }
            val turned = (number(MediaMetadataRetriever.METADATA_KEY_VIDEO_ROTATION) ?: 0) % 180 != 0
            val width = number(MediaMetadataRetriever.METADATA_KEY_VIDEO_WIDTH)
            val height = number(MediaMetadataRetriever.METADATA_KEY_VIDEO_HEIGHT)
            MediaFacts(
                takenAt = videoDate(text(MediaMetadataRetriever.METADATA_KEY_DATE)),
                location = videoLocation(text(MediaMetadataRetriever.METADATA_KEY_LOCATION)),
                width = if (turned) height else width, height = if (turned) width else height,
                durationMs = number(MediaMetadataRetriever.METADATA_KEY_DURATION),
            )
        } finally {
            retriever.release()
        }
    }

    internal companion object {
        private val videoTime = DateTimeFormatter.ofPattern("yyyyMMdd'T'HHmmss[.SSS]X").withZone(ZoneOffset.UTC)
        private val iso6709 = Regex("""([+-]\d{1,2}(?:\.\d+)?)([+-]\d{1,3}(?:\.\d+)?).*""")

        /** 시각을 모르는 카메라는 1904년이나 1970년을 적는다. */
        private val oldest = Instant.parse("1990-01-01T00:00:00Z")

        /** 위치를 얻지 못한 카메라는 (0, 0)을 적는다. */
        fun validLocation(lat: Double, lng: Double): GeoPoint? =
            if (lat in -90.0..90.0 && lng in -180.0..180.0 && (lat != 0.0 || lng != 0.0)) GeoPoint(lat, lng) else null

        /** `+35.0000+139.0000/` 형식 */
        fun videoLocation(text: String?): GeoPoint? = text?.let(iso6709::matchEntire)?.destructured?.let { (lat, lng) ->
            validLocation(lat.toDouble(), lng.toDouble())
        }

        /** `20270504T030000.000Z` 형식 */
        fun videoDate(text: String?): Instant? = try {
            text?.let { videoTime.parse(it, Instant::from) }?.takeIf { it >= oldest }
        } catch (_: DateTimeParseException) {
            null
        }
    }
}
