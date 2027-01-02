package com.seonology.journey.feature.media

import com.seonology.journey.api.model.BatchConflict
import com.seonology.journey.api.model.BatchResult
import com.seonology.journey.api.model.MediaBatchRequest
import com.seonology.journey.api.model.MediaItem
import com.seonology.journey.api.model.VersionedId
import com.seonology.journey.core.designsystem.UNDO_MILLIS
import com.seonology.journey.core.network.MediaApi
import com.seonology.journey.core.sync.Edits
import com.seonology.journey.core.sync.LocalChange
import com.seonology.journey.core.sync.SyncEngine
import com.seonology.journey.core.sync.SyncTrigger
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.async
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import javax.inject.Inject
import javax.inject.Singleton

/** 여러 장을 한 번에 처리한 결과. [done]은 처리한 사진, [kept]는 그사이에 다른 기기가 고쳐 그대로 둔 사진 수이다. */
data class BatchOutcome(val done: List<VersionedId>, val kept: Int)

/**
 * 사진의 즐겨찾기와 삭제.
 *
 * 한 장 삭제는 인터넷이 없어도 저장한다. 화면에서 바로 숨기고, 되돌리기 알림이 사라진 뒤에 전송한다.
 * 그사이에 화면을 벗어나도 삭제가 끝나고, 앱이 꺼지면 사진이 남는다.
 * 여러 장은 `/media:batch`로 바로 휴지통에 넣고, 되돌리면 같은 요청으로 복원한다. 인터넷이 필요하다.
 */
@Singleton
class MediaEdits internal constructor(
    private val save: suspend (LocalChange) -> Unit,
    private val trigger: SyncTrigger,
    private val scope: CoroutineScope,
    private val batch: suspend (MediaBatchRequest) -> BatchResult,
) {
    @Inject
    constructor(engine: SyncEngine, trigger: SyncTrigger, api: MediaApi) :
        this(engine::save, trigger, CoroutineScope(SupervisorJob() + Dispatchers.Default), { api.batchMedia(it) })

    data class Deleted(val id: String, val isVideo: Boolean)

    private val waiting = mutableMapOf<String, Job>()
    private val _hidden = MutableStateFlow(emptySet<String>())
    private val _undoable = MutableStateFlow<Deleted?>(null)

    /** 삭제했거나 삭제를 기다리는 사진 */
    val hidden: StateFlow<Set<String>> = _hidden.asStateFlow()

    /** 지금 되돌릴 수 있는 마지막 삭제 */
    val undoable: StateFlow<Deleted?> = _undoable.asStateFlow()

    fun favorite(id: String, on: Boolean) {
        scope.launch {
            save(Edits.updateMedia(id, buildJsonObject { put("is_favorite", on) }))
            trigger.request()
        }
    }

    @Synchronized
    fun delete(id: String, isVideo: Boolean) {
        if (id in waiting) return
        val deleted = Deleted(id, isVideo)
        _hidden.update { it + id }
        _undoable.value = deleted
        waiting[id] = scope.launch {
            delay(UNDO_MILLIS)
            if (!claim(id)) return@launch
            _undoable.compareAndSet(deleted, null)
            save(Edits.deleteMedia(id))
            trigger.request()
        }
    }

    /** 이미 전송을 시작했으면 되돌리지 않는다. */
    fun undo(id: String) {
        if (!claim(id)) return
        _undoable.update { if (it?.id == id) null else it }
        _hidden.update { it - id }
    }

    /** 삭제와 되돌리기 가운데 먼저 부른 쪽만 true를 받는다. */
    @Synchronized
    private fun claim(id: String) = waiting.remove(id) != null

    /** 여러 장을 휴지통에 넣는다. 화면을 벗어나도 끝까지 보낸다. 한 장도 처리하지 못했으면 null이다. */
    suspend fun trash(items: List<MediaItem>): BatchOutcome? = scope.async {
        val targets = items.distinctBy { it.id }.map { VersionedId(it.id, it.version) }
        _hidden.update { now -> now + targets.map { it.id } }
        send(MediaBatchRequest.Action.TRASH, targets).also { outcome ->
            val gone = outcome?.done.orEmpty().mapTo(mutableSetOf()) { it.id }
            _hidden.update { now -> now - targets.map { it.id }.filterNot(gone::contains).toSet() }
        }
    }.await()

    /** [trash]로 지운 사진을 복원한다. 복원하지 못한 사진이 있으면 false이다. */
    suspend fun restore(items: List<VersionedId>): Boolean = scope.async {
        val outcome = send(MediaBatchRequest.Action.RESTORE, items)
        _hidden.update { now -> now - outcome?.done.orEmpty().map { it.id }.toSet() }
        outcome?.done?.size == items.size
    }.await()

    /** 500장씩 나눠 보낸다. 중간에 끊기면 그때까지 처리한 사진만 돌려준다. 이미 처리된 사진(`missing`)도 처리한 것으로 본다. */
    private suspend fun send(action: MediaBatchRequest.Action, items: List<VersionedId>): BatchOutcome? {
        val restoring = action == MediaBatchRequest.Action.RESTORE
        val done = mutableListOf<VersionedId>()
        var kept = 0
        try {
            for (part in items.chunked(BATCH)) {
                val versions = part.associate { it.id to it.version }
                var result = batch(MediaBatchRequest(action, part))
                done += (result.succeeded + result.missing).map { VersionedId(it, (versions[it] ?: 0) + 1) } // 처리하면 버전이 오른다
                val changed = result.conflicts.filter { it.conflictReason != BatchConflict.ConflictReason.DUPLICATE }
                // 휴지통에 있는 동안 서버의 작업이 버전을 올릴 수 있다. 되돌리기는 사진의 내용을 바꾸지 않으므로 새 버전으로 한 번 더 보낸다.
                if (restoring && changed.isNotEmpty()) {
                    result = batch(MediaBatchRequest(action, changed.map { VersionedId(it.id, it.version) }))
                    done += (result.succeeded + result.missing).map { VersionedId(it, 0) }
                }
                kept += result.conflicts.size
            }
        } catch (e: CancellationException) {
            throw e
        } catch (_: Exception) {
            if (done.isEmpty()) return null
        }
        trigger.request()
        return BatchOutcome(done, kept)
    }

    private companion object {
        /** `/media:batch`가 한 번에 받는 사진 수 */
        const val BATCH = 500
    }
}
