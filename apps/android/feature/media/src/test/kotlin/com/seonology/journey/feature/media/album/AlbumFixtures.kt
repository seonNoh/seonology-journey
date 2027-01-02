package com.seonology.journey.feature.media.album

import android.content.Context
import androidx.room3.Room
import androidx.room3.withWriteTransaction
import androidx.sqlite.driver.AndroidSQLiteDriver
import com.seonology.journey.api.model.MediaItem
import com.seonology.journey.core.database.JourneyDatabase
import com.seonology.journey.core.database.OutboxEntry
import com.seonology.journey.core.database.Transactor
import com.seonology.journey.core.database.UploadItem
import com.seonology.journey.core.network.ApiJson
import com.seonology.journey.core.sync.AlbumStore
import com.seonology.journey.core.sync.ChangesResult
import com.seonology.journey.core.sync.MediaStore
import com.seonology.journey.core.sync.SendResult
import com.seonology.journey.core.sync.SyncApi
import com.seonology.journey.core.sync.SyncEngine
import com.seonology.journey.core.sync.TripStore
import kotlinx.coroutines.delay
import kotlinx.coroutines.withTimeout
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.jsonObject
import org.robolectric.RuntimeEnvironment

internal fun json(text: String): JsonObject = ApiJson.parseToJsonElement(text).jsonObject

/** 정해 둔 답을 돌려주는 서버. 받은 요청은 [sent]에 남는다. */
internal class FakeAlbumServer : SyncApi {
    val sent = mutableListOf<OutboxEntry>()
    var answer: (OutboxEntry) -> SendResult = { SendResult.Ok(null) }

    override suspend fun send(entry: OutboxEntry): SendResult {
        sent += entry
        return answer(entry)
    }

    override suspend fun changes(cursor: String?): ChangesResult = ChangesResult.Page(emptyList(), "c-1", false)
}

/** 실제 Room과 실제 동기화 엔진. 자료는 모두 지어낸 값이다. */
internal class AlbumFixtures {
    val context: Context = RuntimeEnvironment.getApplication()
    val db = Room.inMemoryDatabaseBuilder<JourneyDatabase>(context).setDriver(AndroidSQLiteDriver()).build()
    val server = FakeAlbumServer()
    private val trips = TripStore(db.trips())
    private val albums = AlbumStore(db.albums())
    private val media = MediaStore(db.media())
    val engine = SyncEngine(Transactor { block -> db.withWriteTransaction { block() } }, db.outbox(), db.sync(), server, setOf(trips, albums, media))
    var syncs = 0
    val editor = AlbumEditor(db.albums(), db.media(), db.outbox(), db.uploads(), engine, { syncs++ })

    suspend fun trip(id: String, title: String = id) =
        trips.put(id, json("""{"title":"$title","start_date":"2027-01-10","end_date":"2027-01-12","status":"planning","version":3}"""))

    suspend fun photo(item: MediaItem) = media.put(item.id, ApiJson.encodeToJsonElement(MediaItem.serializer(), item).jsonObject)
    suspend fun album(id: String, ids: List<String>, title: String = "교토", tripId: String? = "t1", version: Int = 1) = albums.put(id, payload(id, ids, title, tripId, version))

    fun payload(id: String, ids: List<String>, title: String = "교토", tripId: String? = "t1", version: Int = 1) = json(
        """{"id":"$id","title":"$title","trip_id":${tripId?.let { "\"$it\"" }},"cover_media_id":null,"item_count":${ids.size},
        "media_ids":[${ids.joinToString { "\"$it\"" }}],"created_by":"s","version":$version,"updated_at":"2027-01-11T00:00:00Z"}""",
    )

    suspend fun uploading(mediaId: String) = db.uploads().save(
        UploadItem(
            id = "u-$mediaId", mediaId = mediaId, role = "original", uri = "content://x/$mediaId", request = "{}", byteSize = 1,
            needsWifi = false, needsCharging = false, createdAt = 1,
        ),
    )

    suspend fun ids(album: String) = db.albums().mediaIds(album)
    suspend fun waiting(album: String) = db.outbox().forEntity(album)
}

/** 다른 스레드의 흐름이 값을 바꿀 때까지 기다린다. */
internal suspend fun waitUntil(what: String, condition: suspend () -> Boolean) = try {
    withTimeout(10_000) { while (!condition()) delay(10) }
} catch (e: Exception) {
    throw AssertionError("기다린 조건이 오지 않음: $what", e)
}
