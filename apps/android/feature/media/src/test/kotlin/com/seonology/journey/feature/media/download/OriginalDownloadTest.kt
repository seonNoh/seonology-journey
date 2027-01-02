package com.seonology.journey.feature.media.download

import android.content.Context
import android.content.pm.ProviderInfo
import android.provider.MediaStore
import androidx.work.ListenableWorker
import androidx.work.WorkerFactory
import androidx.work.WorkerParameters
import androidx.work.testing.TestListenableWorkerBuilder
import com.seonology.journey.api.model.MediaItem
import com.seonology.journey.api.model.MediaType
import com.seonology.journey.api.model.OriginalState
import com.seonology.journey.core.network.ApiBase
import com.seonology.journey.core.network.ApiJson
import com.seonology.journey.core.network.MediaApi
import com.seonology.journey.core.network.NetworkModule
import com.seonology.journey.feature.media.album.AlbumFixtures
import com.seonology.journey.feature.media.album.waitUntil
import com.seonology.journey.feature.media.photo
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.cancelAndJoin
import kotlinx.coroutines.launch
import kotlinx.coroutines.runBlocking
import mockwebserver3.Dispatcher
import mockwebserver3.MockResponse
import mockwebserver3.MockWebServer
import mockwebserver3.RecordedRequest
import okhttp3.OkHttpClient
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.Robolectric
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import java.util.concurrent.TimeUnit

/** 여행의 원본을 골라 갤러리에 저장하기까지 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class OriginalDownloadTest {
    private val fixtures = AlbumFixtures()
    private val context: Context = fixtures.context
    private val server = MockWebServer()
    private val gallery: FakeGallery =
        Robolectric.buildContentProvider(FakeGallery::class.java).create(ProviderInfo().apply { authority = MediaStore.AUTHORITY }).get()
    private val items = mutableMapOf<String, MediaItem>()
    private val asked = mutableListOf<String>()
    private val tokens = mutableListOf<String?>()
    private var file: (id: String, attempt: Int) -> MockResponse = { id, _ -> MockResponse(200, body = content(id)) }
    private var detail: (String) -> MockResponse = { id -> MockResponse(200, body = detailOf(items.getValue(id))) }
    private var room = Long.MAX_VALUE

    private val planner = DownloadPlanner(context, fixtures.db.trips(), fixtures.db.media(), fixtures.db.albums(), fixtures.engine)
    private val downloader by lazy {
        val api = NetworkModule.retrofit(OkHttpClient(), ApiBase(server.url("/").toString()), ApiJson)
        val store = MediaStoreOriginals(context)
        OriginalDownloader(api.create(MediaApi::class.java), OkHttpClient(), object : OriginalStore by store {
            override fun hasRoomFor(bytes: Long) = bytes < room
        })
    }

    private fun content(id: String) = "original-$id"

    private fun detailOf(item: MediaItem, state: String = "stored") =
        """{"media":${ApiJson.encodeToString(MediaItem.serializer(), item)},"variants":[],"original_url":"${server.url("/file/${item.id}")}",
        "original_state":"$state","is_motion_photo":false,"processing_status":"ready","transaction_ids":[],"burst":[]}"""

    private suspend fun add(id: String, trip: String? = "t1", change: MediaItem.() -> MediaItem = { this }) {
        val item = photo(id, trip = trip).copy(originalName = "$id.jpg", byteSize = content(id).length.toLong()).change()
        items[id] = item
        fixtures.photo(item)
    }

    @Before
    fun start() = runBlocking {
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                val id = request.url.pathSegments.last()
                synchronized(asked) { asked += request.url.encodedPath }
                if (!request.url.encodedPath.startsWith("/file/")) return detail(id)
                tokens += request.headers["Authorization"]
                return file(id, asked.count { it == "/file/$id" })
            }
        }
        server.start()
        fixtures.trip("t1", "겨울 여행")
        add("a")
        add("b")
    }

    @After
    fun stop() {
        server.close()
        fixtures.db.close()
    }

    private val saved get() = gallery.rows.values.map { it.path }
    private suspend fun run(target: DownloadTarget = DownloadTarget.Trip("t1")) = downloader.run(planner.plan(target).files)

    @Test
    fun `원본이 없는 항목과 예약표를 빼고 수를 알린다`() = runBlocking {
        add("pending") { copy(originalState = OriginalState.PENDING) }
        add("skipped") { copy(originalState = OriginalState.SKIPPED) }
        add("voucher") { copy(mediaType = MediaType.VOUCHER) }
        add("other", trip = null)
        val trip = planner.plan(DownloadTarget.Trip("t1"))
        assertEquals(listOf("a", "b"), trip.files.map { it.id })
        assertEquals(1 to 1, trip.pending to trip.skipped)
        assertEquals("Pictures/Journey/겨울 여행/" to "20270110_100000_a.jpg", trip.files[0].folder to trip.files[0].name)
        assertEquals(20L, trip.bytes)

        fixtures.album("album", listOf("other", "b", "voucher", "hidden"))
        assertEquals(setOf("b" to "겨울 여행", "other" to "여행 미지정"), planner.plan(DownloadTarget.Album("album")).files.map { it.id to it.folder.split('/')[2] }.toSet())
        val picked = planner.plan(DownloadTarget.Photos(listOf("voucher", "a", "uploading", "a")))
        assertEquals(setOf("a", "voucher") to 1, picked.files.map { it.id }.toSet() to picked.pending)
    }

    @Test
    fun `내려받은 파일은 모두 여행의 하위 폴더에 있고 내용이 원본과 같다`() = runBlocking {
        assertEquals(DownloadResult(saved = 2), run())
        assertEquals(listOf("Pictures/Journey/겨울 여행/20270110_100000_a.jpg", "Pictures/Journey/겨울 여행/20270110_100000_b.jpg"), saved)
        assertEquals(listOf("original-a", "original-b"), gallery.rows.values.map { it.file.readText() })
        assertTrue(gallery.rows.values.none { it.pending })
        // 자동 올리기는 이 폴더에 바로 든 파일만 촬영한 사진으로 본다.
        val folders = gallery.rows.values.map { it.values.getAsString(MediaStore.MediaColumns.RELATIVE_PATH) }
        assertTrue(folders.all { it.startsWith(DownloadNames.ROOT) && it != DownloadNames.ROOT })
        assertTrue("서명 주소에는 로그인 토큰을 보내지 않는다", tokens.all { it == null })
    }

    @Test
    fun `같은 이름의 파일이 있으면 요청하지 않고 건너뛴다`() = runBlocking {
        run()
        add("c")
        asked.clear()
        assertEquals(DownloadResult(saved = 1, existing = 2), run())
        assertEquals(listOf("/media/c", "/file/c"), asked)
        assertEquals(3, saved.size)
    }

    @Test
    fun `같은 초에 찍은 같은 이름의 사진은 한 장만 골라도 번호가 같다`() = runBlocking {
        add("c") { copy(originalName = "a.jpg", createdAt = "2027-01-12T00:00:00Z") }
        assertEquals(DownloadResult(saved = 1), run(DownloadTarget.Photos(listOf("a"))))
        assertEquals(DownloadResult(saved = 1), run(DownloadTarget.Photos(listOf("c"))))
        assertEquals(DownloadResult(saved = 1, existing = 2), run())
        assertTrue("Pictures/Journey/겨울 여행/20270110_100000_a_2.jpg" in saved)
    }

    @Test
    fun `다시 설치해서 보이지 않는 파일도 두 번 저장하지 않는다`() = runBlocking {
        run()
        gallery.invisible += gallery.rows.keys
        assertEquals(DownloadResult(existing = 2), run())
        assertEquals(2, saved.size)
    }

    @Test
    fun `만료된 주소와 잘린 파일은 다시 받고 그사이 지운 사진은 뺀다`() = runBlocking {
        file = { id, attempt ->
            when {
                id == "a" && attempt == 1 -> MockResponse(403)
                id == "a" && attempt == 2 -> MockResponse(200, body = "orig")
                else -> MockResponse(200, body = content(id))
            }
        }
        add("gone")
        detail = { id -> if (id == "gone") MockResponse(404) else MockResponse(200, body = detailOf(items.getValue(id), if (id == "b") "skipped" else "stored")) }
        assertEquals(DownloadResult(saved = 1, missing = 2), run())
        assertEquals(3, asked.count { it == "/file/a" })
        assertEquals(listOf("original-a"), gallery.rows.values.map { it.file.readText() }) // 잘린 파일은 남지 않는다
    }

    @Test
    fun `한 장이 끝내 실패해도 나머지를 받는다`() = runBlocking {
        file = { id, _ -> if (id == "a") MockResponse(404) else MockResponse(200, body = content(id)) }
        assertEquals(DownloadResult(saved = 1, failed = 1), run())
        assertEquals(1, saved.size)
    }

    @Test
    fun `저장 공간이 부족하거나 연결이 끊기면 멈추고 이어서 받을 수 있다`() = runBlocking {
        room = 5
        assertEquals(DownloadResult(stop = DownloadStop.NO_SPACE), run())
        assertTrue(asked.isEmpty())
        room = Long.MAX_VALUE
        val url = server.url("/")
        server.close()
        assertEquals(DownloadResult(stop = DownloadStop.CONNECTION), run())
        assertTrue(saved.isEmpty())
        assertNotEquals("", url.host)
    }

    @Test
    fun `취소하면 받던 파일을 지운다`() = runBlocking {
        file = { id, _ -> MockResponse.Builder().body(content(id)).bodyDelay(30, TimeUnit.SECONDS).build() }
        val job = launch(Dispatchers.Default) { run() }
        waitUntil("받기 시작") { gallery.rows.isNotEmpty() && asked.any { it.startsWith("/file/") } }
        val started = System.nanoTime()
        job.cancelAndJoin()
        assertTrue("취소가 늦음", TimeUnit.NANOSECONDS.toSeconds(System.nanoTime() - started) < 10)
        assertTrue(saved.isEmpty())
    }

    @Test
    fun `작업은 결과를 남기고 고른 사진의 목록을 지운다`() = runBlocking {
        val target = DownloadTarget.Photos(listOf("a", "uploading"))
        val input = DownloadInput.write(context, target)
        assertEquals(target, DownloadInput.read(context, input))
        val worker = TestListenableWorkerBuilder<OriginalDownloadWorker>(context, input).setWorkerFactory(object : WorkerFactory() {
            override fun createWorker(appContext: Context, workerClassName: String, workerParameters: WorkerParameters): ListenableWorker =
                OriginalDownloadWorker(appContext, workerParameters, planner, downloader)
        }).build()
        val result = worker.doWork()
        assertEquals(DownloadResult(saved = 1, missing = 1), DownloadData.result((result as ListenableWorker.Result.Success).outputData))
        assertNull(DownloadInput.read(context, input)) // 로그아웃한 뒤에 남은 작업도 실행하지 않는다
    }

    @Test
    fun `고른 사진이 많아도 작업에 넣을 수 있고 순서가 달라도 같은 작업이다`() {
        val ids = List(2_000) { java.util.UUID.randomUUID().toString() }
        val target = DownloadTarget.Photos(ids)
        assertEquals(target, DownloadInput.read(context, DownloadInput.write(context, target)))
        assertEquals(target.key, DownloadTarget.Photos(ids.reversed()).key)
        DownloadInput.clear(context)
        assertNull(DownloadInput.read(context, androidx.work.workDataOf("photos" to target.key)))
    }
}
