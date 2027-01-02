package com.seonology.journey.core.sync

import com.seonology.journey.core.database.IdAlias
import com.seonology.journey.core.database.OutboxDao
import com.seonology.journey.core.database.OutboxEntry
import com.seonology.journey.core.database.SyncDao
import com.seonology.journey.core.database.SyncIndex
import com.seonology.journey.core.database.SyncState
import com.seonology.journey.core.database.Transactor
import com.seonology.journey.core.model.Uuid7
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.flowOf
import kotlinx.coroutines.test.runTest
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.jsonObject
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertNotEquals
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

class SyncEngineTest {
    private val outbox = FakeOutbox()
    private val sync = FakeSync()
    private val store = FakeStore()
    private val api = FakeApi()
    private var clock = 1_000L
    private val engine = SyncEngine(Transactor { it() }, outbox, sync, api, setOf(store)) { clock }

    @Test
    fun `보내기 전에 연달아 고치면 요청 하나로 합친다`() = runTest {
        seed("""{"id":"a","version":3,"title":"점심","memo":""}""")
        engine.save(update("a", """{"title":"브런치"}"""))
        engine.save(update("a", """{"title":"저녁","memo":"창가"}"""))
        assertEquals(SyncOutcome.Done, engine.run())
        assertEquals(listOf("""PATCH a v3 {"title":"저녁","memo":"창가"}"""), api.log)
        assertEquals("저녁", store.text("a", "title"))
    }

    @Test
    fun `만들고 고친 항목은 POST 한 번으로 보낸다`() = runTest {
        engine.save(create("b", """{"id":"b","title":"장보기"}"""))
        engine.save(update("b", """{"title":"장보기 2"}"""))
        engine.run()
        assertEquals(listOf("""POST b vnull {"id":"b","title":"장보기 2"}"""), api.log)
    }

    @Test
    fun `보내기 전에 지운 새 항목은 전송하지 않는다`() = runTest {
        engine.save(create("c", """{"id":"c","title":"실수"}"""))
        engine.save(LocalChange.Delete("card", "c", "cards/c"))
        engine.run()
        assertTrue(api.log.isEmpty())
        assertNull(store.rows["c"])
    }

    @Test
    fun `상대가 다른 칸을 고쳤으면 자동으로 합쳐서 다시 보낸다`() = runTest {
        seed("""{"id":"a","version":1,"title":"점심","memo":""}""")
        engine.save(update("a", """{"memo":"창가"}"""))
        api.replies += SendResult.Conflict(json("""{"id":"a","version":2,"title":"저녁","memo":""}"""))
        assertEquals(SyncOutcome.Done, engine.run())
        assertEquals(listOf("""PATCH a v1 {"memo":"창가"}""", """PATCH a v2 {"memo":"창가"}"""), api.log)
        assertNotEquals(api.keys[0], api.keys[1])
        assertEquals("저녁", store.text("a", "title"))
        assertEquals("창가", store.text("a", "memo"))
    }

    @Test
    fun `같은 칸을 다르게 고치면 멈추고 다른 항목은 계속 보낸다`() = runTest {
        seed("""{"id":"a","version":1,"title":"점심"}""")
        seed("""{"id":"b","version":1,"title":"관광"}""")
        engine.save(update("a", """{"title":"브런치"}"""))
        engine.save(update("b", """{"title":"온천"}"""))
        api.replies += SendResult.Conflict(json("""{"id":"a","version":2,"title":"저녁"}"""))
        assertEquals(SyncOutcome.Done, engine.run())
        assertEquals(OutboxEntry.CONFLICT, outbox.rows.single().state)
        assertEquals("브런치", store.text("a", "title"))
        assertEquals("""PATCH b v1 {"title":"온천"}""", api.log.last())

        engine.choose(outbox.rows.single().opId, "a", keepMine = true)
        assertEquals(SyncOutcome.Done, engine.run())
        assertEquals("""PATCH a v2 {"title":"브런치"}""", api.log.last())
        assertTrue(outbox.rows.isEmpty())
    }

    @Test
    fun `전송 결과를 모르면 같은 키로 다시 보내고 그 뒤의 수정은 따로 보낸다`() = runTest {
        seed("""{"id":"a","version":1,"title":"점심"}""")
        engine.save(update("a", """{"title":"브런치"}"""))
        api.replies += SendResult.Retry("timeout")
        assertEquals(SyncOutcome.RetryIn(30_000), engine.run())
        engine.save(update("a", """{"title":"저녁"}"""))
        clock += 1_000
        assertEquals(SyncOutcome.RetryIn(29_000), engine.run()) // 30초가 지나지 않아 보내지 않음
        assertEquals(1, api.log.size)
        clock += 31_000
        assertEquals(SyncOutcome.Done, engine.run())
        assertEquals(api.keys[0], api.keys[1])
        assertEquals(listOf("""PATCH a v1 {"title":"브런치"}""", """PATCH a v2 {"title":"저녁"}"""), api.log.drop(1))
        assertEquals("저녁", store.text("a", "title"))
    }

    @Test
    fun `서버의 변경을 받아도 보내지 않은 수정은 남는다`() = runTest {
        seed("""{"id":"a","version":1,"title":"점심","memo":""}""")
        api.replies += SendResult.Retry("offline")
        engine.save(update("a", """{"memo":"창가"}"""))
        engine.run()
        api.pages += ChangesResult.Page(listOf(Change("card", "a", json("""{"id":"a","version":5,"title":"저녁","memo":""}"""))), "c1", false)
        engine.run()
        assertEquals("저녁", store.text("a", "title"))
        assertEquals("창가", store.text("a", "memo"))
    }

    @Test
    fun `커서가 만료되면 처음부터 받고 서버에서 없어진 항목을 지운다`() = runTest {
        api.pages += ChangesResult.Page(listOf(change("a", 1), change("b", 1)), "c1", false)
        engine.run()
        api.pages += listOf(ChangesResult.Expired, ChangesResult.Page(listOf(change("a", 2)), "c2", true), ChangesResult.Page(listOf(change("d", 1)), "c3", false))
        assertEquals(SyncOutcome.Done, engine.run())
        assertEquals(setOf("a", "d"), store.rows.keys)
        assertEquals("c3", sync.state?.cursor)
    }

    @Test
    fun `자료 종류가 늘어난 새 버전은 처음부터 다시 받는다`() = runTest {
        sync.state = SyncState(cursor = "c9", generation = 1, complete = true, entities = "note")
        api.pages += ChangesResult.Page(listOf(change("a", 3)), "c10", false)
        engine.run()
        engine.run()
        assertEquals(listOf(null, "c10"), api.asked)
        assertEquals(setOf("a"), store.rows.keys)
    }

    @Test
    fun `거절된 요청은 그 항목만 멈춘다`() = runTest {
        seed("""{"id":"a","version":1,"title":"점심"}""")
        engine.save(update("a", """{"title":""}"""))
        engine.save(create("b", """{"id":"b","title":"새 카드"}"""))
        api.replies += SendResult.Rejected("VALIDATION_FAILED")
        assertEquals(SyncOutcome.Done, engine.run())
        assertEquals(OutboxEntry.REJECTED, outbox.rows.single().state)
        assertEquals(2, api.log.size)
    }

    @Test
    fun `거절된 요청을 고치면 새 키로 다시 보낸다`() = runTest {
        engine.save(create("b", """{"id":"b","title":""}"""))
        api.replies += SendResult.Rejected("VALIDATION_FAILED")
        engine.run()
        engine.save(update("b", """{"title":"장보기"}"""))
        assertEquals(SyncOutcome.Done, engine.run())
        assertEquals("""POST b vnull {"id":"b","title":"장보기"}""", api.log.last())
        assertNotEquals(api.keys[0], api.keys[1])
        assertTrue(outbox.rows.isEmpty())
    }

    @Test
    fun `거절된 새 항목을 지우면 서버에 보낼 것이 없다`() = runTest {
        engine.save(create("b", """{"id":"b","title":""}"""))
        api.replies += SendResult.Rejected("VALIDATION_FAILED")
        engine.run()
        engine.save(LocalChange.Delete("card", "b", "cards/b"))
        engine.run()
        assertEquals(1, api.log.size)
        assertTrue(outbox.rows.isEmpty())
    }

    @Test
    fun `답을 받지 못한 새 항목을 지우면 POST를 확인한 뒤 DELETE를 보낸다`() = runTest {
        engine.save(create("b", """{"id":"b","title":"장보기"}"""))
        api.replies += SendResult.Retry("timeout", offline = true)
        engine.run()
        engine.save(LocalChange.Delete("card", "b", "cards/b"))
        clock += 31_000
        assertEquals(SyncOutcome.Done, engine.run())
        assertEquals(listOf("POST b", "POST b", "DELETE b"), api.log.map { it.substringBefore(" v") })
        assertNull(store.rows["b"])
    }

    @Test
    fun `보내는 동안 고친 내용은 다음 요청으로 보낸다`() = runTest {
        seed("""{"id":"a","version":1,"title":"점심","memo":""}""")
        engine.save(update("a", """{"title":"저녁"}"""))
        api.onSend = {
            api.onSend = null
            engine.save(update("a", """{"memo":"창가"}"""))
        }
        assertEquals(SyncOutcome.Done, engine.run())
        assertEquals(listOf("""PATCH a v1 {"title":"저녁"}""", """PATCH a v2 {"memo":"창가"}"""), api.log)
        assertEquals("창가", store.text("a", "memo"))
    }

    @Test
    fun `한 항목의 서버 오류는 다른 항목을 막지 않고 연결이 끊기면 바로 멈춘다`() = runTest {
        listOf("a", "b", "c").forEach { engine.save(create(it, """{"id":"$it","title":"$it"}""")) }
        api.replies += SendResult.Retry("http_500")
        assertEquals(SyncOutcome.RetryIn(30_000), engine.run())
        assertEquals("a", outbox.rows.single().entityId)

        engine.save(create("d", """{"id":"d","title":"d"}"""))
        clock += 31_000
        api.replies += SendResult.Retry("UnknownHostException", offline = true)
        assertEquals(SyncOutcome.RetryIn(60_000), engine.run())
        assertEquals(setOf("a", "d"), outbox.rows.map { it.entityId }.toSet())
        assertEquals(4, api.log.size)
    }

    @Test
    fun `확정하기 전에 상대가 고쳤으면 최신 내용을 보여 주고 멈춘다`() = runTest {
        seed("""{"id":"r","version":1,"total":"900","status":"review"}""")
        engine.save(LocalChange.Action("card", "r", "receipts/r", "confirm", json("{}"), json("""{"status":"confirmed"}""")))
        assertEquals("confirmed", store.text("r", "status"))
        api.replies += SendResult.Conflict(json("""{"id":"r","version":2,"total":"980","status":"review"}"""))
        assertEquals(SyncOutcome.Done, engine.run())
        assertEquals("review", store.text("r", "status"))
        assertEquals("980", store.text("r", "total"))
        assertEquals(SyncEngine.CHANGED, outbox.rows.single().lastError)

        engine.save(LocalChange.Action("card", "r", "receipts/r", "confirm", json("{}"), json("""{"status":"confirmed"}""")))
        assertEquals(SyncOutcome.Done, engine.run())
        assertEquals("POST r v2 {}", api.log.last())
        assertTrue(outbox.rows.isEmpty())
    }

    @Test
    fun `로그인이 풀리면 대기 자료를 그대로 두고 멈춘다`() = runTest {
        engine.save(create("b", """{"id":"b","title":"장보기"}"""))
        api.replies += SendResult.SignedOut
        assertEquals(SyncOutcome.SignedOut, engine.run())
        assertEquals(OutboxEntry.PENDING, outbox.rows.single().state)
        assertEquals("장보기", store.text("b", "title"))
    }

    @Test
    fun `거절된 수정을 버리면 고치기 전 값으로 돌아간다`() = runTest {
        seed("""{"id":"a","version":1,"title":"점심"}""")
        engine.save(update("a", """{"title":""}"""))
        api.replies += SendResult.Rejected("VALIDATION_FAILED")
        engine.run()
        engine.discard(outbox.rows.single().opId, "a")
        assertEquals("점심", store.text("a", "title"))
        assertTrue(outbox.rows.isEmpty())
    }

    @Test
    fun `보내는 동안 고친 시각의 표기를 서버가 바꿔도 충돌로 보지 않는다`() = runTest {
        seed("""{"id":"a","version":1,"start_at":"2027-01-10T00:00:00Z"}""")
        engine.save(update("a", """{"start_at":"2027-01-10T10:00:00+09:00"}"""))
        api.onSend = {
            api.onSend = null
            engine.save(update("a", """{"start_at":"2027-01-10T11:00:00+09:00"}"""))
            api.replies += SendResult.Ok(json("""{"id":"a","version":2,"start_at":"2027-01-10T01:00:00Z"}"""))
        }
        assertEquals(SyncOutcome.Done, engine.run())
        assertEquals("""PATCH a v2 {"start_at":"2027-01-10T11:00:00+09:00"}""", api.log.last())
        assertTrue(outbox.rows.isEmpty())
    }

    @Test
    fun `버전이 같은데 거절된 요청은 반복해서 보내지 않는다`() = runTest {
        seed("""{"id":"a","version":1,"title":"점심"}""")
        engine.save(update("a", """{"title":"저녁"}"""))
        api.replies += SendResult.Conflict(json("""{"id":"a","version":1,"title":"점심"}"""))
        assertEquals(SyncOutcome.Done, engine.run())
        assertEquals(OutboxEntry.REJECTED, outbox.rows.single().state)
        assertEquals(1, api.log.size)
    }

    @Test
    fun `서버 오류로 전송을 멈춰도 상대의 변경은 받는다`() = runTest {
        listOf("a", "b", "c", "d").forEach { engine.save(create(it, """{"id":"$it","title":"$it"}""")) }
        repeat(3) { api.replies += SendResult.Retry("http_500") }
        api.pages += ChangesResult.Page(listOf(change("z", 1)), "c1", false)
        assertEquals(SyncOutcome.RetryIn(30_000), engine.run())
        assertEquals(3, api.log.size)
        assertTrue("z" in store.rows)
    }

    @Test
    fun `보내지 않은 항목을 지우면 그 아래에 만든 항목도 함께 지운다`() = runTest {
        val (parent, child) = Uuid7.next() to Uuid7.next()
        engine.save(create(parent, """{"title":"여행"}"""))
        engine.save(LocalChange.Create("card", child, "cards/$parent/items", json("""{"title":"카드"}"""), parentId = parent))
        engine.save(LocalChange.Delete("card", parent, "cards/$parent"))
        assertTrue(outbox.rows.isEmpty())
        assertTrue(store.rows.isEmpty())
    }

    @Test
    fun `아직 없는 항목을 가리키는 수정은 그 항목을 보낸 뒤에 새 번호로 보낸다`() = runTest {
        val temporary = Uuid7.next()
        seed("""{"id":"photo","version":1,"favorite":false,"card_id":null}""")
        engine.save(update("photo", """{"favorite":true}""")) // 카드보다 먼저 저장한 수정
        engine.save(create(temporary, """{"title":"새 카드"}"""))
        engine.save(update("photo", """{"card_id":"$temporary"}"""))
        api.replies += SendResult.Ok(json("""{"id":"server","version":1,"title":"새 카드"}"""))
        assertEquals(SyncOutcome.Done, engine.run())
        assertEquals(listOf("POST $temporary", "PATCH photo"), api.log.map { it.substringBefore(" v") })
        assertTrue(""""card_id":"server"""" in api.log.last())
        assertEquals("server", store.text("photo", "card_id"))
        assertTrue("server" in store.rows && temporary !in store.rows)
    }

    @Test
    fun `만드는 요청을 보내는 동안 지우면 서버의 번호로 지운다`() = runTest {
        val temporary = Uuid7.next()
        engine.save(create(temporary, """{"title":"실수"}"""))
        api.onSend = {
            api.onSend = null
            engine.save(LocalChange.Delete("card", temporary, "cards/$temporary"))
            api.replies += SendResult.Ok(json("""{"id":"server","version":1,"title":"실수"}"""))
        }
        assertEquals(SyncOutcome.Done, engine.run())
        assertEquals("DELETE server", api.log.last().substringBefore(" v"))
        assertTrue(store.rows.isEmpty())
    }

    @Test
    fun `목록에서 새로 읽은 값은 저장된 항목에만 넣고 더 새로운 버전은 지킨다`() = runTest {
        seed("""{"id":"a","version":2,"url":"old"}""")
        seed("""{"id":"b","version":5,"url":"old"}""")
        engine.refresh("card", listOf(json("""{"id":"a","version":2,"url":"new"}"""), json("""{"id":"b","version":4,"url":"new"}"""), json("""{"id":"gone","version":1}""")))
        assertEquals("new", store.text("a", "url"))
        assertEquals("old", store.text("b", "url"))
        assertTrue("gone" !in store.rows)
    }

    /** 서버와 화면이 같은 값을 가진 상태에서 시작한다. */
    private fun seed(text: String) {
        val payload = json(text)
        val id = payload.getValue("id").toString().trim('"')
        store.rows[id] = payload
        api.known[id] = payload
    }

    private fun json(text: String): JsonObject = Json.parseToJsonElement(text).jsonObject
    private fun update(id: String, fields: String) = LocalChange.Update("card", id, "cards/$id", json(fields))
    private fun create(id: String, body: String) = LocalChange.Create("card", id, "cards", json(body))
    private fun change(id: String, version: Int) = Change("card", id, json("""{"id":"$id","version":$version}"""))
}

private class FakeStore : EntityStore {
    override val entity = "card"
    val rows = linkedMapOf<String, JsonObject>()
    fun text(id: String, key: String) = rows.getValue(id).getValue(key).toString().trim('"')
    override suspend fun get(id: String) = rows[id]
    override suspend fun put(id: String, payload: JsonObject) { rows[id] = payload }
    override suspend fun delete(id: String) { rows.remove(id) }
}

private class FakeApi : SyncApi {
    val log = mutableListOf<String>()
    val keys = mutableListOf<String>()
    val replies = ArrayDeque<SendResult>()
    val pages = ArrayDeque<ChangesResult>()
    val known = mutableMapOf<String, JsonObject>()
    var onSend: (suspend () -> Unit)? = null
    override suspend fun send(entry: OutboxEntry): SendResult {
        log += "${entry.method} ${entry.entityId} v${entry.baseVersion} ${entry.body}"
        keys += entry.opId
        onSend?.invoke()
        replies.removeFirstOrNull()?.let {
            if (it is SendResult.Conflict) known[entry.entityId] = it.current
            return it
        }
        val body = Json.parseToJsonElement(entry.body ?: "{}").jsonObject
        val saved = body + mapOf("id" to Json.parseToJsonElement("\"${entry.entityId}\""), "version" to Json.parseToJsonElement("${(entry.baseVersion ?: 0) + 1}"))
        return SendResult.Ok(if (entry.method == "DELETE") null else JsonObject(server(entry.entityId) + saved).also { known[entry.entityId] = it })
    }

    private fun server(id: String) = known[id] ?: JsonObject(emptyMap())
    val asked = mutableListOf<String?>()
    override suspend fun changes(cursor: String?): ChangesResult {
        asked += cursor
        return pages.removeFirstOrNull() ?: ChangesResult.Page(emptyList(), cursor ?: "c0", false)
    }
}

private class FakeOutbox : OutboxDao {
    override suspend fun unsentCreates() = rows.filter { it.method == "POST" && (it.resource == null || it.resource == it.path) }.map { it.entityId }.distinct()
    val rows = mutableListOf<OutboxEntry>()
    private fun sorted() = rows.sortedWith(compareBy({ it.createdAt }, { it.opId }))
    override suspend fun next(now: Long) = sorted().firstOrNull { o ->
        o.state == OutboxEntry.PENDING && o.nextAttemptAt <= now && rows.none { it.createdAt < o.createdAt && (it.entityId == o.entityId || it.entityId == o.parentId) }
    }
    override suspend fun forEntity(id: String) = sorted().filter { it.entityId == id }
    override suspend fun mentioning(id: String) = sorted().filter { o ->
        listOfNotNull(o.entityId, o.parentId, o.path, o.resource, o.body, o.base, o.theirs).any { id in it }
    }
    override suspend fun save(entry: OutboxEntry) { rows.removeAll { it.opId == entry.opId }; rows += entry }
    override suspend fun delete(opId: String) { rows.removeAll { it.opId == opId } }
    override suspend fun resetSending() { rows.replaceAll { if (it.state == OutboxEntry.SENDING) it.copy(state = OutboxEntry.PENDING) else it } }
    override suspend fun nextAttemptAt(now: Long) = rows.filter { it.state == OutboxEntry.PENDING && it.nextAttemptAt > now }.minOfOrNull { it.nextAttemptAt }
    override suspend fun lastCreatedAt() = rows.maxOfOrNull { it.createdAt }
    override fun observeWaiting() = flowOf(rows.size)
    override fun observeProblems() = flowOf(emptyList<OutboxEntry>())
}

private class FakeSync : SyncDao {
    var state: SyncState? = null
    val index = mutableMapOf<Pair<String, String>, SyncIndex>()
    override suspend fun state() = state
    override suspend fun saveState(state: SyncState) { this.state = state }
    override suspend fun saveIndex(index: SyncIndex) { this.index[index.entity to index.id] = index }
    override suspend fun deleteIndex(entity: String, id: String) { index.remove(entity to id) }
    override suspend fun olderThan(generation: Int) = index.values.filter { it.generation < generation }
    val aliases = MutableStateFlow(emptyList<IdAlias>())
    override suspend fun saveAlias(alias: IdAlias) { aliases.value += alias }
    override suspend fun aliases(ids: Collection<String>) = aliases.value.filter { it.temporary in ids }
    override fun observeAliases() = aliases
    override suspend fun deleteAliases(before: Long) { aliases.value = aliases.value.filter { it.createdAt >= before } }
}
