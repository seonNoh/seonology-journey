package com.seonology.journey.core.media.convert

import android.content.Context
import android.content.pm.ServiceInfo
import android.net.Uri
import android.os.Build
import androidx.core.net.toFile
import androidx.core.net.toUri
import androidx.work.NetworkType
import androidx.work.WorkManager
import androidx.work.testing.WorkManagerTestInitHelper
import com.seonology.journey.api.model.MediaUploadCreateRequest
import com.seonology.journey.api.model.UploadRole
import com.seonology.journey.core.database.UploadItem
import com.seonology.journey.core.media.UploadFixture
import com.seonology.journey.core.media.auto.MediaPreparer
import com.seonology.journey.core.media.auto.PhotoTraits
import com.seonology.journey.core.media.face.FaceFinder
import com.seonology.journey.core.media.face.FaceScorer
import com.seonology.journey.core.media.face.FaceTraits
import com.seonology.journey.core.media.motion.MotionPhotos
import com.seonology.journey.core.media.motion.MotionSample
import com.seonology.journey.core.network.ApiBase
import com.seonology.journey.core.network.ApiJson
import com.seonology.journey.core.network.MediaApiModule
import com.seonology.journey.core.network.NetworkModule
import com.seonology.journey.core.network.TokenSource
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.runBlocking
import mockwebserver3.Dispatcher
import mockwebserver3.MockResponse
import mockwebserver3.MockWebServer
import mockwebserver3.RecordedRequest
import okio.Buffer
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.annotation.Config
import org.robolectric.util.ReflectionHelpers
import java.io.File
import java.io.IOException
import java.util.concurrent.CopyOnWriteArrayList

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class ConvertRunnerTest {
    private val context: Context = RuntimeEnvironment.getApplication()
    private val waiting = object : MediaPreparer { // 전송 쪽이 변환이 끝나기를 기다리게 한다
        override suspend fun traits(uri: Uri, mimeType: String) = PhotoTraits()
        override suspend fun registered(original: UploadItem) = Unit
    }
    private val upload = UploadFixture(waiting)
    private val dao = upload.dao
    private val store = ConvertStore(context)
    private val dir = File(context.noBackupFilesDir, "convert")
    private val sent = File(context.filesDir, "uploads")
    private val clips = FakeClips()
    private val server = MockWebServer()
    private val web = WebVideos(server)
    private var free = Long.MAX_VALUE / 4
    private val files = ConvertFiles(dir) { free }
    private var clean = true
    private lateinit var runner: ConvertRunner

    /** 만드는 파일의 내용은 원본의 내용 뒤에 종류를 붙인 것이다. */
    private class FakeClips : ClipMaker {
        val made = CopyOnWriteArrayList<String>()
        var before: suspend (String) -> Unit = {}

        private suspend fun make(kind: String, source: Uri, target: File) {
            made += kind
            before(kind)
            target.writeText(source.toFile().readText() + "-$kind")
        }

        override suspend fun playback(source: Uri, target: File) = make("playback", source, target).let { ClipSize(1920, 1080) }
        override suspend fun preview(source: Uri, target: File) = make("preview", source, target).let { ClipSize(640, 360) }
        override suspend fun poster(source: Uri, target: File) = make("poster", source, target).let { true }
    }

    /** 웹에서 올린 동영상의 목록, 상세, 원본 파일을 돌려주는 서버 */
    private class WebVideos(private val server: MockWebServer) : Dispatcher() {
        val bytes = "0123456789".toByteArray()
        val log = CopyOnWriteArrayList<RecordedRequest>()
        var ids = listOf("m1")
        var state = ""","original_state":"stored""""
        var mime = "video/quicktime"
        var variants = "[]"
        var broken = false

        private fun item(id: String) = """{"id":"$id","trip_id":"t1","uploader_sub":"s","media_type":"video","sha256_hex":"0","mime_type":"$mime",
            "byte_size":${bytes.size},"ai_status":"done","ai_tags":[],"is_group_primary":true,"is_favorite":false,"created_at":"2027-01-01T00:00:00Z","version":1$state}"""

        override fun dispatch(request: RecordedRequest): MockResponse {
            log += request
            val path = request.url.encodedPath
            val id = path.substringAfterLast('/')
            return when {
                path.endsWith("/media") -> json("""{"items":[${ids.joinToString(",") { item(it) }}],"next_cursor":null}""")
                path.startsWith("/file/") -> {
                    val from = request.headers["Range"]?.removePrefix("bytes=")?.removeSuffix("-")?.toInt() ?: 0
                    val body = bytes.copyOfRange(from, if (broken) bytes.size - 3 else bytes.size)
                    MockResponse.Builder().code(if (from > 0) 206 else 200).body(Buffer().write(body)).build()
                }
                else -> json(
                    """{"media":${item(id)},"variants":$variants,"original_state":"stored","is_motion_photo":false,"processing_status":"ready",
                    "transaction_ids":[],"burst":[],"original_url":"${server.url("/file/$id")}"}""",
                )
            }
        }

        private fun json(text: String) = MockResponse.Builder().code(200).setHeader("Content-Type", "application/json").body(text).build()
        val downloads get() = log.filter { it.url.encodedPath.startsWith("/file/") }
    }

    @Before
    fun start() {
        WorkManagerTestInitHelper.initializeTestWorkManager(context)
        server.dispatcher = web
        server.start()
        val base = ApiBase(server.url("/api/v1/").toString())
        val tokens = object : TokenSource {
            override suspend fun current() = "token"
            override suspend fun refresh(rejected: String?): String? = null
        }
        val retrofit = NetworkModule.retrofit(NetworkModule.client(tokens, base), base, NetworkModule.json())
        runner = ConvertRunner(
            context, dao, store, files, clips, MotionPhotos(context), DerivedUploads(dao, upload.queue) { clean }, upload.queue, NetworkModule.journeyApi(retrofit),
            MediaApiModule.mediaApi(retrofit), OriginalDownload(NetworkModule.plainClient()),
        )
    }

    @After
    fun stop() {
        server.close()
        upload.close()
    }

    private suspend fun original(id: String = "o1", mediaId: String = "m1", state: String = UploadItem.QUEUED, skipped: Boolean? = null): UploadItem {
        val file = File(sent, "$id.mp4").apply { parentFile!!.mkdirs(); writeText("video") }
        val request = MediaUploadCreateRequest(id, mediaId, UploadRole.ORIGINAL, "video/mp4", file.length(), "0".repeat(64), tripId = "t1", originalSkipped = skipped)
        val item = UploadItem(
            id, mediaId, "original", file.toUri().toString(), ApiJson.encodeToString(MediaUploadCreateRequest.serializer(), request), file.length(),
            needsWifi = true, needsCharging = true, state = state, createdAt = 1, tripId = "t1", priority = UploadItem.PRIORITY_VIDEO_ORIGINAL,
        )
        dao.save(item)
        store.save(ConvertJob(ConvertKind.LOCAL, id))
        return item
    }

    private suspend fun derived(mediaId: String = "m1") = dao.ofMedia(mediaId).filter { it.role != "original" }
    private fun job(id: String = "o1", kind: ConvertKind = ConvertKind.LOCAL) = store.find(kind, id)
    private fun local(foreground: Boolean = false) = runBlocking { runner.local { foreground } }
    private fun web(foreground: Boolean = false) = runBlocking { runner.web { foreground } }
    private fun left() = dir.listFiles().orEmpty().map { it.name }
    private fun interrupt(run: () -> Unit) = try { run() } catch (_: CancellationException) { }

    @Test
    fun `포스터, 재생본, 미리보기를 와이파이 조건으로 등록한다`() = runBlocking {
        val original = original()
        assertTrue(local())

        val items = derived()
        assertEquals(listOf("poster", "playback", "preview"), items.map { it.role })
        assertEquals(listOf(0, 1, 2), items.map { it.priority })
        assertTrue(items.all { it.needsWifi && !it.needsCharging && it.tripId == "t1" })
        val playback = ApiJson.decodeFromString(MediaUploadCreateRequest.serializer(), items[1].request)
        assertEquals("video-playback", items[1].uri.toUri().toFile().readText())
        assertEquals(listOf(items[1].id, "m1", "video/mp4", 14L, 1920), playback.run { listOf(id, mediaId, mimeType, byteSize, widthPx) })
        assertEquals("image/jpeg", ApiJson.decodeFromString(MediaUploadCreateRequest.serializer(), items[0].request).mimeType)
        assertEquals("원본은 바뀌지 않는다", "video", original.uri.toUri().toFile().readText())
        assertEquals(3, upload.started)
        assertNull(job())
        assertEquals(emptyList<String>(), left())
    }

    @Test
    fun `위치가 남은 동영상은 등록하지 않고 세 번 뒤에 그만둔다`() = runBlocking {
        original()
        clean = false
        assertFalse(local())
        assertEquals(listOf("poster"), derived().map { it.role })
        assertFalse(local())
        assertTrue(local())
        assertNull(job())
        assertEquals(listOf("poster"), derived().map { it.role })
        assertEquals(setOf("o1.mp4", "o1.released", derived().single().uri.toUri().toFile().name), sent.list()!!.toSet())
        assertEquals(emptyList<String>(), left())
    }

    @Test
    fun `변환하는 동안 사진의 번호가 바뀌면 새 번호로 등록한다`() = runBlocking {
        original()
        clips.before = { if (it == "playback") dao.moveMedia("m1", "m2") }
        assertTrue(local())
        assertEquals(listOf("poster", "playback", "preview"), derived("m2").map { it.role })
        assertTrue(derived("m2").all { ApiJson.decodeFromString(MediaUploadCreateRequest.serializer(), it.request).mediaId == "m2" })
    }

    @Test
    fun `변환하는 동안 사진을 지우면 등록하지 않는다`() = runBlocking {
        original()
        clips.before = { dao.deleteMedia("m1") }
        assertTrue(local())
        assertEquals(emptyList<UploadItem>(), derived())
        assertEquals(listOf("o1.mp4"), sent.list()!!.filter { it.endsWith("mp4") || it.endsWith("jpg") })
    }

    @Test
    fun `두 번 중단되면 앱이 보일 때만 이어서 하고 만든 파일은 다시 만들지 않는다`() = runBlocking {
        original()
        clips.before = { if (it == "playback") throw CancellationException() }
        interrupt { local() }
        interrupt { local() }
        assertEquals(2, job()!!.interruptions)
        clips.made.clear()
        assertTrue("백그라운드에서 다시 등록하지 않는다", local())
        assertEquals(emptyList<String>(), clips.made)

        clips.before = {}
        assertTrue(local(foreground = true))
        assertEquals(listOf("playback", "preview"), clips.made)
        assertEquals(listOf("poster", "playback", "preview"), derived().map { it.role })
    }

    @Test
    fun `공간이 모자라면 미루고 실패로 세지 않는다`() = runBlocking {
        original()
        free = 4
        repeat(4) { assertFalse(local()) }
        assertEquals(ConvertJob(ConvertKind.LOCAL, "o1"), job())
        assertEquals(emptyList<String>(), clips.made)
        free = 5
        assertTrue(local())
    }

    @Test
    fun `먼저 전송한 원본의 사본은 변환한 뒤에 지운다`() = runBlocking {
        val original = original(state = UploadItem.DONE)
        assertTrue(local())
        assertFalse(original.uri.toUri().toFile().exists())
        assertEquals(3, derived().size)
    }

    @Test
    fun `원본을 보관하지 않는 동영상을 변환하지 못하면 원본을 올린다`() = runBlocking {
        val original = original(state = UploadItem.DONE, skipped = true)
        clips.before = { if (it == "playback") throw IOException() }
        repeat(3) { local() }
        val now = dao.find("o1")!!
        assertEquals(UploadItem.QUEUED to null, now.state to ApiJson.decodeFromString(MediaUploadCreateRequest.serializer(), now.request).originalSkipped)
        assertTrue(original.uri.toUri().toFile().exists())
    }

    @Test
    fun `공유받은 모션 포토의 동영상은 전송하기 전에 꺼내 둔다`() = runBlocking {
        val photo = TestClip.file(context.filesDir, "motion.jpg", MotionSample.photo("clip"))
        val preparer = ConvertPreparer(context, store, files, MotionPhotos(context), FaceScorer(NoFaces))
        assertEquals(PhotoTraits(isMotionPhoto = true), preparer.traits(photo.toUri(), "image/jpeg"))
        val request = MediaUploadCreateRequest("p1", "m1", UploadRole.ORIGINAL, "image/jpeg", 1, "0".repeat(64), isMotionPhoto = true)
        val item = UploadItem(
            "p1", "m1", "original", photo.toUri().toString(), ApiJson.encodeToString(MediaUploadCreateRequest.serializer(), request), 1,
            needsWifi = false, needsCharging = false, createdAt = 1,
        )
        dao.save(item)
        preparer.registered(item)
        preparer.registered(item) // 앱을 시작할 때 다시 부른다
        assertTrue(photo.delete())
        assertTrue(local())
        assertEquals("motion", derived().single().role)
        assertTrue(derived().single().uri.toUri().toFile().readText().endsWith("clip-playback"))
        assertEquals(emptyList<String>(), left())
    }

    private object NoFaces : FaceFinder {
        override suspend fun isReady() = false
        override suspend fun find(photo: Uri) = emptyList<FaceTraits>()
    }

    @Test
    fun `변환할 파일이 없으면 알림을 띄우지 않는다`() = runBlocking {
        var shown = 0
        assertTrue(runner.local { shown++; true })
        web.ids = emptyList()
        runner.web { shown++; true }
        assertEquals(0, shown)
    }

    @Test
    fun `웹 동영상을 내려받아 포스터와 재생본을 등록하고 임시 파일을 지운다`() = runBlocking {
        web()
        val items = derived()
        assertEquals(listOf("poster", "playback"), items.map { it.role })
        assertEquals(listOf("0123456789-poster", "0123456789-playback"), items.map { it.uri.toUri().toFile().readText() })
        assertTrue(items.all { it.needsWifi && !it.needsCharging && it.tripId == "t1" })
        assertEquals("true", web.log.first().url.queryParameter("needs_playback"))
        assertNull("서명 주소에 토큰을 보내지 않는다", web.downloads.single().headers["Authorization"])
        assertEquals(emptyList<String>(), left())

        web() // 아직 전송하지 않아 서버의 목록에 남아 있다
        assertEquals(1, web.downloads.size)
    }

    @Test
    fun `포스터가 서버나 대기열에 있으면 재생본만 만든다`() = runBlocking {
        web.variants = """[{"kind":"poster","url":"https://r2.test/p","mime_type":"image/jpeg","byte_size":1}]"""
        web()
        assertEquals(listOf("playback"), derived().map { it.role })

        web.variants = "[]"
        web.ids = listOf("m2")
        clips.before = { if (it == "playback") throw IOException() }
        web()
        assertEquals(listOf("poster"), derived("m2").map { it.role })
        clips.before = {}
        clips.made.clear()
        web()
        assertEquals(listOf("playback"), clips.made)
        assertEquals(listOf("poster", "playback"), derived("m2").map { it.role })
    }

    @Test
    fun `여유 공간이 원본의 두 배보다 적으면 미룬다`() = runBlocking {
        free = 19
        web()
        assertEquals(0, web.downloads.size)
        assertEquals(emptyList<UploadItem>(), derived())
        assertEquals(0, job("m1", ConvertKind.WEB)!!.run { interruptions + failures })
        free = 20
        web()
        assertEquals(2, derived().size)
    }

    @Test
    fun `끊긴 곳부터 이어 받고 끊긴 것은 실패로 세지 않는다`() = runBlocking {
        web.broken = true
        web()
        assertEquals(listOf("m1.part"), left())
        assertEquals(0, job("m1", ConvertKind.WEB)!!.failures)
        web.broken = false
        web()
        assertEquals("bytes=7-", web.downloads.last().headers["Range"])
        assertEquals("0123456789-playback", derived().last().uri.toUri().toFile().readText())
    }

    @Test
    fun `웹 동영상은 한 번에 하나씩 변환하고 실패한 파일이 다음 파일을 막지 않는다`() = runBlocking {
        web.ids = listOf("m1", "m2")
        clips.before = { if (clips.made.size == 1) throw IOException() else assertEquals(1, left().count { it.endsWith(".part") } - 1) }
        web()
        assertEquals(1, job("m1", ConvertKind.WEB)!!.failures)
        assertEquals(2, derived("m2").size)
        clips.before = { throw IOException() }
        repeat(4) { web() }
        assertTrue(job("m1", ConvertKind.WEB)!!.gaveUp)
        assertEquals(5, clips.made.size) // m1 세 번, m2의 포스터와 재생본
        assertEquals(emptyList<String>(), left())
    }

    @Test
    fun `변환할 필요가 없는 동영상은 내려받지 않는다`() = runBlocking {
        web.state = "" // 3.7.0 서버는 조건을 모르고 모든 사진을 돌려준다
        web()
        web.state = ""","original_state":"pending""""
        web()
        web.state = ""","original_state":"stored""""
        web.mime = "image/jpeg"
        web()
        web.mime = "video/mp4"
        web.variants = """[{"kind":"playback","url":"https://r2.test/p","mime_type":"video/mp4","byte_size":1}]""" // 다른 휴대폰이 먼저 변환했다
        web()
        web.variants = "[]"
        original() // 이 휴대폰의 원본으로 변환할 차례이다
        web()
        assertEquals(0, web.downloads.size)
        assertEquals(emptyList<String>(), clips.made)
    }

    @Test
    fun `로그아웃하면 대기열과 임시 파일을 지운다`() = runBlocking {
        original()
        web.broken = true
        web()
        runner.clear()
        assertEquals(emptyList<ConvertJob>(), ConvertKind.entries.flatMap(store::all))
        assertFalse(dir.exists())
    }

    @Test
    fun `웹 동영상은 와이파이에서 충전할 때만 변환한다`() {
        val queue = ConvertQueue(context, store, runner)
        fun work(name: String) = WorkManager.getInstance(context).getWorkInfosForUniqueWork(name).get()
        queue.watch()
        assertEquals(NetworkType.UNMETERED to true, work("convert-web").single().constraints.run { requiredNetworkType to requiresCharging() })
        queue.resume()
        assertEquals(0, work("convert-local").size + work("convert-web-now").size)
        store.save(ConvertJob(ConvertKind.LOCAL, "o1"))
        queue.resume()
        assertEquals(NetworkType.NOT_REQUIRED to true, work("convert-local").single().constraints.run { requiredNetworkType to requiresBatteryNotLow() })
        store.save(ConvertJob(ConvertKind.WEB, "m1", interruptions = 2))
        queue.resume()
        assertEquals(1, work("convert-web-now").size)
    }

    @Test
    fun `안드로이드 15부터 mediaProcessing을 쓴다`() {
        fun type(sdk: Int): Int {
            ReflectionHelpers.setStaticField(Build.VERSION::class.java, "SDK_INT", sdk)
            return ConvertWorker.serviceType()
        }
        try {
            assertEquals(ServiceInfo.FOREGROUND_SERVICE_TYPE_DATA_SYNC, type(34))
            assertEquals(ServiceInfo.FOREGROUND_SERVICE_TYPE_MEDIA_PROCESSING, type(35))
        } finally {
            ReflectionHelpers.setStaticField(Build.VERSION::class.java, "SDK_INT", 36)
        }
    }
}
