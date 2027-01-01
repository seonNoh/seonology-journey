package com.seonology.journey.feature.today.review

import com.seonology.journey.core.designsystem.UNDO_MILLIS
import kotlinx.coroutines.CancellationException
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

enum class ReviewAction { CONFIRM, TOTAL_ONLY, REJECT, ASK, LATER }

/** 되돌릴 수 있는 일 하나 */
data class ReviewStep(val number: Long, val action: ReviewAction, val entry: ReviewEntry)

data class ReviewFailure(val step: ReviewStep, val error: Exception)

/**
 * 확인함에서 한 일과 되돌리기.
 *
 * 확정과 제외를 되돌리는 주소가 서버에 없으므로, 카드는 바로 치우고 요청은 5초 뒤에 저장한다.
 * 화면을 떠나도 끝까지 처리하고, 그사이에 앱이 꺼지면 확정하지 않은 것으로 남는다.
 * 미룬 것은 앱이 떠 있는 동안만 기억한다.
 */
@Singleton
class ReviewQueue internal constructor(private val scope: CoroutineScope) {
    @Inject
    constructor() : this(CoroutineScope(SupervisorJob() + Dispatchers.Default))

    private class Pending(val step: ReviewStep, val commit: (suspend () -> Unit)?, val timer: Job)

    private var pending: Pending? = null
    private var last = 0L

    private val _current = MutableStateFlow<ReviewStep?>(null)

    /** 지금 되돌릴 수 있는 것 */
    val current: StateFlow<ReviewStep?> = _current.asStateFlow()

    private val _hidden = MutableStateFlow<Set<String>>(emptySet())

    /** 처리하는 중이라 목록에서 뺄 카드 */
    val hidden: StateFlow<Set<String>> = _hidden.asStateFlow()

    private val _later = MutableStateFlow<Set<String>>(emptySet())

    /** 나중에 보기로 미룬 카드 */
    val later: StateFlow<Set<String>> = _later.asStateFlow()

    private val _failures = MutableSharedFlow<ReviewFailure>(extraBufferCapacity = 4)

    /** 처리하지 못한 것. 카드는 목록에 다시 나온다. */
    val failures: SharedFlow<ReviewFailure> = _failures.asSharedFlow()

    /** 카드를 치우고 되돌리기 시간이 지나면 [commit]을 실행한다. */
    @Synchronized
    fun act(action: ReviewAction, entry: ReviewEntry, commit: suspend () -> Unit) {
        if (entry.key in _hidden.value) return // 같은 카드를 잇달아 두 번 밀었다
        _hidden.update { it + entry.key }
        start(action, entry, commit)
    }

    @Synchronized
    fun postpone(entry: ReviewEntry) {
        if (entry.key in _later.value || entry.key in _hidden.value) return
        _later.update { it + entry.key }
        start(ReviewAction.LATER, entry, commit = null)
    }

    /** 미룬 것을 모두 다시 꺼낸다. */
    @Synchronized
    fun showLater() {
        _later.value = emptySet()
        if (pending?.step?.action == ReviewAction.LATER) clearPending()
    }

    private fun start(action: ReviewAction, entry: ReviewEntry, commit: (suspend () -> Unit)?) {
        pending?.let { finish(it) } // 다음 카드를 처리하면 앞의 것은 바로 확정한다
        val step = ReviewStep(++last, action, entry)
        pending = Pending(step, commit, scope.launch { delay(UNDO_MILLIS); expire(step.number) })
        _current.value = step
    }

    @Synchronized
    private fun expire(number: Long) {
        pending?.takeIf { it.step.number == number }?.let { finish(it) }
    }

    private fun finish(target: Pending) {
        pending = null
        _current.value = null
        val commit = target.commit ?: return
        scope.launch {
            val key = target.step.entry.key
            try {
                commit()
                delay(SETTLE_MILLIS)
                _later.update { it - key }
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                _failures.emit(ReviewFailure(target.step, e))
            } finally {
                _hidden.update { it - key }
            }
        }
    }

    /** 되돌린 카드의 번호를 돌려준다. 이미 처리한 것이면 null이다. */
    @Synchronized
    fun undo(number: Long): String? {
        val target = pending?.takeIf { it.step.number == number }?.step ?: return null
        clearPending()
        if (target.action == ReviewAction.LATER) _later.update { it - target.entry.key } else _hidden.update { it - target.entry.key }
        return target.entry.key
    }

    private fun clearPending() {
        pending?.timer?.cancel()
        pending = null
        _current.value = null
    }

    private companion object {
        /** 저장한 내용이 목록에 반영될 때까지 카드를 숨겨 두는 시간. 없으면 처리한 카드가 잠깐 다시 보인다. */
        const val SETTLE_MILLIS = 1_000L
    }
}
