package com.seonology.journey.core.network

import com.seonology.journey.api.model.Coordinates
import com.seonology.journey.api.model.CountryCode
import com.seonology.journey.api.model.GeofencePlan
import com.seonology.journey.api.model.GeofenceRequest
import com.seonology.journey.api.model.LocationBatchRequest
import com.seonology.journey.api.model.NearbyRequest
import com.seonology.journey.api.model.NearbyResult
import com.seonology.journey.api.model.PlaceCandidatePage
import com.seonology.journey.api.model.PlaceDetail
import com.seonology.journey.api.model.PlaceResolveRequest
import com.seonology.journey.api.model.RevisitPage
import com.seonology.journey.api.model.SavedPlacePage
import com.seonology.journey.api.model.VisitBatchResult
import com.seonology.journey.api.model.VisitPage
import com.seonology.journey.api.model.VisitedAreas
import com.seonology.journey.api.model.WeekendPlan
import com.seonology.journey.core.model.PlaceCategory
import com.seonology.journey.core.model.Uuid7
import com.seonology.journey.core.model.VisitState
import dagger.Module
import dagger.Provides
import dagger.hilt.InstallIn
import dagger.hilt.components.SingletonComponent
import kotlinx.serialization.json.JsonObject
import retrofit2.Response
import retrofit2.Retrofit
import retrofit2.http.Body
import retrofit2.http.GET
import retrofit2.http.Header
import retrofit2.http.POST
import retrofit2.http.Path
import retrofit2.http.Query
import javax.inject.Singleton
import kotlin.math.round

/**
 * 장소와 추천의 요청 가운데 전송 대기열을 거치지 않는 것.
 *
 * 장소, 메모, 방문, 평가, 메뉴, 찜, 기록 제외 구역의 저장은 인터넷이 없어도 되도록 `:core:sync`의 `PlaceEdits`를 쓴다.
 * 현재 위치를 보내는 요청에는 [coarse]로 줄인 좌표를 넣는다. 응답의 `google`은 화면에만 표시하고 저장하지 않는다.
 * 콜론이 든 주소는 앞부분이 URL 스킴으로 읽히지 않도록 `./`로 시작한다.
 */
interface PlacesApi {
    /** [status]는 `visited`, `wished`, `all`, [sort]는 `recent`, `stars`, `visits`, `distance`, `name`이다. */
    @GET("places")
    suspend fun listPlaces(
        @Query("status") status: String? = null,
        @Query("q") q: String? = null,
        @Query("category") category: PlaceCategory? = null,
        @Query("area") area: String? = null,
        @Query("trip") trip: String? = null,
        @Query("sort") sort: String? = null,
        @Query("lat") lat: Double? = null,
        @Query("lng") lng: Double? = null,
        @Query("cursor") cursor: String? = null,
        @Query("limit") limit: Int = PAGE_LIMIT,
    ): SavedPlacePage

    /** 링크, 글, 화면 캡처에서 읽은 글로 후보를 찾는다. 사진은 보내지 않고 휴대폰에서 읽은 글을 `text`에 넣는다. */
    @POST("./places:resolve")
    suspend fun resolvePlaces(@Body body: PlaceResolveRequest, @Header("Idempotency-Key") key: String = Uuid7.next()): PlaceCandidatePage

    /** 사진, 거래, 통계가 든 상세. 나머지는 Room에 있다. */
    @GET("places/{id}")
    suspend fun place(@Path("id") id: String): PlaceDetail

    @GET("visits")
    suspend fun listVisits(
        @Query("state") state: VisitState? = null,
        @Query("place") place: String? = null,
        @Query("trip") trip: String? = null,
        @Query("from") from: String? = null,
        @Query("to") to: String? = null,
        @Query("cursor") cursor: String? = null,
        @Query("limit") limit: Int = PAGE_LIMIT,
    ): VisitPage

    /** 지난 방문을 500건까지 한 번에 올린다. 다시 보낼 때 같은 내용과 같은 [key]를 쓰도록 `visit_batch`에 저장한 본문을 그대로 넘긴다. */
    @POST("./visits:batch")
    suspend fun importVisits(@Body body: JsonObject, @Header("Idempotency-Key") key: String): VisitBatchResult

    @POST("discover/nearby")
    suspend fun nearby(@Body body: NearbyRequest, @Header("Idempotency-Key") key: String = Uuid7.next()): NearbyResult

    /** [nights]는 당일 0, 1박 1 */
    @GET("discover/weekend")
    suspend fun weekend(@Query("nights") nights: Int = 0): WeekendPlan

    @GET("discover/revisit")
    suspend fun revisit(@Query("cursor") cursor: String? = null, @Query("limit") limit: Int = PAGE_LIMIT): RevisitPage

    /** 14일 동안 추천에서 뺀다. [placeId]는 추천의 번호가 아니라 장소의 번호이다. */
    @POST("discover/recommendations/{id}/dismiss")
    suspend fun dismiss(@Path("id") placeId: String, @Header("Idempotency-Key") key: String = Uuid7.next()): Response<Unit>

    /** 휴대폰에 등록할 알림 구역 */
    @POST("discover/geofences")
    suspend fun geofences(@Body body: GeofenceRequest, @Header("Idempotency-Key") key: String = Uuid7.next()): GeofencePlan

    @POST("./locations:batch")
    suspend fun uploadLocations(@Body body: LocationBatchRequest, @Header("Idempotency-Key") key: String): Response<Unit>

    @GET("areas/visited")
    suspend fun visitedAreas(@Query("country") country: CountryCode): VisitedAreas
}

/** 현재 위치를 소수점 셋째 자리(약 100m)로 줄인다. 집 앞이나 머문 건물이 서버에 드러나지 않는다. */
fun coarse(lat: Double, lng: Double) = Coordinates(lat = round(lat * 1_000) / 1_000, lng = round(lng * 1_000) / 1_000)

@Module
@InstallIn(SingletonComponent::class)
object PlacesApiModule {
    @Provides
    @Singleton
    fun placesApi(retrofit: Retrofit): PlacesApi = retrofit.create(PlacesApi::class.java)
}
