package com.seonology.journey.core.media

import com.seonology.journey.api.model.MediaItem
import com.seonology.journey.core.network.ApiJson
import com.seonology.journey.core.network.JourneyApi
import kotlinx.coroutines.runBlocking
import mockwebserver3.Dispatcher
import mockwebserver3.MockResponse
import mockwebserver3.MockWebServer
import mockwebserver3.RecordedRequest
import okhttp3.MediaType.Companion.toMediaType
import org.junit.jupiter.api.AfterEach
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.BeforeEach
import org.junit.jupiter.api.Test
import retrofit2.Retrofit
import retrofit2.converter.kotlinx.serialization.asConverterFactory
import java.util.concurrent.CopyOnWriteArrayList

/** 화면에 보이는 사진의 주소만 새로 받는지 확인한다. */
class MediaUrlsTest {
    private val server = MockWebServer()
    private val log = CopyOnWriteArrayList<RecordedRequest>()
    private val saved = mutableListOf<String>()
    private var pages = 1

    private fun json(id: String) =
        """{"id":"$id","trip_id":"t1","is_favorite":false,"uploader_sub":"s","media_type":"photo","sha256_hex":"0","mime_type":"image/jpeg","byte_size":1,
        "ai_status":"done","ai_tags":[],"is_group_primary":true,"created_at":"2027-01-01T00:00:00Z","version":1}"""

    private fun item(id: String, trip: String? = "t1", on: String? = null, at: String? = null) =
        ApiJson.decodeFromString(MediaItem.serializer(), json(id)).copy(tripId = trip, takenOn = on, takenAt = at)

    @BeforeEach
    fun start() {
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                log += request
                val number = request.url.queryParameter("cursor")?.removePrefix("c")?.toInt() ?: 0
                val next = if (number + 1 < pages) "\"c${number + 1}\"" else "null"
                return MockResponse(body = """{"items":[${json("p$number")}],"nextCursor":$next}""")
            }
        }
        server.start()
    }

    @AfterEach
    fun stop() = server.close()

    private fun refresh(vararg items: MediaItem) = runBlocking {
        val api = Retrofit.Builder().baseUrl(server.url("/")).addConverterFactory(ApiJson.asConverterFactory("application/json".toMediaType())).build()
        MediaUrls(api.create(JourneyApi::class.java)) { all -> saved += all.map { it.id } }.refreshVisible(items.toList())
    }

    @Test
    fun `보이는 사진의 여행과 날짜로 좁히고 모두 찾으면 멈춘다`() {
        pages = 50
        refresh(item("p0", on = "2027-01-05"), item("p1", at = "2027-01-03T20:00:00Z"))
        assertEquals(listOf("p0", "p1"), saved)
        assertEquals(listOf(null, "c1"), log.map { it.url.queryParameter("cursor") })
        assertEquals(setOf(Triple("t1", "2027-01-02", "2027-01-06")), log.map { Triple(it.url.queryParameter("tripId"), it.url.queryParameter("from"), it.url.queryParameter("to")) }.toSet())
        assertTrue(log.all { it.url.queryParameter("limit") == "100" })
    }

    @Test
    fun `여행이 다르면 따로 묻고 찾지 못해도 10쪽에서 멈춘다`() {
        pages = 50
        refresh(item("gone"))
        assertEquals(10, log.size)
        log.clear()
        refresh(item("p0"), item("p0", trip = null))
        assertEquals(listOf("t1", null), log.map { it.url.queryParameter("tripId") })
    }

    @Test
    fun `보이는 사진이 없으면 요청하지 않는다`() {
        refresh()
        assertTrue(log.isEmpty())
    }
}
