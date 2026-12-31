package com.seonology.journey.core.media

import android.content.Context
import android.net.Uri
import androidx.core.net.toFile
import androidx.core.net.toUri
import com.seonology.journey.api.model.MediaUploadCreateRequest
import com.seonology.journey.api.model.UploadRole
import com.seonology.journey.core.database.UploadItem
import com.seonology.journey.core.model.Uuid7
import com.seonology.journey.core.network.ApiJson
import java.io.File
import java.security.MessageDigest

/** 촬영하거나 공유받은 파일을 전송할 때까지 두는 폴더. 1.15.1과 위치가 같아 옛 대기 파일을 옮기지 않고 쓴다. */
internal class UploadFiles(context: Context) {
    val dir = File(context.filesDir, "uploads")

    fun create(extension: String): File {
        dir.mkdirs()
        return File(dir, "${Uuid7.next()}.$extension")
    }

    /** 다시 시도할 때도 같은 파일을 쓰도록 항목 번호로 이름을 정한다. */
    fun poster(itemId: String) = File(dir, "$itemId.poster.webp")

    fun owns(file: File) = file.canonicalFile.parentFile == dir.canonicalFile

    /** 이 폴더에 있는 사본만 지운다. 갤러리의 원본은 지우지 않는다. */
    fun discard(uri: Uri) {
        if (uri.scheme == "file") uri.toFile().let { if (owns(it)) it.delete() }
    }
}

/** 서버가 받는 형식과 확장자 */
internal val UPLOAD_TYPES = mapOf(
    "image/jpeg" to "jpg", "image/png" to "png", "video/mp4" to "mp4", "video/webm" to "webm", "video/quicktime" to "mov",
)

/** 이 앱의 폴더에 있는 원본 파일 하나를 대기열 항목으로 만든다. */
internal fun uploadItem(tripId: String, file: File, mimeType: String, sha256: String, createdAt: Long): UploadItem {
    val id = Uuid7.next()
    val mediaId = Uuid7.next()
    val request = MediaUploadCreateRequest(id, mediaId, UploadRole.ORIGINAL, mimeType, file.length(), sha256, tripId = tripId)
    return UploadItem(
        id = id, mediaId = mediaId, role = UploadRole.ORIGINAL.value, uri = file.toUri().toString(),
        request = ApiJson.encodeToString(MediaUploadCreateRequest.serializer(), request),
        byteSize = file.length(), needsWifi = false, needsCharging = false, createdAt = createdAt, tripId = tripId,
    )
}

internal fun sha256Hex(file: File): String {
    val digest = MessageDigest.getInstance("SHA-256")
    file.inputStream().use { input ->
        val buffer = ByteArray(64 * 1024)
        while (true) {
            val read = input.read(buffer)
            if (read < 0) break
            digest.update(buffer, 0, read)
        }
    }
    return digest.digest().joinToString("") { "%02x".format(it) }
}
