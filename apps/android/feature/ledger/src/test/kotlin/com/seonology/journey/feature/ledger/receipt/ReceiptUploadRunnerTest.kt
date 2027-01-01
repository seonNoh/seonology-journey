package com.seonology.journey.feature.ledger.receipt

import com.seonology.journey.core.database.OutboxEntry
import com.seonology.journey.core.database.ReceiptUploadRow
import com.seonology.journey.core.model.Uuid7
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.async
import kotlinx.coroutines.cancelAndJoin
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.runBlocking
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import java.io.File
import java.util.concurrent.TimeUnit

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class ReceiptUploadRunnerTest {
    private val f = ReceiptFixtures()

    @After
    fun close() = f.close()

    private suspend fun error(id: String) = f.dao.find(id)?.lastError

    @Test
    fun `등록, 쪽마다 전송, 제출의 순서로 보내고 인식이 끝날 때까지 사본을 남긴다`() = runBlocking {
        val receipt = f.send(pages = 2)
        assertNull(f.runner.run())
        assertEquals(listOf("register", "put 1", "put 2", "submit"), f.journey.log)
        assertEquals(listOf(null, null), f.journey.putTokens) // 저장소에는 로그인 토큰을 보내지 않는다
        receipt.pages.forEach { assertEquals(File(it.path).readText(), f.journey.files["${receipt.id}/${it.page}"]!!.decodeToString()) }
        assertEquals(ReceiptUploadRow.SUBMITTED, f.state(receipt.id))
        assertTrue(f.exists(receipt.id))
        assertTrue(f.synced.get() > 0)
    }

    @Test
    fun `어느 단계에서 응답을 잃어도 같은 키로 이어서 보내고 영수증은 하나만 만든다`() = runBlocking {
        for (step in listOf("register", "put 1", "put 2", "submit")) {
            f.journey.log.clear()
            val receipt = f.send(pages = 2)
            val keys = f.dao.find(receipt.id)!!.let { it.createKey to it.submitKey }
            f.lost = step
            assertEquals(step, 30_000L, f.runner.run())
            assertFalse(step, f.state(receipt.id) == ReceiptUploadRow.SUBMITTED)

            f.restart()
            f.now += 30_000
            assertNull(step, f.runner.run())
            assertEquals(step, ReceiptUploadRow.SUBMITTED, f.state(receipt.id))
            val scan = f.journey.scans.getValue(receipt.id)
            assertEquals(step, keys, scan.key to scan.submitKey)
            // 끝난 단계는 되풀이하지 않는다. 응답을 잃은 단계만 한 번 더 보낸다.
            assertEquals(step, listOf("register", "put 1", "put 2", "submit").flatMap { if (it == step) listOf(it, it) else listOf(it) }, f.journey.log)
        }
        assertEquals(4, f.journey.scans.size)
    }

    @Test
    fun `전송하는 도중에 앱이 꺼져도 기다리지 않고 남은 단계부터 이어서 보낸다`() = runBlocking {
        val receipt = f.send(pages = 2)
        f.journey.hang = "put 2"
        val sending = async(Dispatchers.IO) { f.runner.run() }
        assertTrue(f.journey.arrived.await(10, TimeUnit.SECONDS))
        sending.cancelAndJoin()
        assertEquals(ReceiptUploadRow.REGISTERED, f.state(receipt.id))
        assertEquals(listOf(true, false), f.dao.pages(receipt.id).map { it.sent })
        f.journey.release()

        f.restart()
        assertNull(f.runner.run())
        assertEquals(listOf("register", "put 1", "put 2", "put 2", "submit"), f.journey.log)
        assertEquals(ReceiptUploadRow.SUBMITTED, f.state(receipt.id))
    }

    @Test
    fun `업로드 주소가 만료됐으면 같은 키로 새 주소를 받는다`() = runBlocking {
        val receipt = f.send()
        f.lost = "put 1"
        f.runner.run()
        val old = f.dao.pages(receipt.id).single().url
        f.now += TimeUnit.HOURS.toMillis(1)
        assertNull(f.runner.run())
        assertEquals(listOf("register", "put 1", "register", "put 1", "submit"), f.journey.log)
        assertFalse(old == f.dao.pages(receipt.id).single().url)
    }

    @Test
    fun `저장소가 주소를 거절하면 한 번만 새로 받는다`() = runBlocking {
        f.send()
        f.journey.errors["put 1"] = 403
        assertNull(f.runner.run())
        assertEquals(listOf("register", "put 1", "register", "put 1", "submit"), f.journey.log)
    }

    @Test
    fun `연결이 끊기면 모두 남기고 멈춘다`() = runBlocking {
        val ids = List(2) { f.send().id }
        f.airplane = true
        assertEquals(30_000L, f.runner.run())
        assertEquals(listOf(ReceiptUploadRow.QUEUED, ReceiptUploadRow.QUEUED), ids.map { f.state(it) })
        assertTrue(f.journey.log.isEmpty())
        f.airplane = false
        f.now += 30_000
        assertNull(f.runner.run())
        assertEquals(setOf(ReceiptUploadRow.SUBMITTED), ids.map { f.state(it) }.toSet())
    }

    @Test
    fun `로그인이 만료되면 대기열에 남기고 다시 로그인한 뒤 보낸다`() = runBlocking {
        val receipt = f.send()
        f.journey.errors["register"] = 401
        assertNull(f.runner.run())
        assertEquals(ReceiptUploadRow.QUEUED, f.state(receipt.id))
        f.runner.run()
        assertEquals(ReceiptUploadRow.SUBMITTED, f.state(receipt.id))
    }

    @Test
    fun `서버가 받지 않는 영수증은 실패로 표시하고 다음 영수증을 보낸다`() = runBlocking {
        val bad = f.send()
        f.now += 1
        val good = f.send()
        f.journey.errors["register"] = 422
        assertNull(f.runner.run())
        assertEquals("http_422", error(bad.id))
        assertEquals(listOf(ReceiptUploadRow.FAILED, ReceiptUploadRow.SUBMITTED), listOf(f.state(bad.id), f.state(good.id)))
        assertTrue(f.exists(bad.id))
    }

    @Test
    fun `서버 오류는 기다렸다가 다시 보낸다`() = runBlocking {
        val receipt = f.send()
        f.journey.errors["submit"] = 503
        assertEquals(30_000L, f.runner.run())
        f.journey.errors["submit"] = 503
        f.now += 30_000
        assertEquals(60_000L, f.runner.run())
        f.now += 60_000
        assertNull(f.runner.run())
        assertEquals(ReceiptUploadRow.SUBMITTED, f.state(receipt.id))
    }

    @Test
    fun `같은 파일이 있으면 올리기 전에 알리고, 그래도 보내면 보낸다`() = runBlocking {
        f.journey.duplicate = "r-old"
        val receipt = f.send()
        f.runner.run()
        assertEquals(listOf("register"), f.journey.log)
        assertEquals("r-old", f.queue.failed.first().single().duplicateOf)
        f.queue.resend(receipt.id)
        f.runner.run()
        assertEquals(ReceiptUploadRow.SUBMITTED, f.state(receipt.id))
        assertEquals(1, f.journey.scans.size)
    }

    @Test
    fun `아직 서버에 없는 여행의 영수증은 여행의 번호가 정해진 뒤에 보낸다`() = runBlocking {
        val trip = Uuid7.next()
        f.db.outbox().save(OutboxEntry(opId = "1", entity = "trip", entityId = trip, method = "POST", path = "trips", createdAt = 1))
        val receipt = f.send(options = CaptureOptions(tripId = trip))
        assertEquals(TimeUnit.MINUTES.toMillis(15), f.runner.run())
        assertTrue(f.journey.log.isEmpty())

        f.db.outbox().delete("1")
        f.starts.clear()
        f.queue.onTripRenamed(trip, "server-trip")
        assertEquals(listOf(0L), f.starts)
        f.runner.run()
        assertTrue(f.journey.scans.getValue(receipt.id).body.contains("\"trip_id\":\"server-trip\""))
        assertEquals("server-trip", f.dao.find(receipt.id)?.tripId)
    }

    @Test
    fun `파일이 없어진 영수증은 등록하지 않는다`() = runBlocking {
        val receipt = f.send()
        f.files.delete(receipt.id)
        f.runner.run()
        assertEquals(ReceiptUploadRunner.MISSING, error(receipt.id))
        assertTrue(f.journey.log.isEmpty())
    }
}
