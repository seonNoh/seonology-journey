package com.seonology.journey.core.media.history

import android.Manifest.permission
import android.app.Application
import android.content.ContentProvider
import android.content.ContentValues
import android.content.Context
import android.database.Cursor
import android.database.MatrixCursor
import android.net.Uri
import android.os.ParcelFileDescriptor
import android.provider.MediaStore
import androidx.exifinterface.media.ExifInterface
import com.seonology.journey.core.media.GeoPoint
import com.seonology.journey.core.model.ZoneInfo
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.launch
import kotlinx.coroutines.runBlocking
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.Robolectric
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config
import java.io.File
import java.io.FileNotFoundException
import java.time.Instant

/** 지어낸 사진. 좌표는 바다 위이다. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class PhotoHistoryReaderTest {
    private data class Zone(override val lat: Double, override val lng: Double, override val radiusM: Int) : ZoneInfo

    private val context: Application = RuntimeEnvironment.getApplication()
    private val reader = PhotoHistoryReader(context)
    private val noon = Instant.parse("2020-10-10T03:00:00Z")
    private lateinit var album: Album

    @Before
    fun start() {
        album = Robolectric.setupContentProvider(Album::class.java, MediaStore.AUTHORITY)
    }

    private fun read(zones: List<ZoneInfo> = emptyList(), progress: MutableList<Pair<Int, Int>> = mutableListOf()) =
        runBlocking { reader.read(zones) { done, total -> synchronized(progress) { progress += done to total } } }

    @Test
    fun `카메라 폴더의 사진에서 시각과 위치만 읽는다`() {
        album.add(1, noon, 30.5, 150.25)
        album.add(2, noon.plusSeconds(60), 30.5, 150.25, folder = "Pictures/Screenshots/")
        album.add(3, null, 30.5, 150.25)
        val found = read()
        assertEquals(listOf(HistoryPhoto("content://media/external_primary/images/media/1", noon, GeoPoint(30.5, 150.25))), found.photos)
        assertEquals(1 to 0, found.total to found.withoutLocation)

        val query = album.queries.single()
        assertEquals(listOf("_id", "datetaken"), query.columns) // 파일 이름과 경로는 읽지 않는다
        assertEquals("/external_primary/images/media", query.uri.path) // 동영상은 조회하지 않는다
        assertEquals(listOf("DCIM/Camera/%"), query.args)
        assertEquals("1", album.opened.single().getQueryParameter("requireOriginal"))
    }

    @Test
    fun `위치가 없거나 0,0이거나 열 수 없는 사진은 세기만 한다`() {
        album.add(1, noon, null, null)
        album.add(2, noon, 0.0, 0.0)
        album.add(3, noon, 30.5, 150.25)
        album.add(4, noon, 30.5, 150.25)
        album.broken += 4
        val found = read()
        assertEquals(1, found.photos.size)
        assertEquals(4 to 3, found.total to found.withoutLocation)
        assertNull(PhotoHistoryReader.valid(91.0, 0.0))
        assertNull(PhotoHistoryReader.valid(Double.NaN, 0.0))
        assertEquals(GeoPoint(0.0, 20.0), PhotoHistoryReader.valid(0.0, 20.0)) // 적도
    }

    @Test
    fun `기록 제외 구역 안의 사진은 돌려주지 않는다`() {
        album.add(1, noon, 30.5, 150.25)
        album.add(2, noon, 30.6, 150.25)
        assertEquals(listOf(30.6), read(listOf(Zone(30.5, 150.25, 200))).photos.map { it.location.lat })
    }

    @Test
    fun `진행률은 0에서 시작해 전체 수로 끝난다`() {
        for (id in 1L..45L) album.add(id, noon, null, null)
        val progress = mutableListOf<Pair<Int, Int>>()
        read(progress = progress)
        assertEquals(listOf(0 to 45, 20 to 45, 40 to 45, 45 to 45), progress)
    }

    @Test
    fun `취소하면 다음 사진을 열지 않는다`() = runBlocking {
        for (id in 1L..10L) album.add(id, noon, 30.5, 150.25)
        var finished = false
        val job = launch(start = CoroutineStart.LAZY) {
            reader.read(emptyList()) { _, _ -> }
            finished = true
        }
        album.onOpen = { if (album.opened.size == 3) job.cancel() }
        job.join()
        assertTrue(job.isCancelled && !finished)
        assertEquals(3, album.opened.size)
    }

    @Test
    fun `자동 올리기가 마지막으로 본 세대 번호를 바꾸지 않는다`() {
        val prefs = context.getSharedPreferences("media_scan", Context.MODE_PRIVATE)
        album.add(1, noon, 30.5, 150.25)
        read()
        assertTrue(prefs.all.isEmpty())
        prefs.edit().putString("version", "v").putLong("generation", 7).commit()
        read()
        assertEquals(mapOf("version" to "v", "generation" to 7L), prefs.all)
    }

    @Test
    fun `권한에 따라 읽을 수 있는 범위를 구분한다`() {
        fun access(sdk: Int, vararg granted: String) = PhotoHistoryReader.access(sdk) { it in granted }
        val location = permission.ACCESS_MEDIA_LOCATION
        assertEquals(PhotoAccess.ALL, access(36, permission.READ_MEDIA_IMAGES, location))
        assertEquals(PhotoAccess.SELECTED, access(36, permission.READ_MEDIA_VISUAL_USER_SELECTED, location))
        assertEquals(PhotoAccess.NO_LOCATION, access(36, permission.READ_MEDIA_IMAGES))
        assertEquals(PhotoAccess.DENIED, access(36, location))
        assertEquals(PhotoAccess.DENIED, access(33, permission.READ_MEDIA_VISUAL_USER_SELECTED, location)) // 13에는 없는 권한이다
        assertEquals(PhotoAccess.ALL, access(32, permission.READ_EXTERNAL_STORAGE, location))
        assertEquals(listOf(true, true, false, false), PhotoAccess.entries.map { it.readable })
        assertEquals(listOf(permission.READ_EXTERNAL_STORAGE, location), PhotoHistoryReader.permissions(32))
        assertFalse(PhotoHistoryReader.permissions(36).any { "VIDEO" in it })

        assertEquals(PhotoAccess.DENIED, reader.access())
        shadowOf(context).grantPermissions(permission.READ_MEDIA_IMAGES, location)
        assertEquals(PhotoAccess.ALL, reader.access())
    }

    @Test
    fun `문자열에 좌표가 들어가지 않는다`() {
        album.add(1, noon, 30.5, 150.25)
        assertFalse("30.5" in "${read()}")
    }

    class Album : ContentProvider() {
        class Query(val uri: Uri, val columns: List<String>, val args: List<String>)
        private class Row(val id: Long, val folder: String, val taken: Instant?, val file: File)

        private val rows = mutableListOf<Row>()
        val queries = mutableListOf<Query>()
        val opened = mutableListOf<Uri>()
        val broken = mutableSetOf<Long>()
        var onOpen: () -> Unit = {}

        fun add(id: Long, taken: Instant?, lat: Double?, lng: Double?, folder: String = "DCIM/Camera/") {
            val file = File(context!!.cacheDir, "$id.jpg").apply { writeBytes(JPEG) }
            if (lat != null && lng != null) ExifInterface(file).apply { setLatLong(lat, lng) }.saveAttributes()
            rows += Row(id, folder, taken, file)
        }

        override fun onCreate() = true
        override fun getType(uri: Uri) = "image/jpeg"

        override fun query(uri: Uri, projection: Array<String>?, selection: String?, args: Array<String>?, order: String?): Cursor {
            queries += Query(uri, projection!!.toList(), args!!.toList())
            return MatrixCursor(projection).apply {
                rows.filter { it.taken != null && it.folder.startsWith(args.single().removeSuffix("%")) }.sortedBy { it.taken }
                    .forEach { addRow(arrayOf<Any>(it.id, it.taken!!.toEpochMilli())) }
            }
        }

        override fun openFile(uri: Uri, mode: String): ParcelFileDescriptor {
            opened += uri
            onOpen()
            val id = uri.lastPathSegment!!.toLong()
            if (id in broken) throw FileNotFoundException("$id")
            return ParcelFileDescriptor.open(rows.first { it.id == id }.file, ParcelFileDescriptor.MODE_READ_ONLY)
        }

        override fun insert(uri: Uri, values: ContentValues?) = null
        override fun delete(uri: Uri, selection: String?, args: Array<String>?) = error("읽기만 한다")
        override fun update(uri: Uri, values: ContentValues?, selection: String?, args: Array<String>?) = error("읽기만 한다")
    }

    private companion object {
        /** 내용이 없는 JPEG. 시작, 끝 표시만 있다. */
        val JPEG = byteArrayOf(0xFF.toByte(), 0xD8.toByte(), 0xFF.toByte(), 0xD9.toByte())
    }
}
