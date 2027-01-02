package com.seonology.journey.core.media

import android.content.Context
import android.database.sqlite.SQLiteDatabase
import androidx.core.net.toUri
import androidx.room3.Room
import androidx.room3.withWriteTransaction
import androidx.sqlite.driver.AndroidSQLiteDriver
import androidx.work.OneTimeWorkRequestBuilder
import androidx.work.WorkInfo
import androidx.work.WorkManager
import androidx.work.Worker
import androidx.work.WorkerParameters
import androidx.work.testing.WorkManagerTestInitHelper
import com.seonology.journey.api.model.MediaUploadCreateRequest
import com.seonology.journey.core.database.JourneyDatabase
import com.seonology.journey.core.database.Transactor
import com.seonology.journey.core.database.UploadItem
import com.seonology.journey.core.network.ApiJson
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.runBlocking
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
import java.io.File
import java.util.UUID
import java.util.concurrent.TimeUnit

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class LegacyUploadMigratorTest {
    private val context: Context = RuntimeEnvironment.getApplication()
    private val db = Room.inMemoryDatabaseBuilder<JourneyDatabase>(context).setDriver(AndroidSQLiteDriver()).build()
    private val dao = db.uploads()
    private val migrator = LegacyUploadMigrator(context, Transactor { block -> db.withWriteTransaction { block() } }, dao, FakeSettings())
    private var old: SQLiteDatabase? = null

    @Before
    fun start() = WorkManagerTestInitHelper.initializeTestWorkManager(context)

    @After
    fun stop() {
        old?.close()
        db.close()
    }

    /** 1.15.1이 만든 테이블. 앱이 갑자기 꺼진 것처럼 WAL을 본문에 합치지 않고 연 채로 둔다. */
    private fun createOld(): SQLiteDatabase {
        val file = context.getDatabasePath("journey.db").apply { parentFile!!.mkdirs() }
        return SQLiteDatabase.openOrCreateDatabase(file, null).also {
            old = it
            it.enableWriteAheadLogging()
            it.execSQL(
                "CREATE TABLE IF NOT EXISTS `upload_queue` (`id` TEXT NOT NULL, `tripId` TEXT NOT NULL, `localPath` TEXT NOT NULL, " +
                    "`mimeType` TEXT NOT NULL, `mediaType` TEXT NOT NULL, `byteSize` INTEGER NOT NULL, `sha256` TEXT, `state` TEXT NOT NULL, " +
                    "`attempts` INTEGER NOT NULL, `lastError` TEXT, `mediaId` TEXT, `createdAt` INTEGER NOT NULL, PRIMARY KEY(`id`))",
            )
        }
    }

    private fun SQLiteDatabase.upload(name: String, state: String, at: Long, mime: String = "image/jpeg", write: Boolean = true): File {
        val file = File(context.filesDir, "uploads/$name").apply { parentFile!!.mkdirs() }
        if (write) file.writeText(name)
        execSQL(
            "INSERT INTO upload_queue VALUES (?,?,?,?,?,?,?,?,?,?,?,?)",
            arrayOf<Any?>(UUID.randomUUID().toString(), "trip-$name", file.path, mime, "photo", 1, null, state, 3, null, null, at),
        )
        return file
    }

    private suspend fun moved() = dao.observeActive().first()

    @Test
    fun `대기와 실패 3건을 새 번호로 옮기고 이미 올린 사본과 옛 자료를 지운다`() = runBlocking {
        val oldDb = createOld()
        val waiting = listOf(oldDb.upload("a.jpg", "queued", 10), oldDb.upload("b.jpg", "failed", 20), oldDb.upload("c.mp4", "queued", 30, "video/mp4"))
        val sent = listOf(oldDb.upload("d.jpg", "done", 5), oldDb.upload("e.jpg", "duplicate", 6))
        oldDb.upload("gone.jpg", "queued", 40, write = false)
        val map = File(context.filesDir, "maps/x.png").apply { parentFile!!.mkdirs(); writeText("x") }
        context.getSharedPreferences("journey_ui", Context.MODE_PRIVATE).edit().putString("theme_mode", "DARK").commit()
        val oldIds = oldDb.rawQuery("SELECT id FROM upload_queue", null).use { row -> buildList { while (row.moveToNext()) add(row.getString(0)) } }

        assertEquals(LegacyResult(moved = 3, missing = 1, theme = "dark"), migrator.migrate())

        val items = moved()
        assertEquals(waiting.map { it.toUri().toString() }, items.map { it.uri })
        assertEquals(listOf("trip-a.jpg", "trip-b.jpg", "trip-c.mp4"), items.map { it.tripId })
        assertEquals(listOf(10L, 20L, 30L), items.map { it.createdAt })
        assertTrue(items.all { it.state == UploadItem.QUEUED && it.attempts == 0 && it.lastError == null })
        val ids = items.flatMap { listOf(it.id, it.mediaId) }
        assertEquals(6, ids.toSet().size)
        assertTrue(ids.all { UUID.fromString(it).version() == 7 && it !in oldIds })
        items.zip(waiting).forEach { (item, file) ->
            val request = ApiJson.decodeFromString(MediaUploadCreateRequest.serializer(), item.request)
            assertEquals(listOf(item.id, item.mediaId, sha256Hex(file)), listOf(request.id, request.mediaId, request.sha256Hex))
            assertEquals(file.length(), request.byteSize)
        }
        assertTrue(waiting.all { it.exists() })
        assertTrue(sent.none { it.exists() })
        assertFalse(map.exists())
        listOf("journey.db", "journey.db-wal", "journey.db-shm").forEach { assertFalse(it, context.getDatabasePath(it).exists()) }
    }

    @Test
    fun `WAL에만 있는 행도 읽는다`() = runBlocking {
        createOld().upload("a.jpg", "queued", 1)
        assertTrue(context.getDatabasePath("journey.db-wal").length() > 0)
        assertEquals(1, migrator.migrate()?.moved)
    }

    @Test
    fun `저장한 뒤 앱이 꺼져 다시 실행해도 두 번 넣지 않는다`() = runBlocking {
        val file = createOld().upload("a.jpg", "queued", 1)
        dao.save(uploadItem("trip-a.jpg", file, "image/jpeg", sha256Hex(file), 1))
        assertEquals(0, migrator.migrate()?.moved)
        assertEquals(1, moved().size)
    }

    @Test
    fun `옛 DB가 없으면 아무것도 하지 않고 읽지 못하면 지우지 않는다`() = runBlocking {
        assertNull(migrator.migrate())
        val broken = context.getDatabasePath("journey.db").apply { parentFile!!.mkdirs(); writeText("not a database ".repeat(200)) }
        assertNull(migrator.migrate())
        assertTrue(broken.exists())
    }

    @Test
    fun `1_15_1의 예약 작업만 취소한다`() {
        val work = WorkManager.getInstance(context)
        listOf("journey-upload", "journey-departure", "sync").forEach {
            work.enqueueUniqueWork(it, androidx.work.ExistingWorkPolicy.KEEP, OneTimeWorkRequestBuilder<Idle>().setInitialDelay(1, TimeUnit.DAYS).build()).result.get()
        }
        LegacyUploadMigrator.cancelLegacyWork(context)
        fun state(name: String) = work.getWorkInfosForUniqueWork(name).get().single().state
        assertEquals(WorkInfo.State.CANCELLED, state("journey-upload"))
        assertEquals(WorkInfo.State.CANCELLED, state("journey-departure"))
        assertEquals(WorkInfo.State.ENQUEUED, state("sync"))
    }

    @Test
    fun `화면 모드를 소문자로 읽고 고른 적이 없으면 null이다`() {
        val prefs = context.getSharedPreferences("journey_ui", Context.MODE_PRIVATE)
        assertNull(LegacyTheme.saved(context))
        listOf("SYSTEM" to "system", "LIGHT" to "light", "DARK" to "dark", "PINK" to null).forEach { (old, new) ->
            prefs.edit().putString("theme_mode", old).commit()
            assertEquals(new, LegacyTheme.saved(context))
        }
    }

    class Idle(context: Context, parameters: WorkerParameters) : Worker(context, parameters) {
        override fun doWork() = Result.success()
    }
}
