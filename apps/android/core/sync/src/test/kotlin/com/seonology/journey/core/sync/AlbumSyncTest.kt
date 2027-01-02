package com.seonology.journey.core.sync

import androidx.room3.Room
import androidx.room3.withWriteTransaction
import androidx.sqlite.driver.AndroidSQLiteDriver
import com.seonology.journey.api.model.Album
import com.seonology.journey.api.model.Track
import com.seonology.journey.core.database.JourneyDatabase
import com.seonology.journey.core.database.OutboxEntry
import com.seonology.journey.core.database.ScanItemRow
import com.seonology.journey.core.database.TrackBatchRow
import com.seonology.journey.core.database.TrackPointRow
import com.seonology.journey.core.database.Transactor
import com.seonology.journey.core.network.ApiBase
import com.seonology.journey.core.network.ApiJson
import com.seonology.journey.core.network.NetworkModule
import com.seonology.journey.core.network.TokenSource
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.runBlocking
import kotlinx.serialization.json.JsonObject
import mockwebserver3.MockWebServer
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.annotation.Config

/** 실제 Room과 실제 HTTP 요청으로 앨범, 이동 경로, 사진의 새 칸을 확인한다. 좌표는 모두 지어낸 값이다. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class AlbumSyncTest {
    private val db = Room.inMemoryDatabaseBuilder<JourneyDatabase>(RuntimeEnvironment.getApplication()).setDriver(AndroidSQLiteDriver()).build()
    private val journey = FakeJourneyServer()
    private val server = MockWebServer()
    private lateinit var engine: SyncEngine

    private val tokens = object : TokenSource {
        override suspend fun current() = "token"
        override suspend fun refresh(rejected: String?): String? = null
    }

    @Before
    fun start() {
        server.dispatcher = journey
        server.start()
        val base = ApiBase(server.url("/api/v1/").toString())
        val stores = setOf(TripStore(db.trips()), TripDayStore(db.tripDays()), MediaStore(db.media()), AlbumStore(db.albums()), TrackStore(db.tracks()))
        engine = SyncModule.engine(
            Transactor { block -> db.withWriteTransaction { block() } }, db.outbox(), db.sync(), db.uploads(), db.receiptUploads(), db.visitBatches(),
            db.albums(), db.trackPoints(), db.trackBatches(), db.scanItems(),
            SyncModule.api(NetworkModule.client(tokens, base), base, stores), stores,
        )
        (1..5).forEach { journey.store(Entities.MEDIA, "m$it", json("""{"media_type":"photo","taken_at":"2027-01-10T0$it:00:00Z"}""")) }
    }

    @After
    fun stop() {
        server.close()
        db.close()
    }

    private fun json(text: String): JsonObject = parse(text)
    private suspend fun problems() = db.outbox().observeProblems().first()
    private suspend fun ids(id: String = ALBUM) = db.albums().mediaIds(id)
    private fun savedIds(id: String = ALBUM) = album(journey.row(Entities.ALBUM, id)).mediaIds
    private fun album(row: JsonObject) = ApiJson.decodeFromString<Album>(JsonObject(row + json("""{"created_by":"me","updated_at":"2027-01-10T00:00:00Z"}""")).toString())

    private suspend fun sync() {
        assertEquals(SyncOutcome.Done, engine.run())
        assertEquals(emptyList<OutboxEntry>(), problems())
    }

    private suspend fun seed(vararg ids: String = arrayOf("m1", "m2", "m3")) {
        journey.store(
            Entities.ALBUM, ALBUM,
            json("""{"title":"교토","trip_id":"trip","cover_media_id":"m2","item_count":${ids.size},"media_ids":[${ids.joinToString { "\"$it\"" }}],"created_by":"partner","updated_at":"2027-01-10T00:00:00Z"}"""),
        )
        sync()
        journey.log.clear()
    }

    @Test
    fun `받은 앨범의 순서를 저장하고 상대가 바꾼 순서와 삭제를 따른다`() = runBlocking {
        seed("m3", "m1")
        val row = db.albums().find(ALBUM)!!
        assertEquals(listOf("교토", "trip", "m2", 2, 1_799_539_200_000L), listOf(row.title, row.tripId, row.coverMediaId, row.itemCount, row.updatedAtMs))
        assertEquals(listOf("m3", "m1"), ids())
        journey.edit(Entities.ALBUM, ALBUM, json("""{"media_ids":["m2","m3","m1"],"item_count":3}"""))
        sync()
        assertEquals(listOf("m2", "m3", "m1"), ids())
        journey.remove(Entities.ALBUM, ALBUM)
        sync()
        assertNull(db.albums().find(ALBUM))
        assertTrue(ids().isEmpty())
    }

    @Test
    fun `인터넷 없이 만든 앨범에 사진을 더하고 순서와 이름을 바꿔도 순서대로 모두 보낸다`() = runBlocking {
        sync()
        journey.log.clear()
        val create = AlbumEdits.create("새 앨범", mediaIds = listOf("m1", "m2", "m1"))
        engine.save(create)
        engine.save(AlbumEdits.changeItems(create.id, ids(create.id), add = listOf("m3")))
        engine.save(AlbumEdits.changeItems(create.id, ids(create.id), remove = listOf("m2")))
        engine.save(AlbumEdits.rename(create.id, "고친 이름"))
        engine.save(AlbumEdits.changeItems(create.id, ids(create.id), order = listOf("m3", "m1")))
        // 보내기 전에도 화면에는 결과가 보인다.
        assertEquals(listOf("m3", "m1"), ids(create.id))
        assertEquals("고친 이름" to 2, db.albums().find(create.id)!!.let { it.title to it.itemCount })

        sync()
        assertEquals(listOf("m3", "m1"), savedIds(create.id))
        assertEquals("고친 이름", journey.row(Entities.ALBUM, create.id).text("title"))
        assertEquals(listOf("m3", "m1"), ids(create.id))
        assertEquals("고친 이름", db.albums().find(create.id)?.title)
        assertEquals("POST albums", journey.log.first { !it.startsWith("GET") })
        assertEquals(3, journey.log.count { it == "PUT albums/${create.id}/items" })
    }

    @Test
    fun `연달아 바꾼 사진은 내 요청 때문에 오른 버전을 상대의 수정으로 보지 않는다`() = runBlocking {
        seed()
        engine.save(AlbumEdits.changeItems(ALBUM, ids(), add = listOf("m4")))
        engine.save(AlbumEdits.changeItems(ALBUM, ids(), order = listOf("m4", "m3", "m2", "m1")))
        engine.save(AlbumEdits.changeItems(ALBUM, ids(), remove = listOf("m2")))
        engine.save(AlbumEdits.setCover(ALBUM, "m4"))
        sync()
        assertEquals(listOf("m4", "m3", "m1"), savedIds())
        assertEquals(savedIds(), ids())
        assertEquals("m4", db.albums().find(ALBUM)?.coverMediaId)
    }

    @Test
    fun `상대가 먼저 고쳤으면 내 사진 변경을 멈추고 최신 순서를 보여 준다`() = runBlocking {
        seed()
        engine.save(AlbumEdits.changeItems(ALBUM, ids(), remove = listOf("m1")))
        journey.edit(Entities.ALBUM, ALBUM, json("""{"media_ids":["m1","m2","m3","m5"],"item_count":4}"""))
        assertEquals(SyncOutcome.Done, engine.run())
        val problem = problems().single()
        assertEquals(OutboxEntry.REJECTED to SyncEngine.CHANGED, problem.state to problem.lastError)
        assertEquals(listOf("m1", "m2", "m3", "m5"), savedIds())
        assertEquals(savedIds(), ids())
        // 버려도 상대의 수정은 남는다.
        engine.discard(problem.opId, ALBUM)
        assertEquals(savedIds(), ids())

        // 최신 순서를 보고 다시 누르면 보낸다.
        engine.save(AlbumEdits.changeItems(ALBUM, ids(), remove = listOf("m1")))
        sync()
        assertEquals(listOf("m2", "m3", "m5"), savedIds())
    }

    @Test
    fun `이름을 고치는 사이 상대가 사진을 더하면 합치고 앨범을 지워도 사진은 남는다`() = runBlocking {
        seed()
        engine.save(AlbumEdits.rename(ALBUM, "새 이름"))
        journey.edit(Entities.ALBUM, ALBUM, json("""{"media_ids":["m1","m2","m3","m5"],"item_count":4}"""))
        sync()
        assertEquals("새 이름" to 4, db.albums().find(ALBUM)!!.let { it.title to it.itemCount })
        assertEquals(listOf("m1", "m2", "m3", "m5"), ids())
        assertTrue("GET albums" in journey.log) // 앨범은 단건을 조회할 수 없다

        engine.save(AlbumEdits.setCover(ALBUM, null))
        engine.save(AlbumEdits.delete(ALBUM))
        assertNull(db.albums().find(ALBUM))
        assertTrue(ids().isEmpty())
        sync()
        assertTrue(Entities.ALBUM to ALBUM !in journey.rows)
        assertEquals(5, db.media().observeCount().first())
    }

    @Test
    fun `이동 경로는 선을 그대로 저장하고 사진은 새 칸을 열에 저장한다`() = runBlocking {
        journey.store(
            Entities.TRACK, "track",
            json("""{"trip_id":"trip","day_id":null,"user_sub":"partner","mode":"walk","started_at":"2027-01-10T00:00:00Z","ended_at":"2027-01-10T01:00:00Z","polyline":"_p~iF~ps|U_ulLnnqC","distance_m":1200}"""),
        )
        journey.edit(Entities.MEDIA, "m1", json("""{"duration_ms":61000,"original_state":"stored","processing_status":"ready","geom":{"lat":10.5,"lng":20.25},"is_favorite":true}"""))
        sync()
        val row = db.tracks().observe("trip").first().single()
        assertEquals(listOf("partner", "walk", 1_799_539_200_000L, 3_600_000L, 1_200), listOf(row.userSub, row.mode, row.startedAtMs, row.endedAtMs - row.startedAtMs, row.distanceM))
        assertEquals("_p~iF~ps|U_ulLnnqC", ApiJson.decodeFromString<Track>(row.payload).polyline)
        assertEquals(listOf(61_000L, "stored", "ready", 10.5, 20.25), db.media().find("m1")!!.let { listOf(it.durationMs, it.originalState, it.processingStatus, it.lat, it.lng) })
        assertEquals(List(5) { null }, db.media().find("m2")!!.let { listOf(it.durationMs, it.originalState, it.processingStatus, it.lat, it.lng) })

        // 휴지통에 들어간 사진은 지우고, 되살리면 다시 저장한다.
        journey.edit(Entities.MEDIA, "m1", json("""{"deleted_at":"2027-01-11T00:00:00Z"}"""))
        sync()
        assertNull(db.media().find("m1"))
        journey.edit(Entities.MEDIA, "m1", json("""{"deleted_at":null}"""))
        sync()
        assertEquals(10.5, db.media().find("m1")?.lat)
    }

    @Test
    fun `여행을 보내면 앨범, 위치, 이동 경로, 확인할 사진의 여행 번호도 바뀐다`() = runBlocking {
        sync()
        val trip = Edits.createTrip(json("""{"title":"오사카","start_date":"2027-02-01","end_date":"2027-02-03"}"""))
        engine.save(trip)
        val album = AlbumEdits.create("여행 앨범", tripId = trip.id, mediaIds = listOf("m2"))
        engine.save(album)
        db.trackPoints().add(listOf(TrackPointRow(tripId = trip.id, recordedAtMs = 1, lat = 10.5, lng = 20.5, accuracyM = 5.0, segment = 1)))
        db.trackBatches().save(TrackBatchRow("b", trip.id, """{"tracks":[]}""", createdAt = 1))
        db.scanItems().save(listOf(ScanItemRow("content://1", 1, "image/jpeg", 1, null, null, trip.id, ScanItemRow.ASK)))
        assertNull(db.trackBatches().next(Long.MAX_VALUE)) // 여행보다 먼저 보내지 않는다
        sync()

        val saved = journey.all(Entities.TRIP).single().text("id")!!
        assertNotEquals(trip.id, saved)
        assertEquals(saved, journey.row(Entities.ALBUM, album.id).text("trip_id"))
        assertEquals(saved to saved, db.albums().find(album.id)!!.let { it.tripId to parse(it.payload).text("trip_id") })
        assertEquals(listOf("m2"), ids(album.id))
        assertEquals(1, db.trackPoints().ofTrip(saved).size)
        assertEquals(saved, db.trackBatches().next(Long.MAX_VALUE)?.tripId)
        assertEquals(saved, db.scanItems().find("content://1")?.tripId)
    }

    private companion object {
        const val ALBUM = "album"
    }
}
