package com.seonology.journey.core.media

import android.content.ContentProvider
import android.content.ContentValues
import android.content.Context
import android.content.Intent
import android.net.Uri
import android.os.ParcelFileDescriptor
import androidx.core.net.toUri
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
    private val fixture = UploadFixture()
    private val db = fixture.db
    private val helper = ShareMediaHelper(fixture.queue, db.trips())
    private val photo = "content://album/photo.jpg".toUri()
    private val video = "content://album/video.mp4".toUri()
    private val heic = "content://album/photo.heic".toUri()
    private val gif = "content://album/photo.gif".toUri()

    @Before
    fun start() {
        Robolectric.setupContentProvider(Album::class.java, "album")
    }

    @After
    fun stop() = fixture.close()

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
        val result = helper.receive(listOf(photo, video, heic, gif))
        assertEquals(ShareResult.Added(added = 3, failed = 1), result)
        assertEquals("3개를 올립니다. 1개는 올릴 수 없는 파일입니다", result.message(context))
        val items = db.uploads().observeActive().first()
        assertEquals(setOf("now"), items.map { it.tripId }.toSet())
        assertEquals(setOf("jpg", "mp4", "heic"), items.map { it.uri.substringAfterLast('.') }.toSet())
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
            "heic" -> "image/heic"
            else -> "image/gif"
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
