package com.seonology.journey.core.media

import android.content.ContentProvider
import android.content.ContentValues
import android.content.Context
import android.content.Intent
import android.net.Uri
import android.os.ParcelFileDescriptor
import androidx.core.net.toUri
import androidx.room3.Room
import androidx.room3.withWriteTransaction
import androidx.sqlite.driver.AndroidSQLiteDriver
import com.seonology.journey.core.database.JourneyDatabase
import com.seonology.journey.core.database.Transactor
import com.seonology.journey.core.database.TripRow
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.runBlocking
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Before
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.Robolectric
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.annotation.Config
import java.io.File
import java.time.LocalDate

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36], qualifiers = "ko")
class ShareMediaHelperTest {
    private val context: Context = RuntimeEnvironment.getApplication()
    private val db = Room.inMemoryDatabaseBuilder<JourneyDatabase>(context).setDriver(AndroidSQLiteDriver()).build()
    private val runner = UploadRunner(context, db.uploads(), { _, _ -> }, { _, _ -> false }, {})
    private val queue = UploadQueue(context, Transactor { block -> db.withWriteTransaction { block() } }, db.uploads(), db.sync(), runner) {}
    private val helper = ShareMediaHelper(queue, db.trips())
    private val photo = "content://album/photo.jpg".toUri()
    private val video = "content://album/video.mp4".toUri()
    private val heic = "content://album/photo.heic".toUri()

    @Before
    fun start() {
        Robolectric.setupContentProvider(Album::class.java, "album")
    }

    @After
    fun stop() = db.close()

    private suspend fun trip(id: String, status: String, start: LocalDate) =
        db.trips().save(TripRow(id, id, status, start.toString(), start.plusDays(2).toString(), "Asia/Tokyo", "{}"))

    @Test
    fun `공유 인텐트에서 파일 하나와 여러 개를 읽는다`() {
        assertEquals(listOf(photo), helper.uris(Intent(Intent.ACTION_SEND).putExtra(Intent.EXTRA_STREAM, photo)))
        val many = Intent(Intent.ACTION_SEND_MULTIPLE).putParcelableArrayListExtra(Intent.EXTRA_STREAM, arrayListOf(photo, video, photo))
        assertEquals(listOf(photo, video), helper.uris(many))
        assertEquals(emptyList<Uri>(), helper.uris(Intent(Intent.ACTION_VIEW)))
        assertEquals(emptyList<Uri>(), helper.uris(null))
    }

    @Test
    fun `진행 중인 여행에 넣고 받을 수 없는 형식은 세어서 알린다`() = runBlocking {
        trip("next", "planning", LocalDate.now().plusDays(30))
        trip("now", "ongoing", LocalDate.now())
        val result = helper.receive(listOf(photo, video, heic))
        assertEquals(ShareResult.Added(added = 2, failed = 1), result)
        assertEquals("2개를 올립니다. 1개는 올릴 수 없는 파일입니다", result.message(context))
        val items = db.uploads().observeActive().first()
        assertEquals(setOf("now"), items.map { it.tripId }.toSet())
        assertEquals(setOf("jpg", "mp4"), items.map { it.uri.substringAfterLast('.') }.toSet())
    }

    @Test
    fun `여행이나 파일이 없으면 넣지 않는다`() = runBlocking {
        assertEquals(ShareResult.Empty, helper.receive(emptyList()))
        assertEquals(ShareResult.NoTrip, helper.receive(listOf(photo)))
        assertEquals(ShareResult.Added(1, 0), helper.receive(listOf(photo), tripId = "picked"))
        assertEquals("picked", db.uploads().observeActive().first().single().tripId)
    }

    class Album : ContentProvider() {
        override fun onCreate() = true
        override fun getType(uri: Uri) = when (uri.toString().substringAfterLast('.')) {
            "jpg" -> "image/jpeg"
            "mp4" -> "video/mp4"
            else -> "image/heic"
        }

        override fun openFile(uri: Uri, mode: String): ParcelFileDescriptor {
            val file = File(context!!.cacheDir, uri.lastPathSegment!!).apply { writeText(uri.toString()) }
            return ParcelFileDescriptor.open(file, ParcelFileDescriptor.MODE_READ_ONLY)
        }

        override fun query(uri: Uri, projection: Array<String>?, selection: String?, args: Array<String>?, order: String?) = null
        override fun insert(uri: Uri, values: ContentValues?) = null
        override fun delete(uri: Uri, selection: String?, args: Array<String>?) = 0
        override fun update(uri: Uri, values: ContentValues?, selection: String?, args: Array<String>?) = 0
    }
}
