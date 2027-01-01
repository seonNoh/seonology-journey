package com.seonology.journey.feature.places.history

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.seonology.journey.core.media.history.PhotoAccess
import dagger.hilt.android.lifecycle.HiltViewModel
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Job
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.receiveAsFlow
import kotlinx.coroutines.flow.stateIn
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import javax.inject.Inject

sealed interface HistoryStep {
    data object Intro : HistoryStep
    data class Reading(val done: Int = 0, val total: Int = 0) : HistoryStep

    /** [selected]는 방문으로 저장할 것의 번호이다. 고르지 않은 방문은 어디에도 남기지 않는다. */
    data class Preview(val found: HistoryFound, val selected: Set<Int> = emptySet()) : HistoryStep {
        /** 최근 연도부터, 연도 안에서는 최근 방문부터 */
        val years: List<Pair<Int, List<HistoryVisit>>> =
            found.visits.groupBy { it.startsAt.year }.toSortedMap(reverseOrder()).map { (year, visits) -> year to visits.sortedByDescending { it.start } }
    }
}

data class HistoryUiState(
    val step: HistoryStep = HistoryStep.Intro,
    val access: PhotoAccess = PhotoAccess.DENIED,
    val waiting: Int = 0,
    val failed: Int = 0,
    val sent: SentVisits = SentVisits(),
)

enum class HistoryMessage { READ_FAILED, NOT_SYNCED }

@HiltViewModel
class HistoryViewModel @Inject constructor(private val importer: HistoryImporter) : ViewModel() {
    private val step = MutableStateFlow<HistoryStep>(HistoryStep.Intro)
    private val access = MutableStateFlow(importer.access())
    private val notices = Channel<HistoryMessage>(Channel.BUFFERED)
    private var reading: Job? = null
    private var saving: Job? = null

    val messages: Flow<HistoryMessage> = notices.receiveAsFlow()
    val permissions: List<String> = importer.permissions()

    val state: StateFlow<HistoryUiState> = combine(step, access, importer.counts, importer.sent) { step, access, counts, sent ->
        HistoryUiState(step, access, counts.waiting, counts.failed, sent)
    }.stateIn(viewModelScope, SharingStarted.WhileSubscribed(5_000), HistoryUiState(access = access.value))

    /** 설정에서 권한을 바꾸고 돌아왔을 때도 부른다. */
    fun refreshAccess(): PhotoAccess = importer.access().also { access.value = it }

    fun read() {
        if (reading?.isActive == true || !refreshAccess().readable) return
        step.value = HistoryStep.Reading()
        reading = viewModelScope.launch {
            try {
                // 취소한 뒤에 도착한 진행률이 첫 화면을 덮지 않도록 읽는 중일 때만 바꾼다.
                val found = importer.find { done, total -> step.update { if (it is HistoryStep.Reading) HistoryStep.Reading(done, total) else it } }
                step.value = HistoryStep.Preview(found)
            } catch (e: CancellationException) {
                throw e
            } catch (_: Exception) {
                step.value = HistoryStep.Intro
                notices.trySend(HistoryMessage.READ_FAILED)
            }
        }
    }

    fun cancel() {
        reading?.cancel()
        reading = null
        step.value = HistoryStep.Intro
    }

    fun toggle(id: Int) = preview { it.copy(selected = if (id in it.selected) it.selected - id else it.selected + id) }

    /** 한 해의 방문을 모두 고른다. 이미 모두 골랐으면 모두 뺀다. */
    fun toggleYear(year: Int) = preview { preview ->
        val ids = preview.years.firstOrNull { it.first == year }?.second.orEmpty().map { it.id }.toSet()
        preview.copy(selected = if (preview.selected.containsAll(ids)) preview.selected - ids else preview.selected + ids)
    }

    fun confirm() {
        val preview = step.value as? HistoryStep.Preview ?: return
        if (preview.selected.isEmpty() || saving?.isActive == true) return
        saving = viewModelScope.launch {
            val chosen = preview.found.visits.filter { it.id in preview.selected }
            if (!importer.confirm(chosen)) {
                notices.trySend(HistoryMessage.NOT_SYNCED)
                return@launch
            }
            preview { now -> HistoryStep.Preview(now.found.copy(visits = now.found.visits.filterNot { it.id in preview.selected }), now.selected - preview.selected) }
        }
    }

    fun discardFailed() {
        viewModelScope.launch { importer.discardFailed() }
    }

    private fun preview(change: (HistoryStep.Preview) -> HistoryStep.Preview) = step.update { if (it is HistoryStep.Preview) change(it) else it }
}
