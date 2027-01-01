package com.seonology.journey.core.sync

import android.content.Context
import androidx.room3.Room
import androidx.sqlite.driver.AndroidSQLiteDriver
import com.seonology.journey.api.model.NearbyResult
import com.seonology.journey.api.model.RevisitPage
import com.seonology.journey.core.database.DiscoverSnapshotRow
import com.seonology.journey.core.database.JourneyDatabase
import com.seonology.journey.core.network.ApiBase
import com.seonology.journey.core.network.ApiJson
import com.seonology.journey.core.network.NetworkModule
import com.seonology.journey.core.network.PlacesApiModule
import com.seonology.journey.core.network.TokenSource
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.runBlocking
import mockwebserver3.MockResponse
import mockwebserver3.MockWebServer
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

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class PlacesOnlineTest {
    private val context: Context = RuntimeEnvironment.getApplication()
    private val db = Room.inMemoryDatabaseBuilder<JourneyDatabase>(context).setDriver(AndroidSQLiteDriver()).build()
    private val server = MockWebServer()

    private object Tokens : TokenSource {
        override suspend fun current() = "token"
        override suspend fun refresh(rejected: String?): String? = null
    }

    @Before
    fun start() = server.start()

    @After
    fun stop() {
        server.close()
        db.close()
    }

    private fun availability(): PlacesAvailability {
        val base = ApiBase(server.url("/api/v1/").toString())
        return PlacesAvailability(context, PlacesApiModule.placesApi(NetworkModule.retrofit(NetworkModule.client(Tokens, base), base, ApiJson)))
    }

    private fun reply(code: Int, body: String = "") = server.enqueue(MockResponse(code = code, body = body))

    // F12
    @Test
    fun `501이면 숨기고 다른 오류에서는 마지막 값을 유지하며 성공하면 다시 보인다`() = runBlocking {
        val places = availability()
        assertTrue(places.available.value) // 확인하기 전
        reply(501)
        places.refresh()
        assertFalse(places.available.value)
        assertEquals("limit=1", server.takeRequest().url.query)
        for (code in listOf(500, 503, 404, 401)) {
            reply(code)
            places.refresh()
            assertFalse("$code", places.available.value)
        }
        assertFalse(availability().available.value) // 앱을 다시 열어도 유지된다
        reply(200, """{"items":[],"nextCursor":null}""")
        places.refresh()
        assertTrue(places.available.value)
        reply(200, "<html>Wi-Fi 로그인</html>")
        places.refresh()
        assertTrue(places.available.value)
        server.close()
        places.refresh()
        assertTrue(places.available.value)
    }

    private val place = """{"id":"p","source":"overture","name":{"original":"시험 카페"},"category":"cafe","country_code":"JP","geom":{"lat":10,"lng":20},"tags":[],"hidden":false,
        "visit_count":0,"again_by":[],"wished":false,"version":1}"""

    @Test
    fun `추천을 저장할 때 Google과 Hot Pepper의 값을 남기지 않는다`() = runBlocking {
        val snapshots = DiscoverSnapshots(db.discoverSnapshots())
        val result = ApiJson.decodeFromString<NearbyResult>(
            """{"revisit":[],"wished":[],"new":[{"id":"r","place":$place,"score":0.7,"reasons":[{"code":"near","params":{"min":"8","mode":"walk"}}]}],
            "google":[{"place_id":"g","name":"지도에만 있는 곳","geom":{"lat":1,"lng":2},"rating":4.5,"maps_url":"https://maps.google.com/?cid=1"}]}""",
        )
        assertEquals(1, result.google.size)
        snapshots.save(DiscoverSnapshotRow.NEARBY, "walk", NearbyResult.serializer(), result, now = 77)
        val saved = snapshots.observe(DiscoverSnapshotRow.NEARBY, "walk", NearbyResult.serializer()).first()!!
        assertEquals(77L to result.copy(google = emptyList()), saved.fetchedAt to saved.value)
        val raw = db.discoverSnapshots().observe(DiscoverSnapshotRow.NEARBY, "walk").first()!!.payload
        assertFalse("지도에만" in raw || "maps.google" in raw || "4.5" in raw)
    }

    @Test
    fun `저장한 것이 없거나 읽을 수 없으면 null이다`() = runBlocking {
        val snapshots = DiscoverSnapshots(db.discoverSnapshots())
        assertNull(snapshots.observe(DiscoverSnapshotRow.REVISIT, "", RevisitPage.serializer()).first())
        db.discoverSnapshots().save(DiscoverSnapshotRow(DiscoverSnapshotRow.REVISIT, "", """{"items":1}""", 1))
        assertNull(snapshots.observe(DiscoverSnapshotRow.REVISIT, "", RevisitPage.serializer()).first())
    }
}
