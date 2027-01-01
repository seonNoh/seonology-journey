package com.seonology.journey.feature.places

import androidx.compose.foundation.layout.Box
import androidx.room3.Room
import androidx.room3.withWriteTransaction
import androidx.sqlite.driver.AndroidSQLiteDriver
import com.seonology.journey.api.model.Coordinates
import com.seonology.journey.api.model.CountryCode
import com.seonology.journey.api.model.NearbyRequest
import com.seonology.journey.api.model.NearbyResult
import com.seonology.journey.api.model.PlaceCandidate
import com.seonology.journey.api.model.PlaceDetail
import com.seonology.journey.api.model.PlaceResolveRequest
import com.seonology.journey.api.model.RevisitPage
import com.seonology.journey.api.model.SavedPlace
import com.seonology.journey.api.model.Visit
import com.seonology.journey.api.model.VisitDish
import com.seonology.journey.api.model.VisitedAreas
import com.seonology.journey.api.model.WeekendPlan
import com.seonology.journey.api.model.WishPlace
import com.seonology.journey.core.database.AreaVisits
import com.seonology.journey.core.database.JourneyDatabase
import com.seonology.journey.core.database.OutboxEntry
import com.seonology.journey.core.database.PlaceRow
import com.seonology.journey.core.database.PlaceSummary
import com.seonology.journey.core.database.PrivateZoneRow
import com.seonology.journey.core.database.Transactor
import com.seonology.journey.core.database.UserSettingsRow
import com.seonology.journey.core.database.VisitDishRow
import com.seonology.journey.core.database.VisitRow
import com.seonology.journey.core.database.VisitSpent
import com.seonology.journey.core.database.WishPlaceRow
import com.seonology.journey.core.model.PlaceText
import com.seonology.journey.core.model.distanceM
import com.seonology.journey.core.network.ApiBase
import com.seonology.journey.core.network.ApiJson
import com.seonology.journey.core.network.NetworkModule
import com.seonology.journey.core.network.PlacesApiModule
import com.seonology.journey.core.network.TokenSource
import com.seonology.journey.core.sync.ChangesResult
import com.seonology.journey.core.sync.DiscoverSnapshots
import com.seonology.journey.core.sync.Entities
import com.seonology.journey.core.sync.LocalChange
import com.seonology.journey.core.sync.PlaceStore
import com.seonology.journey.core.sync.SendResult
import com.seonology.journey.core.sync.Snapshot
import com.seonology.journey.core.sync.SyncApi
import com.seonology.journey.core.sync.SyncEngine
import com.seonology.journey.core.sync.SyncTrigger
import com.seonology.journey.core.sync.WishPlaceStore
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.runBlocking
import mockwebserver3.MockResponse
import mockwebserver3.MockWebServer
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.annotation.Config
import java.io.IOException
import java.time.OffsetDateTime

/** 시험에 쓰는 지어낸 자료. 좌표는 바다 위이고 가게 이름은 실제로 없다. 내 식별자는 `a`, 상대는 `b`이다. */
internal class PlaceFixtures(private val ja: Boolean = false) {
    fun t(ko: String, japanese: String) = if (ja) japanese else ko

    val cafe = summary("p1", t("파도 카페", "波カフェ"), "cafe", alias = t("비 오는 날 카페", "雨の日カフェ"), visits = 3, last = "2020-12-01", wish = "w1")
    val ramen = summary("p2", t("돌고래 라멘", "イルカラーメン"), "restaurant", lat = LAT + 0.004, visits = 1, last = "2020-10-11")
    val onsen = summary("p3", t("고래 온천", "くじら温泉"), "onsen", lat = LAT + 0.02, wish = "w3")

    val visit = visit("v1", "p1", cafe.place.name, "2020-12-01")
    val suggested = visit("v2", null, "", "2020-12-12", state = "suggested", source = "photo")
    val latte = dish("d1", "v1", t("라테", "ラテ"), 600, liked = listOf("a", "b"))
    val cake = dish("d2", "v1", t("치즈 케이크", "チーズケーキ"), 720, disliked = listOf("a"))
    val wish = wish("w1", "p1", liked = listOf("b"))
    val zone = PrivateZoneRow("z1", t("집", "自宅"), LAT - 1, LNG - 1, 200, """{"id":"z1","label":"z","geom":{"lat":${LAT - 1},"lng":${LNG - 1}},"radius_m":200,"version":1}""")

    /** 지금 주변의 결과. 네 구역에 하나씩 들어 있고 Google 결과는 [google]이 false이면 비어 있다. */
    fun nearby(google: Boolean = true): NearbyResult = ApiJson.decodeFromString(
        """{"revisit":[${recommend(cafe, 0.82, """{"code":"both_again","params":{}},{"code":"long_ago","params":{"months":"2"}}""", 6)}],
        "wished":[${recommend(onsen, 0.74, """{"code":"wish","params":{"name":"B"}},{"code":"near","params":{"min":"12","mode":"car"}}""", 12)}],
        "new":[${recommend(ramen, 0.66, """{"code":"open_now","params":{"time":"21:00"}},{"code":"within_budget","params":{}}""", 8)}],
        "google":[${if (google) """{"place_id":"g1","name":"${t("지도 식당", "地図食堂")}","geom":{"lat":$LAT,"lng":$LNG},"rating":4.2,"user_ratings":120,"open_now":true,"maps_url":"https://maps.google.com/?cid=1"}""" else ""}],
        "weather":{"area_code":"01000","date":"2020-12-14","code":61,"temp_max":4.5,"temp_min":-1,"rain_prob":70}}""",
    )

    fun revisit(): RevisitPage = ApiJson.decodeFromString("""{"items":[${recommend(cafe, 0.91, """{"code":"long_ago","params":{"months":"2"}}""", 6)}],"nextCursor":null}""")

    fun weekend(): WeekendPlan = ApiJson.decodeFromString(
        """{"saturday":"2020-12-19","origin_minutes_limit":90,"computed_at":"2020-12-17T09:00:00Z","areas":[{"id":"r1","area_code":"01000","area_name":{"original":"波の町","ko":"파도 마을","ja":"波の町"},
        "minutes":75,"visited":false,"weather":[{"area_code":"01000","date":"2020-12-19","code":1,"temp_max":3,"temp_min":-4,"snow_cm":2}],
        "reasons":[{"code":"new_area","params":{}}],"places":[${saved(onsen)},${saved(ramen)}],"estimated_minor_jpy":8000,"score":0.77}]}""",
    )

    fun areas(): VisitedAreas = ApiJson.decodeFromString(
        """{"country_code":"JP","visited":1,"total":1892,"boundaries_url":"https://example.com/areas/","areas":[{"code":"01000","name":{"original":"波の町","ko":"파도 마을"},"prefecture":"01",
        "visit_count":4,"first_on":"2020-10-11","last_on":"2020-12-01","spent_minor_jpy":5320}]}""",
    )

    fun detail(): PlaceDetail = ApiJson.decodeFromString(
        """{"place":${saved(cafe)},"stats":{"visit_count":3,"last_visited_on":"2020-12-01","days_since":13,"spent_minor_jpy":3960,"average_minor_jpy":1320,"per_person_minor_jpy":660,
        "stars":[{"user_sub":"a","average":4.5,"again":1},{"user_sub":"b","average":4,"again":1}]},"visits":[${visit.payload}],"dishes":[],"media":[],"transactions":[],"wish":${wish.payload}}""",
    )

    fun candidate(catalogId: String? = "p2"): PlaceCandidate = ApiJson.decodeFromString(
        """{"name":{"original":"${ramen.place.name}"},"category":"restaurant","geom":{"lat":$LAT,"lng":$LNG},"confidence":0.9,"catalog_id":${catalogId?.let { "\"$it\"" }}}""",
    )

    fun savedPlace(summary: PlaceSummary): SavedPlace = ApiJson.decodeFromString(saved(summary))

    private fun saved(it: PlaceSummary) = it.place.payload
    private fun recommend(it: PlaceSummary, score: Double, reasons: String, minutes: Int) =
        """{"id":"r-${it.place.id}","place":${saved(it)},"score":$score,"reasons":[$reasons],"minutes":$minutes}"""

    companion object {
        const val LAT = 30.0
        const val LNG = 150.0

        fun summary(
            id: String, name: String, category: String, lat: Double = LAT, lng: Double = LNG, alias: String? = null, memo: String? = null, visits: Int = 0, last: String? = null,
            wish: String? = null, source: String = "overture", openingHours: String? = null,
        ): PlaceSummary {
            val hours = openingHours?.let { "\"$it\"" }
            val payload = """{"id":"$id","source":"$source","name":{"original":"$name","ko":null,"ja":null},"category":"$category","country_code":"JP","area_code":"01000","area_name":"波の町",
                "geom":{"lat":$lat,"lng":$lng},"opening_hours":$hours,"tags":[],"hidden":false,"visit_count":$visits,"last_visited_on":${last?.let { "\"$it\"" }},"again_by":[],"wished":${wish != null},
                "attribution":"© Overture Maps Foundation","version":1}"""
            return PlaceSummary(
                PlaceRow(id, source, name, null, null, PlaceText.searchable(name), category, "JP", "01000", lat, lng, openingHours, null, payload), alias, memo, visits, last, wish,
            )
        }

        /** [more]는 `"note":"메모"`처럼 방문에 더할 칸 */
        fun visit(id: String, placeId: String?, name: String, on: String, state: String = "confirmed", source: String = "manual", more: String = ""): VisitRow {
            val at = "${on}T12:00:00+09:00"
            val payload = """{"id":"$id","place_id":${placeId?.let { "\"$it\"" }},"place_name":"$name","state":"$state","source":"$source","arrived_at":"$at","timezone":"Asia/Tokyo","visited_on":"$on",
                "area_code":"01000","visitors":["a","b"],"candidates":[],"ratings":[{"user_sub":"b","stars":4,"again":1}],"dishes":[],"media_count":0,"version":1${if (more.isEmpty()) "" else ",$more"}}"""
            return VisitRow(id, placeId, name, null, null, state, source, OffsetDateTime.parse(at).toInstant().toEpochMilli(), on, "01000", null, null, null, payload)
        }

        fun dish(id: String, visitId: String, name: String, minor: Long, liked: List<String> = emptyList(), disliked: List<String> = emptyList()): VisitDishRow {
            fun list(people: List<String>) = people.joinToString(",", "[", "]") { "\"$it\"" }
            val payload = """{"id":"$id","visit_id":"$visitId","name":"$name","price":{"minor":$minor,"currency":"JPY"},"liked_by":${list(liked)},"disliked_by":${list(disliked)},"version":1}"""
            return VisitDishRow(id, visitId, name, null, minor, "JPY", payload)
        }

        fun wish(id: String, placeId: String, liked: List<String> = listOf("a")): WishPlaceRow {
            val people = liked.joinToString(",", "[", "]") { "\"$it\"" }
            val payload = """{"id":"$id","place_id":"$placeId","added_by":"${liked.first()}","liked_by":$people,"tags":[],"notify_nearby":true,"version":1,"created_at":"2020-12-01T00:00:00Z"}"""
            return WishPlaceRow(id, placeId, null, notifyNearby = true, archived = false, createdAtMs = 1_606_780_800_000, payload = payload)
        }
    }
}

/** 지도를 그리지 않는 [PlacesMapContent]. Robolectric에서는 Google 지도를 그릴 수 없다. */
internal val EmptyMap = PlacesMapContent { _, _, _, modifier -> Box(modifier) }

/** 화면 시험에서 쓰는 이동. 연 화면은 [opened]에 쌓인다. */
internal class FakeNavigation {
    val opened = mutableListOf<Any>()
    val navigation = PlacesNavigation(
        navigate = { opened += it }, back = { opened += "back" }, openTrip = { opened += "trip:$it" }, openTransaction = { opened += "transaction:$it" },
        openReview = { opened += "review" }, map = EmptyMap,
    )
}

/**
 * 값을 바꿔 가며 화면을 시험하는 저장소. 저장한 요청은 [changes]에 쌓이고 화면 자료는 바뀌지 않는다.
 * 온라인 요청은 [failure]가 있으면 모두 그 오류로 끝난다. 기본은 오프라인이다.
 */
internal class FakePlacesRepository(fixtures: PlaceFixtures = PlaceFixtures()) : PlacesRepository {
    val all = MutableStateFlow(listOf(fixtures.cafe, fixtures.ramen, fixtures.onsen))
    val visitRows = MutableStateFlow(listOf(fixtures.visit, fixtures.suggested))
    val dishRows = MutableStateFlow(listOf(fixtures.latte, fixtures.cake))
    val wishRows = MutableStateFlow(listOf(fixtures.wish))
    val zoneRows = MutableStateFlow(listOf(fixtures.zone))
    val spentRows = MutableStateFlow(listOf(VisitSpent("v1", 1_320)))
    val areaRows = MutableStateFlow(listOf(AreaVisits("01000", 4, "2020-10-11", "2020-12-01")))
    val nearbySnapshot = MutableStateFlow<Snapshot<NearbyResult>?>(null)
    val weekendSnapshot = MutableStateFlow<Snapshot<WeekendPlan>?>(null)
    val revisitSnapshot = MutableStateFlow<Snapshot<RevisitPage>?>(null)
    val areasSnapshot = MutableStateFlow<Snapshot<VisitedAreas>?>(null)

    var failure: Throwable? = IOException("오프라인")
    var nearbyResult = fixtures.nearby()
    var weekendResult = fixtures.weekend()
    var revisitResult = fixtures.revisit()
    var areasResult = fixtures.areas()
    var detailResult = fixtures.detail()
    var candidates = listOf(fixtures.candidate())

    val changes = mutableListOf<LocalChange>()
    val requests = mutableListOf<Any>()
    val remembered = mutableListOf<SavedPlace>()

    override val me = MutableStateFlow<String?>("a")
    override fun visited() = all.map { rows -> rows.filter { it.visitCount > 0 }.sortedByDescending { it.lastVisitedOn } }
    override fun wished() = all.map { rows -> rows.filter { it.wishId != null } }
    override fun search(text: String) = all.map { rows -> rows.filter { text in it.place.name || text in it.alias.orEmpty() } }
    override fun place(id: String) = all.map { rows -> rows.find { it.place.id == id } }
    override fun wish(placeId: String) = wishRows.map { rows -> rows.find { it.placeId == placeId && !it.archived } }
    override fun visits(placeId: String) = visitRows.map { rows -> rows.filter { it.placeId == placeId && it.state == "confirmed" }.sortedByDescending { it.arrivedAtMs } }
    override fun visit(id: String) = visitRows.map { rows -> rows.find { it.id == id } }
    override fun dishes(visitId: String) = dishRows.map { rows -> rows.filter { it.visitId == visitId } }
    override fun placeDishes(placeId: String): Flow<List<VisitDishRow>> = dishRows.map { rows -> rows.filter { dish -> visitRows.value.any { it.id == dish.visitId && it.placeId == placeId } } }
    override fun spent(placeId: String) = spentRows
    override fun areas() = areaRows
    override fun zones() = zoneRows
    override suspend fun around(lat: Double, lng: Double, radiusM: Int) =
        all.value.map { PlaceAt(it, distanceM(lat, lng, it.place.lat, it.place.lng)) }.filter { it.distanceM <= radiusM }.sortedBy { it.distanceM }

    override fun savedNearby() = nearbySnapshot
    override fun savedWeekend(nights: Int) = weekendSnapshot
    override fun savedRevisit() = revisitSnapshot
    override fun savedAreas(country: CountryCode) = areasSnapshot

    private fun <T> answer(request: Any, value: () -> T): Result<T> {
        requests += request
        return failure?.let { Result.failure(it) } ?: Result.success(value())
    }

    override suspend fun nearby(request: NearbyRequest) = answer(request) { nearbyResult }
    override suspend fun refreshWeekend(nights: Int) = answer("weekend:$nights") { weekendResult }
    override suspend fun refreshRevisit() = answer("revisit") { revisitResult }
    override suspend fun refreshAreas(country: CountryCode) = answer("areas:$country") { areasResult }
    override suspend fun detail(id: String) = answer("detail:$id") { detailResult }
    override suspend fun dismiss(placeId: String) = answer("dismiss:$placeId") { }
    override suspend fun resolve(request: PlaceResolveRequest) = answer(request) { candidates }
    override suspend fun save(vararg changes: LocalChange) {
        this.changes += changes
    }

    override suspend fun addWish(place: SavedPlace, tripId: String?, reason: String?): String {
        remembered += place
        requests += "wish:${place.id}"
        return "wish-${place.id}"
    }

    override suspend fun remember(place: SavedPlace) {
        remembered += place
    }
}

/** 공용 자료가 API 모델과 맞는지, 실제 저장소가 Room과 요청에 바르게 이어지는지 확인한다. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class PlaceFixturesTest {
    private object Tokens : TokenSource {
        override suspend fun current() = "token"
        override suspend fun refresh(rejected: String?): String? = null
    }

    private val offline = object : SyncApi {
        override suspend fun send(entry: OutboxEntry): SendResult = SendResult.Retry("offline", offline = true)
        override suspend fun changes(cursor: String?): ChangesResult = error("오프라인")
    }

    @Test
    fun `공용 자료는 한국어와 일본어 모두 API 모델로 읽을 수 있다`() {
        for (fixtures in listOf(PlaceFixtures(), PlaceFixtures(ja = true))) {
            assertEquals(fixtures.cafe.place.name, fixtures.savedPlace(fixtures.cafe).name.original)
            assertEquals(1, fixtures.nearby().google.size)
            assertTrue(fixtures.nearby(google = false).google.isEmpty())
            assertEquals("2020-12-19", fixtures.weekend().saturday)
            assertEquals(1, fixtures.revisit().items.size)
            assertEquals(1, fixtures.areas().areas.size)
            assertEquals("v1", fixtures.detail().visits.single().id)
            assertEquals("p2", fixtures.candidate().catalogId)
            ApiJson.decodeFromString<Visit>(fixtures.suggested.payload)
            ApiJson.decodeFromString<VisitDish>(fixtures.latte.payload)
            ApiJson.decodeFromString<WishPlace>(fixtures.wish.payload)
        }
    }

    @Test
    fun `저장소는 좌표를 줄여 보내고 Google 결과 없이 저장하며 찜한 곳을 바로 보여 준다`() = runBlocking {
        val fixtures = PlaceFixtures()
        val db = Room.inMemoryDatabaseBuilder<JourneyDatabase>(RuntimeEnvironment.getApplication()).setDriver(AndroidSQLiteDriver()).build()
        val server = MockWebServer().apply { start() }
        try {
            val base = ApiBase(server.url("/api/v1/").toString())
            val store = PlaceStore(db.places())
            var synced = 0
            val engine = SyncEngine(
                Transactor { block -> db.withWriteTransaction { block() } }, db.outbox(), db.sync(), offline, setOf(store, WishPlaceStore(db.wishPlaces(), db.userSettings())),
            )
            val repository: PlacesRepository = DefaultPlacesRepository(
                db.userSettings(), db.places(), db.visits(), db.visitDishes(), db.wishPlaces(), db.privateZones(), DiscoverSnapshots(db.discoverSnapshots()), store,
                PlacesApiModule.placesApi(NetworkModule.retrofit(NetworkModule.client(Tokens, base), base, ApiJson)), engine, SyncTrigger { synced++ },
            )
            db.userSettings().save(UserSettingsRow("a", "ko", "system", "{}"))

            server.enqueue(MockResponse(body = ApiJson.encodeToString(fixtures.nearby())))
            val result = repository.nearby(NearbyRequest(Coordinates(30.123456, 150.987654), NearbyRequest.Mode.WALK)).getOrThrow()
            assertEquals(1, result.google.size)
            assertTrue(repository.savedNearby().first()!!.value.google.isEmpty())
            assertTrue("""{"lat":30.123,"lng":150.988}""" in server.takeRequest().body!!.utf8())

            val id = repository.addWish(fixtures.savedPlace(fixtures.onsen), reason = "노천탕")
            assertEquals(listOf("p3"), repository.wished().first().map { it.place.id })
            assertEquals("p3" to listOf("a"), repository.wish("p3").first()!!.let { it.placeId to ApiJson.decodeFromString<WishPlace>(it.payload).likedBy })
            assertEquals(Entities.WISH_PLACE to 1, db.outbox().forEntity(id).single().entity to synced)
            assertEquals(listOf("p3"), repository.search("고래").first().map { it.place.id })
            assertEquals(listOf("p3"), repository.around(PlaceFixtures.LAT, PlaceFixtures.LNG, 2_300).map { it.place.place.id })
            assertTrue(repository.around(PlaceFixtures.LAT, PlaceFixtures.LNG, 2_200).isEmpty()) // 2,224m 떨어져 있다

            server.enqueue(MockResponse(code = 404))
            assertFalse(repository.dismiss("p3").isSuccess)
        } finally {
            server.close()
            db.close()
        }
    }
}
