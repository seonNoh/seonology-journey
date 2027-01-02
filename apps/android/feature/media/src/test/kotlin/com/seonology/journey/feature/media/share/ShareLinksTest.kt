package com.seonology.journey.feature.media.share

import android.content.ClipDescription
import android.content.Context
import android.content.Intent
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.junit4.v2.createComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import androidx.compose.ui.test.printToString
import androidx.lifecycle.viewModelScope
import com.seonology.journey.api.model.ShareLink
import com.seonology.journey.core.network.ApiBase
import com.seonology.journey.core.network.ApiJson
import com.seonology.journey.core.network.MediaApi
import com.seonology.journey.core.network.NetworkModule
import com.seonology.journey.core.sync.AlbumEdits
import com.seonology.journey.core.testing.Devices
import com.seonology.journey.core.testing.JourneyTestContent
import com.seonology.journey.feature.media.album.AlbumFixtures
import com.seonology.journey.feature.media.album.json
import com.seonology.journey.feature.media.album.waitUntil
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.cancelAndJoin
import kotlinx.coroutines.job
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.test.UnconfinedTestDispatcher
import kotlinx.coroutines.test.resetMain
import kotlinx.coroutines.test.setMain
import mockwebserver3.Dispatcher
import mockwebserver3.MockResponse
import mockwebserver3.MockWebServer
import mockwebserver3.RecordedRequest
import okhttp3.OkHttpClient
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode
import org.robolectric.shadows.ShadowLog
import java.io.File
import java.time.Instant

@OptIn(ExperimentalCoroutinesApi::class)
@RunWith(RobolectricTestRunner::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@Config(sdk = [36], qualifiers = Devices.FOLDED)
class ShareLinksTest {
    @get:Rule
    val compose = createComposeRule()

    private val fixtures = AlbumFixtures()
    private val server = MockWebServer()
    private val requests = mutableListOf<Pair<String, String>>()
    private var links = mutableListOf<String>()
    private var createAnswer: () -> MockResponse = { ok(link("new", url = "\"$URL\"")) }
    private lateinit var shares: ShareLinks

    private fun ok(body: String) = MockResponse(200, body = body)

    private fun link(id: String, kind: String = "album", target: String = "album", url: String = "null", expires: String = "2099-01-15T00:00:00Z", revoked: String = "null") =
        """{"id":"$id","kind":"$kind","${kind}_id":"$target","title":"교토","include_plan":false,"allow_original":true,"url":$url,
        "expires_at":"$expires","revoked_at":$revoked,"view_count":3,"created_at":"2027-01-01T00:00:00Z"}"""

    @Before
    fun start() {
        Dispatchers.setMain(UnconfinedTestDispatcher())
        ShadowLog.clear()
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                val body = request.body?.utf8().orEmpty()
                synchronized(requests) { requests += "${request.method} ${request.url.encodedPath}" to body }
                return when (request.method) {
                    "POST" -> createAnswer()
                    "DELETE" -> MockResponse(if (request.url.encodedPath.endsWith("/gone")) 404 else 204)
                    else -> ok("""{"items":[${links.joinToString()}],"nextCursor":null}""")
                }
            }
        }
        server.start()
        val api = NetworkModule.retrofit(OkHttpClient(), ApiBase(server.url("/").toString()), ApiJson)
        shares = ShareLinks(api.create(MediaApi::class.java), fixtures.engine, fixtures.db.outbox())
    }

    private val models = mutableListOf<ShareViewModel>()
    private fun model() = ShareViewModel(album, shares).also { models += it }

    @After
    fun stop() {
        // 조회가 남아 있으면 닫힌 DB를 읽는다.
        runBlocking { models.forEach { it.viewModelScope.coroutineContext.job.cancelAndJoin() } }
        server.close()
        fixtures.db.close()
        Dispatchers.resetMain()
    }

    private val album = ShareTarget.Album("album", "교토")

    @Test
    fun `앨범의 요청에는 일정이 없고 기간은 90일을 넘지 않는다`() = runBlocking {
        shares.create(album, ShareOptions(" 교토 ", days = 365, includePlan = true))
        val sent = json(requests.single { it.first.startsWith("POST") }.second)
        assertEquals(setOf("id", "kind", "title", "album_id", "allow_original", "expires_in_days"), sent.keys)
        assertEquals(listOf("\"교토\"", "90", "false"), listOf("title", "expires_in_days", "allow_original").map { sent.getValue(it).toString() })

        shares.create(ShareTarget.Trip("t1", "여행"), ShareOptions("여행", includePlan = true))
        val trip = json(requests.last { it.first.startsWith("POST") }.second)
        assertEquals(listOf("\"t1\"", "true", "14"), listOf("trip_id", "include_plan", "expires_in_days").map { trip.getValue(it).toString() })
        assertTrue(sent["id"] != trip["id"])
    }

    @Test
    fun `서버에 아직 없는 앨범은 요청하지 않는다`() = runBlocking {
        val change = AlbumEdits.create("새 앨범")
        fixtures.engine.save(change)
        val error = runCatching { shares.create(ShareTarget.Album(change.id, "새 앨범"), ShareOptions("새 앨범")) }.exceptionOrNull()
        assertEquals(ShareFailure.UNSENT, (error as ShareException).reason)
        assertTrue(requests.isEmpty())
    }

    @Test
    fun `이미 없는 링크는 중지한 것으로 보고 서버 오류와 끊긴 연결은 구분한다`() = runBlocking {
        shares.revoke("gone")
        createAnswer = { MockResponse(503) }
        assertEquals(ShareFailure.SERVER, (runCatching { shares.create(album, ShareOptions("교토")) }.exceptionOrNull() as ShareException).reason)
        createAnswer = { MockResponse(400) }
        assertEquals(ShareFailure.GONE, (runCatching { shares.create(album, ShareOptions("교토")) }.exceptionOrNull() as ShareException).reason)
        server.close()
        assertEquals(ShareFailure.OFFLINE, (runCatching { shares.list() }.exceptionOrNull() as ShareException).reason)
    }

    @Test
    fun `주소는 메모리에만 있고 시트를 닫으면 버린다`() = runBlocking {
        links += link("other", target = "다른 앨범")
        val model = model()
        model.load()
        waitUntil("목록") { model.state.value.links?.isEmpty() == true } // 다른 앨범의 링크는 빼고 보여 준다
        links += link("new")
        model.create(ShareOptions("교토"))
        waitUntil("주소") { model.state.value.made != null && !model.state.value.busy }
        assertEquals(URL, model.state.value.made!!.reveal())
        assertTrue(model.state.value.links!!.all { it.url == null })
        assertFalse("상태를 글자로 바꿔도 주소가 없다", TOKEN in model.state.value.toString())

        model.forget()
        assertNull(model.state.value.made)
        assertSavedNowhere()
    }

    @Test
    fun `서버가 주소를 주지 않으면 만든 링크를 중지하도록 안내한다`() = runBlocking {
        createAnswer = { ok(link("new")) }
        links += link("new")
        val model = model()
        model.create(ShareOptions("교토"))
        waitUntil("안내") { model.state.value.madeWithoutUrl && !model.state.value.busy }
        assertNull(model.state.value.made)
        model.revoke("new")
        waitUntil("중지") { model.state.value.stopped && !model.state.value.madeWithoutUrl }
        assertEquals(1, requests.count { it.first == "DELETE /shares/new" })
    }

    @Test
    fun `링크를 중지하면 그 주소도 버린다`() = runBlocking {
        val model = model()
        model.create(ShareOptions("교토"))
        waitUntil("주소") { model.state.value.made != null && !model.state.value.busy }
        model.revoke("new")
        waitUntil("중지") { model.state.value.stopped }
        assertNull(model.state.value.made)
    }

    @Test
    fun `복사와 보내기에만 주소를 넘기고 화면에는 적지 않는다`() {
        val url = ShareUrl(URL)
        val clip = clip(url)
        assertEquals(URL, clip.getItemAt(0).text)
        assertTrue(clip.description.extras.getBoolean(ClipDescription.EXTRA_IS_SENSITIVE))
        assertEquals("", clip.description.label)
        assertEquals(URL, sendIntent(url).getStringExtra(Intent.EXTRA_TEXT))

        compose.setContent { JourneyTestContent { ShareBody(album, ShareState(links = emptyList(), made = url), {}, {}, {}) } }
        compose.onNodeWithText("이 창을 닫으면 다시 볼 수 없습니다", substring = true).assertIsDisplayed()
        assertFalse(TOKEN in compose.onRoot(useUnmergedTree = true).printToString(Int.MAX_VALUE))
        compose.onNodeWithTag("share-send").performClick()
        val chooser = shadowOf(fixtures.context as android.app.Application).nextStartedActivity
        assertEquals(Intent.ACTION_CHOOSER, chooser.action)
        assertSavedNowhere()
    }

    @Test
    fun `일정 포함은 여행에만 있고 공개되는 내용을 안내한다`() {
        var target by mutableStateOf<ShareTarget>(ShareTarget.Trip("t1", "겨울 여행"))
        val made = mutableListOf<ShareOptions>()
        compose.setContent { JourneyTestContent { key(target) { ShareBody(target, ShareState(links = emptyList()), { made += it }, {}, {}) } } }
        compose.onNodeWithText("숙소 외 일반 카드 제목에 적은 내용은 그대로 공개됩니다.").assertIsDisplayed()
        compose.onNodeWithTag("share-plan").performClick()
        compose.onNodeWithTag("share-days-90").performClick()
        compose.onNodeWithTag("share-create").performScrollTo().performClick()
        assertEquals(listOf(ShareOptions("겨울 여행", 90, includePlan = true)), made)

        target = album
        compose.onNodeWithTag("share-plan").assertDoesNotExist()
        compose.onNodeWithTag("share-create").performScrollTo().performClick()
        assertEquals(ShareOptions("교토", 14), made.last()) // 기본은 14일이고 원본과 일정은 꺼져 있다
    }

    @Test
    fun `끝난 링크는 따로 보여 주고 중지할 수 없다`() {
        fun decoded(text: String) = ApiJson.decodeFromString<ShareLink>(text)
        val now = Instant.parse("2027-01-10T00:00:00Z")
        val all = listOf(
            decoded(link("on")), decoded(link("old", expires = "2027-01-09T00:00:00Z")), decoded(link("off", revoked = "\"2027-01-05T00:00:00Z\"")),
        )
        assertEquals(listOf(LinkStatus.ACTIVE, LinkStatus.EXPIRED, LinkStatus.REVOKED), all.map { it.status(now) })
        val stopped = mutableListOf<String>()
        compose.setContent { JourneyTestContent { ShareLinksScreen(ShareState(links = all), { stopped += it }, {}, {}, now) } }
        compose.onNodeWithText("기간 만료").assertIsDisplayed()
        compose.onNodeWithText("중지됨").assertIsDisplayed()
        compose.onNodeWithTag("share-stop").performClick() // 사용 중인 링크 하나에만 있다
        assertTrue(stopped.isEmpty())
        compose.onNodeWithTag("confirm-ok").performClick()
        assertEquals(listOf("on"), stopped)
    }

    /** 앱 폴더의 모든 파일, 전송 대기열, 로그 어디에도 토큰이 없다. */
    private fun assertSavedNowhere() {
        val context: Context = fixtures.context
        val files = listOfNotNull(context.dataDir, context.filesDir, context.cacheDir, context.noBackupFilesDir).flatMap { it.walkTopDown().filter(File::isFile) }
        files.forEach { assertFalse("파일에 주소가 남음: ${it.name}", TOKEN in it.readText(Charsets.ISO_8859_1)) }
        assertNull(runBlocking { fixtures.db.outbox().lastCreatedAt() }) // 전송 대기열을 거치지 않는다
        ShadowLog.getLogs().forEach { log ->
            assertFalse("로그에 주소가 남음: ${log.tag}", TOKEN in "${log.msg}${log.throwable?.stackTraceToString()}")
        }
    }

    private companion object {
        const val TOKEN = "test-token-not-real"
        const val URL = "https://share.invalid/s/$TOKEN"
    }
}
