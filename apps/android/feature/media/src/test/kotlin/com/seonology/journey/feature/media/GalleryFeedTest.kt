package com.seonology.journey.feature.media

import androidx.compose.ui.test.junit4.v2.createComposeRule
import androidx.paging.compose.LazyPagingItems
import androidx.paging.compose.collectAsLazyPagingItems
import androidx.room3.Room
import androidx.sqlite.driver.AndroidSQLiteDriver
import com.seonology.journey.api.model.MediaItem
import com.seonology.journey.api.model.MediaItemPage
import com.seonology.journey.api.model.MediaType
import com.seonology.journey.api.model.Scene
import com.seonology.journey.core.database.JourneyDatabase
import com.seonology.journey.core.network.ApiBase
import com.seonology.journey.core.network.ApiJson
import com.seonology.journey.core.network.JourneyApi
import com.seonology.journey.core.network.NetworkModule
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.flowOf
import kotlinx.coroutines.flow.stateIn
import kotlinx.coroutines.runBlocking
import mockwebserver3.Dispatcher
import mockwebserver3.MockResponse
import mockwebserver3.MockWebServer
import mockwebserver3.RecordedRequest
import okhttp3.OkHttpClient
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.annotation.Config
import java.time.Instant
import java.util.concurrent.CopyOnWriteArrayList

/** 저장소와 가짜 서버를 붙여 격자에 나오는 순서를 확인한다. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class GalleryFeedTest {
    @get:Rule(order = 0)
    val drain = DrainRule()

    @get:Rule(order = 1)
    val compose = createComposeRule()

    private val db = Room.inMemoryDatabaseBuilder<JourneyDatabase>(RuntimeEnvironment.getApplication()).setDriver(AndroidSQLiteDriver()).build()
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Main)
    private val server = MockWebServer()
    private val asked = CopyOnWriteArrayList<RecordedRequest>()

    /** 문장 검색의 답. null이면 오류를 돌려준다. */
    @Volatile
    private var found: List<MediaItem>? = emptyList()
    private val filter = MutableStateFlow(GalleryFilter())
    private val hidden = MutableStateFlow(emptySet<String>())
    private lateinit var photos: LazyPagingItems<GalleryEntry>
    private lateinit var state: StateFlow<GalleryState>

    @Before
    fun start() {
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                asked += request
                val items = found ?: return MockResponse(code = 503)
                return MockResponse(body = ApiJson.encodeToString(MediaItemPage.serializer(), MediaItemPage(items, null)))
            }
        }
        server.start()
    }

    @After
    fun stop() {
        scope.cancel()
        server.close()
        db.close()
    }

    private fun save(vararg items: MediaItem) = runBlocking { items.forEach { db.media().save(it.row()) } }

    private fun open(tripId: String? = null, vararg trips: String = arrayOf("t1")) {
        runBlocking {
            trips.forEach { db.trips().save(trip(it)) }
            db.tripDays().save(day("d1", 1))
        }
        val api = NetworkModule.retrofit(OkHttpClient(), ApiBase(server.url("/").toString()), ApiJson)
        val feed = GalleryFeed(
            tripId, db.trips(), db.tripDays(), db.media(), api.create(JourneyApi::class.java), flowOf(emptyMap()), filter, hidden, scope,
        )
        state = feed.state.stateIn(scope, SharingStarted.Eagerly, GalleryState())
        compose.setContent { photos = feed.photos.collectAsLazyPagingItems() }
    }

    private fun shown() = photos.itemSnapshotList.items.map { if (it is GalleryEntry.Photo) it.item.id else "#" }
    private fun waitFor(vararg keys: String) {
        compose.settle { shown() == keys.toList() }
        assertEquals(keys.toList(), shown())
    }

    @Test
    fun `저장된 사진은 최근 것부터 날짜로 묶고 예약표와 지운 사진은 뺀다`() {
        save(
            photo("a", day = "d1", at = "2027-01-10T01:00:00Z"), photo("b", at = "2027-01-10T02:00:00Z"), photo("c", at = "2027-01-20T01:00:00Z"),
            photo("v", at = "2027-01-15T01:00:00Z", type = MediaType.VOUCHER), photo("x", trip = "other"),
        )
        open()
        waitFor("#", "c", "#", "b", "a")
        hidden.value = setOf("c")
        waitFor("#", "b", "a")
        save(photo("new", at = "2027-01-10T03:00:00Z")) // 동기화로 들어온 사진
        waitFor("#", "new", "b", "a")
        assertTrue(asked.isEmpty())
    }

    @Test
    fun `문장 검색은 서버의 순서를 지키고 저장된 즐겨찾기를 반영한다`() {
        save(photo("a", at = "2027-01-10T01:00:00Z"), photo("b", at = "2027-01-10T02:00:00Z"), photo("c", at = "2027-01-10T03:00:00Z"))
        found = listOf(photo("b"), photo("c"), photo("a"))
        filter.value = GalleryFilter(axis = GalleryAxis.THEME, query = "강가")
        open()
        waitFor("b", "c", "a")
        assertEquals("강가", asked.single().url.queryParameter("q"))
        save(photo("a", at = "2027-01-10T01:00:00Z", favorite = true))
        assertTrue(compose.settle { (photos.itemSnapshotList.items.last() as GalleryEntry.Photo).item.isFavorite })
        assertEquals(listOf("b", "c", "a"), shown())
        assertEquals(1, asked.size) // 사진이 바뀌어도 다시 검색하지 않는다
    }

    @Test
    fun `서버에 연결되지 않으면 저장된 설명에서 찾는다`() {
        save(
            photo("a", scene = Scene.FOOD, caption = "라멘 한 그릇"), photo("b", scene = Scene.SCENERY, caption = "라멘 가게 앞 거리"),
            photo("c", scene = Scene.FOOD, caption = "우동"),
        )
        found = null
        filter.value = GalleryFilter(axis = GalleryAxis.THEME, scene = "food", query = "라멘")
        open()
        waitFor("a")
        assertTrue(compose.settle { state.value.notice == GalleryNotice.SEARCH_OFFLINE })
    }

    @Test
    fun `5천 장이 있어도 보이는 곳의 앞뒤만 읽고 멀리 뛸 수 있다`() {
        runBlocking {
            db.media().save(photo("seed").row())
            repeat(5_000) { db.media().save(photo("p%04d".format(it), at = Instant.ofEpochSecond(1_800_000_000L + it).toString()).row()) }
        }
        open("t1")
        assertTrue(compose.settle { photos.itemCount > 5_000 })
        assertTrue("읽은 수 ${photos.itemSnapshotList.items.size}", photos.itemSnapshotList.items.size < 300)
        compose.runOnIdle { photos[4_000] }
        assertTrue(compose.settle { photos.peek(4_000) != null })
        assertTrue("읽은 수 ${photos.itemSnapshotList.items.size}", photos.itemSnapshotList.items.size <= 482)
        assertTrue(compose.settle { state.value.dates.sumOf { it.count } == 5_001 })
    }
}
