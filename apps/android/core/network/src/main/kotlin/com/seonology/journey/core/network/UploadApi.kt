package com.seonology.journey.core.network

import com.seonology.journey.api.model.MediaDetail
import com.seonology.journey.api.model.MediaUpload
import com.seonology.journey.api.model.MediaUploadCreateRequest
import com.seonology.journey.api.model.PartSignRequest
import com.seonology.journey.api.model.PartSignResult
import com.seonology.journey.api.model.UploadCompleteRequest
import dagger.Module
import dagger.Provides
import dagger.hilt.InstallIn
import dagger.hilt.components.SingletonComponent
import retrofit2.Response
import retrofit2.Retrofit
import retrofit2.http.Body
import retrofit2.http.DELETE
import retrofit2.http.GET
import retrofit2.http.POST
import retrofit2.http.Path
import java.io.IOException
import javax.inject.Singleton

/**
 * 조각으로 나눠 올리는 업로드. 서버는 업로드의 `id`로 중복을 막으므로 Idempotency-Key를 붙이지 않는다.
 *
 * 이 요청은 로그인한 클라이언트로 보낸다. 응답에 든 서명 주소(R2)로 파일을 보낼 때는 [PlainClient]를 쓴다.
 * 3.7.0까지의 서버는 501을 돌려준다.
 */
interface UploadApi {
    /** 같은 `id`로 다시 부르면 진행 중인 업로드와 이미 올라간 조각을 돌려준다. 3일이 지나 취소된 업로드는 새로 연다. 같은 `id`의 내용이 다르면 409이다. */
    @POST("uploads")
    suspend fun create(@Body body: MediaUploadCreateRequest): MediaUpload

    @GET("uploads/{id}")
    suspend fun get(@Path("id") id: String): MediaUpload

    /** 조각마다 1시간 동안 쓸 수 있는 주소. 번호는 한 번에 100개까지 넣는다. */
    @POST("uploads/{id}/parts:sign")
    suspend fun sign(@Path("id") id: String, @Body body: PartSignRequest): PartSignResult

    /** 다른 요청이 완료하는 중이면 409이다. */
    @POST("uploads/{id}/complete")
    suspend fun complete(@Path("id") id: String, @Body body: UploadCompleteRequest): MediaDetail

    /** 업로드를 취소한다. 이미 완료했으면 404이다. */
    @DELETE("uploads/{id}")
    suspend fun abort(@Path("id") id: String): Response<Unit>
}

/** 서명 주소(R2)가 돌려준 오류. 응답의 본문에는 주소와 서명이 들어 있을 수 있으므로 번호만 남긴다. */
class StorageException(val code: Int) : IOException("storage_$code") {
    /** 주소의 유효 시간이 지났다. 새 주소를 받아 같은 조각을 다시 보낸다. */
    val expired: Boolean get() = code == 403

    /** 기다렸다가 같은 요청을 다시 보내면 될 수 있다. */
    val temporary: Boolean get() = code == 408 || code == 429 || code >= 500

    /** 다시 보내도 결과가 같다. 이 파일만 멈추고 다음 파일을 보낸다. */
    val permanent: Boolean get() = !expired && !temporary
}

/** 올릴 수 있는 형식과 확장자. 서버의 `JOURNEY_UPLOAD_MIME_TYPES`에서 PDF를 뺀 목록과 같아야 한다. */
val MEDIA_UPLOAD_TYPES: Map<String, String> = mapOf(
    "image/jpeg" to "jpg", "image/png" to "png", "image/webp" to "webp", "image/heic" to "heic", "image/heif" to "heif", "image/avif" to "avif",
    "video/mp4" to "mp4", "video/webm" to "webm", "video/quicktime" to "mov",
)

@Module
@InstallIn(SingletonComponent::class)
object UploadApiModule {
    @Provides
    @Singleton
    fun uploadApi(retrofit: Retrofit): UploadApi = retrofit.create(UploadApi::class.java)
}
