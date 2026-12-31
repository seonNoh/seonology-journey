package com.seonology.journey.feature.media

import com.seonology.journey.core.designsystem.UNDO_MILLIS
import com.seonology.journey.core.sync.Edits
import com.seonology.journey.core.sync.LocalChange
import com.seonology.journey.core.sync.SyncEngine
import com.seonology.journey.core.sync.SyncTrigger
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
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

/**
 * 사진의 즐겨찾기와 삭제.
 *
 * 삭제는 화면에서 바로 숨기고, 되돌리기 알림이 사라진 뒤에 전송한다. 삭제한 사진을 되살리는 API가 없기 때문이다.
 * 그사이에 화면을 벗어나도 삭제가 끝나고, 앱이 꺼지면 사진이 남는다.
 */
@Singleton
class MediaEdits internal constructor(private val save: suspend (LocalChange) -> Unit, private val trigger: SyncTrigger, private val scope: CoroutineScope) {
    @Inject
    constructor(engine: SyncEngine, trigger: SyncTrigger) : this(engine::save, trigger, CoroutineScope(SupervisorJob() + Dispatchers.Default))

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
}
