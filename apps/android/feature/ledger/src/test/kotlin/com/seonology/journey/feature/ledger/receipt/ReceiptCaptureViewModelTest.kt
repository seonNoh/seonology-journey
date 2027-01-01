package com.seonology.journey.feature.ledger.receipt

import android.graphics.Bitmap
import android.net.Uri
import androidx.core.net.toUri
import androidx.lifecycle.SavedStateHandle
import androidx.lifecycle.viewModelScope
import com.seonology.journey.api.model.ReceiptSource
import com.seonology.journey.core.database.MerchantRow
import com.seonology.journey.core.database.ReceiptUploadRow
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.Job
import kotlinx.coroutines.cancelAndJoin
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.test.resetMain
import kotlinx.coroutines.test.setMain
import kotlinx.coroutines.withTimeout
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode
import java.io.File

/** 실제 파일과 Room에 저장한다. 글자 인식만 정한 글로 바꾼다. */
@OptIn(ExperimentalCoroutinesApi::class)
@RunWith(RobolectricTestRunner::class)
@GraphicsMode(GraphicsMode.Mode.NATIVE)
@Config(sdk = [36])
class ReceiptCaptureViewModelTest {
    private val f = ReceiptFixtures()
    private val saved = SavedStateHandle()
    private var recognized = CompletableDeferred(RecognizedText())
    private val models = mutableListOf<ReceiptCaptureViewModel>()

    @Before
    fun main() = Dispatchers.setMain(Dispatchers.Default.limitedParallelism(1))

    @After
    fun close() {
        runBlocking { models.forEach { it.close() } }
        Dispatchers.resetMain()
        f.close()
    }

    /** 화면이 닫히면 이 화면의 작업은 모두 취소된다. */
    private suspend fun ReceiptCaptureViewModel.close() = viewModelScope.coroutineContext[Job]!!.cancelAndJoin()

    private fun open(handle: SavedStateHandle = saved) =
        ReceiptCaptureViewModel("trip", handle, f.files, f.queue, { recognized.await() }, f.db.merchants()).also { models += it }

    private suspend fun ReceiptCaptureViewModel.until(ready: (CaptureUiState) -> Boolean) = withTimeout(10_000) { state.first(ready) }
    private suspend fun ReceiptCaptureViewModel.idle(receipts: Int) = until { it.receipts.size == receipts && !it.importing && it.reading.isEmpty() }

    /** 저장까지 끝나기를 기다린다. */
    private suspend fun stored(id: String, ready: (CapturedReceipt?) -> Boolean) = withTimeout(10_000) {
        f.dao.observeAll().first { ready(f.queue.held(id)) }
    }

    private fun photo(name: String): Uri = File(f.context.filesDir, "$name.png").apply {
        outputStream().use { Bitmap.createBitmap(20, 40, Bitmap.Config.ARGB_8888).compress(Bitmap.CompressFormat.PNG, 100, it) }
    }.toUri()

    @Test
    fun `읽는 사이에 고친 칸은 읽은 값으로 바뀌지 않고 나머지 칸만 임시 값으로 채운다`() = runBlocking<Unit> {
        recognized = CompletableDeferred()
        val model = open()
        model.add(listOf(photo("a")), ReceiptSource.CAMERA)
        val id = model.until { it.receipts.size == 1 && it.reading.isNotEmpty() }.receipts.single().id
        model.editField(id, DraftField.TOTAL) { copy(totalMinor = 999) }
        model.until { it.receipts.single().fields.totalMinor == 999L }
        recognized.complete(RecognizedText(japanese = "テストストア\nTEL 03-0000-0000\n2027-01-05\n合計 ¥3,482"))

        val fields = model.idle(1).receipts.single().fields
        assertEquals(DraftFields(999, "JPY", "2027-01-05", "03-0000-0000", edited = setOf(DraftField.TOTAL)), fields)
        assertFalse(fields.isProvisional(DraftField.TOTAL))
        assertTrue(fields.isProvisional(DraftField.PHONE))
        stored(id) { it?.fields == fields }
    }

    @Test
    fun `등록번호가 같은 가게의 이름을 임시로 채운다`() = runBlocking {
        f.db.merchants().save(MerchantRow("m", "テストストア", null, "", "T8700110005901", null, "{}"))
        recognized = CompletableDeferred(RecognizedText(japanese = "登録番号 T8700110005901\n合計 ¥3,482"))
        val model = open()
        model.add(listOf(photo("a")), ReceiptSource.CAMERA)
        assertEquals("テストストア", model.until { it.receipts.singleOrNull()?.fields?.merchantName != null }.receipts.single().fields.merchantName)
    }

    @Test
    fun `저장을 누르지 않아도 촬영한 영수증이 대기열에 있고, 화면을 다시 만들면 이어진다`() = runBlocking {
        val model = open()
        model.add(listOf(photo("a"), photo("b")), ReceiptSource.GALLERY)
        val shown = model.idle(2).receipts
        shown.forEach { receipt -> stored(receipt.id) { it != null } }
        assertEquals(shown.map { it.id }.toSet(), f.dao.observeAll().first().map { it.id }.toSet())
        assertTrue(f.dao.observeAll().first().all { it.nextAttemptAt > f.now && it.tripId == "trip" })

        model.close()
        val restored = open().until { it.receipts.size == 2 }.receipts
        assertEquals(shown.map { it.id to it.pages }, restored.map { it.id to it.pages })
        assertEquals(ReceiptSource.GALLERY, restored.first().source)
    }

    @Test
    fun `저장이 끝났다고 알릴 때 이미 전송이 예약되어 있고, 화면이 없어져도 보낸다`() = runBlocking {
        val model = open()
        model.add(listOf(photo("a")), ReceiptSource.CAMERA)
        val id = model.idle(1).receipts.single().id
        val closed = CompletableDeferred<Long>()
        model.save { closed.complete(f.starts.last()) }
        assertEquals(0L, withTimeout(10_000) { closed.await() })
        assertEquals(0L, f.dao.find(id)?.nextAttemptAt)
        model.close()

        f.restart()
        f.runner.run()
        assertEquals(ReceiptUploadRow.SUBMITTED, f.state(id))
    }

    @Test
    fun `이어서 찍으면 같은 영수증의 다음 쪽이 되고, 계속 찍으면 새 영수증이 된다`() = runBlocking {
        val model = open()
        model.add(listOf(photo("a")), ReceiptSource.CAMERA)
        model.idle(1)
        model.add(listOf(photo("b")), ReceiptSource.CAMERA, continued = true)
        val long = model.until { it.receipts.singleOrNull()?.pages?.size == 2 }.receipts.single()
        assertEquals(listOf(1, 2), long.pages.map { it.page })
        model.add(listOf(photo("c")), ReceiptSource.CAMERA)
        val second = model.idle(2).receipts.last()

        model.joinPrevious(second.id)
        val joined = model.until { it.receipts.size == 1 }.receipts.single()
        assertEquals(listOf(1, 2, 3), joined.pages.map { it.page })
        assertTrue(joined.pages.all { File(it.path).exists() })
        withTimeout(10_000) { f.dao.observeAll().first { rows -> rows.map { it.id } == listOf(long.id) } }
        assertEquals(3, f.dao.pages(long.id).size)
    }

    @Test
    fun `저장하지 않고 닫으면 대기열과 사진을 지운다`() = runBlocking {
        val model = open()
        model.add(listOf(photo("a")), ReceiptSource.CAMERA)
        val id = model.idle(1).receipts.single().id
        val closed = CompletableDeferred<Unit>()
        model.discardAll { closed.complete(Unit) }
        withTimeout(10_000) { closed.await() }
        assertTrue(f.dao.observeAll().first().isEmpty())
        assertFalse(f.exists(id))
    }

    @Test
    fun `열 수 없는 사진은 수만 알린다`() = runBlocking {
        val model = open()
        val text = File(f.context.filesDir, "note.txt").apply { writeText("x") }
        model.add(listOf(text.toUri(), photo("a")), ReceiptSource.GALLERY)
        assertEquals(1, model.idle(1).unreadable)
    }
}
