package com.seonology.journey.core.media

import com.seonology.journey.api.model.MediaConfirmRequest
import com.seonology.journey.api.model.MediaType
import com.seonology.journey.api.model.MediaUploadCreateRequest
import com.seonology.journey.api.model.PosterUploadRequest
import com.seonology.journey.api.model.PresignUploadRequest
import com.seonology.journey.api.model.UploadRole
import com.seonology.journey.api.poly.PresignUploadResponse
import com.seonology.journey.core.network.JourneyApi
import com.seonology.journey.core.network.MEDIA_UPLOAD_TYPES
import com.seonology.journey.core.network.PlainClient
import com.seonology.journey.core.network.StorageException
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.launch
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.RequestBody
import okio.Buffer
import okio.BufferedSink
import okio.source
import retrofit2.HttpException
import java.io.File
import java.io.IOException
import javax.inject.Inject

/**
 * 보낼 파일 하나. [poster]는 동영상의 첫 장면을 만들며, 만들지 못하면 null을 돌려준다.
 * [original]은 재생본처럼 원본에 딸린 파일을 보내기 전에 먼저 등록할 원본의 요청이다.
 * 서버가 사진의 번호를 정하면 [assigned]를 부른다.
 */
class UploadJob(
    val tripId: String?,
    val request: MediaUploadCreateRequest,
    val source: UploadSource,
    val original: MediaUploadCreateRequest? = null,
    val assigned: suspend (AssignedMedia) -> Unit = {},
    val poster: suspend () -> File? = { null },
)

/** 서버가 정한 사진의 번호. [originalStored]이면 원본이 이미 서버에 있어 보낼 필요가 없다. */
data class AssignedMedia(val mediaId: String, val originalStored: Boolean = false)

/** 파일 하나를 서버에 올리는 방법. 끝까지 올리지 못하면 예외를 던진다. */
fun interface UploadTransport {
    suspend fun send(job: UploadJob, onSent: suspend (Long) -> Unit)
}

/** 다시 보내도 결과가 같은 실패 */
class UploadRejectedException(val reason: String) : Exception(reason)

/** 서버가 조각 전송을 지원하지 않고 이전 방식으로도 보낼 수 없는 파일이다. 서버를 다시 올릴 때까지 대기열에 둔다. */
class UploadUnavailableException : Exception("http_501")

/** 서버가 받는 최대 크기 */
internal object UploadLimits {
    const val PHOTO_BYTES = 200L * 1024 * 1024
    const val VIDEO_BYTES = 4L * 1024 * 1024 * 1024

    /** 올릴 수 없는 파일이면 그 이유 */
    fun problem(mimeType: String, byteSize: Long): String? = when {
        mimeType !in MEDIA_UPLOAD_TYPES -> "unsupported_type"
        byteSize <= 0 -> "file_empty"
        byteSize > (if (mimeType.startsWith("video/")) VIDEO_BYTES else PHOTO_BYTES) -> "too_large"
        else -> null
    }
}

/**
 * `/uploads`로 나눠 올린다. 동영상의 재생본은 원본의 정보를 먼저 등록한 뒤에 보낸다.
 * 서버가 3.7.0으로 돌아가 501을 주면 [PresignTransport]가 받을 수 있는 원본만 그 방식으로 보낸다.
 */
class MediaTransport @Inject constructor(private val uploader: Uploader, private val presign: PresignTransport) : UploadTransport {
    override suspend fun send(job: UploadJob, onSent: suspend (Long) -> Unit) {
        UploadLimits.problem(job.request.mimeType, job.request.byteSize)?.let { throw UploadRejectedException(it) }
        try {
            var request = job.request
            job.original?.let { original ->
                // 등록한 지 3일이 지나면 서버가 지우므로 보낼 때마다 다시 등록한다.
                val answer = uploader.register(original)
                val mediaId = answer.existingMediaId ?: answer.mediaId
                job.assigned(AssignedMedia(mediaId, originalStored = answer.existingMediaId != null))
                request = request.copy(mediaId = mediaId)
            }
            uploader.upload(request, job.source, { job.assigned(AssignedMedia(it)) }, onSent)
        } catch (e: HttpException) {
            if (e.code() != 501) throw e
            if (!PresignTransport.accepts(job.request)) throw UploadUnavailableException()
            presign.send(job, onSent)
        }
    }
}

/** 3.7.0까지의 방식. `media:presign`, 서명 주소로 PUT, `media:confirm` 순서로 올린다. */
class PresignTransport @Inject constructor(
    private val api: JourneyApi,
    @param:PlainClient private val client: OkHttpClient,
) : UploadTransport {
    override suspend fun send(job: UploadJob, onSent: suspend (Long) -> Unit) {
        val tripId = job.tripId ?: throw UploadRejectedException("no_trip")
        val file = job.request
        val type = if (file.mimeType.startsWith("video/")) MediaType.VIDEO else MediaType.PHOTO
        val poster = if (type == MediaType.VIDEO) job.poster() else null
        val answer = api.presignMedia(
            tripId,
            PresignUploadRequest(
                type, file.sha256Hex, file.mimeType, file.byteSize,
                poster = poster?.let { PosterUploadRequest(PosterUploadRequest.MimeType.IMAGE_SLASH_WEBP, it.length()) },
            ),
        )
        // 같은 여행에 이미 있는 사진이면 서버가 그 사진을 돌려준다.
        val upload = when (answer) {
            is PresignUploadResponse.Upload -> answer.upload
            is PresignUploadResponse.Existing -> {
                job.assigned(AssignedMedia(answer.media.id))
                return onSent(file.byteSize)
            }
        }

        val posterUpload = upload.posterUpload?.takeIf { poster != null }
        if (poster != null && posterUpload != null) {
            put(posterUpload.uploadUrl, posterUpload.headers, POSTER_MIME, poster.length(), { poster.inputStream().apply { skip(it) } })
        }
        coroutineScope {
            val sent = MutableStateFlow(0L)
            val reporter = launch {
                sent.collect {
                    onSent(it)
                    delay(REPORT_MILLIS) // 그사이의 값은 건너뛰고 마지막 값만 받는다
                }
            }
            try {
                put(upload.uploadUrl, upload.headers, file.mimeType, file.byteSize, job.source) { sent.value = it }
            } finally {
                reporter.cancel()
            }
        }
        val saved = api.confirmMedia(
            tripId,
            MediaConfirmRequest(upload.mediaId, upload.objectKey, type, file.sha256Hex, file.mimeType, file.byteSize, posterUpload?.objectKey),
        )
        job.assigned(AssignedMedia(saved.id))
        onSent(file.byteSize)
    }

    private suspend fun put(
        url: String,
        headers: Map<String, String>,
        mime: String,
        length: Long,
        source: UploadSource,
        onSent: (Long) -> Unit = {},
    ) {
        val body = object : RequestBody() {
            override fun contentType() = mime.toMediaType()
            override fun contentLength() = length
            override fun writeTo(sink: BufferedSink) {
                source.open(0).source().use { input ->
                    val buffer = Buffer()
                    var sent = 0L
                    while (sent < length) {
                        val read = input.read(buffer, minOf(CHUNK, length - sent))
                        if (read < 0) throw IOException("file_truncated")
                        sink.write(buffer, read)
                        sent += read
                        onSent(sent)
                    }
                }
            }
        }
        val request = Request.Builder().url(url).put(body).apply { headers.forEach { (name, value) -> header(name, value) } }.build()
        client.newCall(request).await().use { if (!it.isSuccessful) throw StorageException(it.code) }
    }

    companion object {
        private const val POSTER_MIME = "image/webp"
        private const val CHUNK = 64L * 1024
        private const val REPORT_MILLIS = 500L

        /** 3.7.0의 `JOURNEY_UPLOAD_MIME_TYPES`와 `JOURNEY_MAX_UPLOAD_BYTES`의 기본값 */
        private val types = setOf("image/jpeg", "image/png", "video/mp4", "video/webm", "video/quicktime")
        private const val MAX_BYTES = 50L * 1024 * 1024

        fun accepts(request: MediaUploadCreateRequest) = request.role == UploadRole.ORIGINAL && request.originalSkipped != true &&
            request.tripId != null && request.mimeType in types && request.byteSize <= MAX_BYTES
    }
}
