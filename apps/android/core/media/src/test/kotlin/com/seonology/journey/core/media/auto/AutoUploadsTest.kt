package com.seonology.journey.core.media.auto

import android.net.Uri
import com.seonology.journey.core.database.ScanItemRow
import com.seonology.journey.core.database.UploadItem
import com.seonology.journey.core.media.GeoPoint
import com.seonology.journey.core.media.UploadFixture
import com.seonology.journey.core.media.history.PhotoAccess
import kotlinx.coroutines.runBlocking
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertThrows
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import java.io.File
import java.time.Duration
import java.time.Instant
import java.time.LocalDate
import java.time.ZoneId

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class AutoUploadsTest {
    private val f = UploadFixture()
    private val gallery = FakeMediaStore.install()
    private val harbor = GeoPoint(35.0, 139.0)
    private val far = GeoPoint(43.0, 141.0)
    private val now = Instant.now()
    private val today = LocalDate.now(ZoneId.of("Asia/Tokyo"))

    @Before
    fun start() = runBlocking {
        f.settings.setAuto(true)
        f.trip("t1", today.minusDays(2), today.plusDays(2), harbor)
    }

    @After
    fun stop() = f.close()

    private fun ago(minutes: Long) = now.minus(Duration.ofMinutes(minutes))

    private fun shoot(name: String, at: Instant, location: GeoPoint? = harbor, mime: String = "image/jpeg", path: String = "DCIM/Camera/", pending: Boolean = false): Uri =
        gallery.add(name, at, path, mime, pending = pending).also { f.facts[it.toString()] = MediaFacts(location = location) }

    private suspend fun queued() = f.active().map { it.uri }.toSet()
    private suspend fun state(uri: Uri) = f.scanned(uri)?.state

    @Test
    fun `처음 켜면 진행 중인 여행의 사진만 한 번 찾고 그전의 사진은 열어 보지도 않는다`() = runBlocking {
        val old = (1..30L).map { shoot("old$it", now.minus(Duration.ofDays(30 + it))) }
        f.trip("done", today.minusDays(60), today.minusDays(40), harbor, status = "completed")
        val during = shoot("during", ago(120))
        f.scanner.begin()
        f.auto.scan()
        assertEquals(setOf(during.toString()), queued())
        assertEquals(listOf(during.toString()), f.inspected)
        assertTrue(old.all { f.scanned(it) == null })

        val later = shoot("later", ago(1))
        f.auto.scan()
        assertEquals(setOf(during.toString(), later.toString()), queued())
    }

    @Test
    fun `저장된 번호가 없어도 모든 사진을 찾지 않는다`() = runBlocking {
        f.trip("done", today.minusDays(31), today.minusDays(29), harbor, status = "completed")
        shoot("old", now.minus(Duration.ofDays(30)))
        f.auto.scan()
        assertTrue(queued().isEmpty() && f.inspected.isEmpty())
    }

    @Test
    fun `등록하지 못하면 다음에 같은 사진을 다시 찾는다`() = runBlocking {
        f.scanner.begin()
        f.auto.scan()
        val photo = shoot("a", ago(5))
        f.failSaves = true
        assertThrows(IllegalStateException::class.java) { runBlocking { f.auto.scan() } }
        assertTrue(queued().isEmpty())
        f.failSaves = false
        f.auto.scan()
        assertEquals(setOf(photo.toString()), queued())
        f.auto.scan()
        assertEquals(1, f.active().size)
    }

    @Test
    fun `위치가 없는 사진은 먼저 처리한 사진과도 비교한다`() = runBlocking {
        f.scanner.begin()
        shoot("placed", ago(200))
        f.auto.scan()
        val near = shoot("near", ago(150), null)
        val apart = shoot("apart", ago(60), null)
        f.auto.scan()
        assertEquals(ScanItemRow.UPLOAD, state(near))
        assertEquals(ScanItemRow.ASK, state(apart))
        // 나중에 찍은 사진의 위치로 먼저 찾은 사진의 여행이 정해진다
        shoot("after", ago(20))
        f.auto.scan()
        assertEquals(ScanItemRow.UPLOAD, state(apart))
        assertEquals(4, queued().size)
    }

    @Test
    fun `여행지 밖의 사진은 확인을 기다리고 고르면 올린다`() = runBlocking {
        f.scanner.begin()
        val one = shoot("one", ago(10), far)
        val two = shoot("two", ago(9), far)
        f.auto.scan()
        assertTrue(queued().isEmpty())
        assertEquals(listOf(ScanItemRow.ASK, ScanItemRow.ASK), listOf(state(one), state(two)))
        assertEquals(0, f.auto.upload(listOf(one.toString()), "t1"))
        f.auto.exclude(listOf(two.toString()))
        f.auto.scan()
        assertEquals(setOf(one.toString()), queued())
        assertEquals(listOf(ScanItemRow.UPLOAD, ScanItemRow.SKIP), listOf(state(one), state(two)))
    }

    @Test
    fun `화면 캡처와 내려받은 사진은 찾지 않는다`() = runBlocking {
        f.scanner.begin()
        shoot("shot", ago(10), path = "Pictures/Screenshots/")
        gallery.add("downloaded", ago(10), "Pictures/Journey/trip/", owner = f.context.packageName)
        f.auto.scan()
        assertTrue(queued().isEmpty() && f.inspected.isEmpty())
    }

    @Test
    fun `저장하는 중이던 동영상은 다 찍은 뒤에 찾는다`() = runBlocking {
        f.scanner.begin()
        val video = shoot("video", ago(10), mime = "video/mp4", pending = true)
        shoot("photo", ago(9))
        f.auto.scan()
        assertEquals(1, queued().size)
        gallery.publish(video)
        f.auto.scan()
        assertTrue(video.toString() in queued())
        assertEquals(true to true, f.active().first { it.uri == video.toString() }.let { it.needsWifi to it.needsCharging })
    }

    @Test
    fun `사진 목록이 새로 만들어져도 모든 사진을 찾지 않는다`() = runBlocking {
        shoot("old", now.minus(Duration.ofDays(1)))
        f.scanner.begin()
        f.scanner.finish(f.scanner.next(emptyList()))
        gallery.version = "v2"
        gallery.generation = 1
        val fresh = shoot("fresh", ago(1))
        f.auto.scan()
        assertEquals(setOf(fresh.toString()), queued())
    }

    @Test
    fun `꺼져 있거나 모든 사진을 읽을 수 없으면 찾지 않고 번호도 넘기지 않는다`() = runBlocking {
        f.scanner.begin()
        val photo = shoot("a", ago(5))
        f.access = PhotoAccess.SELECTED
        f.auto.scan()
        f.settings.setAuto(false)
        f.access = PhotoAccess.ALL
        f.auto.scan()
        assertTrue(queued().isEmpty())
        f.settings.setAuto(true)
        f.auto.scan()
        assertEquals(setOf(photo.toString()), queued())
    }

    @Test
    fun `지운 사진은 건너뛰고 나머지를 올린다`() = runBlocking {
        f.scanner.begin()
        gallery.remove(shoot("gone", ago(6)))
        val kept = shoot("kept", ago(5))
        f.auto.scan()
        assertEquals(setOf(kept.toString()), queued())
    }

    @Test
    fun `앱 카메라로 찍은 사진은 갤러리에 저장하고 자동 올리기가 다시 넣지 않는다`() = runBlocking {
        f.scanner.begin()
        val temporary = f.file("capture")
        f.queue.enqueueCaptured("t1", temporary, "image/jpeg")
        val row = gallery.rows().single()
        assertEquals(listOf("Pictures/Journey/", "0", "image/jpeg"), listOf(row["relative_path"], row["is_pending"], row["mime_type"]))
        assertTrue(!temporary.exists())
        val item = f.active().single()
        assertTrue(item.uri.startsWith("content://media/"))
        f.auto.scan()
        assertEquals(1, f.active().size)
        assertTrue(f.runner.run())
        assertEquals(listOf("capture"), f.sent.toList())
        assertEquals(UploadItem.DONE, f.dao.find(item.id)?.state)
        assertTrue(File(f.context.cacheDir, "gallery-${row["_id"]}").exists()) // 올린 뒤에도 갤러리에 남는다
    }

    @Test
    fun `갤러리에 저장하지 못하면 앱의 사본을 올린다`() = runBlocking {
        gallery.failInserts = true
        f.queue.enqueueCaptured("t1", f.file("capture"), "image/jpeg")
        assertTrue(f.active().single().uri.startsWith("file:"))
        assertTrue(f.runner.run())
        assertEquals(listOf("capture"), f.sent.toList())
    }

    @Test
    fun `기록에 좌표를 남기지 않는다`() {
        val facts = MediaFacts(location = GeoPoint(35.1234, 139.5678))
        assertTrue("35.1234" !in facts.toString())
        assertNull(MediaFacts().location)
    }
}
