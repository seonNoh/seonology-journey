package com.seonology.journey.feature.places.history

import com.seonology.journey.core.database.OutboxEntry
import com.seonology.journey.core.database.VisitBatchCounts
import com.seonology.journey.core.database.VisitRow
import com.seonology.journey.core.network.ApiJson
import com.seonology.journey.feature.places.PlaceFixtures
import com.seonology.journey.feature.places.PlaceFixtures.Companion.LAT
import com.seonology.journey.feature.places.PlaceFixtures.Companion.LNG
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.runBlocking
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonObject
import mockwebserver3.MockResponse
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/** 사진을 읽고 방문을 골라 서버로 보낼 때까지. 실제 Room에 저장하고 MockWebServer가 받은 요청을 확인한다. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class HistoryImportTest {
    private val f = HistoryFixtures()

    @After
    fun close() = f.close()

    private suspend fun find() = f.importer.find { _, _ -> }.visits
    private suspend fun counts() = f.importer.counts.first()
    private suspend fun queue(count: Int) {
        f.photos.photos = days(count)
        assertTrue(f.importer.confirm(find()))
    }

    private fun size(body: String) = ApiJson.parseToJsonElement(body).jsonObject.getValue("visits").jsonArray.size

    @Test
    fun `501건을 500건과 1건으로 보내고 사진은 하나도 보내지 않는다`() = runBlocking {
        queue(501)
        assertEquals(VisitBatchCounts(501, 0) to 1, counts() to f.starter.started)
        assertTrue(f.runner.run())

        assertEquals(listOf("POST /api/v1/visits:batch", "POST /api/v1/visits:batch"), f.requests.map { "${it.method} ${it.path}" })
        assertEquals(setOf(500, 1), f.requests.map { size(it.body) }.toSet())
        assertEquals(2, f.requests.mapNotNull { it.key }.distinct().size)
        for (sent in f.requests) {
            assertTrue(sent.type!!.startsWith("application/json"))
            for (secret in listOf("content:", "media/", "IMG_", ".jpg", "DCIM", "uri", "cover", "파도")) assertFalse(secret, secret in sent.body)
        }
        assertEquals(VisitBatchCounts(0, 0) to SentVisits(created = 501), counts() to f.runner.sent.value)
        assertEquals(2, f.synced)
    }

    @Test
    fun `고르기 전에는 저장하거나 보내지 않고 고른 방문만 보낸다`() = runBlocking {
        f.photos.photos = days(3)
        val found = find()
        assertEquals(3 to 0, found.size to counts().waiting)
        assertTrue(f.importer.confirm(found.take(1)))
        f.runner.run()
        val text = f.requests.single().body
        assertEquals(1, size(text))
        assertFalse("2020-10-11" in text || "2020-10-12" in text)
    }

    @Test
    fun `응답을 받지 못하면 같은 키와 같은 본문으로 다시 보낸다`() = runBlocking {
        queue(2)
        f.answers += listOf(MockResponse(code = 503), MockResponse(code = 409), MockResponse(body = "<html>"), f.result(duplicates = 2))
        repeat(3) { assertFalse(f.runner.run()) }
        assertEquals(2, counts().waiting)
        assertTrue(f.runner.run())
        assertEquals(4, f.requests.size)
        assertEquals(1, f.requests.map { it.key to it.body }.distinct().size)
        assertEquals(SentVisits(duplicates = 2), f.runner.sent.value)
    }

    @Test
    fun `거절된 묶음은 남겨 두고 다음 묶음을 보낸다`() = runBlocking {
        queue(501)
        f.answers += MockResponse(code = 400)
        assertTrue(f.runner.run())
        assertEquals(2, f.requests.size)
        assertEquals(0 to size(f.requests.first().body), counts().let { it.waiting to it.failed })
        f.importer.discardFailed()
        assertEquals(VisitBatchCounts(0, 0), counts())
    }

    @Test
    fun `로그인이 끝났으면 기다리고 다시 로그인하면 이어서 보낸다`() = runBlocking {
        queue(1)
        f.answers += MockResponse(code = 401)
        assertTrue(f.runner.run()) // 로그인할 때까지 다시 시도하지 않는다
        assertEquals(1, counts().waiting)
        assertTrue(f.runner.run())
        assertEquals(1, f.requests.map { it.key }.distinct().size)
        assertEquals(0, counts().waiting)
    }

    @Test
    fun `로그아웃하며 지운 묶음은 보내지 않는다`() = runBlocking {
        queue(1)
        f.runner.clear { f.db.visitBatches().delete("queued") }
        assertTrue(f.runner.run())
        assertTrue(f.requests.isEmpty())
    }

    @Test
    fun `기록 제외 구역의 방문은 고른 뒤에 추가한 구역이라도 보내지 않는다`() = runBlocking {
        f.photos.photos = days(1)
        val found = find()
        assertEquals(1, found.size)
        f.places.zoneRows.value = listOf(f.places.zoneRows.value.single().copy(lat = LAT, lng = LNG))
        assertTrue(find().isEmpty())
        assertTrue(f.importer.confirm(found))
        assertEquals(0 to 0, counts().waiting to f.starter.started)
    }

    @Test
    fun `내 식별자를 받기 전에는 저장하지 않는다`() = runBlocking {
        f.photos.photos = days(1)
        f.places.me.value = null
        assertFalse(f.importer.confirm(find()))
        assertEquals(0 to 0, counts().waiting to f.starter.started)
    }

    @Test
    fun `이미 가져온 방문은 다시 찾지 않는다`() = runBlocking {
        f.photos.photos = days(2)
        val saved: VisitRow = PlaceFixtures.visit("v9", null, "", "2020-10-10", source = "photo")
        f.db.visits().save(saved)
        assertEquals(NOON.toEpochMilli(), saved.arrivedAtMs)
        assertEquals(listOf(NOON.plusSeconds(86_400)), find().map { it.start })
        assertNull(find().single().tripId)
    }

    @Test
    fun `여행을 아직 보내지 않았으면 기다렸다가 보낸다`() = runBlocking {
        f.db.trips().save(trip("t-local", "2020-10-10", "2020-10-10"))
        f.db.outbox().save(
            OutboxEntry(opId = "o1", entity = "trip", entityId = "t-local", method = "POST", path = "trips", body = "{}", createdAt = 1),
        )
        queue(1)
        assertFalse(f.runner.run())
        assertTrue(f.requests.isEmpty())
    }
}
