package com.seonology.journey.feature.media.album

import com.seonology.journey.core.database.AlbumDao
import com.seonology.journey.core.database.MediaDao
import com.seonology.journey.core.database.OutboxDao
import com.seonology.journey.core.database.OutboxEntry
import com.seonology.journey.core.database.UploadDao
import com.seonology.journey.core.network.ApiJson
import com.seonology.journey.core.sync.AlbumEdits
import com.seonology.journey.core.sync.Entities
import com.seonology.journey.core.sync.LocalChange
import com.seonology.journey.core.sync.SyncEngine
import com.seonology.journey.core.sync.SyncTrigger
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.map
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.jsonObject
import javax.inject.Inject

/** 사진을 더한 결과. [uploading]은 아직 올리는 중이라 넣지 못한 사진의 수이다. */
internal data class AddResult(val added: Int, val already: Int, val uploading: Int)

/** 사람이 확인해야 하는 앨범의 변경 */
internal data class AlbumProblem(val opId: String, val albumId: String, val kind: Kind, val mine: String? = null, val theirs: String? = null) {
    enum class Kind {
        /** 상대가 먼저 고쳐 내 사진 변경을 보내지 않았다. 화면은 이미 최신 순서이다. */
        CHANGED,

        /** 두 사람이 이름을 다르게 고쳤다. */
        TITLE,

        /** 서버가 받지 않았다. 버리면 고치기 전으로 돌아간다. */
        REJECTED,
    }
}

/** 앨범의 저장. 모두 전송 대기열을 거치므로 인터넷이 없어도 저장된다. */
internal class AlbumEditor @Inject constructor(
    private val albums: AlbumDao,
    private val media: MediaDao,
    private val outbox: OutboxDao,
    uploads: UploadDao,
    private val engine: SyncEngine,
    private val trigger: SyncTrigger,
) {
    /** 인터넷 없이 만든 앨범은 전송한 뒤 번호가 바뀐다. */
    fun current(id: String): Flow<String> = engine.idAliases.map { it[id] ?: id }.distinctUntilChanged()

    val problems: Flow<List<AlbumProblem>> = outbox.observeProblems().map { all -> all.filter { it.entity == Entities.ALBUM }.map(::describe) }.distinctUntilChanged()

    /** 올리는 중이라 아직 앨범에 넣을 수 없는 사진의 수. 재생본을 먼저 보낸 동영상은 서버가 이미 알고 있으므로 세지 않는다. */
    val uploading: Flow<Int> = combine(uploads.observeActive(), media.observeCount()) { items, _ -> items.map { it.mediaId }.distinct() }
        .map { ids -> ids.size - known(ids).size }.distinctUntilChanged()

    /** 만든 앨범의 번호와 넣은 결과 */
    suspend fun create(title: String, tripId: String?, mediaIds: List<String> = emptyList()): Pair<String, AddResult> {
        val wanted = mediaIds.distinct()
        val known = known(wanted)
        val change = AlbumEdits.create(title.trim(), tripId, known)
        save(change)
        return change.id to AddResult(known.size, 0, wanted.size - known.size)
    }

    suspend fun rename(id: String, title: String) = save(AlbumEdits.rename(id, title.trim()))
    suspend fun setCover(id: String, mediaId: String) = save(AlbumEdits.setCover(id, mediaId))

    /** 사진은 남는다. */
    suspend fun delete(id: String) = save(AlbumEdits.delete(id))

    suspend fun add(id: String, mediaIds: List<String>): AddResult {
        val current = albums.mediaIds(id)
        val wanted = mediaIds.distinct()
        val known = known(wanted)
        val fresh = known - current.toSet()
        if (fresh.isNotEmpty()) save(AlbumEdits.changeItems(id, current, add = fresh))
        return AddResult(fresh.size, known.size - fresh.size, wanted.size - known.size)
    }

    /** 뺀 사진을 되돌릴 수 있도록 빼기 전의 순서를 돌려준다. */
    suspend fun remove(id: String, mediaIds: Set<String>): List<String> {
        val current = albums.mediaIds(id)
        val present = current.filter { it in mediaIds }
        if (present.isNotEmpty()) save(AlbumEdits.changeItems(id, current, remove = present))
        return current
    }

    /** [before]의 자리에 다시 넣는다. 그사이 더해진 사진은 뒤에 남는다. */
    suspend fun restore(id: String, mediaIds: Set<String>, before: List<String>) {
        val current = albums.mediaIds(id)
        val add = before.filter { it in mediaIds && it !in current }
        if (add.isEmpty()) return
        val kept = current.toSet() + add
        val order = before.filter { it in kept }
        save(AlbumEdits.changeItems(id, current, add = add, order = order + (current - order.toSet())))
    }

    /** [base]는 고치기 시작할 때의 순서이다. 그사이 순서가 바뀌었으면 저장하지 않고 false를 돌려준다. */
    suspend fun reorder(id: String, base: List<String>, order: List<String>): Boolean {
        val current = albums.mediaIds(id)
        if (current != base) return false
        if (order != current) save(AlbumEdits.changeItems(id, current, order = order))
        return true
    }

    /** 거절된 변경을 버린다. 상대가 먼저 고친 경우에는 상대의 수정이 그대로 남는다. */
    suspend fun dismiss(problem: AlbumProblem) {
        engine.discard(problem.opId, problem.albumId)
        trigger.request()
    }

    suspend fun chooseTitle(problem: AlbumProblem, keepMine: Boolean) {
        engine.choose(problem.opId, problem.albumId, keepMine)
        trigger.request()
    }

    private suspend fun save(change: LocalChange) {
        engine.save(change)
        trigger.request()
    }

    /** 서버에서 받은 사진만 남긴다. 순서는 그대로이다. */
    private suspend fun known(ids: List<String>): List<String> {
        val found = ids.chunked(CHUNK).flatMap { media.findAll(it) }.map { it.id }.toSet()
        return ids.filter { it in found }
    }

    private companion object {
        const val CHUNK = 500

        fun describe(entry: OutboxEntry): AlbumProblem {
            val kind = when {
                entry.state == OutboxEntry.CONFLICT -> AlbumProblem.Kind.TITLE
                entry.lastError == SyncEngine.CHANGED -> AlbumProblem.Kind.CHANGED
                else -> AlbumProblem.Kind.REJECTED
            }
            return AlbumProblem(entry.opId, entry.entityId, kind, title(entry.body), title(entry.theirs))
        }

        private fun title(json: String?): String? =
            json?.let { runCatching { (ApiJson.parseToJsonElement(it).jsonObject["title"] as? JsonPrimitive)?.contentOrNull }.getOrNull() }
    }
}
