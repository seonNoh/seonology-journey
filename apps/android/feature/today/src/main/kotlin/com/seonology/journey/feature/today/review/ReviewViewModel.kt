package com.seonology.journey.feature.today.review

import android.content.Context
import android.os.SystemClock
import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.seonology.journey.core.database.OutboxDao
import com.seonology.journey.feature.today.online
import dagger.hilt.android.lifecycle.HiltViewModel
import dagger.hilt.android.qualifiers.ApplicationContext
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.SharedFlow
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asSharedFlow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.stateIn
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import javax.inject.Inject

data class ReviewState(
    /** 지금 확인할 것. 미룬 것은 뺀다. */
    val waiting: List<ReviewEntry> = emptyList(),
    val later: Int = 0,
    val selected: String? = null,
    val choices: Map<String, ReviewChoice> = emptyMap(),
    val names: Map<String, CategoryName> = emptyMap(),
    val undo: ReviewStep? = null,
    /** 다시 읽기를 요청하는 중인 카드 */
    val retrying: Set<String> = emptySet(),
    val online: Boolean = true,
    val sending: Int = 0,
) {
    val current: ReviewEntry? get() = waiting.find { it.key == selected } ?: waiting.firstOrNull()
    fun choice(entry: ReviewEntry): ReviewChoice = choices[entry.key] ?: ReviewChoice()
}

@HiltViewModel
class ReviewViewModel @Inject constructor(
    @ApplicationContext context: Context,
    private val inbox: ReviewInbox,
    private val queue: ReviewQueue,
    private val commits: ReviewCommits,
    outbox: OutboxDao,
) : ViewModel() {
    private data class Input(val selected: String? = null, val choices: Map<String, ReviewChoice> = emptyMap(), val retrying: Set<String> = emptySet())

    private val input = MutableStateFlow(Input())
    private val reloaded = mutableMapOf<String, Long>()
    private val connection = context.online()

    private val _problems = MutableSharedFlow<ReviewProblem>(extraBufferCapacity = 4)

    /** 처리하지 못한 이유 */
    val problems: SharedFlow<ReviewProblem> = _problems.asSharedFlow()

    val state: StateFlow<ReviewState?> = combine(
        inbox.list,
        combine(queue.later, queue.current) { later, current -> later to current },
        input,
        connection,
        outbox.observeWaiting(),
    ) { list, (later, undo), typed, online, sending ->
        ReviewState(
            waiting = list.entries.filter { it.key !in later },
            later = list.entries.count { it.key in later },
            selected = typed.selected,
            choices = typed.choices,
            names = list.names,
            undo = undo,
            retrying = typed.retrying,
            online = online,
            sending = sending,
        )
    }.stateIn(viewModelScope, SharingStarted.WhileSubscribed(5_000), null)

    init {
        viewModelScope.launch { queue.failures.collect { _problems.emit(ReviewProblem.of(it.error)) } }
        viewModelScope.launch {
            connection.collect { online ->
                inbox.identify()
                if (online) inbox.refresh()
            }
        }
    }

    fun select(entry: ReviewEntry) = input.update { it.copy(selected = entry.key) }

    fun choose(entry: ReviewEntry, choice: ReviewChoice) = input.update { it.copy(choices = it.choices + (entry.key to choice)) }

    fun confirm(entry: ReviewEntry) = act(ReviewAction.CONFIRM, entry) { choice -> commits.confirm(entry, choice, byItem = true) }

    fun totalOnly(entry: ReviewEntry) = act(ReviewAction.TOTAL_ONLY, entry) { choice -> commits.confirm(entry, choice, byItem = false) }

    fun reject(entry: ReviewEntry) = act(ReviewAction.REJECT, entry) { commits.reject(entry) }

    fun ask(entry: ReviewEntry) = act(ReviewAction.ASK, entry) { commits.ask(entry) }

    fun later(entry: ReviewEntry) = queue.postpone(entry)

    /** 고른 값은 누른 순간의 것을 쓴다. */
    private fun act(action: ReviewAction, entry: ReviewEntry, commit: suspend (ReviewChoice) -> Unit) {
        val choice = input.value.choices[entry.key] ?: ReviewChoice()
        queue.act(action, entry) { commit(choice) }
    }

    fun undo(step: ReviewStep) {
        val key = queue.undo(step.number) ?: return
        input.update { it.copy(selected = key) }
    }

    fun showLater() = queue.showLater()

    fun retry(entry: ReviewEntry) {
        if (entry.key in input.value.retrying) return
        input.update { it.copy(retrying = it.retrying + entry.key) }
        viewModelScope.launch {
            try {
                commits.retry(entry)
                inbox.reading(entry.id)
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                _problems.emit(ReviewProblem.of(e))
            } finally {
                input.update { it.copy(retrying = it.retrying - entry.key) }
            }
        }
    }

    /** 서명 주소가 만료됐으면 새로 받는다. 사진이 없어진 영수증에서 되풀이하지 않도록 1분에 한 번만 한다. */
    fun imageFailed(entry: ReviewEntry) {
        val now = SystemClock.elapsedRealtime()
        if (reloaded[entry.key]?.let { now - it < RELOAD_MILLIS } == true) return
        reloaded[entry.key] = now
        viewModelScope.launch {
            try {
                if (entry.type == ReviewType.RECEIPT) commits.reloadImage(entry) else inbox.refresh()
            } catch (e: CancellationException) {
                throw e
            } catch (_: Exception) {
                // 사진 자리에 아이콘을 보여 준다
            }
        }
    }

    private companion object {
        const val RELOAD_MILLIS = 60_000L
    }
}
