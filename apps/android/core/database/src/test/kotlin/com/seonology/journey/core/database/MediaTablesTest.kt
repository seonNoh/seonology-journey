package com.seonology.journey.core.database

import androidx.paging.PagingConfig
import androidx.paging.PagingSource
import androidx.paging.PagingState
import androidx.room3.Room
import androidx.sqlite.driver.AndroidSQLiteDriver
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.test.runTest
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.annotation.Config

/** 앨범, 사진 격자, 올릴 파일, 이동 경로, 자동 올리기의 테이블. 좌표는 모두 지어낸 값이다. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class MediaTablesTest {
    private val db = Room.inMemoryDatabaseBuilder<JourneyDatabase>(RuntimeEnvironment.getApplication())
        .setDriver(AndroidSQLiteDriver()).build()

    @After
    fun close() = db.close()

    private fun media(
        id: String, at: Long = 1, trip: String? = "t", on: String = "2027-01-10", type: String = "photo", favorite: Boolean = false,
        burst: String? = null, primary: Boolean = false, lat: Double? = null, lng: Double? = null, visit: String? = null,
    ) = MediaRow(
        id, trip, null, null, type, at, favorite, burst, primary, null,
        """{"id":"$id","taken_on":"$on","visit_id":${visit?.let { "\"$it\"" }}}""", lat = lat, lng = lng,
    )

    private suspend fun save(vararg rows: MediaRow) = rows.forEach { db.media().save(it) }

    private fun album(id: String, updated: Long = 1, trip: String? = null, cover: String? = null) = AlbumRow(id, id, trip, cover, 0, updated, """{"id":"$id","trip_id":"$trip"}""")

    /** 첫 쪽 */
    private suspend fun PagingSource<Int, MediaRow>.ids(size: Int = 50): List<String> =
        (load(PagingSource.LoadParams.Refresh(null, size, false)) as PagingSource.LoadResult.Page).data.map { it.id }

    @Test
    fun `앨범의 순서를 통째로 바꾸고 표지와 사진 수는 받은 사진으로 정한다`() = runTest {
        save(media("m1"), media("m2"), media("m3"))
        db.albums().save(album("old", updated = 1), listOf("m3", "m1", "m3", "later"))
        db.albums().save(album("new", updated = 2, trip = "t", cover = "m2"), listOf("m1"))
        db.albums().save(album("empty", updated = 0), emptyList())
        assertEquals(listOf("m3", "m1", "later"), db.albums().mediaIds("old")) // 두 번 나온 사진은 앞의 것만
        assertEquals(listOf("new" to 1, "old" to 2, "empty" to 0), db.albums().observeAll().first().map { it.album.id to it.count })
        assertEquals(listOf("m2", "m3", null), db.albums().observeAll().first().map { it.coverPayload?.substringAfter("\"id\":\"")?.take(2) })
        assertEquals(listOf("new"), db.albums().observeTrip("t").first().map { it.album.id })
        assertEquals(listOf("m3", "m1"), db.albums().observeMedia("old").first().map { it.id })
        assertEquals(listOf("m3", "m1"), db.albums().pageMedia("old").ids())
        assertEquals(listOf("new", "old"), db.albums().observeContaining("m1").first().map { it.id })

        // 늦게 온 사진은 정해진 자리에 나온다.
        save(media("later"))
        db.albums().save(album("old", updated = 3), null)
        assertEquals(listOf("m3", "m1", "later"), db.albums().observeMedia("old").first().map { it.id })
        db.albums().save(album("old", updated = 3), listOf("later", "m3"))
        assertEquals(listOf("later", "m3"), db.albums().mediaIds("old"))

        db.albums().delete("old")
        assertNull(db.albums().observe("old").first())
        assertTrue(db.albums().mediaIds("old").isEmpty())
        assertEquals(4, db.media().observeCount().first()) // 사진은 남는다
    }

    @Test
    fun `격자는 최근 사진부터 나누어 읽고 날짜별 수와 조건이 같다`() = runTest {
        save(
            media("a", 400, on = "2027-01-11"), media("b", 300, burst = "g", primary = true), media("c", 310, burst = "g"),
            media("d", 200, trip = "u", favorite = true), media("e", 100, on = "2027-01-09", type = "video"),
        )
        val dao = db.media()
        assertEquals(listOf("a", "c", "b", "d", "e"), dao.page().ids())
        assertEquals(listOf("a", "b", "e"), dao.page(tripId = "t", collapse = true).ids())
        assertEquals(listOf("d"), dao.page(favorite = true).ids())
        assertEquals(listOf("e"), dao.page(mediaType = "video").ids())
        assertEquals(listOf(MediaDate("2027-01-11", 1), MediaDate("2027-01-10", 3), MediaDate("2027-01-09", 1)), dao.observeDates().first())
        assertEquals(listOf(MediaDate("2027-01-11", 1), MediaDate("2027-01-10", 1), MediaDate("2027-01-09", 1)), dao.observeDates(tripId = "t", collapse = true).first())
        assertEquals(listOf("b", "c"), dao.observeBurst("g").first().map { it.id })
        assertEquals(4, dao.observeCount("t").first())

        // 다음 쪽은 앞쪽에 이어진다.
        val source = dao.page()
        val first = source.load(PagingSource.LoadParams.Refresh(null, 2, false)) as PagingSource.LoadResult.Page
        val second = source.load(PagingSource.LoadParams.Append(first.nextKey!!, 2, false)) as PagingSource.LoadResult.Page
        assertEquals(listOf("a", "c", "b", "d"), (first.data + second.data).map { it.id })
        assertEquals(0, source.getRefreshKey(PagingState(listOf(first), 0, PagingConfig(2), 0)))
    }

    @Test
    fun `지도에는 범위 안의 위치가 있는 사진만 나오고 방문의 사진은 찍은 순서이다`() = runTest {
        save(
            media("in", 2, lat = 10.5, lng = 20.5, visit = "v"), media("edge", 3, trip = "u", lat = 10.0, lng = 20.0), media("out", lat = 50.0, lng = 20.5),
            media("none", 1, visit = "v"),
        )
        assertEquals(listOf("edge", "in"), db.media().within(10.0, 20.0, 11.0, 21.0).map { it.id })
        assertEquals(listOf("in"), db.media().within(10.0, 20.0, 11.0, 21.0, "t").map { it.id })
        assertEquals(listOf("none", "in"), db.media().observeVisit("v").first().map { it.id })
    }

    private fun upload(
        id: String, media: String = id, at: Long = 1, role: String = "original", wifi: Boolean = false, charging: Boolean = false,
        priority: Int = UploadItem.PRIORITY_NORMAL, mime: String = "image/jpeg", trip: String? = null, state: String = UploadItem.QUEUED,
    ) = UploadItem(
        id, media, role, "file:///$id", """{"media_id":"$media","mime_type":"$mime","trip_id":"$trip"}""", 10, wifi, charging,
        state = state, createdAt = at, tripId = trip, priority = priority,
    )

    @Test
    fun `먼저 보낼 파일부터 고르고 조건이 다른 작업은 서로의 파일을 막지 않는다`() = runTest {
        val dao = db.uploads()
        dao.saveAll(
            listOf(
                upload("video", at = 1, wifi = true, charging = true, priority = UploadItem.PRIORITY_VIDEO_ORIGINAL, mime = "video/mp4"),
                upload("playback", "video", 1, "playback", wifi = true, priority = UploadItem.PRIORITY_PLAYBACK),
                upload("photo", at = 5), upload("poster", "video", 1, "poster"),
            ),
        )
        assertEquals("poster", dao.next(wifi = true, charging = true, now = 0)?.id)
        assertEquals(listOf("poster", "playback", "video"), dao.ofMedia("video").map { it.id })
        assertEquals(listOf(UploadLane(false, false), UploadLane(true, false), UploadLane(true, true)), dao.lanes())
        assertEquals("playback", dao.nextInLane(wifi = true, charging = false, now = 0)?.id)
        assertEquals("video", dao.nextInLane(wifi = true, charging = true, now = 0)?.id)
        dao.markDone("poster")
        dao.markDone("photo")
        assertNull(dao.next(wifi = false, charging = false, now = 0))

        // 「이번만 허용」하면 와이파이를 기다리지 않는다.
        dao.setAllowMetered(listOf("playback"), true)
        assertEquals("playback", dao.next(wifi = false, charging = false, now = 0)?.id)
        assertEquals(listOf(UploadLane(false, false), UploadLane(true, true)), dao.lanes())

        dao.setPaused("playback", true)
        assertNull(dao.next(wifi = false, charging = true, now = 0))
        dao.setAllPaused(false)
        dao.retryLater("playback", 500, "http_503")
        assertNull(dao.next(wifi = false, charging = true, now = 499))
        assertEquals(500L, dao.nextAttemptAt(0))
        assertEquals(1, dao.next(wifi = false, charging = true, now = 500)?.attempts)
        dao.wake()
        assertEquals("playback", dao.next(wifi = false, charging = true, now = 0)?.id)
        assertTrue(dao.find("playback")!!.allowMetered) // 다시 시도해도 허용은 남는다

        dao.markFailed("playback", "storage_400")
        assertNull(dao.nextInLane(wifi = false, charging = false, now = 0))
        dao.retry("playback")
        assertEquals(UploadItem.QUEUED to 0, dao.find("playback")!!.let { it.state to it.attempts })
        dao.retry("photo")
        assertEquals(UploadItem.DONE, dao.find("photo")?.state) // 보낸 파일은 다시 보내지 않는다
    }

    @Test
    fun `사진의 와이파이 조건만 바꾸고 서버에 이미 있는 사진의 번호로 옮긴다`() = runTest {
        val dao = db.uploads()
        dao.saveAll(
            listOf(
                upload("photo"), upload("video", mime = "video/mp4"), upload("poster", "video", role = "poster"), upload("sent", "saved", state = UploadItem.DONE),
                upload("savedPoster", "saved", role = "poster"),
            ),
        )
        dao.setPhotosNeedWifi(true)
        assertEquals(mapOf("photo" to true, "video" to false, "poster" to false, "savedPoster" to false), dao.observeActive().first().associate { it.id to it.needsWifi })
        assertEquals(setOf("file:///photo", "file:///sent"), dao.knownUris(listOf("file:///photo", "file:///sent", "file:///none")).toSet())
        assertEquals(listOf("sent"), dao.sentOriginals(listOf("saved", "photo", "video")).map { it.id })

        // 같은 종류가 이미 있으면 옮기지 않고 돌려준다.
        assertEquals(setOf("video", "poster"), dao.moveMedia("video", "saved").map { it.id }.toSet())
        assertTrue(dao.ofMedia("video").isEmpty())
        assertEquals(emptyList<UploadItem>(), dao.moveMedia("photo", "other"))
        assertEquals("other" to true, dao.find("photo")!!.let { it.mediaId to ("\"media_id\":\"other\"" in it.request) })
        assertEquals(emptyList<UploadItem>(), dao.moveMedia("other", "other"))
        assertEquals(1, dao.ofMedia("other").size)
    }

    private fun point(at: Long, segment: Int, trip: String = "t") = TrackPointRow(tripId = trip, recordedAtMs = at, lat = 10.123456, lng = 20.654321, accuracyM = 5.0, segment = segment)

    @Test
    fun `위치를 묶음으로 바꾸며 지우고 여행을 보낸 뒤에 보낸다`() = runTest {
        db.trackPoints().add(listOf(point(30, 2), point(10, 1), point(20, 1), point(5, 1, "u")))
        assertEquals(listOf(10L, 20L, 30L), db.trackPoints().ofTrip("t").map { it.recordedAtMs })
        assertEquals(30L to 2, db.trackPoints().last("t")?.let { it.recordedAtMs to it.segment })
        assertEquals(listOf("t", "u"), db.trackPoints().trips())

        db.trackBatches().pack("t", 1, TrackBatchRow("b1", "t", "{}", createdAt = 1))
        db.trackBatches().pack("u", 1, null)
        assertEquals(listOf(30L), db.trackPoints().ofTrip("t").map { it.recordedAtMs })
        assertEquals(listOf("t"), db.trackPoints().trips())

        val create = OutboxEntry(opId = "op", entity = "trip", entityId = "t", method = "POST", path = "trips", createdAt = 1)
        db.outbox().save(create)
        assertNull(db.trackBatches().next(100))
        db.outbox().delete("op")
        assertEquals("b1", db.trackBatches().next(100)?.id)
        db.trackBatches().save(TrackBatchRow("b1", "t", "{}", attempts = 1, nextAttemptAt = 200, createdAt = 1))
        assertNull(db.trackBatches().next(100))
        assertEquals(200L, db.trackBatches().nextAttemptAt(100))
        db.trackBatches().save(TrackBatchRow("b1", "t", "{}", TrackBatchRow.FAILED, 9, createdAt = 1))
        assertEquals(TrackBatchCounts(0, 1), db.trackBatches().observeCounts().first())
        db.trackBatches().retryFailed()
        assertEquals(TrackBatchCounts(1, 0), db.trackBatches().observeCounts().first())
        db.trackBatches().delete("b1")
        assertEquals(TrackBatchCounts(0, 0), db.trackBatches().observeCounts().first())
    }

    private fun scan(uri: String, at: Long, state: String, trip: String? = null) = ScanItemRow(uri, at, "image/jpeg", 10, null, null, trip, state)

    @Test
    fun `사람이 제외한 사진은 다시 묻지 않고 앞뒤 시간의 사진을 찾는다`() = runTest {
        val dao = db.scanItems()
        dao.addNew(listOf(scan("1", 100, ScanItemRow.ASK), scan("2", 200, ScanItemRow.UPLOAD, "t"), scan("3", 300, ScanItemRow.ASK)))
        dao.setState(listOf("1"), ScanItemRow.SKIP)
        dao.addNew(listOf(scan("1", 100, ScanItemRow.ASK)))
        assertEquals(listOf("3"), dao.observeAsking().first().map { it.uri })
        assertEquals(listOf("2"), dao.uploadedBetween(200, 300).map { it.uri })
        assertEquals(listOf("3"), dao.askingBetween(100, 300).map { it.uri })
        dao.assign(listOf("3"), "t")
        assertEquals(0, dao.observeAskingCount().first())
        assertEquals(listOf("2", "3"), dao.uploadedBetween(0, 999).map { it.uri })
        dao.addNew(listOf(scan("old", 1, ScanItemRow.ASK)))
        dao.deleteBefore(250)
        assertEquals(setOf("3", "old"), dao.findAll(listOf("1", "2", "3", "old")).map { it.uri }.toSet())
        dao.delete(listOf("3"))
        assertNull(dao.find("3"))
        dao.clear()
        assertNull(dao.find("old"))
    }

    @Test
    fun `여행의 임시 번호를 모든 표와 저장된 본문에서 바꾼다`() = runTest {
        db.albums().save(album("a", trip = "temporary"), listOf("m"))
        db.trackPoints().add(listOf(point(1, 1, "temporary")))
        db.trackBatches().save(TrackBatchRow("b", "temporary", "{}", createdAt = 1))
        db.scanItems().save(listOf(scan("1", 1, ScanItemRow.ASK, "temporary"), scan("2", 1, ScanItemRow.ASK)))
        db.uploads().save(upload("u", trip = "temporary"))
        db.albums().moveTrip("temporary", "saved")
        db.trackPoints().moveTrip("temporary", "saved")
        db.trackBatches().moveTrip("temporary", "saved")
        db.scanItems().moveTrip("temporary", "saved")
        db.uploads().moveTrip("temporary", "saved")
        assertEquals("saved" to """{"id":"a","trip_id":"saved"}""", db.albums().find("a")?.let { it.tripId to it.payload })
        assertEquals(1, db.trackPoints().ofTrip("saved").size)
        assertEquals("saved", db.trackBatches().next(1)?.tripId)
        assertEquals(listOf("saved", null), db.scanItems().findAll(listOf("1", "2")).sortedBy { it.uri }.map { it.tripId })
        assertEquals("saved" to true, db.uploads().find("u")!!.let { it.tripId to ("\"trip_id\":\"saved\"" in it.request) })
    }

    @Test
    fun `좌표가 든 행을 문자열로 바꿔도 좌표가 나오지 않는다`() {
        val rows = listOf(
            point(1, 1), TrackRow("t", "t", null, "me", "walk", 1, 2, 3, """{"polyline":"abc10.123456"}"""), TrackBatchRow("b", "t", "10.123456", createdAt = 1),
            ScanItemRow("content://1", 1, "image/jpeg", 1, 10.123456, 20.654321, null, ScanItemRow.ASK), MediaPoint("m", 10.123456, 20.654321, 1, false),
        )
        rows.forEach { assertFalse(it.toString(), Regex("10\\.1|20\\.6").containsMatchIn(it.toString())) }
    }
}
