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
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.Job
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.SharedFlow
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asSharedFlow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.flatMapLatest
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.flow.stateIn
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import javax.inject.Inject

/** 방문의 「다른 장소」를 고르는 시트. [found]가 null이면 서버에서 아직 찾지 않았다. */
data class PlaceSearch(
    val entry: ReviewEntry,
    val query: String = "",
    val saved: List<ReviewPlace> = emptyList(),
    val found: List<ReviewPlace>? = null,
    val finding: Boolean = false,
    val problem: ReviewProblem? = null,
)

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
    val search: PlaceSearch? = null,
) {
    val current: ReviewEntry? get() = waiting.find { it.key == selected } ?: waiting.firstOrNull()
    fun choice(entry: ReviewEntry): ReviewChoice = choices[entry.key] ?: ReviewChoice()
}

@OptIn(ExperimentalCoroutinesApi::class)
@HiltViewModel
class ReviewViewModel @Inject constructor(
    @ApplicationContext context: Context,
    private val inbox: ReviewInbox,
    private val queue: ReviewQueue,
    private val commits: ReviewCommits,
    private val finder: PlaceFinder,
    outbox: OutboxDao,
) : ViewModel() {
    private data class Input(val selected: String? = null, val choices: Map<String, ReviewChoice> = emptyMap(), val retrying: Set<String> = emptySet())

    private val input = MutableStateFlow(Input())
    private val search = MutableStateFlow<PlaceSearch?>(null)
    private var finding: Job? = null
    private val searched = combine(search, search.map { it?.query.orEmpty() }.distinctUntilChanged().flatMapLatest(finder::saved)) { open, saved -> open?.copy(saved = saved) }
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
        combine(outbox.observeWaiting(), searched) { sending, open -> sending to open },
    ) { list, (later, undo), typed, online, (sending, open) ->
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
            search = open,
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

    /** 고른 값은 누른 순간의 것을 쓴다. 방문을 확정할 때의 알림에는 고른 장소의 이름이 나온다. */
    private fun act(action: ReviewAction, entry: ReviewEntry, commit: suspend (ReviewChoice) -> Unit) {
        val choice = input.value.choices[entry.key] ?: ReviewChoice()
        val place = if (action == ReviewAction.CONFIRM) entry.place(choice) else null
        val shown = if (place == null) entry else entry.copy(title = place.name, titleKo = place.nameKo, titleJa = place.nameJa)
        queue.act(action, shown) { commit(choice) }
    }

    fun openSearch(entry: ReviewEntry) {
        search.value = PlaceSearch(entry)
    }

    fun closeSearch() {
        finding?.cancel()
        search.value = null
    }

    fun typeSearch(query: String) {
        finding?.cancel()
        search.update { it?.copy(query = query, found = null, finding = false, problem = null) }
    }

    /** 서버에서 찾는다. Google 검색의 하루 한도를 아끼려고 글자를 칠 때마다 보내지 않는다. */
    fun find() {
        val query = search.value?.query?.trim().orEmpty()
        if (query.isEmpty()) return
        finding?.cancel()
        search.update { it?.copy(finding = true, found = null, problem = null) }
        finding = viewModelScope.launch {
            try {
                val found = finder.find(query)
                search.update { it?.copy(finding = false, found = found) }
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                search.update { it?.copy(finding = false, problem = ReviewProblem.of(e)) }
            }
        }
    }

    /** 고른 장소는 카드에 표시만 하고, 「확정」을 눌러야 저장한다. */
    fun pickPlace(place: ReviewPlace) {
        val entry = search.value?.entry ?: return
        choose(entry, (input.value.choices[entry.key] ?: ReviewChoice()).copy(place = place))
        closeSearch()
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
