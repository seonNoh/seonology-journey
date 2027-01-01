package com.seonology.journey.feature.places.detail

import androidx.room3.Room
import androidx.room3.withWriteTransaction
import androidx.sqlite.driver.AndroidSQLiteDriver
import com.seonology.journey.api.model.Visit
import com.seonology.journey.api.model.VisitDish
import com.seonology.journey.core.database.JourneyDatabase
import com.seonology.journey.core.database.OutboxEntry
import com.seonology.journey.core.database.Transactor
import com.seonology.journey.core.database.UserSettingsRow
import com.seonology.journey.core.network.ApiBase
import com.seonology.journey.core.network.ApiFailure
import com.seonology.journey.core.network.ApiJson
import com.seonology.journey.core.network.NetworkModule
import com.seonology.journey.core.network.PlacesApiModule
import com.seonology.journey.core.network.TokenSource
import com.seonology.journey.core.sync.ChangesResult
import com.seonology.journey.core.sync.DiscoverSnapshots
import com.seonology.journey.core.sync.PlaceProfileStore
import com.seonology.journey.core.sync.PlaceStore
import com.seonology.journey.core.sync.PrivateZoneStore
import com.seonology.journey.core.sync.SendResult
import com.seonology.journey.core.sync.SyncApi
import com.seonology.journey.core.sync.SyncEngine
import com.seonology.journey.core.sync.SyncTrigger
import com.seonology.journey.core.sync.VisitDishStore
import com.seonology.journey.core.sync.VisitStore
import com.seonology.journey.core.sync.WishPlaceStore
import com.seonology.journey.feature.places.DefaultPlacesRepository
import com.seonology.journey.feature.places.PlaceFixtures
import com.seonology.journey.feature.places.PlacesRepository
import com.seonology.journey.feature.places.list.decode
import com.seonology.journey.feature.places.rating.RatingDraft
import com.seonology.journey.feature.places.rating.VisitRatingViewModel
import com.seonology.journey.feature.places.zones.CurrentLocation
import com.seonology.journey.feature.places.zones.PrivateZonesViewModel
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.filterNotNull
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.test.UnconfinedTestDispatcher
import kotlinx.coroutines.test.resetMain
import kotlinx.coroutines.test.setMain
import kotlinx.coroutines.withTimeout
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.annotation.Config

/** 비행기 모드에서 평가, 메뉴, 메모, 찜, 구역을 저장하고 실제 Room과 전송 대기열에 남는지 확인한다. */
@OptIn(ExperimentalCoroutinesApi::class)
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class OfflinePlacesTest {
    private object Tokens : TokenSource {
        override suspend fun current() = "token"
        override suspend fun refresh(rejected: String?): String? = null
    }

    private val offline = object : SyncApi {
        override suspend fun send(entry: OutboxEntry): SendResult = SendResult.Retry("offline", offline = true)
        override suspend fun changes(cursor: String?): ChangesResult = error("오프라인")
    }
    private val fixtures = PlaceFixtures()
    private lateinit var db: JourneyDatabase
    private lateinit var repository: PlacesRepository
    private lateinit var problems: PlaceProblems
    private lateinit var ids: PlaceIds

    @Before
    fun open() {
        Dispatchers.setMain(UnconfinedTestDispatcher())
        db = Room.inMemoryDatabaseBuilder<JourneyDatabase>(RuntimeEnvironment.getApplication()).setDriver(AndroidSQLiteDriver()).build()
        val places = PlaceStore(db.places())
        val stores = setOf(
            places, PlaceProfileStore(db.placeProfiles()), VisitStore(db.visits(), db.places(), db.userSettings()), VisitDishStore(db.visitDishes(), db.userSettings()),
            WishPlaceStore(db.wishPlaces(), db.userSettings()), PrivateZoneStore(db.privateZones()),
        )
        val engine = SyncEngine(Transactor { block -> db.withWriteTransaction { block() } }, db.outbox(), db.sync(), offline, stores)
        // 아무도 듣지 않는 주소이므로 온라인 요청은 모두 연결 오류로 끝난다
        val base = ApiBase("http://127.0.0.1:1/api/v1/")
        repository = DefaultPlacesRepository(
            db.userSettings(), db.places(), db.visits(), db.visitDishes(), db.wishPlaces(), db.privateZones(), DiscoverSnapshots(db.discoverSnapshots()), places,
            PlacesApiModule.placesApi(NetworkModule.retrofit(NetworkModule.client(Tokens, base), base, ApiJson)), engine, SyncTrigger { },
        )
        problems = PlaceProblems(db.outbox(), engine, SyncTrigger { })
        ids = PlaceIds(db.sync())
        runBlocking {
            db.userSettings().save(UserSettingsRow("a", "ko", "system", "{}"))
            db.places().save(fixtures.cafe.place)
            db.visits().save(fixtures.visit)
            db.visitDishes().save(fixtures.latte)
        }
    }

    @After
    fun close() {
        db.close()
        Dispatchers.resetMain()
    }

    private suspend fun <T : Any> Flow<T?>.until(condition: (T) -> Boolean): T = withTimeout(10_000) { filterNotNull().first(condition) }
    private suspend fun queued(id: String) = db.outbox().forEntity(id).map { it.method to it.path }

    @Test
    fun `평가를 저장한 뒤에 화면을 닫고 대기열에 남긴다`() = runBlocking {
        val model = VisitRatingViewModel("v1", repository, ids)
        val state = model.state.until { it.dishes.isNotEmpty() && it.place != null && it.me != null }
        val closed = CompletableDeferred<Unit>()
        model.save(RatingDraft.of(state.mine).copy(stars = 5, again = 1, verdicts = mapOf("d1" to -1))) { closed.complete(Unit) }
        withTimeout(10_000) { closed.await() }
        val visit = checkNotNull(decode<Visit>(checkNotNull(db.visits().find("v1")).payload))
        assertEquals(mapOf("a" to 5, "b" to 4), visit.ratings.associate { it.userSub to it.stars })
        assertEquals(listOf("a"), decode<VisitDish>(checkNotNull(db.visitDishes().find("d1")).payload)?.dislikedBy)
        assertEquals(listOf("PUT" to "visits/v1/rating"), queued("v1"))
        assertEquals(listOf("PATCH" to "dishes/d1"), queued("d1"))
    }

    @Test
    fun `메뉴를 추가하면 장소의 통화로 저장한다`() = runBlocking {
        val model = VisitRatingViewModel("v1", repository, ids)
        model.state.until { it.place != null }
        model.addDish(" 말차 빙수 ", 900)
        // 화면이 없어도 저장은 계속되므로 상태를 계속 지켜본다
        val added = model.state.until { it.dishes.size == 2 }.dishes.first { it.id != "d1" }
        assertEquals(Triple("말차 빙수", 900L, "JPY"), Triple(added.name, added.price?.minor, added.price?.currency))
        assertEquals(listOf("POST" to "visits/v1/dishes"), queued(added.id))
    }

    @Test
    fun `인터넷이 없어도 상세를 보여 주고 메모와 찜을 저장한다`() = runBlocking {
        val model = PlaceDetailViewModel("p1", repository, problems, ids)
        val first = model.state.until { it.failure != null && it.figures.visits.isNotEmpty() }
        assertEquals(ApiFailure.Offline, first.failure)
        assertEquals(fixtures.cafe.place.name, first.place?.name?.original)
        assertNull(first.online)

        model.saveProfile("", "창가 자리")
        assertEquals("창가 자리", model.state.until { it.memo != null }.memo)
        assertEquals("""{"memo":"창가 자리"}""", db.outbox().forEntity("p1").single().body)

        model.toggleWish()
        val wish = model.state.until { it.wish != null }
        assertTrue(wish.liked)
        model.toggleWish() // 아직 보내지 않은 찜은 대기열에서도 사라진다
        model.state.until { it.wish == null }
        assertEquals(emptyList<Pair<String, String>>(), queued(checkNotNull(wish.wish).id))
    }

    @Test
    fun `구역을 고치면 새로 만든 뒤에 지운다`() = runBlocking {
        db.privateZones().save(fixtures.zone)
        val model = PrivateZonesViewModel(repository, CurrentLocation(RuntimeEnvironment.getApplication()), problems)
        val zone = model.state.until { it.zones.isNotEmpty() }.zones.single()
        model.edit(zone)
        model.save("직장", 300)
        val changed = model.state.until { state -> state.zones.singleOrNull()?.label == "직장" }.zones.single()
        assertEquals(Triple(zone.lat, zone.lng, 300), Triple(changed.lat, changed.lng, changed.radiusM))
        assertEquals(listOf("DELETE" to "private-zones/z1"), queued("z1"))
        assertEquals(listOf("POST" to "private-zones"), queued(changed.id))
        val order = listOf(changed.id, "z1").map { db.outbox().forEntity(it).single().createdAt }
        assertTrue("만들기를 먼저 보낸다", order[0] < order[1])
        assertTrue(listOf(zone.toString(), model.state.value.toString()).none { "${zone.lat}" in it }) // 로그용 문자열에 좌표가 없다
    }

    @Test
    fun `위치 권한이 없으면 지도에서 고르게 한다`() = runBlocking {
        val model = PrivateZonesViewModel(repository, CurrentLocation(RuntimeEnvironment.getApplication()), problems)
        model.state.until { true }
        model.useCurrent()
        assertNull(model.state.until { it.locationFailed }.draft)
        model.pick(30.0, 150.0)
        assertEquals(200, model.state.until { it.draft != null }.draft?.radiusM)
    }
}
