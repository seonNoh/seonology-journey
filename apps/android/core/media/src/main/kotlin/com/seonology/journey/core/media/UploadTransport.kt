package com.seonology.journey.core.media

import com.seonology.journey.api.model.MediaConfirmRequest
import com.seonology.journey.api.model.MediaType
import com.seonology.journey.api.model.MediaUploadCreateRequest
import com.seonology.journey.api.model.PosterUploadRequest
import com.seonology.journey.api.model.PresignUploadRequest
import com.seonology.journey.api.poly.PresignUploadResponse
import com.seonology.journey.core.network.JourneyApi
import com.seonology.journey.core.network.PlainClient
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.launch
import kotlinx.coroutines.suspendCancellableCoroutine
import okhttp3.Call
import okhttp3.Callback
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.RequestBody
import okhttp3.Response
import okio.Buffer
import okio.BufferedSink
import okio.source
import java.io.File
import java.io.IOException
import javax.inject.Inject
import kotlin.coroutines.resume
import kotlin.coroutines.resumeWithException

/** 보낼 파일 하나. [poster]는 동영상의 첫 장면을 만들며, 만들지 못하면 null을 돌려준다. */
class UploadJob(
    val tripId: String?,
    val request: MediaUploadCreateRequest,
    val source: UploadSource,
    val poster: suspend () -> File? = { null },
)

/**
 * 파일 하나를 서버에 올리는 방법. 끝까지 올리지 못하면 예외를 던진다.
 *
 * 지금 서버는 `/uploads`에 501을 돌려주므로 [PresignTransport]를 쓴다. 5단계에서 조각 전송으로 바꿀 때는
 * [Uploader]를 부르는 구현을 만들어 [MediaModule]의 연결만 바꾼다. 대기열에 저장한 [UploadJob.request]는 그대로 쓸 수 있다.
 */
fun interface UploadTransport {
    suspend fun send(job: UploadJob, onSent: suspend (Long) -> Unit)
}

/** 다시 보내도 결과가 같은 실패 */
class UploadRejectedException(val reason: String) : Exception(reason)

/** 서명 주소(R2)가 돌려준 오류 */
class StorageException(val code: Int) : IOException("storage_$code")

/** `media:presign`, 서명 주소로 PUT, `media:confirm` 순서로 올린다. */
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
        val upload = (answer as? PresignUploadResponse.Upload)?.upload ?: return onSent(file.byteSize)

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
        api.confirmMedia(
            tripId,
            MediaConfirmRequest(upload.mediaId, upload.objectKey, type, file.sha256Hex, file.mimeType, file.byteSize, posterUpload?.objectKey),
        )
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

    /** 작업이 취소되면 전송도 바로 멈춘다. */
    private suspend fun Call.await(): Response = suspendCancellableCoroutine { continuation ->
        continuation.invokeOnCancellation { cancel() }
        enqueue(
            object : Callback {
                override fun onFailure(call: Call, e: IOException) = continuation.resumeWithException(e)
                override fun onResponse(call: Call, response: Response) = continuation.resume(response) { _, unused, _ -> unused.close() }
            },
        )
    }

    private companion object {
        const val POSTER_MIME = "image/webp"
        const val CHUNK = 64L * 1024
        const val REPORT_MILLIS = 500L
    }
}
