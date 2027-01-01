package com.seonology.journey.feature.places

import com.seonology.journey.api.model.CountryCode
import com.seonology.journey.api.model.NearbyRequest
import com.seonology.journey.api.model.NearbyResult
import com.seonology.journey.api.model.PlaceCandidate
import com.seonology.journey.api.model.PlaceDetail
import com.seonology.journey.api.model.PlaceResolveRequest
import com.seonology.journey.api.model.RevisitPage
import com.seonology.journey.api.model.SavedPlace
import com.seonology.journey.api.model.VisitedAreas
import com.seonology.journey.api.model.WeekendPlan
import com.seonology.journey.core.database.AreaVisits
import com.seonology.journey.core.database.DiscoverSnapshotRow
import com.seonology.journey.core.database.PlaceDao
import com.seonology.journey.core.database.PlaceSummary
import com.seonology.journey.core.database.PrivateZoneDao
import com.seonology.journey.core.database.PrivateZoneRow
import com.seonology.journey.core.database.UserSettingsDao
import com.seonology.journey.core.database.VisitDao
import com.seonology.journey.core.database.VisitDishDao
import com.seonology.journey.core.database.VisitDishRow
import com.seonology.journey.core.database.VisitRow
import com.seonology.journey.core.database.VisitSpent
import com.seonology.journey.core.database.WishPlaceDao
import com.seonology.journey.core.database.WishPlaceRow
import com.seonology.journey.core.model.PlaceText
import com.seonology.journey.core.model.distanceM
import com.seonology.journey.core.network.ApiJson
import com.seonology.journey.core.network.PlacesApi
import com.seonology.journey.core.network.coarse
import com.seonology.journey.core.network.patchBody
import com.seonology.journey.core.sync.DiscoverSnapshots
import com.seonology.journey.core.sync.LocalChange
import com.seonology.journey.core.sync.PlaceEdits
import com.seonology.journey.core.sync.PlaceStore
import com.seonology.journey.core.sync.Snapshot
import com.seonology.journey.core.sync.SyncEngine
import com.seonology.journey.core.sync.SyncTrigger
import dagger.Binds
import dagger.Module
import dagger.hilt.InstallIn
import dagger.hilt.components.SingletonComponent
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.map
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.encodeToJsonElement
import kotlinx.serialization.json.jsonObject
import javax.inject.Inject
import kotlin.math.cos

/** 장소와 현재 위치의 직선거리 */
data class PlaceAt(val place: PlaceSummary, val distanceM: Double)

/**
 * 장소의 여러 화면이 함께 쓰는 읽기와 저장. 화면 시험은 이 인터페이스의 가짜 구현(`FakePlacesRepository`)을 쓴다.
 *
 * `Flow`는 Room을 읽으므로 인터넷이 없어도 된다. `Result`를 돌려주는 함수는 온라인에서만 되며, 실패한 이유는 `ApiFailure.from`으로 구분한다.
 */
interface PlacesRepository {
    /** 내 사용자 식별자. 설정을 받기 전에는 null이다. */
    val me: Flow<String?>

    fun visited(): Flow<List<PlaceSummary>>
    fun wished(): Flow<List<PlaceSummary>>

    /** 다녀왔거나 찜한 곳에서 이름, 별칭, 메모, 메뉴로 찾는다. */
    fun search(text: String): Flow<List<PlaceSummary>>
    fun place(id: String): Flow<PlaceSummary?>
    fun wish(placeId: String): Flow<WishPlaceRow?>

    /** 장소 한 곳의 확정한 방문. 최근 것부터 */
    fun visits(placeId: String): Flow<List<VisitRow>>
    fun visit(id: String): Flow<VisitRow?>
    fun dishes(visitId: String): Flow<List<VisitDishRow>>

    /** 장소 한 곳에서 먹은 모든 메뉴. 최근 방문부터 */
    fun placeDishes(placeId: String): Flow<List<VisitDishRow>>
    fun spent(placeId: String): Flow<List<VisitSpent>>
    fun areas(): Flow<List<AreaVisits>>
    fun zones(): Flow<List<PrivateZoneRow>>

    /** 다녀왔거나 찜한 곳 가운데 [radiusM] 안에 있는 곳. 가까운 것부터 */
    suspend fun around(lat: Double, lng: Double, radiusM: Int): List<PlaceAt>

    /** 마지막으로 받은 추천. Google의 결과는 들어 있지 않다. */
    fun savedNearby(): Flow<Snapshot<NearbyResult>?>
    fun savedWeekend(nights: Int): Flow<Snapshot<WeekendPlan>?>
    fun savedRevisit(): Flow<Snapshot<RevisitPage>?>
    fun savedAreas(country: CountryCode): Flow<Snapshot<VisitedAreas>?>

    /** 지금 갈 만한 곳. 요청의 좌표는 여기서 소수점 셋째 자리로 줄인다. 응답의 `google`은 화면에만 표시한다. */
    suspend fun nearby(request: NearbyRequest): Result<NearbyResult>
    suspend fun refreshWeekend(nights: Int): Result<WeekendPlan>
    suspend fun refreshRevisit(): Result<RevisitPage>
    suspend fun refreshAreas(country: CountryCode): Result<VisitedAreas>

    /** 사진, 거래, 통계가 든 상세 */
    suspend fun detail(id: String): Result<PlaceDetail>

    /** 추천에서 14일 동안 뺀다. */
    suspend fun dismiss(placeId: String): Result<Unit>

    /** 링크나 글에서 찾은 장소 후보 */
    suspend fun resolve(request: PlaceResolveRequest): Result<List<PlaceCandidate>>

    /** 화면 자료와 보낼 요청을 함께 저장한다. 요청은 `PlaceEdits`로 만든다. */
    suspend fun save(vararg changes: LocalChange)

    /** 추천이나 검색에서 받은 장소를 찜한다. 찜의 번호를 돌려주므로 `PlaceEdits.deleteWish`로 되돌릴 수 있다. */
    suspend fun addWish(place: SavedPlace, tripId: String? = null, reason: String? = null): String

    /** 추천이나 검색에서 받은 장소를 휴대폰에 저장한다. 그 장소로 방문을 기록하기 전에 부른다. */
    suspend fun remember(place: SavedPlace)
}

internal class DefaultPlacesRepository @Inject constructor(
    settings: UserSettingsDao,
    private val places: PlaceDao,
    private val visits: VisitDao,
    private val dishes: VisitDishDao,
    private val wishes: WishPlaceDao,
    private val zones: PrivateZoneDao,
    private val snapshots: DiscoverSnapshots,
    private val store: PlaceStore,
    private val api: PlacesApi,
    private val engine: SyncEngine,
    private val trigger: SyncTrigger,
) : PlacesRepository {
    override val me = settings.observe().map { it?.id }.distinctUntilChanged()

    override fun visited() = places.observeVisited()
    override fun wished() = places.observeWished()
    override fun search(text: String) = text.trim().let { places.search(PlaceText.searchable(it), it, SEARCH_LIMIT) }
    override fun place(id: String) = places.observe(id)
    override fun wish(placeId: String) = wishes.observePlace(placeId)
    override fun visits(placeId: String) = visits.observePlace(placeId)
    override fun visit(id: String) = visits.observeOne(id)
    override fun dishes(visitId: String) = dishes.observe(visitId)
    override fun placeDishes(placeId: String) = dishes.observePlace(placeId)
    override fun spent(placeId: String) = visits.observeSpent(placeId)
    override fun areas() = visits.observeAreas()
    override fun zones() = zones.observeAll()

    override suspend fun around(lat: Double, lng: Double, radiusM: Int): List<PlaceAt> {
        val height = radiusM / METERS_PER_DEGREE
        val width = height / cos(Math.toRadians(lat)).coerceAtLeast(0.01)
        return places.within(lat - height, lng - width, lat + height, lng + width)
            .map { PlaceAt(it, distanceM(lat, lng, it.place.lat, it.place.lng)) }
            .filter { it.distanceM <= radiusM }
            .sortedBy { it.distanceM }
    }

    override fun savedNearby() = snapshots.observe(DiscoverSnapshotRow.NEARBY, LAST, NearbyResult.serializer())
    override fun savedWeekend(nights: Int) = snapshots.observe(DiscoverSnapshotRow.WEEKEND, "$nights", WeekendPlan.serializer())
    override fun savedRevisit() = snapshots.observe(DiscoverSnapshotRow.REVISIT, LAST, RevisitPage.serializer())
    override fun savedAreas(country: CountryCode) = snapshots.observe(DiscoverSnapshotRow.AREAS, country.value, VisitedAreas.serializer())

    override suspend fun nearby(request: NearbyRequest) = online {
        api.nearby(request.copy(location = coarse(request.location.lat, request.location.lng)))
            .also { snapshots.save(DiscoverSnapshotRow.NEARBY, LAST, NearbyResult.serializer(), it) }
    }

    override suspend fun refreshWeekend(nights: Int) = online {
        api.weekend(nights).also { snapshots.save(DiscoverSnapshotRow.WEEKEND, "$nights", WeekendPlan.serializer(), it) }
    }

    override suspend fun refreshRevisit() = online { api.revisit().also { snapshots.save(DiscoverSnapshotRow.REVISIT, LAST, RevisitPage.serializer(), it) } }

    override suspend fun refreshAreas(country: CountryCode) = online {
        api.visitedAreas(country).also { snapshots.save(DiscoverSnapshotRow.AREAS, country.value, VisitedAreas.serializer(), it) }
    }

    override suspend fun detail(id: String) = online { api.place(id) }
    override suspend fun dismiss(placeId: String) = online {
        val response = api.dismiss(placeId)
        if (!response.isSuccessful) throw retrofit2.HttpException(response)
    }

    override suspend fun resolve(request: PlaceResolveRequest) = online { api.resolvePlaces(request).items }

    override suspend fun save(vararg changes: LocalChange) {
        changes.forEach { engine.save(it) }
        trigger.request()
    }

    override suspend fun addWish(place: SavedPlace, tripId: String?, reason: String?): String {
        remember(place)
        val fields = listOfNotNull(tripId?.let { "trip_id" to JsonPrimitive(it) }, reason?.let { "reason" to JsonPrimitive(it) })
        val change = PlaceEdits.createWish(place.id, me.first(), patchBody(*fields.toTypedArray()))
        save(change)
        return change.id
    }

    override suspend fun remember(place: SavedPlace) = store.remember(ApiJson.encodeToJsonElement(place).jsonObject)

    /** 화면을 떠나 작업이 취소된 것은 실패로 보지 않는다. */
    private suspend fun <T> online(block: suspend () -> T): Result<T> = try {
        Result.success(block())
    } catch (e: CancellationException) {
        throw e
    } catch (e: Exception) {
        Result.failure(e)
    }

    private companion object {
        const val LAST = ""
        const val SEARCH_LIMIT = 50
        const val METERS_PER_DEGREE = 111_000.0 // 위도 1도보다 조금 짧게 잡아 사각형이 원을 모두 덮는다
    }
}

@Module
@InstallIn(SingletonComponent::class)
internal abstract class PlacesModule {
    @Binds
    abstract fun repository(repository: DefaultPlacesRepository): PlacesRepository
}
