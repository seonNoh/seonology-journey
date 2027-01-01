package com.seonology.journey.feature.ledger.receipt

import android.graphics.Bitmap
import androidx.core.net.toUri
import com.seonology.journey.api.model.ReceiptReviewState
import com.seonology.journey.core.database.ReceiptUploadCounts
import com.seonology.journey.core.database.ReceiptUploadRow
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.runBlocking
import kotlinx.serialization.json.JsonPrimitive
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode
import java.io.File
import java.util.concurrent.TimeUnit

@RunWith(RobolectricTestRunner::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@Config(sdk = [36])
class ReceiptQueueTest {
    private val f = ReceiptFixtures()
    private val edited = DraftFields(totalMinor = 999, issuedOn = "2027-01-05", edited = setOf(DraftField.TOTAL))

    @After
    fun close() = f.close()

    private suspend fun changes(id: String) = f.db.outbox().forEntity(id)

    @Test
    fun `저장하지 않은 영수증은 10분 뒤에 보내고, 저장하면 바로 보낸다`() = runBlocking {
        val receipt = f.captured()
        assertTrue(f.queue.hold(receipt, CaptureOptions()))
        assertEquals(listOf(ReceiptQueue.HOLD_MS), f.starts)
        assertEquals(ReceiptQueue.HOLD_MS, f.runner.run())
        assertTrue(f.journey.log.isEmpty())

        f.queue.send(listOf(receipt), CaptureOptions())
        assertEquals(0L, f.starts.last())
        f.runner.run()
        assertEquals(ReceiptUploadRow.SUBMITTED, f.state(receipt.id))
    }

    @Test
    fun `촬영한 뒤 앱이 꺼져도 읽은 값과 함께 보낸다`() = runBlocking {
        val receipt = f.captured(fields = edited)
        f.queue.hold(receipt, CaptureOptions())
        f.restart()
        f.now += ReceiptQueue.HOLD_MS
        assertNull(f.runner.run())
        assertTrue(f.journey.scans.getValue(receipt.id).body.contains("\"total_minor\":999"))
    }

    @Test
    fun `촬영 화면은 저장한 영수증을 그대로 되살리고, 보내기 시작한 영수증은 바꾸지 않는다`() = runBlocking {
        val receipt = f.captured(pages = 2, fields = edited)
        f.queue.hold(receipt, CaptureOptions(private = true))
        assertEquals(receipt, f.queue.held(receipt.id)?.let { it.copy(capturedAt = receipt.capturedAt) })
        f.airplane = true
        f.queue.send(listOf(receipt), CaptureOptions())
        f.runner.run()
        assertNull(f.queue.held(receipt.id))
        assertFalse(f.queue.hold(receipt.copy(fields = DraftFields()), CaptureOptions()))
        assertTrue(f.dao.find(receipt.id)!!.request.contains("\"total_minor\":999"))
    }

    @Test
    fun `로그아웃 화면의 수에는 보내지 못한 것과 실패한 것만 넣는다`() = runBlocking {
        f.send()
        f.runner.run() // 서버가 읽는 중
        f.now += 1
        f.send()
        f.journey.errors["register"] = 422
        f.runner.run()
        f.now += 1
        f.send()
        assertEquals(ReceiptUploadCounts(waiting = 1, failed = 1), f.queue.counts.first())
        assertEquals(2, f.queue.pendingCount())
    }

    @Test
    fun `로그아웃하면 작업, 대기열, 사본을 모두 지운다`() = runBlocking {
        val ids = List(2) { f.send(pages = 2).id }
        f.queue.clearAll()
        f.queue.clearAll()
        assertEquals(2, f.cancels)
        assertEquals(0, f.queue.pendingCount())
        assertTrue(f.dao.observeAll().first().isEmpty())
        for (id in ids) assertTrue(f.dao.pages(id).isEmpty() && !f.exists(id))
        assertNull(f.runner.run())
        assertTrue(f.journey.log.isEmpty())
    }

    @Test
    fun `버린 영수증은 보낸 적이 있을 때만 서버에서도 지운다`() = runBlocking {
        val kept = f.captured()
        f.queue.hold(kept, CaptureOptions())
        f.queue.discard(kept.id)
        assertTrue(changes(kept.id).isEmpty())
        assertFalse(f.exists(kept.id))

        val sent = f.send()
        f.runner.run()
        f.queue.discard(sent.id)
        assertEquals("DELETE receipt-scans/${sent.id}", changes(sent.id).single().let { "${it.method} ${it.path}" })
    }

    @Test
    fun `공유받은 사진은 파일마다 영수증으로 바로 등록하고, 열 수 없는 파일은 건너뛴다`() = runBlocking {
        val photo = File(f.context.cacheDir, "shared.png").apply {
            outputStream().use { Bitmap.createBitmap(20, 40, Bitmap.Config.ARGB_8888).compress(Bitmap.CompressFormat.PNG, 100, it) }
        }
        val broken = File(f.context.cacheDir, "shared.txt").apply { writeText("x") }
        assertEquals(1, f.queue.enqueueShared(listOf(photo.toUri(), broken.toUri())))
        assertEquals(listOf(0L), f.starts)
        assertTrue(f.dao.observeAll().first().single().request.contains("\"source\":\"share\""))
    }

    @Test
    fun `인식이 끝나면 사본을 지우고, 고친 칸만 결과에 다시 적용한다`() = runBlocking {
        val sent = f.send(fields = edited)
        f.runner.run()
        f.recognized(sent.id, ReceiptFixtures.receipt(scanId = sent.id))
        f.settler.settle()
        val change = changes("r").single()
        assertEquals("PATCH receipts/r", "${change.method} ${change.path}")
        assertEquals(mapOf("total_minor" to JsonPrimitive(999)), ReceiptFixtures.json(change.body!!).toMap())
        assertNull(f.dao.find(sent.id))
        assertFalse(f.exists(sent.id))
    }

    @Test
    fun `고치지 않은 임시 값과 이미 확정된 영수증에는 적용하지 않는다`() = runBlocking {
        val untouched = f.send(fields = DraftFields(totalMinor = 5, phone = "03-0000-0000"))
        val confirmed = f.send(fields = edited)
        f.runner.run()
        f.recognized(untouched.id, ReceiptFixtures.receipt("r1", untouched.id))
        f.recognized(confirmed.id, ReceiptFixtures.receipt("r2", confirmed.id, reviewState = ReceiptReviewState.AUTO_CONFIRMED))
        f.settler.settle()
        assertTrue(changes("r1").isEmpty() && changes("r2").isEmpty())
        assertTrue(f.dao.observeAll().first().isEmpty())
    }

    @Test
    fun `읽지 못한 영수증과 아직 읽는 영수증은 사본을 남긴다`() = runBlocking {
        val failed = f.send()
        val reading = f.send()
        f.runner.run()
        f.recognized(failed.id, state = "failed")
        f.recognized(reading.id, state = "reading")
        f.settler.settle()
        assertTrue(f.exists(failed.id) && f.exists(reading.id))
        assertEquals(2, f.dao.observeAll().first().size)
    }

    @Test
    fun `확인함에서 제외한 실패 묶음의 사본은 30일이 지나면 지운다`() = runBlocking {
        val sent = f.send()
        f.runner.run()
        f.recognized(sent.id, state = "failed")
        f.scanStore.delete(sent.id)
        f.settler.settle()
        assertTrue(f.exists(sent.id))
        val row = f.dao.find(sent.id)!!
        f.dao.enqueue(row.copy(createdAt = System.currentTimeMillis() - TimeUnit.DAYS.toMillis(31)), f.dao.pages(sent.id))
        f.settler.settle()
        assertFalse(f.exists(sent.id))
        assertNull(f.dao.find(sent.id))
    }

    @Test
    fun `묶음이 영수증보다 먼저 도착하면 영수증을 받을 때까지 기다린다`() = runBlocking {
        val sent = f.send(fields = edited)
        f.runner.run()
        val receipt = ReceiptFixtures.receipt(scanId = sent.id)
        f.scanStore.put(sent.id, ReceiptFixtures.json(FakeReceiptServer.scanJson(sent.id, "done", listOf(receipt.id))))
        f.settler.settle()
        assertTrue(f.exists(sent.id))
        f.store(receipt)
        f.settler.settle()
        assertFalse(f.exists(sent.id))
        assertEquals(1, changes("r").size)
    }

    @Test
    fun `앱을 다시 열면 남은 영수증을 보내고, 등록하지 못한 오래된 사진만 지운다`() = runBlocking {
        val waiting = f.send()
        val old = f.captured().also { f.files.folder(it.id).setLastModified(f.now - TimeUnit.DAYS.toMillis(2)) }
        val fresh = f.captured()
        f.starts.clear()
        f.queue.resume()
        assertEquals(listOf(0L), f.starts)
        assertEquals(listOf(true, false, true), listOf(waiting, old, fresh).map { f.exists(it.id) })
    }
}
