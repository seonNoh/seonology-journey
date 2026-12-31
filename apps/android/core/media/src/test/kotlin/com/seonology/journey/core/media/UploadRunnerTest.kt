package com.seonology.journey.core.media

import android.content.Context
import androidx.core.net.toUri
import androidx.room3.Room
import androidx.room3.withWriteTransaction
import androidx.sqlite.driver.AndroidSQLiteDriver
import com.seonology.journey.core.database.JourneyDatabase
import com.seonology.journey.core.database.OutboxEntry
import com.seonology.journey.core.database.Transactor
import com.seonology.journey.core.database.UploadItem
import com.seonology.journey.core.model.Uuid7
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.runBlocking
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.annotation.Config
import java.io.File
import java.net.UnknownHostException

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class UploadRunnerTest {
    private val context: Context = RuntimeEnvironment.getApplication()
    private val db = Room.inMemoryDatabaseBuilder<JourneyDatabase>(context).setDriver(AndroidSQLiteDriver()).build()
    private val dao = db.uploads()
    private val sent = mutableListOf<String>()
    private val failures = mutableMapOf<String, Exception>()
    private var synced = 0
    private var started = 0
    private lateinit var runner: UploadRunner
    private lateinit var queue: UploadQueue

    @Before
    fun start() {
        runner = UploadRunner(
            context, dao,
            transport = { job, onSent ->
                val name = job.source.open(0).use { it.readBytes().decodeToString() }
                failures[name]?.let { throw it }
                sent += name
                onSent(job.request.byteSize)
            },
            posters = { _, _ -> false },
            sync = { synced++ },
        )
        queue = UploadQueue(context, Transactor { block -> db.withWriteTransaction { block() } }, dao, db.sync(), runner) { started++ }
    }

    @After
    fun stop() = db.close()

    private suspend fun add(name: String, at: Long, trip: String = "t1"): UploadItem {
        val file = File(context.filesDir, "uploads/$name.jpg").apply { parentFile!!.mkdirs(); writeText(name) }
        return uploadItem(trip, file, "image/jpeg", sha256Hex(file), at).also { dao.save(it) }
    }

    private suspend fun active() = dao.observeActive().first()
    private fun exists(name: String) = File(context.filesDir, "uploads/$name.jpg").exists()

    @Test
    fun `차례로 올리고 앱의 사본을 지운 뒤 동기화를 요청한다`() = runBlocking {
        add("b", 2)
        add("a", 1)
        assertTrue(runner.run())
        assertEquals(listOf("a", "b"), sent)
        assertTrue(active().isEmpty())
        assertFalse(exists("a") || exists("b"))
        assertEquals(1, synced)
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
        assertEquals(0, synced)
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
        assertEquals(1, started)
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
        assertEquals(1, started)
        runner.run()
        assertEquals(listOf("new"), sent)
    }

    @Test
    fun `로그아웃하면 대기열과 사본을 모두 지운다`() = runBlocking {
        add("a", 1)
        runner.clear { db.wipe() }
        assertTrue(active().isEmpty())
    }
}
