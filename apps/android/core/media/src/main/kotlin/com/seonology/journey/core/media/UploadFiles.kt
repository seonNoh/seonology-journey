package com.seonology.journey.core.media

import android.content.Context
import android.net.Uri
import android.provider.MediaStore
import androidx.core.net.toFile
import androidx.core.net.toUri
import com.seonology.journey.api.model.Coordinates
import com.seonology.journey.api.model.MediaUploadCreateRequest
import com.seonology.journey.api.model.UploadRole
import com.seonology.journey.core.database.UploadItem
import com.seonology.journey.core.media.auto.MediaFacts
import com.seonology.journey.core.model.Uuid7
import com.seonology.journey.core.network.ApiJson
import java.io.File
import java.io.FileNotFoundException
import java.io.InputStream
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

    /** 동영상 변환이 끝나 원본의 사본이 더 필요하지 않다는 표시 */
    fun released(itemId: String) = File(dir, "$itemId.released")

    fun owns(file: File) = file.canonicalFile.parentFile == dir.canonicalFile

    /** 이 폴더에 있는 사본만 지운다. 갤러리의 원본은 지우지 않는다. */
    fun discard(uri: Uri) {
        if (uri.scheme == "file") uri.toFile().let { if (owns(it)) it.delete() }
    }
}

/** 위치가 든 원본의 주소. 갤러리의 파일을 그냥 열면 위치가 지워지고 SHA-256도 달라진다. */
internal fun originalUri(uri: Uri): Uri = if (uri.authority == MediaStore.AUTHORITY) MediaStore.setRequireOriginal(uri) else uri

/** 등록할 때와 보낼 때 같은 바이트를 읽도록 두 곳에서 함께 쓴다. */
internal fun Context.openOriginal(uri: Uri): InputStream = contentResolver.openInputStream(originalUri(uri)) ?: throw FileNotFoundException(uri.toString())

/** 대기열에 넣을 원본 하나. [facts]는 파일에서 읽은 촬영 정보, [faceScore]는 얼굴 점수이다. */
internal class NewOriginal(
    val uri: Uri,
    val mimeType: String,
    val byteSize: Long,
    val sha256: String,
    val tripId: String?,
    val createdAt: Long,
    val name: String? = null,
    val facts: MediaFacts = MediaFacts(),
    val faceScore: Double? = null,
    val isMotionPhoto: Boolean = false,
)

/**
 * 원본 하나를 대기열 항목으로 만든다. 사진은 설정에 따라 바로 보내고, 동영상은 와이파이와 충전을 기다린다.
 * 원본을 보관하지 않는 동영상은 서버에 정보만 알리므로 기다리지 않는다.
 */
internal fun uploadItem(new: NewOriginal, settings: UploadPreferences = UploadPreferences()): UploadItem {
    val id = Uuid7.next()
    val mediaId = Uuid7.next()
    val video = new.mimeType.startsWith("video/")
    val skipped = video && when (settings.originals) {
        OriginalPolicy.ALL -> false
        OriginalPolicy.PLAYBACK -> true
        // 공유받은 사본은 올린 뒤 지우므로 나중에 즐겨찾기해도 다시 읽을 수 없다.
        OriginalPolicy.FAVORITES -> new.uri.scheme == "content"
    }
    val request = MediaUploadCreateRequest(
        id, mediaId, UploadRole.ORIGINAL, new.mimeType, new.byteSize, new.sha256, tripId = new.tripId,
        originalName = new.name?.take(MAX_NAME), takenAt = new.facts.takenAt?.toString(),
        location = new.facts.location?.let { Coordinates(it.lat, it.lng) },
        widthPx = new.facts.width, heightPx = new.facts.height, durationMs = new.facts.durationMs,
        isMotionPhoto = true.takeIf { new.isMotionPhoto }, cameraMakeModel = new.facts.camera?.take(MAX_NAME),
        originalSkipped = true.takeIf { skipped }, faceScore = new.faceScore,
    )
    return UploadItem(
        id = id, mediaId = mediaId, role = UploadRole.ORIGINAL.value, uri = new.uri.toString(), request = request.json(), byteSize = new.byteSize,
        needsWifi = if (video) !skipped else settings.photosWifiOnly, needsCharging = video && !skipped,
        createdAt = new.createdAt, tripId = new.tripId,
        priority = if (video && !skipped) UploadItem.PRIORITY_VIDEO_ORIGINAL else UploadItem.PRIORITY_NORMAL,
    )
}

/** 이 앱의 폴더에 있는 원본 파일 하나를 대기열 항목으로 만든다. */
internal fun uploadItem(
    tripId: String, file: File, mimeType: String, sha256: String, createdAt: Long, settings: UploadPreferences = UploadPreferences(),
): UploadItem = uploadItem(NewOriginal(file.toUri(), mimeType, file.length(), sha256, tripId, createdAt), settings)

internal fun MediaUploadCreateRequest.json() = ApiJson.encodeToString(MediaUploadCreateRequest.serializer(), this)
internal fun UploadItem.body() = ApiJson.decodeFromString(MediaUploadCreateRequest.serializer(), request)
internal val UploadItem.isOriginal get() = role == UploadRole.ORIGINAL.value

/** 글자 하나가 UTF-8로 4바이트까지 되므로 서버의 길이 제한보다 짧게 자른다. */
private const val MAX_NAME = 120

internal fun sha256Hex(file: File): String = file.inputStream().use(::sha256Hex)

internal fun sha256Hex(input: InputStream): String {
    val digest = MessageDigest.getInstance("SHA-256")
    val buffer = ByteArray(64 * 1024)
    while (true) {
        val read = input.read(buffer)
        if (read < 0) break
        digest.update(buffer, 0, read)
    }
    return digest.digest().joinToString("") { "%02x".format(it) }
}
