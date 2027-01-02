package com.seonology.journey.core.network

import com.seonology.journey.api.model.AlbumPage
import com.seonology.journey.api.model.BatchResult
import com.seonology.journey.api.model.CleanupPage
import com.seonology.journey.api.model.DownloadCreateRequest
import com.seonology.journey.api.model.DownloadResult
import com.seonology.journey.api.model.MediaBatchRequest
import com.seonology.journey.api.model.MediaClusterPage
import com.seonology.journey.api.model.MediaDatePage
import com.seonology.journey.api.model.MediaDetail
import com.seonology.journey.api.model.ShareLink
import com.seonology.journey.api.model.ShareLinkCreateRequest
import com.seonology.journey.api.model.ShareLinkPage
import com.seonology.journey.api.model.TrackPage
import com.seonology.journey.core.model.Uuid7
import dagger.Module
import dagger.Provides
import dagger.hilt.InstallIn
import dagger.hilt.components.SingletonComponent
import kotlinx.serialization.json.JsonObject
import retrofit2.Response
import retrofit2.Retrofit
import retrofit2.http.Body
import retrofit2.http.DELETE
import retrofit2.http.GET
import retrofit2.http.Header
import retrofit2.http.POST
import retrofit2.http.Path
import retrofit2.http.Query
import javax.inject.Singleton

/**
 * 사진, 앨범, 공유 링크, 이동 경로의 요청 가운데 전송 대기열을 거치지 않는 것.
 *
 * 사진 한 장의 즐겨찾기와 삭제, 앨범의 만들기·수정·삭제는 인터넷이 없어도 저장되도록 `:core:sync`의 `Edits`, `AlbumEdits`를 쓴다.
 * 사진의 목록은 [JourneyApi.listMedia]에, 파일을 올리는 요청은 [UploadApi]에 있다. 3.7.0까지의 서버는 501이나 404를 돌려준다.
 * 콜론이 든 주소는 앞부분이 URL 스킴으로 읽히지 않도록 `./`로 시작한다.
 */
interface MediaApi {
    /** 연결된 거래와 방문, NAS에 복사된 시각, 동영상의 장면이 든 상세 */
    @GET("media/{mediaId}")
    suspend fun media(@Path("mediaId") id: String): MediaDetail

    /** 날짜별 사진 수. 한 번에 전부 온다. 조건은 [JourneyApi.listMedia]와 같다. */
    @GET("media/dates")
    suspend fun mediaDates(
        @Query("tripId") tripId: String? = null,
        @Query("dayId") dayId: String? = null,
        @Query("cardId") cardId: String? = null,
        @Query("mediaType") mediaType: String? = null,
        @Query("scene") scene: String? = null,
        @Query("collapseBursts") collapseBursts: Boolean? = null,
        @Query("favorite") favorite: Boolean? = null,
        @Query("albumId") albumId: String? = null,
        @Query("visitId") visitId: String? = null,
        @Query("from") from: String? = null,
        @Query("to") to: String? = null,
        @Query("deleted") deleted: Boolean? = null,
    ): MediaDatePage

    /**
     * 여러 사진의 휴지통, 복원, 즐겨찾기, 여행·방문 지정, 대표 지정. 한 번에 500장까지 넘긴다.
     * 일부만 처리될 수 있다. `conflicts`의 `conflict_reason`이 `duplicate`이면 옮길 여행에 같은 파일이 있다.
     */
    @POST("./media:batch")
    suspend fun batchMedia(@Body body: MediaBatchRequest, @Header("Idempotency-Key") key: String = Uuid7.next()): BatchResult

    /** 지도의 사진 묶음. [bbox]는 [mapBox]로 만든다. [from]과 [to]는 날짜(`2027-01-05`)이다. */
    @GET("media/map")
    suspend fun mediaMap(
        @Query("bbox") bbox: String,
        @Query("zoom") zoom: Int,
        @Query("trip") trip: String? = null,
        @Query("from") from: String? = null,
        @Query("to") to: String? = null,
    ): MediaClusterPage

    /** 정리할 사진의 묶음. 연속, 중복, 흔들린 사진, 큰 동영상 */
    @GET("media/cleanup")
    suspend fun listCleanup(
        @Query("trip") trip: String? = null,
        @Query("cursor") cursor: String? = null,
        @Query("limit") limit: Int = PAGE_LIMIT,
    ): CleanupPage

    /** 화면은 Room의 앨범을 읽는다. 이 목록은 표지의 주소(`cover_url`)가 만료됐을 때 쓴다. */
    @GET("albums")
    suspend fun listAlbums(
        @Query("trip") trip: String? = null,
        @Query("cursor") cursor: String? = null,
        @Query("limit") limit: Int = PAGE_LIMIT,
    ): AlbumPage

    /** 만든 공유 링크. `url`은 들어 있지 않다. */
    @GET("shares")
    suspend fun listShares(@Query("cursor") cursor: String? = null, @Query("limit") limit: Int = PAGE_LIMIT): ShareLinkPage

    /** `url`은 이 응답에만 한 번 들어 있다. 주소를 아는 사람은 누구나 볼 수 있으므로 저장하거나 로그에 남기지 않는다. */
    @POST("shares")
    suspend fun createShare(@Body body: ShareLinkCreateRequest, @Header("Idempotency-Key") key: String = Uuid7.next()): ShareLink

    /** 공유를 멈춘다. */
    @DELETE("shares/{id}")
    suspend fun revokeShare(@Path("id") id: String, @Header("Idempotency-Key") key: String = Uuid7.next()): Response<Unit>

    /** 이동 경로를 올린다. 다시 보낼 때 같은 내용과 같은 [key]를 쓰도록 `track_batch`에 저장한 본문(`TrackBatchRequest`)을 그대로 넘긴다. */
    @POST("trips/{tripId}/tracks")
    suspend fun uploadTracks(@Path("tripId") tripId: String, @Body body: JsonObject, @Header("Idempotency-Key") key: String): Response<Unit>

    /** 화면은 Room의 이동 경로를 읽는다. */
    @GET("trips/{tripId}/tracks")
    suspend fun listTracks(
        @Path("tripId") tripId: String,
        @Query("cursor") cursor: String? = null,
        @Query("limit") limit: Int = PAGE_LIMIT,
    ): TrackPage

    /** 원본 zip의 주소. 2GB마다 하나이고 로그인 없이 1시간 동안 받을 수 있다. 여행, 앨범, 사진 번호 가운데 하나만 넣는다. */
    @POST("downloads")
    suspend fun createDownload(@Body body: DownloadCreateRequest): DownloadResult
}

/** [MediaApi.mediaMap]의 범위. 서쪽, 남쪽, 동쪽, 북쪽 순서이다. 날짜 변경선을 넘는 화면은 둘로 나눠 부른다. */
fun mapBox(west: Double, south: Double, east: Double, north: Double): String = "$west,$south,$east,$north"

@Module
@InstallIn(SingletonComponent::class)
object MediaApiModule {
    @Provides
    @Singleton
    fun mediaApi(retrofit: Retrofit): MediaApi = retrofit.create(MediaApi::class.java)
}
