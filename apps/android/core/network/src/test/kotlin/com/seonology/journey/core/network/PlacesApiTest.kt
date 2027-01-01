package com.seonology.journey.core.network

import com.seonology.journey.api.model.CountryCode
import com.seonology.journey.api.model.GeofenceRequest
import com.seonology.journey.api.model.LocationBatchRequest
import com.seonology.journey.api.model.NearbyRequest
import com.seonology.journey.api.model.PlaceResolveRequest
import com.seonology.journey.core.model.PlaceCategory
import com.seonology.journey.core.model.VisitState
import kotlinx.coroutines.runBlocking
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.jsonObject
import mockwebserver3.MockResponse
import mockwebserver3.MockWebServer
import mockwebserver3.RecordedRequest
import org.junit.jupiter.api.AfterEach
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.BeforeEach
import org.junit.jupiter.api.Test
import java.util.UUID

class PlacesApiTest {
    private val server = MockWebServer()
    private lateinit var api: PlacesApi

    @BeforeEach
    fun start() {
        server.start()
        val base = ApiBase(server.url("/api/v1/").toString())
        api = PlacesApiModule.placesApi(NetworkModule.retrofit(NetworkModule.client(Tokens, base), base, ApiJson))
    }

    @AfterEach
    fun stop() = server.close()

    private object Tokens : TokenSource {
        override suspend fun current(): String? = "secret"
        override suspend fun refresh(rejected: String?): String? = null
    }

    private fun reply(body: String, code: Int = 200) = server.enqueue(MockResponse(code = code, body = body))
    private fun line(request: RecordedRequest) = "${request.method} ${request.url.encodedPath.removePrefix("/api/v1/")}${request.url.query?.let { "?$it" }.orEmpty()}"

    private val place = """{"id":"p","source":"osm","name":{"original":"시험 온천","ko":null,"ja":null},"category":"onsen","country_code":"JP","geom":{"lat":10.5,"lng":20.5},"tags":[],
        "hidden":false,"visit_count":0,"again_by":[],"wished":true,"version":3,"profile_version":null,"attribution":"© OpenStreetMap contributors"}"""

    @Test
    fun `콜론이 든 주소를 그대로 보내고 저장한 본문과 키를 다시 쓴다`() = runBlocking {
        reply("""{"items":[{"name":{"original":"시험 온천"},"category":"onsen","confidence":0.9,"catalog_id":"c"}],"nextCursor":null}""")
        assertEquals("c", api.resolvePlaces(PlaceResolveRequest(text = "시험 온천")).items.single().catalogId)
        val body = Json.parseToJsonElement("""{"visits":[]}""").jsonObject
        repeat(2) { reply("""{"created":1,"duplicates":2,"skipped_private":3}""") }
        assertEquals(3, api.importVisits(body, "batch-1").skippedPrivate)
        api.importVisits(body, "batch-1")
        reply("", 204)
        assertTrue(api.uploadLocations(LocationBatchRequest(emptyList()), "k").isSuccessful)

        val resolve = server.takeRequest()
        assertEquals("POST places:resolve" to """{"text":"시험 온천"}""", line(resolve) to resolve.body?.utf8())
        assertEquals(7, UUID.fromString(resolve.headers["Idempotency-Key"]).version())
        assertEquals(List(2) { Triple("POST visits:batch", "batch-1", """{"visits":[]}""") }, List(2) { server.takeRequest() }.map { Triple(line(it), it.headers["Idempotency-Key"], it.body?.utf8()) })
        assertEquals("POST locations:batch", line(server.takeRequest()))
    }

    @Test
    fun `모르는 이유가 섞인 추천도 읽고 위치는 셋째 자리까지만 보낸다`() = runBlocking {
        reply("""{"revisit":[],"wished":[{"id":"r","place":$place,"score":0.71,"reasons":[{"code":"open_now","params":{"time":"21:00"}},{"code":"나중에_생긴_코드","params":{}}],"minutes":8}],"new":[],"google":[],"weather":null}""")
        val found = api.nearby(NearbyRequest(coarse(10.123456, -20.98765), NearbyRequest.Mode.WALK)).wished.single()
        assertEquals(listOf(PlaceCategory.ONSEN, "21:00", 8), listOf(found.place.category, found.reasons.first().params["time"], found.minutes))
        assertEquals("""{"location":{"lat":10.123,"lng":-20.988},"mode":"walk"}""", server.takeRequest().body?.utf8())
    }

    @Test
    fun `나머지 주소와 조건도 계약과 같다`() = runBlocking {
        // 응답의 내용은 보지 않는다. 형식이 맞지 않아 실패해도 요청의 주소는 확인할 수 있다.
        val calls: List<suspend () -> Any> = listOf(
            { api.listPlaces(status = "visited", category = PlaceCategory.ROAD_STATION, sort = "distance", lat = 1.5, lng = 2.5) }, { api.place("p") },
            { api.listVisits(state = VisitState.SUGGESTED, from = "2027-01-01", to = "2027-01-31") }, { api.weekend(nights = 1) }, { api.revisit() },
            { api.dismiss("p") }, { api.geofences(GeofenceRequest(coarse(1.0, 2.0))) }, { api.visitedAreas(CountryCode.JP) },
        )
        repeat(calls.size) { reply("{}") }
        val lines = calls.map { call ->
            runCatching { call() }
            line(server.takeRequest())
        }
        assertEquals(
            listOf(
                "GET places?status=visited&category=road_station&sort=distance&lat=1.5&lng=2.5&limit=100", "GET places/p",
                "GET visits?state=suggested&from=2027-01-01&to=2027-01-31&limit=100", "GET discover/weekend?nights=1", "GET discover/revisit?limit=100",
                "POST discover/recommendations/p/dismiss", "POST discover/geofences", "GET areas/visited?country=JP",
            ),
            lines,
        )
    }
}
