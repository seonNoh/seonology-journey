package com.seonology.journey.feature.ledger.receipt

import androidx.lifecycle.SavedStateHandle
import androidx.lifecycle.viewModelScope
import com.seonology.journey.api.model.Receipt
import com.seonology.journey.core.database.OutboxEntry
import com.seonology.journey.core.network.ApiJson
import com.seonology.journey.core.sync.SendResult
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.Job
import kotlinx.coroutines.cancelAndJoin
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.launchIn
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.test.resetMain
import kotlinx.coroutines.test.setMain
import kotlinx.coroutines.withTimeout
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.jsonObject
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/** 실제 Room과 실제 동기화 엔진으로 저장한다. 서버의 응답만 흉내 낸다. */
@OptIn(ExperimentalCoroutinesApi::class)
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class ReceiptViewModelTest {
    private val f = ReceiptFixtures()
    private val sent = mutableListOf<OutboxEntry>()
    private lateinit var model: ReceiptViewModel

    @Before
    fun main() = Dispatchers.setMain(Dispatchers.Default.limitedParallelism(1))

    @After
    fun close() {
        runBlocking { model.viewModelScope.coroutineContext[Job]!!.cancelAndJoin() }
        Dispatchers.resetMain()
        f.close()
    }

    private suspend fun open(receipt: Receipt) {
        f.store(receipt)
        model = ReceiptViewModel(
            receipt.id, SavedStateHandle(), f.db.receipts(), f.db.receiptScans(), f.dao, f.db.outbox(), f.db.categories(), f.db.accounts(), f.db.trips(),
            f.engine, f.api, f.queue, { f.synced.incrementAndGet() },
        )
        model.state.launchIn(model.viewModelScope)
        until { it.edit.version == 3 }
    }

    private suspend fun until(ready: (ReceiptForm) -> Boolean) = withTimeout(10_000) {
        model.state.first { state -> !state.busy && (state.content as? ReceiptContent.Loaded)?.view?.form?.let(ready) == true }
    }

    private suspend fun save(mode: SaveMode): ReceiptMessage {
        model.save(mode)
        return withTimeout(10_000) { model.messages.first() }
    }

    /** 고친 칸을 합치고 버전을 1 올려 응답하는 서버 */
    private fun accept(entry: OutboxEntry): SendResult {
        sent += entry
        if (entry.method != "PATCH") return SendResult.Ok(null)
        val before = ApiJson.encodeToJsonElement(Receipt.serializer(), ReceiptFixtures.receipt()).jsonObject
        return SendResult.Ok(JsonObject(before + body(entry) + ("version" to JsonPrimitive(4))))
    }

    private fun body(entry: OutboxEntry) = ReceiptFixtures.json(entry.body!!)
    private suspend fun waiting() = f.db.outbox().forEntity("r").map { "${it.method} ${it.path}" }

    @Test
    fun `고친 칸을 먼저 보내고 새 버전으로 확정한다`() = runBlocking {
        f.reply = ::accept
        open(ReceiptFixtures.receipt())
        model.edit { it.copy(totalMinor = 990) }
        until { it.edit.totalMinor == 990L }
        assertEquals(ReceiptMessage.SAVED, save(SaveMode.ITEMS))
        assertEquals(listOf("PATCH receipts/r" to 3, "POST receipts/r/confirm" to 4), sent.map { "${it.method} ${it.path}" to it.baseVersion })
        assertEquals(JsonPrimitive(true), body(sent.last())["split_by_item"])
        assertEquals("confirmed", f.db.receipts().find("r")?.reviewState)
    }

    @Test
    fun `연결이 없으면 고친 칸만 남기고 확정은 넣지 않는다`() = runBlocking {
        open(ReceiptFixtures.receipt())
        model.edit { it.copy(totalMinor = 990) }
        until { it.edit.totalMinor == 990L }
        assertEquals(ReceiptMessage.EDITS_WAITING, save(SaveMode.ITEMS))
        assertEquals(listOf("PATCH receipts/r"), waiting())
        assertEquals(990L, f.db.receipts().find("r")?.totalMinor)
    }

    @Test
    fun `고친 칸이 없으면 연결이 없어도 확정을 대기열에 넣는다`() = runBlocking {
        open(ReceiptFixtures.receipt())
        assertEquals(ReceiptMessage.WAITING, save(SaveMode.TOTAL_ONLY))
        assertEquals(listOf("POST receipts/r/confirm"), waiting())
    }

    @Test
    fun `연결된 영수증은 거래의 번호로 확정하고 거래 분리만 번호를 뺀다`() = runBlocking {
        f.reply = ::accept
        open(ReceiptFixtures.receipt(transactionId = "t"))
        assertEquals(ReceiptMessage.SAVED, save(SaveMode.ITEMS))
        assertEquals(JsonPrimitive("t"), body(sent.last())["transaction_id"])
        until { true }
        assertEquals(ReceiptMessage.DETACHED, save(SaveMode.DETACH))
        assertTrue("transaction_id" !in body(sent.last()))
    }

    @Test
    fun `상대가 먼저 고쳤으면 확정하지 않고 최신 값을 보여 준다`() = runBlocking {
        val latest = ApiJson.encodeToJsonElement(Receipt.serializer(), ReceiptFixtures.receipt(total = 1_200)).jsonObject + ("version" to JsonPrimitive(5))
        f.reply = { SendResult.Conflict(JsonObject(latest)) }
        open(ReceiptFixtures.receipt())
        assertEquals(ReceiptMessage.CONFLICT, save(SaveMode.ITEMS))
        until { it.edit.version == 5 && it.edit.totalMinor == 1_200L }
        assertTrue(waiting().isEmpty())
        assertEquals("needs_review", f.db.receipts().find("r")?.reviewState)
    }
}
