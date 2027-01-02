package com.seonology.journey.core.media

import com.seonology.journey.api.model.CompletedPart
import com.seonology.journey.api.model.MediaDetail
import com.seonology.journey.api.model.MediaUpload
import com.seonology.journey.api.model.MediaUploadCreateRequest
import com.seonology.journey.api.model.PartSignRequest
import com.seonology.journey.api.model.UploadCompleteRequest
import com.seonology.journey.api.model.UploadTarget
import com.seonology.journey.core.network.PlainClient
import com.seonology.journey.core.network.StorageException
import com.seonology.journey.core.network.UploadApi
import kotlinx.coroutines.async
import kotlinx.coroutines.awaitAll
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.suspendCancellableCoroutine
import kotlinx.coroutines.sync.Semaphore
import kotlinx.coroutines.sync.withPermit
import okhttp3.Call
import okhttp3.Callback
import okhttp3.Dispatcher
import okhttp3.MediaType
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.RequestBody
import okhttp3.Response
import okio.BufferedSink
import okio.source
import retrofit2.HttpException
import java.io.IOException
import java.io.InputStream
import java.util.concurrent.ConcurrentHashMap
import javax.inject.Inject
import javax.inject.Singleton
import kotlin.coroutines.resume
import kotlin.coroutines.resumeWithException

fun interface UploadSource {
    /** [offset]부터 읽는 스트림. 조각마다 따로 연다. */
    fun open(offset: Long): InputStream
}

/** 서버가 완료 요청을 받아들이지 않았다. 다시 시작하면 될 수 있지만, 파일 내용이 형식과 다르면 계속 같은 결과가 나온다. */
class UploadIncompleteException(val code: Int) : Exception("complete_$code")

/** [client]는 서명 주소(R2)로 파일을 보낼 때 쓴다. 로그인 토큰을 붙이지 않는 클라이언트여야 한다. */
@Singleton
class Uploader @Inject constructor(private val api: UploadApi, @PlainClient client: OkHttpClient) {
    /** 기본값은 서버 하나에 5개까지이다. 동영상 조각이 자리를 모두 차지하면 사진이 기다리므로 따로 늘린다. */
    private val client = client.newBuilder().dispatcher(Dispatcher().apply { maxRequestsPerHost = MAX_REQUESTS }).build()

    /** 파일을 보내지 않고 등록만 한다. 재생본보다 먼저 원본의 정보를 알릴 때 쓴다. 같은 [request]로 여러 번 불러도 된다. */
    suspend fun register(request: MediaUploadCreateRequest): MediaUpload = api.create(request)

    /**
     * 파일 하나를 끝까지 올린다. 중간에 끊기면 예외를 던지고, 같은 [request]로 다시 부르면 남은 조각만 보낸다.
     * 서버가 사진의 번호를 정할 때마다 [assigned]를 부른다. 요청한 번호와 다를 수 있다.
     */
    suspend fun upload(
        request: MediaUploadCreateRequest,
        source: UploadSource,
        assigned: suspend (mediaId: String) -> Unit = {},
        onSent: suspend (Long) -> Unit = {},
    ) {
        val upload = api.create(request)
        assigned(upload.existingMediaId ?: upload.mediaId)
        if (upload.existingMediaId != null || upload.status == MediaUpload.Status.DONE) return onSent(request.byteSize)
        if (upload.status == MediaUpload.Status.COMPLETING) {
            // 앞선 완료 요청의 응답을 받지 못했다. 조각은 모두 올라가 있다.
            assigned(complete(upload.id, UploadCompleteRequest()).media.id)
            return onSent(request.byteSize)
        }
        val partSize = upload.partSize
        if (partSize == null) {
            val target = upload.target ?: throw IOException("업로드 주소가 없음")
            put(target, source, 0, request.byteSize) ?: throw StorageException(EXPIRED)
            assigned(complete(upload.id, UploadCompleteRequest()).media.id)
            return onSent(request.byteSize)
        }

        val size = partSize.toLong()
        fun length(number: Int) = minOf(size, request.byteSize - (number - 1) * size)
        val done = ConcurrentHashMap(upload.uploadedParts.associate { it.number to it.etag })
        onSent(done.keys.sumOf(::length))
        while (done.size < upload.partCount) {
            val before = done.size
            val missing = (1..upload.partCount).filterNot(done::containsKey).take(SIGN_AT_ONCE)
            val targets = api.sign(upload.id, PartSignRequest(missing)).parts
            val gate = Semaphore(PARALLEL_PARTS)
            coroutineScope {
                targets.map { part ->
                    async {
                        gate.withPermit {
                            // 주소가 만료된 조각은 비워 두고 다음 차례에 새 주소를 받는다.
                            put(part.target, source, (part.number - 1) * size, length(part.number))?.let { done[part.number] = it }
                            onSent(done.keys.sumOf(::length))
                        }
                    }
                }.awaitAll()
            }
            if (done.size == before) throw StorageException(EXPIRED)
        }
        assigned(complete(upload.id, UploadCompleteRequest(done.toSortedMap().map { CompletedPart(it.key, it.value) })).media.id)
    }

    /** 사람이 취소한 업로드를 서버에서도 지운다. 이미 끝났거나 없는 업로드여도 오류가 아니다. */
    suspend fun abort(id: String) {
        api.abort(id)
    }

    private suspend fun complete(id: String, body: UploadCompleteRequest): MediaDetail = try {
        api.complete(id, body)
    } catch (e: HttpException) {
        if (e.code() in setOf(400, 404, 409)) throw UploadIncompleteException(e.code())
        throw e
    }

    /** ETag를 돌려준다. 주소가 만료됐으면 null이다. */
    private suspend fun put(target: UploadTarget, source: UploadSource, offset: Long, length: Long): String? {
        val request = Request.Builder().url(target.url).put(slice(source, offset, length))
            .apply { target.headers.forEach { (name, value) -> header(name, value) } }.build()
        return client.newCall(request).await().use { response ->
            when {
                response.isSuccessful -> response.header("ETag") ?: throw IOException("ETag가 없음")
                response.code == EXPIRED -> null
                else -> throw StorageException(response.code)
            }
        }
    }

    private fun slice(source: UploadSource, offset: Long, length: Long) = object : RequestBody() {
        override fun contentType(): MediaType? = null // 서명한 헤더에 들어 있다
        override fun contentLength() = length
        override fun writeTo(sink: BufferedSink) {
            source.open(offset).source().use { sink.write(it, length) }
        }
    }

    private companion object {
        const val SIGN_AT_ONCE = 20
        const val PARALLEL_PARTS = 3
        const val MAX_REQUESTS = 16
        const val EXPIRED = 403
    }
}

/** 작업이 취소되면 전송도 바로 멈춘다. */
internal suspend fun Call.await(): Response = suspendCancellableCoroutine { continuation ->
    continuation.invokeOnCancellation { cancel() }
    enqueue(
        object : Callback {
            override fun onFailure(call: Call, e: IOException) = continuation.resumeWithException(e)
            override fun onResponse(call: Call, response: Response) = continuation.resume(response) { _, unused, _ -> unused.close() }
        },
    )
}
