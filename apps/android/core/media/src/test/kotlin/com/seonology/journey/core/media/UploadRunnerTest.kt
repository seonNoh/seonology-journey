package com.seonology.journey.core.media

import android.net.Uri
import androidx.core.net.toUri
import com.seonology.journey.api.model.UploadRole
import com.seonology.journey.core.database.IdAlias
import com.seonology.journey.core.database.MediaRow
import com.seonology.journey.core.database.OutboxEntry
import com.seonology.journey.core.database.UploadItem
import com.seonology.journey.core.database.UploadLane
import com.seonology.journey.core.media.auto.MediaPreparer
import com.seonology.journey.core.media.auto.PhotoTraits
import com.seonology.journey.core.model.Uuid7
import com.seonology.journey.core.network.StorageException
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.async
import kotlinx.coroutines.awaitCancellation
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withTimeout
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import java.io.File
import java.net.UnknownHostException

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class UploadRunnerTest {
    private val fixture = UploadFixture()
    private val context = fixture.context
    private val db = fixture.db
    private val dao = fixture.dao
    private val sent = fixture.sent
    private val runner = fixture.runner
    private val queue = fixture.queue
    private val failures = mutableMapOf<String, Exception>()

    @Before
    fun start() {
        fixture.send = { job -> failures[text(job)]?.let { throw it } }
    }

    @After
    fun stop() = fixture.close()

    private fun text(job: UploadJob) = job.source.open(0).use { it.readBytes().decodeToString() }
    private suspend fun add(name: String, at: Long, trip: String = "t1") = fixture.add(name, at, trip)
    private suspend fun active() = fixture.active()
    private fun exists(name: String) = File(context.filesDir, "uploads/$name.jpg").exists()

    @Test
    fun `차례로 올리고 앱의 사본을 지운 뒤 동기화를 요청한다`() = runBlocking {
        add("b", 2)
        add("a", 1)
        assertTrue(runner.run())
        assertEquals(listOf("a", "b"), sent)
        assertTrue(active().isEmpty())
        assertFalse(exists("a") || exists("b"))
        assertEquals(1, fixture.synced)
    }

    @Test
    fun `파일 하나의 서버 오류가 다른 파일을 막지 않는다`() = runBlocking {
        add("a", 1)
        add("b", 2)
        failures["a"] = StorageException(500)
        assertFalse(runner.run())
        assertEquals(listOf("b"), sent)
        assertEquals(listOf("storage_500" to 1), active().map { it.lastError to it.attempts })
        assertTrue(exists("a"))
        failures.clear()
        assertTrue(runner.run())
        assertEquals(listOf("b", "a"), sent)
    }

    @Test
    fun `연결이 끊기면 멈추고 모두 남긴다`() = runBlocking {
        add("a", 1)
        add("b", 2)
        failures["a"] = UnknownHostException("offline")
        assertFalse(runner.run())
        assertTrue(sent.isEmpty())
        assertEquals(2, active().count { it.state == UploadItem.QUEUED })
        assertEquals(0, fixture.synced)
    }

    @Test
    fun `다시 보내도 같은 오류와 없어진 파일은 실패로 표시하고 다시 시도하면 보낸다`() = runBlocking {
        add("a", 1)
        add("b", 2)
        failures["a"] = StorageException(400)
        File(context.filesDir, "uploads/b.jpg").delete()
        assertTrue(runner.run())
        assertEquals(listOf("storage_400", "file_missing"), active().map { it.lastError })
        assertEquals(UploadSummary(waiting = 0, failed = 2), queue.summary.first())
        failures.clear()
        queue.retryFailed()
        assertEquals(1, fixture.started)
        assertEquals(UploadSummary(waiting = 2, failed = 0), queue.summary.first())
        runner.run()
        assertEquals(listOf("a"), sent)
    }

    @Test
    fun `아직 서버에 없는 여행의 사진은 여행을 보낸 뒤에 올린다`() = runBlocking {
        val trip = Uuid7.next()
        db.outbox().save(OutboxEntry(opId = "1", entity = "trip", entityId = trip, method = "POST", path = "trips", createdAt = 1))
        add("a", 1, trip)
        assertTrue(runner.run())
        assertTrue(sent.isEmpty())
        db.outbox().delete("1")
        assertTrue(runner.run())
        assertEquals(listOf("a"), sent)
    }

    @Test
    fun `갤러리의 원본은 지우지 않는다`() {
        val outside = File(context.cacheDir, "original.jpg").apply { writeText("x") }
        UploadFiles(context).discard(outside.toUri())
        assertTrue(outside.exists())
    }

    @Test
    fun `새 파일은 번호를 새로 붙여 넣고 전송을 시작한다`() = runBlocking {
        val file = queue.newCaptureFile().apply { writeText("new") }
        queue.enqueueFile("t1", file, "image/jpeg")
        val item = active().single()
        assertEquals("t1", item.tripId)
        assertEquals('7', item.id[14])
        assertEquals('7', item.mediaId[14])
        assertEquals(1, fixture.started)
        runner.run()
        assertEquals(listOf("new"), sent)
    }

    @Test
    fun `로그아웃하면 대기열과 사본을 모두 지운다`() = runBlocking {
        add("a", 1)
        runner.clear { db.wipe() }
        assertTrue(active().isEmpty())
    }

    @Test
    fun `큰 동영상을 보내는 동안 사진을 보낸다`() = runBlocking {
        val started = CompletableDeferred<Unit>()
        val release = CompletableDeferred<Unit>()
        fixture.send = { job ->
            if (job.request.mimeType == "video/mp4") {
                started.complete(Unit)
                release.await()
            }
        }
        fixture.add("video", 1, mime = "video/mp4")
        val video = async(Dispatchers.Default) { runner.runLane(UploadLane(true, true)) }
        withTimeout(10_000) { started.await() }
        add("photo", 2)
        assertTrue(withTimeout(10_000) { runner.runLane(UploadLane(false, false)) })
        assertEquals(listOf("photo"), sent.toList())
        release.complete(Unit)
        assertTrue(withTimeout(10_000) { video.await() })
        assertEquals(listOf("photo", "video"), sent.toList())
    }

    @Test
    fun `자기 조건의 파일만 보낸다`() = runBlocking {
        add("photo", 1)
        fixture.add("video", 2, mime = "video/mp4")
        assertTrue(runner.runLane(UploadLane(true, false)))
        assertTrue(sent.isEmpty())
        assertTrue(runner.runLane(UploadLane(false, false)))
        assertEquals(listOf("photo"), sent.toList())
        assertEquals(listOf(UploadLane(true, true)), dao.lanes())
    }

    @Test
    fun `모바일 데이터로 지금 올리면 사진과 이번만 허용한 파일만 보낸다`() = runBlocking {
        add("photo", 1)
        val video = fixture.add("video", 2, mime = "video/mp4")
        queue.addDerived(
            video,
            listOf(
                DerivedFile(UploadRole.POSTER, fixture.file("poster"), "image/jpeg"), DerivedFile(UploadRole.PLAYBACK, fixture.file("playback", "mp4"), "video/mp4"),
            ),
        )
        queue.allowMetered(active().filter { it.role != "poster" }.map { it.id }) // 허용해도 동영상 원본은 보내지 않는다
        assertTrue(runner.run(metered = true))
        assertEquals(setOf("photo", "playback"), sent.toSet())
        assertTrue(runner.run())
        assertEquals(setOf("photo", "playback", "poster", "video"), sent.toSet())
    }

    @Test
    fun `보내는 사이에 조건이 바뀌어도 두 번 보내지 않는다`() = runBlocking {
        val started = CompletableDeferred<Unit>()
        val release = CompletableDeferred<Unit>()
        fixture.send = { started.complete(Unit); release.await() }
        val item = fixture.add("photo", 1, preferences = UploadPreferences(photosWifiOnly = true))
        val first = async(Dispatchers.Default) { runner.runLane(UploadLane(true, false)) }
        withTimeout(10_000) { started.await() }
        queue.allowMetered(listOf(item.id))
        val second = async(Dispatchers.Default) { runner.runLane(UploadLane(false, false)) }
        release.complete(Unit)
        withTimeout(10_000) { first.await(); second.await() }
        assertEquals(listOf("photo"), sent.toList())
    }

    @Test
    fun `서버가 정한 번호로 함께 준비한 파일을 모두 옮기고 이미 있는 원본은 보내지 않는다`() = runBlocking {
        val original = fixture.add("video", 1, mime = "video/mp4")
        queue.addDerived(original, listOf(DerivedFile(UploadRole.PLAYBACK, fixture.file("playback", "mp4"), "video/mp4")))
        fixture.send = { job ->
            assertEquals(original.id, job.original?.id) // 재생본보다 원본의 정보를 먼저 등록한다
            job.assigned(AssignedMedia("m-existing", originalStored = true))
        }
        assertTrue(runner.runLane(UploadLane(true, false)))
        assertEquals(listOf("playback"), sent.toList())
        val rows = dao.ofMedia("m-existing")
        assertEquals(setOf("original", "playback"), rows.map { it.role }.toSet())
        assertTrue(rows.all { it.state == UploadItem.DONE && it.body().mediaId == "m-existing" })
        assertTrue(File(context.filesDir, "uploads").list()!!.isEmpty()) // 보내지 않은 원본의 사본도 지운다
    }

    @Test
    fun `같은 사진을 두 번 넣으면 나중 것은 지운다`() = runBlocking {
        add("a", 1)
        add("b", 2)
        fixture.send = { job -> job.assigned(AssignedMedia("same")) }
        assertTrue(runner.run())
        assertEquals(1, dao.ofMedia("same").size)
        assertTrue(active().isEmpty())
        assertFalse(exists("a") || exists("b"))
    }

    @Test
    fun `등록한 뒤 바뀐 파일은 보내지 않고 그 파일만 실패로 표시한다`() = runBlocking {
        add("a", 1)
        add("b", 2)
        File(context.filesDir, "uploads/a.jpg").writeText("changed")
        assertTrue(runner.run())
        assertEquals(listOf("file_changed"), active().map { it.lastError })
        assertEquals(listOf("b"), sent.toList())
    }

    @Test
    fun `서버가 되돌아가 501이면 대기열에 남긴다`() = runBlocking {
        add("a", 1)
        failures["a"] = UploadUnavailableException()
        assertFalse(runner.run())
        assertEquals(listOf(UploadItem.QUEUED to "http_501"), active().map { it.state to it.lastError })
    }

    @Test
    fun `완료를 두 번 거절당하면 더 보내지 않는다`() = runBlocking {
        add("a", 1)
        failures["a"] = UploadIncompleteException(400)
        assertFalse(runner.run())
        assertEquals(UploadItem.QUEUED, active().single().state)
        assertTrue(runner.run())
        assertEquals(UploadItem.FAILED, active().single().state)
    }

    @Test
    fun `멈추면 보내던 파일을 끊고 다시 켜면 보낸다`() = runBlocking {
        val started = CompletableDeferred<Unit>()
        fixture.send = { started.complete(Unit); awaitCancellation() }
        val item = add("a", 1)
        val run = async(Dispatchers.Default) { runner.run() }
        withTimeout(10_000) {
            started.await()
            queue.setPaused(listOf(item.id), true)
            assertTrue(run.await())
        }
        assertTrue(sent.isEmpty() && active().single().paused)
        fixture.send = { }
        queue.setPaused(listOf(item.id), false)
        assertTrue(runner.run())
        assertEquals(listOf("a"), sent.toList())
    }

    @Test
    fun `취소하면 대기열과 사본을 지우고 서버에도 알린다`() = runBlocking {
        val item = add("a", 1)
        queue.cancel(listOf(item.mediaId))
        assertTrue(active().isEmpty())
        assertFalse(exists("a"))
        assertEquals(listOf(item.id), fixture.cancelled)
    }

    @Test
    fun `원본 보관 방식에 따라 원본을 건너뛰고 즐겨찾기하면 올린다`() = runBlocking {
        fixture.settings.setOriginals(OriginalPolicy.PLAYBACK)
        val skipped = fixture.add("video", 1, mime = "video/mp4")
        assertEquals(true, skipped.body().originalSkipped)
        assertEquals(listOf(UploadLane(false, false)), dao.lanes()) // 정보만 알리므로 와이파이를 기다리지 않는다
        dao.markDone(skipped.id)
        fixture.settings.setOriginals(OriginalPolicy.FAVORITES)
        db.media().save(MediaRow(skipped.mediaId, "t1", null, null, "video", 1, true, null, true, null, "{}", originalState = "skipped"))
        queue.sendFavorites()
        val again = active().single()
        assertEquals(skipped.id, again.id)
        assertEquals(null, again.body().originalSkipped)
        assertEquals(listOf(UploadLane(true, true)), dao.lanes())
    }

    @Test
    fun `임시 번호의 여행이 저장됐으면 요청 본문의 번호도 바꾼다`() = runBlocking {
        db.sync().saveAlias(IdAlias("temporary", "saved", "trip", 1))
        queue.enqueueFile("temporary", fixture.file("a"), "image/jpeg")
        assertEquals("saved" to "saved", active().single().let { it.tripId to it.body().tripId })
    }

    @Test
    fun `변환하는 동안 공유받은 동영상의 사본을 남긴다`() = runBlocking {
        val asked = mutableListOf<String>()
        UploadFixture(object : MediaPreparer {
            override suspend fun traits(uri: Uri, mimeType: String) = PhotoTraits()
            override suspend fun registered(original: UploadItem) { asked += original.id }
        }).use { f ->
            f.queue.enqueueFile("t1", f.file("one", "mp4"), "video/mp4")
            f.queue.enqueueFile("t1", f.file("two", "mp4"), "video/mp4")
            val (one, two) = f.active().sortedBy { it.uri }
            assertEquals(setOf(one.id, two.id), asked.toSet())
            f.queue.releaseOriginal(one.id)
            assertTrue(f.runner.run())
            val files = File(f.context.filesDir, "uploads")
            assertEquals(listOf("two.mp4"), files.list()!!.toList())
            f.queue.releaseOriginal(two.id)
            assertTrue(files.list()!!.isEmpty())
        }
    }
}
