package com.seonology.journey.core.media.auto

import android.content.ContentValues
import android.content.Context
import android.net.Uri
import android.provider.MediaStore
import com.seonology.journey.core.media.MediaScanner
import dagger.hilt.android.qualifiers.ApplicationContext
import java.io.File
import java.io.FileNotFoundException
import java.io.IOException
import java.time.Instant
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import java.util.Locale
import javax.inject.Inject

/** 앱 카메라로 찍은 파일을 갤러리의 `Pictures/Journey`에 저장한다. */
class CaptureStore @Inject constructor(@param:ApplicationContext private val context: Context) {
    /** 저장하지 못하면 null이며, 만들다 만 항목은 지운다. */
    fun save(file: File, mimeType: String, extension: String, takenAt: Instant): Uri? {
        val resolver = context.contentResolver
        val volume = MediaStore.VOLUME_EXTERNAL_PRIMARY
        val collection = if (mimeType.startsWith("video/")) MediaStore.Video.Media.getContentUri(volume) else MediaStore.Images.Media.getContentUri(volume)
        val values = ContentValues().apply {
            put(MediaStore.MediaColumns.DISPLAY_NAME, "${name.format(takenAt.atZone(ZoneId.systemDefault()))}.$extension")
            put(MediaStore.MediaColumns.MIME_TYPE, mimeType)
            put(MediaStore.MediaColumns.RELATIVE_PATH, MediaScanner.CAPTURE_FOLDER)
            put(MediaStore.MediaColumns.DATE_TAKEN, takenAt.toEpochMilli())
            put(MediaStore.MediaColumns.IS_PENDING, 1)
        }
        var uri: Uri? = null
        return try {
            uri = resolver.insert(collection, values) ?: return null
            (resolver.openOutputStream(uri) ?: throw FileNotFoundException()).use { out -> file.inputStream().use { it.copyTo(out) } }
            resolver.update(uri, ContentValues().apply { put(MediaStore.MediaColumns.IS_PENDING, 0) }, null, null)
            uri
        } catch (_: IOException) {
            uri?.let(::remove)
            null
        } catch (_: RuntimeException) { // 저장 공간이 없거나 이름이 겹친다
            uri?.let(::remove)
            null
        }
    }

    private fun remove(uri: Uri) {
        try {
            context.contentResolver.delete(uri, null, null)
        } catch (_: RuntimeException) {
            // 저장을 마치지 않은 항목은 7일 뒤에 시스템이 지운다
        }
    }

    private companion object {
        val name: DateTimeFormatter = DateTimeFormatter.ofPattern("'JOURNEY_'yyyyMMdd_HHmmss_SSS", Locale.ROOT)
    }
}
