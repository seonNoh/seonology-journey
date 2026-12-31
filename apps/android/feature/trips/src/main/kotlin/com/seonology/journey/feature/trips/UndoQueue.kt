package com.seonology.journey.feature.trips

import com.seonology.journey.core.designsystem.UNDO_MILLIS
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.SharedFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asSharedFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import javax.inject.Inject
import javax.inject.Singleton

enum class RemovedKind { TRIP, CARD, CHECKLIST }

data class Removed(val key: Long, val kind: RemovedKind, val id: String, val title: String)

/**
 * 되돌릴 수 있는 삭제. 화면을 옮겨도 되돌리기 알림이 이어지고, 화면이 사라져도 삭제가 끝난다.
 *
 * 카드와 준비물은 서버에 복원 주소가 없으므로 [defer]로 5초 동안 화면에서만 숨긴 뒤에 지운다.
 * 그사이에 앱이 꺼지면 지우지 않은 것으로 남는다.
 */
@Singleton
class UndoQueue internal constructor(private val scope: CoroutineScope) {
    @Inject
    constructor() : this(CoroutineScope(SupervisorJob() + Dispatchers.Default))

    private class Pending(val item: Removed, val commit: (suspend () -> Unit)?, val undo: (suspend () -> Boolean)?, val timer: Job)

    private var pending: Pending? = null
    private var lastKey = 0L

    private val _current = MutableStateFlow<Removed?>(null)

    /** 지금 되돌릴 수 있는 것. 되돌리기 알림을 띄운다. */
    val current: StateFlow<Removed?> = _current.asStateFlow()

    private val _hidden = MutableStateFlow<Set<String>>(emptySet())

    /** 지우기를 기다리는 항목. 목록에서 뺀다. */
    val hidden: StateFlow<Set<String>> = _hidden.asStateFlow()

    private val _failures = MutableSharedFlow<Removed>(extraBufferCapacity = 4)

    /** 되돌리지 못한 것 */
    val failures: SharedFlow<Removed> = _failures.asSharedFlow()

    /** 화면에서 숨기고 되돌리기 시간이 지나면 [commit]을 실행한다. */
    @Synchronized
    fun defer(kind: RemovedKind, id: String, title: String, commit: suspend () -> Unit) {
        _hidden.update { it + id }
        start(kind, id, title, commit, undo = null)
    }

    /** 이미 지운 것. 되돌리면 [undo]를 실행한다. */
    @Synchronized
    fun done(kind: RemovedKind, id: String, title: String, undo: suspend () -> Boolean) = start(kind, id, title, commit = null, undo = undo)

    private fun start(kind: RemovedKind, id: String, title: String, commit: (suspend () -> Unit)?, undo: (suspend () -> Boolean)?) {
        pending?.let { finish(it) } // 새로 지우면 앞의 것은 바로 확정한다
        val item = Removed(++lastKey, kind, id, title)
        pending = Pending(item, commit, undo, scope.launch { delay(UNDO_MILLIS); expire(item.key) })
        _current.value = item
    }

    @Synchronized
    private fun expire(key: Long) {
        pending?.takeIf { it.item.key == key }?.let { finish(it) }
    }

    private fun finish(target: Pending) {
        pending = null
        _current.value = null
        val commit = target.commit ?: return target.timer.cancel()
        // 이 함수를 부른 타이머가 취소돼도 삭제는 끝까지 한다.
        scope.launch {
            val _ = runCatching { commit() }
            _hidden.update { it - target.item.id }
        }
    }

    @Synchronized
    fun undo(key: Long) {
        val target = pending?.takeIf { it.item.key == key } ?: return
        pending = null
        _current.value = null
        target.timer.cancel()
        _hidden.update { it - target.item.id }
        val undo = target.undo ?: return
        scope.launch { if (runCatching { undo() }.getOrDefault(false).not()) _failures.emit(target.item) }
    }
}
