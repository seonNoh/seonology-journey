package com.seonology.journey.core.network

import com.seonology.journey.api.model.CalendarAuthorization
import com.seonology.journey.api.model.CalendarConnection
import com.seonology.journey.api.model.CalendarListEntryPage
import com.seonology.journey.api.model.CalendarPatchRequest
import com.seonology.journey.api.model.ChecklistPage
import com.seonology.journey.api.model.ExpensePage
import com.seonology.journey.api.model.FailedJobPage
import com.seonology.journey.api.model.HereContext
import com.seonology.journey.api.model.LodgingCandidatePage
import com.seonology.journey.api.model.Me
import com.seonology.journey.api.model.MediaConfirmRequest
import com.seonology.journey.api.model.MediaItem
import com.seonology.journey.api.model.MediaItemPage
import com.seonology.journey.api.model.PlacePage
import com.seonology.journey.api.model.PlanCardPage
import com.seonology.journey.api.model.PresignUploadRequest
import com.seonology.journey.api.model.PushDeviceRegistration
import com.seonology.journey.api.model.PushDeviceRequest
import com.seonology.journey.api.model.StationPage
import com.seonology.journey.api.model.TransitRoutePage
import com.seonology.journey.api.model.TransitSearchRequest
import com.seonology.journey.api.model.TripDay
import com.seonology.journey.api.model.TripDetail
import com.seonology.journey.api.model.TripPage
import com.seonology.journey.api.model.UserSettings
import com.seonology.journey.api.model.VoucherDraft
import com.seonology.journey.api.poly.PresignUploadResponse
import com.seonology.journey.core.model.TripStatus
import com.seonology.journey.core.model.Uuid7
import okhttp3.MultipartBody
import retrofit2.Response
import retrofit2.http.Body
import retrofit2.http.DELETE
import retrofit2.http.GET
import retrofit2.http.Header
import retrofit2.http.Multipart
import retrofit2.http.PATCH
import retrofit2.http.POST
import retrofit2.http.Part
import retrofit2.http.Path
import retrofit2.http.Query

/**
 * 2단계에서 쓰는 요청 가운데 전송 대기열을 거치지 않는 것.
 *
 * 여행, 일차, 카드, 준비물, 사진, 설정의 만들기·수정·삭제는 여기에 없다. 인터넷이 없어도 저장되도록 `SyncEngine.save`를 쓴다.
 * `today`, `notifications`는 서버가 501을 돌려주므로 넣지 않았다. 사진 상세와 앨범은 [MediaApi], 파일 올리기는 [UploadApi]에 있다.
 */
interface JourneyApi {
    @GET("me")
    suspend fun me(): Me

    @GET("me/settings")
    suspend fun settings(): UserSettings

    @GET("trips")
    suspend fun listTrips(
        @Query("status") status: TripStatus? = null,
        @Query("cursor") cursor: String? = null,
        @Query("limit") limit: Int = PAGE_LIMIT,
    ): TripPage

    @GET("trips/{tripId}")
    suspend fun trip(@Path("tripId") tripId: String): TripDetail

    /** 휴지통에서 꺼낸다. 휴지통 목록은 서버에 없다. */
    @POST("trips/{tripId}/restore")
    suspend fun restoreTrip(@Path("tripId") tripId: String, @Header("Idempotency-Key") key: String = Uuid7.next()): TripDetail

    @GET("trips/{tripId}/days/{dayId}")
    suspend fun tripDay(@Path("tripId") tripId: String, @Path("dayId") dayId: String): TripDay

    @GET("trips/{tripId}/cards")
    suspend fun listCards(
        @Path("tripId") tripId: String,
        @Query("cursor") cursor: String? = null,
        @Query("limit") limit: Int = PAGE_LIMIT,
    ): PlanCardPage

    @GET("trips/{tripId}/checklists")
    suspend fun listChecklists(
        @Path("tripId") tripId: String,
        @Query("cursor") cursor: String? = null,
        @Query("limit") limit: Int = PAGE_LIMIT,
    ): ChecklistPage

    @GET("trips/{tripId}/expenses")
    suspend fun listExpenses(
        @Path("tripId") tripId: String,
        @Query("cursor") cursor: String? = null,
        @Query("limit") limit: Int = PAGE_LIMIT,
    ): ExpensePage

    /** 예약표 사진이나 PDF에서 카드 초안을 만든다. */
    @Multipart
    @POST("trips/{tripId}/vouchers:parse")
    suspend fun parseVoucher(@Path("tripId") tripId: String, @Part file: MultipartBody.Part): VoucherDraft

    @GET("trips/{tripId}/context/here")
    suspend fun here(@Path("tripId") tripId: String, @Query("lat") lat: Double, @Query("lng") lng: Double): HereContext

    /**
     * 사진 목록. [q]가 있으면 관련이 큰 순서, [albumId]가 있으면 앨범 순서, 나머지는 최근에 찍은 순서이다.
     * [from]과 [to]는 촬영지의 날짜(`2027-01-05`)이며 그날을 포함한다. [deleted]이면 휴지통만, [needsPlayback]이면 재생본이 없는 동영상만 온다.
     */
    @GET("media")
    suspend fun listMedia(
        @Query("tripId") tripId: String? = null,
        @Query("dayId") dayId: String? = null,
        @Query("cardId") cardId: String? = null,
        @Query("mediaType") mediaType: String? = null,
        @Query("scene") scene: String? = null,
        @Query("q") q: String? = null,
        @Query("collapseBursts") collapseBursts: Boolean? = null,
        @Query("favorite") favorite: Boolean? = null,
        @Query("albumId") albumId: String? = null,
        @Query("visitId") visitId: String? = null,
        @Query("from") from: String? = null,
        @Query("to") to: String? = null,
        @Query("deleted") deleted: Boolean? = null,
        @Query("needs_playback") needsPlayback: Boolean? = null,
        @Query("cursor") cursor: String? = null,
        @Query("limit") limit: Int = PAGE_LIMIT,
    ): MediaItemPage

    @GET("trips/{tripId}/media/highlights")
    suspend fun highlights(@Path("tripId") tripId: String): List<MediaItem>

    @POST("trips/{tripId}/media:presign")
    suspend fun presignMedia(@Path("tripId") tripId: String, @Body body: PresignUploadRequest): PresignUploadResponse

    @POST("trips/{tripId}/media:confirm")
    suspend fun confirmMedia(@Path("tripId") tripId: String, @Body body: MediaConfirmRequest): MediaItem

    @POST("integrations/transit:search")
    suspend fun searchTransit(
        @Body body: TransitSearchRequest,
        @Query("cursor") cursor: String? = null,
        @Query("limit") limit: Int = PAGE_LIMIT,
    ): TransitRoutePage

    @GET("integrations/transit/stations")
    suspend fun searchStations(
        @Query("q") q: String,
        @Query("country") country: String? = null,
        @Query("cursor") cursor: String? = null,
        @Query("limit") limit: Int = PAGE_LIMIT,
    ): StationPage

    @GET("integrations/lodging:search")
    suspend fun searchLodging(
        @Header("Accept-Language") language: String,
        @Query("q") q: String,
        @Query("country") country: String? = null,
        @Query("cursor") cursor: String? = null,
        @Query("limit") limit: Int = PAGE_LIMIT,
    ): LodgingCandidatePage

    @GET("integrations/places:search")
    suspend fun searchPlaces(
        @Header("Accept-Language") language: String,
        @Query("q") q: String,
        @Query("country") country: String? = null,
        @Query("cursor") cursor: String? = null,
        @Query("limit") limit: Int = PAGE_LIMIT,
    ): PlacePage

    @POST("integrations/google-calendar:authorize")
    suspend fun authorizeCalendar(): CalendarAuthorization

    @GET("integrations/google-calendar/calendars")
    suspend fun listCalendars(@Query("cursor") cursor: String? = null, @Query("limit") limit: Int = PAGE_LIMIT): CalendarListEntryPage

    @PATCH("integrations/google-calendar")
    suspend fun patchCalendar(@Body body: CalendarPatchRequest): CalendarConnection

    @DELETE("integrations/google-calendar")
    suspend fun disconnectCalendar(): Response<Unit>

    @POST("trips/{tripId}/calendar:sync")
    suspend fun syncCalendar(@Path("tripId") tripId: String): Response<Unit>

    @GET("trips/{tripId}/jobs/failed")
    suspend fun listFailedJobs(
        @Path("tripId") tripId: String,
        @Query("cursor") cursor: String? = null,
        @Query("limit") limit: Int = PAGE_LIMIT,
    ): FailedJobPage

    @POST("trips/{tripId}/jobs/{jobId}/retry")
    suspend fun retryJob(@Path("tripId") tripId: String, @Path("jobId") jobId: String): Response<Unit>

    @POST("push/devices")
    suspend fun registerPushDevice(@Body body: PushDeviceRequest): PushDeviceRegistration

    @DELETE("push/devices/{deviceId}")
    suspend fun deletePushDevice(@Path("deviceId") deviceId: String): Response<Unit>
}
