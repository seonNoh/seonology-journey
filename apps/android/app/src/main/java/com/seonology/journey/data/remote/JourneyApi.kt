package com.seonology.journey.data.remote

import com.seonology.journey.api.model.CalendarConnection
import com.seonology.journey.api.model.CalendarListEntryPage
import com.seonology.journey.api.model.CalendarPatchRequest
import com.seonology.journey.api.model.Checklist
import com.seonology.journey.api.model.ChecklistPage
import com.seonology.journey.api.model.ChecklistPatchRequest
import com.seonology.journey.api.model.ExpensePage
import com.seonology.journey.api.model.FailedJobPage
import com.seonology.journey.api.model.HereContext
import com.seonology.journey.api.model.MediaConfirmRequest
import com.seonology.journey.api.model.MediaItem
import com.seonology.journey.api.model.MediaItemPage
import com.seonology.journey.api.model.MediaPatchRequest
import com.seonology.journey.api.model.Me
import com.seonology.journey.api.model.PlanCardPage
import com.seonology.journey.api.model.PresignUploadRequest
import com.seonology.journey.api.model.PushDeviceRegistration
import com.seonology.journey.api.model.PushDeviceRequest
import com.seonology.journey.api.model.TripCreateRequest
import com.seonology.journey.api.model.TripDetail
import com.seonology.journey.api.model.TripPage
import com.seonology.journey.api.poly.PresignUploadResponse
import kotlinx.serialization.json.Json
import retrofit2.Response
import retrofit2.http.Body
import retrofit2.http.DELETE
import retrofit2.http.GET
import retrofit2.http.PATCH
import retrofit2.http.POST
import retrofit2.http.Path
import retrofit2.http.Query

/** packages/api-schema/openapi.yaml 의 경로 가운데 Android 앱이 쓰는 것만 옮겼다. */
interface JourneyApi {
    @GET("api/v1/me")
    suspend fun getMe(): Me

    @GET("api/v1/trips")
    suspend fun listTrips(
        @Query("cursor") cursor: String? = null,
        @Query("limit") limit: Int? = null,
    ): TripPage

    @POST("api/v1/trips")
    suspend fun createTrip(@Body body: TripCreateRequest): TripDetail

    @GET("api/v1/trips/{tripId}")
    suspend fun getTrip(@Path("tripId") tripId: String): TripDetail

    @GET("api/v1/trips/{tripId}/cards")
    suspend fun listPlanCards(
        @Path("tripId") tripId: String,
        @Query("cursor") cursor: String? = null,
        @Query("limit") limit: Int? = null,
    ): PlanCardPage

    @GET("api/v1/trips/{tripId}/context/here")
    suspend fun getHereContext(
        @Path("tripId") tripId: String,
        @Query("lat") lat: Double,
        @Query("lng") lng: Double,
    ): HereContext

    @POST("api/v1/trips/{tripId}/media:presign")
    suspend fun presignMediaUpload(
        @Path("tripId") tripId: String,
        @Body body: PresignUploadRequest,
    ): PresignUploadResponse

    @POST("api/v1/trips/{tripId}/media:confirm")
    suspend fun confirmMediaUpload(
        @Path("tripId") tripId: String,
        @Body body: MediaConfirmRequest,
    ): MediaItem

    @GET("api/v1/media")
    suspend fun listMedia(
        @Query("tripId") tripId: String? = null,
        @Query("dayId") dayId: String? = null,
        @Query("mediaType") mediaType: String? = null,
        @Query("scene") scene: String? = null,
        @Query("q") q: String? = null,
        @Query("collapseBursts") collapseBursts: Boolean? = null,
        @Query("favorite") favorite: Boolean? = null,
        @Query("cursor") cursor: String? = null,
        @Query("limit") limit: Int? = null,
    ): MediaItemPage

    @PATCH("api/v1/media/{mediaId}")
    suspend fun patchMedia(
        @Path("mediaId") mediaId: String,
        @Body body: MediaPatchRequest,
    ): MediaItem

    @GET("api/v1/trips/{tripId}/expenses")
    suspend fun listExpenses(
        @Path("tripId") tripId: String,
        @Query("cursor") cursor: String? = null,
    ): ExpensePage

    @GET("api/v1/trips/{tripId}/checklists")
    suspend fun listChecklists(
        @Path("tripId") tripId: String,
        @Query("cursor") cursor: String? = null,
    ): ChecklistPage

    @PATCH("api/v1/checklists/{id}")
    suspend fun patchChecklist(
        @Path("id") id: String,
        @Body body: ChecklistPatchRequest,
    ): Checklist

    @GET("api/v1/integrations/google-calendar/calendars")
    suspend fun listGoogleCalendars(
        @Query("cursor") cursor: String? = null,
        @Query("limit") limit: Int? = null,
    ): CalendarListEntryPage

    @PATCH("api/v1/integrations/google-calendar")
    suspend fun patchGoogleCalendar(@Body body: CalendarPatchRequest): CalendarConnection

    @POST("api/v1/trips/{tripId}/calendar:sync")
    suspend fun syncTripCalendar(@Path("tripId") tripId: String): Response<Unit>

    @GET("api/v1/trips/{tripId}/jobs/failed")
    suspend fun listFailedJobs(
        @Path("tripId") tripId: String,
        @Query("cursor") cursor: String? = null,
        @Query("limit") limit: Int? = null,
    ): FailedJobPage

    @POST("api/v1/trips/{tripId}/jobs/{jobId}/retry")
    suspend fun retryFailedJob(@Path("tripId") tripId: String, @Path("jobId") jobId: String): Response<Unit>

    @GET("api/v1/trips/{tripId}/media/highlights")
    suspend fun listTripHighlights(@Path("tripId") tripId: String): List<MediaItem>

    @POST("api/v1/push/devices")
    suspend fun registerPushDevice(@Body body: PushDeviceRequest): PushDeviceRegistration

    @DELETE("api/v1/push/devices/{deviceId}")
    suspend fun deletePushDevice(@Path("deviceId") deviceId: String): Response<Unit>
}

/** 서버와 같은 JSON 규칙. 모르는 필드는 버리고, null 필드는 보내지 않는다. */
val ApiJson: Json = Json {
    ignoreUnknownKeys = true
    explicitNulls = false
    encodeDefaults = true
    coerceInputValues = true
}
