package com.seonology.journey.core.sync

import com.seonology.journey.core.database.IdAlias
import com.seonology.journey.core.database.OutboxDao
import com.seonology.journey.core.database.OutboxEntry
import com.seonology.journey.core.database.OutboxEntry.Companion.CONFLICT
import com.seonology.journey.core.database.OutboxEntry.Companion.PENDING
import com.seonology.journey.core.database.OutboxEntry.Companion.REJECTED
import com.seonology.journey.core.database.OutboxEntry.Companion.SENDING
import com.seonology.journey.core.database.SyncDao
import com.seonology.journey.core.database.SyncIndex
import com.seonology.journey.core.database.SyncState
import com.seonology.journey.core.database.Transactor
import com.seonology.journey.core.model.FieldMerge
import com.seonology.journey.core.model.Uuid7
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.serialization.json.JsonObject

/** 항목 종류마다 하나씩 만든다. 서버가 보낸 JSON을 화면이 읽는 테이블에 넣는다. */
interface EntityStore {
    val entity: String
    suspend fun get(id: String): JsonObject?
    suspend fun put(id: String, payload: JsonObject)
    suspend fun delete(id: String)

    /**
     * 서버가 보낸 값을 휴대폰에서 비교하고 저장하는 형식으로 맞춘다. 요청과 응답의 칸이 다른 항목은 요청의 칸을 여기서 채운다.
     * 채우지 않으면 그 칸의 수정은 기준값도 상대 값도 비어 있어 충돌을 찾지 못한다.
     */
    fun normalize(payload: JsonObject): JsonObject = payload

    /** 아직 보내지 않은 수정 [earlier]에 그 뒤의 수정 [later]를 합친다. */
    fun join(earlier: JsonObject, later: JsonObject): JsonObject = FieldMerge.overlay(earlier, later)

    /** [fields]를 고칠 때 기준값으로 남길 칸. [put]이 다른 칸까지 다시 계산하면 그 칸도 넣어야 수정을 버릴 때 되돌릴 수 있다. */
    fun baseKeys(fields: Set<String>): Set<String> = fields

    /** 아직 보내지 않은 만들기 요청에 [fields]를 합쳐도 되는지. 만들기의 본문에 없는 칸이면 false이고, 수정은 만든 뒤에 따로 보낸다. */
    fun fitsCreate(fields: Set<String>): Boolean = true

    /** 동작 요청([LocalChange.Action])의 응답이 항목 전체인지. true이면 응답을 바로 저장한다. */
    val answersWithItem: Boolean get() = false

    /** 아직 보내지 않은 동작의 본문 [body]를 서버 값 [payload]에 다시 반영한다. 하지 않으면 그 동작을 보낼 때까지 화면이 예전 값으로 돌아간다. */
    fun replay(payload: JsonObject, body: JsonObject): JsonObject = payload
}

/** 화면에서 저장한 변경 1건 */
sealed interface LocalChange {
    val entity: String
    val id: String

    /** [shown]은 서버의 응답이 오기 전까지 화면에만 쓰는 칸이다. [body]에 있는 칸은 [body]의 값을 쓴다. */
    data class Create(
        override val entity: String,
        override val id: String,
        val path: String,
        val body: JsonObject,
        val parentId: String? = null,
        val shown: JsonObject = JsonObject(emptyMap()),
    ) : LocalChange
    data class Update(override val entity: String, override val id: String, val path: String, val fields: JsonObject) : LocalChange
    data class Delete(override val entity: String, override val id: String, val path: String) : LocalChange

    /** 영수증 확정, 별점처럼 `{항목 주소}/{동작}`으로 보내는 요청. [shown]은 화면에 먼저 반영할 값이다. */
    data class Action(
        override val entity: String,
        override val id: String,
        val resource: String,
        val action: String,
        val body: JsonObject,
        val shown: JsonObject,
        val method: String = "POST",
    ) : LocalChange
}

sealed interface SyncOutcome {
    data object Done : SyncOutcome
    data class RetryIn(val millis: Long) : SyncOutcome
    data object SignedOut : SyncOutcome
}

class SyncEngine(
    private val transactor: Transactor,
    private val outbox: OutboxDao,
    private val sync: SyncDao,
    private val api: SyncApi,
    stores: Set<EntityStore>,
    /** 임시 ID를 서버의 ID로 바꿀 때 같은 트랜잭션에서 부른다. 동기화하지 않는 테이블의 ID를 함께 바꾼다. */
    private val onRenamed: suspend (IdAlias) -> Unit = {},
    private val now: () -> Long = System::currentTimeMillis,
) {
    private val stores = stores.associateBy { it.entity }
    private val mutex = Mutex()

    /** 임시 ID에서 서버의 ID로. 임시 ID로 열어 둔 화면은 이 표에 있는 ID로 바꿔 읽는다. */
    val idAliases: Flow<Map<String, String>> = sync.observeAliases().map { all -> all.associate { it.temporary to it.id } }

    /** 화면 자료와 보낼 요청을 한 트랜잭션에 저장한다. */
    suspend fun save(requested: LocalChange) = transactor.run {
        val change = resolved(requested)
        val store = stores.getValue(change.entity)
        val all = requests(change.entity, change.id)
        val (stale, waiting) = all.partition { it.state == REJECTED && it.isAction }
        stale.forEach { outbox.delete(it.opId) } // 거절된 동작은 새 입력이 대신한다
        val parent = unsentParent(change)
        when (change) {
            is LocalChange.Create -> {
                store.put(change.id, FieldMerge.overlay(change.shown, change.body))
                outbox.save(entry(change, "POST", change.path, body = change.body).copy(parentId = parent))
            }

            is LocalChange.Update -> {
                val before = store.get(change.id) ?: return@run
                store.put(change.id, FieldMerge.overlay(before, change.fields))
                val open = waiting.lastOrNull()?.takeIf {
                    it.notApplied && !it.isAction && it.method != "DELETE" && (!it.isCreate || store.fitsCreate(change.fields.keys))
                }
                if (open == null) {
                    val base = FieldMerge.pick(before, store.baseKeys(change.fields.keys))
                    outbox.save(entry(change, "PATCH", change.path, change.path, before.version(), base, change.fields).copy(parentId = parent))
                } else {
                    // 내용이 바뀌므로 새 키를 쓴다. 순서는 createdAt이 지킨다.
                    val base = open.base?.let { FieldMerge.overlay(FieldMerge.pick(before, store.baseKeys(change.fields.keys)), parse(it)) }
                    outbox.delete(open.opId)
                    val merged = open.renewed(open.baseVersion, base, store.join(parse(open.body), change.fields))
                    // 뒤에 만든 새 항목을 가리키게 됐으면 그 항목보다 나중에 보낸다.
                    outbox.save(if (parent == null || open.isCreate) merged else merged.copy(parentId = parent, createdAt = nextCreatedAt()))
                }
            }

            is LocalChange.Action -> {
                val before = store.get(change.id) ?: return@run
                store.put(change.id, FieldMerge.overlay(before, change.shown))
                val base = FieldMerge.pick(before, store.baseKeys(change.shown.keys))
                outbox.save(entry(change, change.method, "${change.resource}/${change.action}", change.resource, before.version(), base, change.body))
            }

            is LocalChange.Delete -> {
                store.delete(change.id)
                val (unsent, uncertain) = waiting.partition { it.notApplied || it.state == CONFLICT }
                unsent.forEach { outbox.delete(it.opId) }
                val unknownToServer = unsent.firstOrNull()?.isCreate == true && uncertain.isEmpty()
                if (unknownToServer) dropChildren(change.id) else outbox.save(entry(change, "DELETE", change.path))
            }
        }
    }

    /** 대기 중인 변경을 보내고 서버의 변경을 받는다. */
    suspend fun run(): SyncOutcome = mutex.withLock {
        val halt = push()
        if (halt != null && !halt.online) return@withLock halt.outcome
        pull() ?: halt?.outcome ?: outbox.nextAttemptAt(now())?.let { SyncOutcome.RetryIn(it - now()) } ?: SyncOutcome.Done
    }

    /** 로그아웃할 때 자료를 지운다. 동기화가 끝나기를 기다리므로 지운 뒤에 앞사람의 자료가 다시 저장되지 않는다. */
    suspend fun clear(wipe: suspend () -> Unit) = mutex.withLock { wipe() }

    /** 전송을 멈춘 이유. 서버에 연결은 되면([online]) 보내기만 멈추고 변경은 받는다. */
    private class Halt(val outcome: SyncOutcome, val online: Boolean)

    /** 보낼 수 있는 요청을 모두 보낸다. 계속할 수 없을 때만 결과를 돌려준다. */
    private suspend fun push(): Halt? {
        outbox.resetSending()
        var failures = 0
        while (true) {
            val entry = claim() ?: return null
            when (val result = api.send(entry)) {
                is SendResult.Ok -> transactor.run {
                    failures = 0
                    outbox.delete(entry.opId)
                    // 동작의 응답은 대부분 항목과 형식이 다르다. 바뀐 항목은 바로 이어지는 변경 받기에서 들어온다.
                    if (!entry.isAction || stores.getValue(entry.entity).answersWithItem) result.body?.let { accepted(entry, it, result.related) }
                }

                is SendResult.Conflict -> transactor.run { resolve(entry, result.current, result.related) }
                is SendResult.Rejected -> outbox.save(entry.copy(state = REJECTED, lastError = result.reason))
                is SendResult.Retry -> {
                    val wait = (30_000L shl (entry.attempts - 1).coerceAtMost(7)).coerceAtMost(3_600_000)
                    outbox.save(entry.copy(state = PENDING, nextAttemptAt = now() + wait, lastError = result.reason))
                    failures++
                    // 한 항목의 서버 오류는 건너뛰고 다음 항목을 보낸다. 연결이 끊겼거나 오류가 이어지면 멈춘다.
                    if (result.offline || failures == 3) return Halt(SyncOutcome.RetryIn(wait), online = !result.offline)
                }

                SendResult.SignedOut -> {
                    outbox.save(entry.copy(state = PENDING))
                    return Halt(SyncOutcome.SignedOut, online = false)
                }
            }
        }
    }

    /** 고르는 일과 보내는 중으로 표시하는 일을 한 트랜잭션에서 한다. 그사이에 저장한 수정이 사라지지 않는다. */
    private suspend fun claim(): OutboxEntry? {
        var claimed: OutboxEntry? = null
        transactor.run {
            claimed = outbox.next(now())?.let { it.copy(state = SENDING, attempts = it.attempts + 1) }?.also { outbox.save(it) }
        }
        return claimed
    }

    /** 서버가 받아들인 요청의 응답을 저장한다. 만들기의 응답에는 서버가 새로 발급한 ID가 들어 있다. */
    private suspend fun accepted(entry: OutboxEntry, body: JsonObject, related: List<Change>) {
        val id = body.text("id")?.takeIf { entry.isCreate } ?: entry.entityId
        if (id != entry.entityId) rename(entry.entity, entry.entityId, id)
        receive(entry.entity, id, body, acknowledged = true)
        rebaseActions(entry, id, stores.getValue(entry.entity).normalize(body).version())
        related.forEach { item -> item.payload?.let { receive(item.entity, item.id, it) } }
    }

    /**
     * 방금 받아들여진 [entry]의 결과 위에서 누른 동작은 새 [version]을 기준으로 보낸다. 그대로 두면 내 요청 때문에 오른 버전이 상대의 수정으로 보인다.
     * 기준 버전이 [entry]와 다르면 그사이 상대가 고친 것이므로 바꾸지 않고 서버의 충돌 응답을 받는다.
     */
    private suspend fun rebaseActions(entry: OutboxEntry, id: String, version: Int?) {
        if (version == null) return
        requests(entry.entity, id).filter { it.isAction && it.state == PENDING && it.attempts == 0 && it.baseVersion == (entry.baseVersion ?: 0) }
            .forEach { outbox.save(it.copy(baseVersion = version)) }
    }

    /** 화면 자료, 받은 항목 목록, 대기 중인 요청에 있는 임시 ID를 모두 서버의 ID로 바꾼다. */
    private suspend fun rename(entity: String, temporary: String, id: String) {
        for (entry in outbox.mentioning(temporary)) {
            outbox.delete(entry.opId)
            // 서버가 모르는 ID로 보낸 요청은 처리됐을 수 없다. 내용이 바뀌었으므로 새 키를 쓴다.
            outbox.save(entry.renamed(temporary, id).copy(opId = if (entry.attempts > 0) Uuid7.next() else entry.opId))
            // 새 여행에 넣은 카드처럼, 아직 보내지 않은 다른 항목의 화면 자료도 임시 ID를 가리킨다. 장소의 메모는 번호 자체가 장소와 같다.
            val store = stores[entry.entity]?.takeIf { entry.entity != entity || entry.entityId != temporary } ?: continue
            val shown = store.get(entry.entityId) ?: continue
            if (entry.entityId == temporary) store.delete(temporary)
            store.put(entry.entityId.replace(temporary, id), shown.renamed(temporary, id))
        }
        // 방문을 지우면 그 메뉴도 지워지므로, 메뉴를 새 방문으로 옮긴 뒤에 지운다.
        stores.getValue(entity).delete(temporary)
        sync.deleteIndex(entity, temporary)
        val alias = IdAlias(temporary, id, entity, now())
        sync.deleteAliases(now() - ALIAS_KEPT_MS)
        sync.saveAlias(alias)
        onRenamed(alias)
    }

    /** 임시 ID로 열어 둔 화면에서 저장한 변경을 서버의 ID로 바꾼다. */
    private suspend fun resolved(change: LocalChange): LocalChange {
        val mentioned = UUID.findAll(change.toString()).map { it.value }.toSet()
        if (mentioned.isEmpty()) return change
        return sync.aliases(mentioned).fold(change) { result, alias -> result.renamed(alias.temporary, alias.id) }
    }

    /** [change]가 가리키는 항목 가운데 아직 서버에 없는 것. 그 항목을 보낸 뒤에 보낸다. 이미 서버에 있는 항목은 기다리지 않는다. */
    private suspend fun unsentParent(change: LocalChange): String? {
        val unsent = outbox.unsentCreates().toSet() - change.id
        if (unsent.isEmpty()) return null
        val mentioned = listOfNotNull((change as? LocalChange.Create)?.parentId) + UUID.findAll(change.toString()).map { it.value }
        return mentioned.find { it in unsent }
    }

    /** 서버에 보내지 않고 지운 여행의 카드처럼, 함께 의미가 없어진 새 항목을 모두 지운다. 만든 뒤에 보내려던 수정과 같은 번호의 메모도 지운다. */
    private suspend fun dropChildren(id: String) {
        for (entry in outbox.mentioning(id).filter { it.isCreate || it.entityId == id }) {
            outbox.forEntity(entry.entityId).forEach { outbox.delete(it.opId) }
            stores[entry.entity]?.delete(entry.entityId)
            if (entry.entityId != id) dropChildren(entry.entityId) // 장소를 버리면 방문이, 방문을 버리면 메뉴가 의미를 잃는다
        }
    }

    private suspend fun resolve(entry: OutboxEntry, latest: JsonObject, related: List<Change>) {
        val store = stores.getValue(entry.entity)
        val current = store.normalize(latest)
        outbox.delete(entry.opId)
        if (entry.baseVersion != null && entry.baseVersion == current.version()) {
            // 버전이 같은데도 거절됐다. 합쳐서 다시 보내도 결과가 같으므로 멈춘다.
            outbox.save(entry.copy(state = REJECTED, lastError = "conflict"))
        } else if (entry.isAction) {
            // 상대가 먼저 고친 항목은 최신 내용을 보고 다시 누르게 한다. 버릴 때 상대의 수정까지 되돌리지 않도록 기준값을 최신 값으로 바꾼다.
            outbox.save(entry.copy(state = REJECTED, lastError = CHANGED, base = FieldMerge.pick(current, parse(entry.base).keys).toString()))
        } else {
            val merged = FieldMerge.merge(parse(entry.base), parse(entry.body), current)
            when {
                merged.conflicts.isNotEmpty() -> outbox.save(entry.copy(state = CONFLICT, theirs = current.toString()))
                merged.body.isNotEmpty() ->
                    outbox.save(entry.renewed(current.version(), FieldMerge.pick(current, store.baseKeys(merged.body.keys)), merged.body))
            }
        }
        receive(entry.entity, entry.entityId, current)
        related.forEach { item -> item.payload?.let { receive(item.entity, item.id, it) } }
    }

    /**
     * 목록 API로 직접 읽은 항목을 넣는다. 15분 뒤 만료되는 사진 주소를 새로 받을 때 쓴다.
     * 저장된 항목만 바꾸고, 그사이 더 새로운 버전을 받았으면 건너뛴다. 새 항목과 삭제는 변경 받기가 처리한다.
     */
    suspend fun refresh(entity: String, items: List<JsonObject>) = transactor.run {
        for (item in items) {
            val id = item.text("id") ?: continue
            val saved = stores.getValue(entity).get(id) ?: continue
            if ((saved.version() ?: 0) <= (item.version() ?: 0)) receive(entity, id, item)
        }
    }

    /** 충돌한 칸에서 내 값과 상대 값 가운데 하나를 골랐을 때 */
    suspend fun choose(opId: String, id: String, keepMine: Boolean) = transactor.run {
        val entry = outbox.forEntity(id).first { it.opId == opId }
        val theirs = parse(entry.theirs)
        outbox.delete(opId)
        if (keepMine) {
            val mine = parse(entry.body)
            outbox.save(entry.renewed(theirs.version(), FieldMerge.pick(theirs, stores.getValue(entry.entity).baseKeys(mine.keys)), mine))
        }
        receive(entry.entity, id, theirs)
    }

    /** 거절된 요청을 버리고 화면을 고치기 전으로 되돌린다. */
    suspend fun discard(opId: String, id: String) = transactor.run {
        val entry = outbox.forEntity(id).first { it.opId == opId }
        val store = stores.getValue(entry.entity)
        outbox.delete(opId)
        if (entry.isCreate) {
            store.delete(id)
            dropChildren(id)
        } else {
            store.get(id)?.let { store.put(id, FieldMerge.overlay(it, parse(entry.base))) }
        }
    }

    private suspend fun pull(): SyncOutcome? {
        val known = stores.keys.sorted().joinToString(",")
        val saved = sync.state()
        // 새 버전에서 자료 종류가 늘면 예전 버전이 건너뛴 자료를 받기 위해 처음부터 다시 받는다.
        var state = saved?.takeIf { it.entities == known }
            ?: SyncState(cursor = null, generation = (saved?.generation ?: 0) + 1, complete = false, entities = known)
        while (true) {
            when (val page = api.changes(state.cursor)) {
                is ChangesResult.Page -> {
                    val done = !page.hasMore
                    val next = state.copy(cursor = page.nextCursor, complete = state.complete || done)
                    transactor.run {
                        for (change in page.changes) {
                            val payload = change.payload
                            if (payload == null) remove(change.entity, change.id) else receive(change.entity, change.id, payload, state.generation)
                        }
                        if (done && !state.complete) {
                            sync.olderThan(state.generation).forEach { if (requests(it.entity, it.id).isEmpty()) remove(it.entity, it.id) }
                        }
                        sync.saveState(next)
                    }
                    state = next
                    if (done) return null
                }

                ChangesResult.Expired -> state = SyncState(cursor = null, generation = state.generation + 1, complete = false, entities = known)
                ChangesResult.Failed -> return SyncOutcome.RetryIn(30_000)
                ChangesResult.SignedOut -> return SyncOutcome.SignedOut
            }
        }
    }

    /**
     * 서버 값을 넣되 아직 보내지 않은 내 수정은 그 위에 남긴다.
     * [acknowledged]이면 방금 보낸 내 요청의 응답이다. 그사이 상대가 고친 내용이 없으므로, 서버가 시각의 표기 등을 바꿨어도 충돌로 보지 않는다.
     */
    private suspend fun receive(entity: String, id: String, received: JsonObject, generation: Int? = null, acknowledged: Boolean = false) {
        val store = stores[entity] ?: return // 새 서버가 보낸 모르는 종류
        val payload = store.normalize(received)
        var unsent = JsonObject(emptyMap())
        val waiting = requests(entity, id)
        for (entry in waiting.filter { it.method == "PATCH" && !it.isAction }) {
            val mine = parse(entry.body)
            val fresh = entry.state == PENDING && entry.attempts == 0
            if (fresh && (acknowledged || FieldMerge.merge(parse(entry.base), mine, payload).conflicts.isEmpty())) {
                outbox.save(entry.copy(baseVersion = payload.version(), base = FieldMerge.pick(payload, store.baseKeys(mine.keys)).toString()))
            }
            unsent = store.join(unsent, mine)
        }
        if (waiting.none { it.method == "DELETE" }) {
            val actions = waiting.filter { it.isAction && it.state != REJECTED }
            store.put(id, actions.fold(FieldMerge.overlay(payload, unsent)) { shown, entry -> store.replay(shown, parse(entry.body)) })
        }
        sync.saveIndex(SyncIndex(entity, id, payload.version() ?: 0, generation ?: sync.state()?.generation ?: 1))
    }

    /** 항목 하나의 대기 중인 요청. 장소와 장소의 메모는 번호가 같으므로 종류까지 맞는 것만 고른다. */
    private suspend fun requests(entity: String, id: String) = outbox.forEntity(id).filter { it.entity == entity }

    private suspend fun remove(entity: String, id: String) {
        stores[entity]?.delete(id)
        sync.deleteIndex(entity, id)
    }

    private suspend fun entry(
        change: LocalChange,
        method: String,
        path: String,
        resource: String? = null,
        baseVersion: Int? = null,
        base: JsonObject? = null,
        body: JsonObject? = null,
    ) = OutboxEntry(
        opId = Uuid7.next(), entity = change.entity, entityId = change.id, method = method, path = path, resource = resource,
        baseVersion = baseVersion, base = base?.toString(), body = body?.toString(),
        createdAt = nextCreatedAt(),
    )

    /** 같은 밀리초에 저장해도 순서가 정해진다. */
    private suspend fun nextCreatedAt() = maxOf(now(), (outbox.lastCreatedAt() ?: 0) + 1)

    private fun OutboxEntry.renewed(baseVersion: Int?, base: JsonObject?, body: JsonObject) = copy(
        opId = Uuid7.next(), state = PENDING, attempts = 0, nextAttemptAt = 0, lastError = null, theirs = null,
        baseVersion = baseVersion, base = base?.toString(), body = body.toString(),
    )

    private val OutboxEntry.isAction get() = resource != null && resource != path
    private val OutboxEntry.isCreate get() = method == "POST" && !isAction

    /** 서버에 반영되지 않은 것이 확실한 요청. 한 번이라도 보내고 답을 받지 못한 요청은 처리됐을 수 있다. */
    private val OutboxEntry.notApplied get() = state == REJECTED || state == PENDING && attempts == 0

    private fun JsonObject.renamed(from: String, to: String) = parse(toString().replace(from, to))

    private fun OutboxEntry.renamed(from: String, to: String) = copy(
        entityId = entityId.replace(from, to), parentId = parentId?.replace(from, to), path = path.replace(from, to), resource = resource?.replace(from, to),
        body = body?.replace(from, to), base = base?.replace(from, to), theirs = theirs?.replace(from, to),
    )

    private fun LocalChange.renamed(from: String, to: String): LocalChange {
        val id = id.replace(from, to)
        return when (this) {
            is LocalChange.Create ->
                copy(id = id, path = path.replace(from, to), body = body.renamed(from, to), parentId = parentId?.replace(from, to), shown = shown.renamed(from, to))
            is LocalChange.Update -> copy(id = id, path = path.replace(from, to), fields = fields.renamed(from, to))
            is LocalChange.Delete -> copy(id = id, path = path.replace(from, to))
            is LocalChange.Action -> copy(id = id, resource = resource.replace(from, to), body = body.renamed(from, to), shown = shown.renamed(from, to))
        }
    }

    companion object {
        /** 상대가 먼저 고쳐서 멈춘 동작 요청의 `lastError` */
        const val CHANGED = "changed"

        /** 임시 ID를 쓰는 화면이 남아 있을 수 있는 기간 */
        private const val ALIAS_KEPT_MS = 30L * 24 * 60 * 60 * 1000
        private val UUID = Regex("[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}")
    }
}
