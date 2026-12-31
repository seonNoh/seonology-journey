package com.seonology.journey.core.media

import com.seonology.journey.api.model.CompletedPart
import com.seonology.journey.api.model.MediaDetail
import com.seonology.journey.api.model.MediaUpload
import com.seonology.journey.api.model.MediaUploadCreateRequest
import com.seonology.journey.api.model.PartSignRequest
import com.seonology.journey.api.model.PartSignResult
import com.seonology.journey.api.model.UploadCompleteRequest
import com.seonology.journey.api.model.UploadTarget
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.async
import kotlinx.coroutines.awaitAll
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.sync.Semaphore
import kotlinx.coroutines.sync.withPermit
import kotlinx.coroutines.withContext
import okhttp3.MediaType
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.RequestBody
import okio.BufferedSink
import okio.source
import retrofit2.http.Body
import retrofit2.http.GET
import retrofit2.http.POST
import retrofit2.http.Path
import java.io.IOException
import java.io.InputStream
import java.util.concurrent.ConcurrentHashMap
import javax.inject.Inject

interface UploadApi {
    /** 같은 `id`로 다시 부르면 진행 중인 업로드와 이미 올라간 조각을 돌려준다. */
    @POST("uploads")
    suspend fun create(@Body body: MediaUploadCreateRequest): MediaUpload

    @GET("uploads/{id}")
    suspend fun get(@Path("id") id: String): MediaUpload

    @POST("uploads/{id}/parts:sign")
    suspend fun sign(@Path("id") id: String, @Body body: PartSignRequest): PartSignResult

    @POST("uploads/{id}/complete")
    suspend fun complete(@Path("id") id: String, @Body body: UploadCompleteRequest): MediaDetail
}

fun interface UploadSource {
    /** [offset]부터 읽는 스트림. 조각마다 따로 연다. */
    fun open(offset: Long): InputStream
}

class Uploader @Inject constructor(private val api: UploadApi, private val client: OkHttpClient) {
    /** 파일 하나를 끝까지 올린다. 중간에 끊기면 예외를 던지고, 같은 [request]로 다시 부르면 남은 조각만 보낸다. */
    suspend fun upload(request: MediaUploadCreateRequest, source: UploadSource, onSent: suspend (Long) -> Unit = {}) {
        val upload = api.create(request)
        if (upload.existingMediaId != null || upload.status == MediaUpload.Status.DONE) return onSent(request.byteSize)
        val partSize = upload.partSize
        if (partSize == null) {
            val target = upload.target ?: throw IOException("업로드 주소가 없음")
            put(target, source, 0, request.byteSize) ?: throw IOException("업로드 주소가 만료됨")
            onSent(request.byteSize)
            api.complete(upload.id, UploadCompleteRequest())
            return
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
            if (done.size == before) throw IOException("업로드 주소를 쓸 수 없음")
        }
        api.complete(upload.id, UploadCompleteRequest(done.toSortedMap().map { CompletedPart(it.key, it.value) }))
    }

    /** ETag를 돌려준다. 주소가 만료됐으면 null이다. */
    private suspend fun put(target: UploadTarget, source: UploadSource, offset: Long, length: Long): String? = withContext(Dispatchers.IO) {
        val request = Request.Builder().url(target.url).put(slice(source, offset, length))
            .apply { target.headers.forEach { (name, value) -> header(name, value) } }.build()
        client.newCall(request).execute().use { response ->
            when {
                response.isSuccessful -> response.header("ETag") ?: throw IOException("ETag가 없음")
                response.code == 403 -> null
                else -> throw IOException("R2 응답 ${response.code}")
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
    }
}
