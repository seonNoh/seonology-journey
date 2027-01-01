package com.seonology.journey.feature.places.history

import androidx.room3.Room
import androidx.sqlite.driver.AndroidSQLiteDriver
import com.seonology.journey.core.database.JourneyDatabase
import com.seonology.journey.core.database.TripRow
import com.seonology.journey.core.media.GeoPoint
import com.seonology.journey.core.media.history.HistoryPhoto
import com.seonology.journey.core.media.history.PhotoAccess
import com.seonology.journey.core.media.history.PhotoHistory
import com.seonology.journey.core.media.history.PhotoHistorySource
import com.seonology.journey.core.model.ZoneInfo
import com.seonology.journey.core.network.ApiBase
import com.seonology.journey.core.network.ApiJson
import com.seonology.journey.core.network.NetworkModule
import com.seonology.journey.core.network.PlacesApiModule
import com.seonology.journey.core.network.TokenSource
import com.seonology.journey.feature.places.FakePlacesRepository
import com.seonology.journey.feature.places.PlaceFixtures
import kotlinx.coroutines.CompletableDeferred
import mockwebserver3.Dispatcher
import mockwebserver3.MockResponse
import mockwebserver3.MockWebServer
import mockwebserver3.RecordedRequest
import org.robolectric.RuntimeEnvironment
import java.time.Duration
import java.time.Instant
import java.time.ZoneId
import java.util.concurrent.CopyOnWriteArrayList

internal val TOKYO: ZoneId = ZoneId.of("Asia/Tokyo")
internal val NOON: Instant = Instant.parse("2020-10-10T03:00:00Z") // 일본 시각으로 12시

/** 지어낸 사진. [north]는 시험 좌표에서 북쪽으로 떨어진 거리(m)이다. */
internal fun photo(at: Instant, north: Double = 0.0, name: String = "IMG_0001.jpg") =
    HistoryPhoto("content://media/external_primary/images/media/$name", at, GeoPoint(PlaceFixtures.LAT + north / 111_195, PlaceFixtures.LNG))

/** 하루에 한 곳씩 다녀온 사진. 묶으면 [count]건의 방문이 된다. */
internal fun days(count: Int) = List(count) { photo(NOON.plus(Duration.ofDays(it.toLong())), name = "IMG_$it.jpg") }

internal fun trip(id: String, start: String, end: String, zone: String = "Asia/Tokyo") = TripRow(id, id, "completed", start, end, zone, "{}")

internal class FakePhotos(var photos: List<HistoryPhoto> = emptyList()) : PhotoHistorySource {
    var allowed = PhotoAccess.ALL
    var failure: Exception? = null

    /** 값이 있으면 첫 진행률을 알린 뒤 끝날 때까지 기다린다. */
    var gate: CompletableDeferred<Unit>? = null

    override fun access() = allowed
    override fun permissions() = listOf("permission")
    override suspend fun read(zones: List<ZoneInfo>, onProgress: (done: Int, total: Int) -> Unit): PhotoHistory {
        onProgress(0, photos.size)
        gate?.await()
        failure?.let { throw it }
        onProgress(photos.size, photos.size)
        return PhotoHistory(photos, photos.size + 2, 2)
    }
}

internal class FakeStarter : VisitBatchStarter {
    var started = 0
    override fun start() {
        started++
    }

    override fun resume() = Unit
    override fun cancel() = Unit
}

/** 실제 Room과 실제 전송 코드에 연결한 가져오기. 서버의 응답만 흉내 낸다. */
internal class HistoryFixtures : AutoCloseable {
    private object Tokens : TokenSource {
        override suspend fun current() = "token"
        override suspend fun refresh(rejected: String?): String? = null
    }

    class Sent(val method: String, val path: String, val key: String?, val type: String?, val body: String)

    val context = RuntimeEnvironment.getApplication()!!
    val db = Room.inMemoryDatabaseBuilder<JourneyDatabase>(context).setDriver(AndroidSQLiteDriver()).build()
    val requests = CopyOnWriteArrayList<Sent>()

    /** 앞에서부터 하나씩 쓰는 응답. 비어 있으면 모두 새로 저장했다고 답한다. */
    val answers = ArrayDeque<MockResponse>()
    val server = MockWebServer().apply {
        dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                val body = request.body?.utf8().orEmpty()
                requests += Sent(request.method, request.url.encodedPath, request.headers["Idempotency-Key"], request.headers["Content-Type"], body)
                return answers.removeFirstOrNull() ?: result(created = Regex("\"dedup_key\"").findAll(body).count())
            }
        }
        start()
    }
    val photos = FakePhotos()
    val places = FakePlacesRepository()
    val starter = FakeStarter()
    var synced = 0
    private val base = ApiBase(server.url("/api/v1/").toString())
    val runner = VisitBatchRunner(
        db.visitBatches(), PlacesApiModule.placesApi(NetworkModule.retrofit(NetworkModule.client(Tokens, base), base, ApiJson)),
    ) { synced++ }
    val importer = HistoryImporter(photos, places, db.trips(), db.visits(), db.visitBatches(), starter, runner)

    fun result(created: Int = 0, duplicates: Int = 0, skipped: Int = 0) =
        MockResponse(body = """{"created":$created,"duplicates":$duplicates,"skipped_private":$skipped}""")

    override fun close() {
        server.close()
        db.close()
    }
}
