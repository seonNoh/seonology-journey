package com.seonology.journey.feature.media.cleanup

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.seonology.journey.core.database.ScanItemDao
import com.seonology.journey.core.database.ScanItemRow
import com.seonology.journey.core.database.TripDao
import com.seonology.journey.core.database.TripRow
import com.seonology.journey.feature.media.uploads.UploadControl
import dagger.hilt.android.lifecycle.HiltViewModel
import kotlinx.coroutines.CancellationException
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

/** 제안하는 여행이 같은 사진. [trip]이 null이면 제안할 여행이 없다. */
internal data class PendingGroup(val trip: TripRow?, val items: List<ScanItemRow>)

internal data class PendingState(
    val groups: List<PendingGroup> = emptyList(),
    val trips: List<TripRow> = emptyList(),
    val picked: Set<String> = emptySet(),
    val loading: Boolean = true,
    val working: Boolean = false,
) {
    val all: List<ScanItemRow> get() = groups.flatMap { it.items }

    /** 고른 사진마다 제안하는 여행이 있으면 여행을 고르지 않고 올릴 수 있다. */
    val suggested: Boolean get() = picked.isNotEmpty() && groups.filter { it.trip == null }.none { group -> group.items.any { it.uri in picked } }
}

internal sealed interface PendingEvent {
    data class Uploaded(val count: Int, val failed: Int) : PendingEvent
    data class Excluded(val uris: List<String>) : PendingEvent
}

/** 자동 올리기가 판단하지 못한 사진. 사람이 올리거나 제외한다. 목록은 이 휴대폰에만 있다. */
@HiltViewModel
internal class PendingViewModel @Inject constructor(private val scans: ScanItemDao, trips: TripDao, private val uploads: UploadControl) : ViewModel() {
    private val picked = MutableStateFlow(emptySet<String>())
    private val working = MutableStateFlow(false)
    private val _events = Channel<PendingEvent>(Channel.UNLIMITED)
    val events: Flow<PendingEvent> = _events.receiveAsFlow()

    val state: StateFlow<PendingState> = combine(scans.observeAsking(), trips.observeAll(), picked, working) { rows, all, picked, working ->
        val byId = all.associateBy { it.id }
        PendingState(
            groups = rows.groupBy { row -> row.tripId?.let(byId::get) }.map { (trip, items) -> PendingGroup(trip, items) },
            trips = all.sortedByDescending { it.startDate },
            picked = picked intersect rows.mapTo(HashSet()) { it.uri },
            loading = false, working = working,
        )
    }.stateIn(viewModelScope, SharingStarted.WhileSubscribed(5_000), PendingState())

    fun toggle(uri: String) = picked.update { if (uri in it) it - uri else it + uri }

    fun pickAll(on: Boolean) {
        picked.value = if (on) state.value.all.mapTo(HashSet()) { it.uri } else emptySet()
    }

    /** [tripId]가 null이면 사진마다 제안하는 여행에 올린다. */
    fun upload(tripId: String?) {
        val now = state.value
        if (now.picked.isEmpty() || tripId == null && !now.suggested) return
        val targets = now.groups.flatMap { group -> group.items.filter { it.uri in now.picked }.map { (tripId ?: group.trip!!.id) to it.uri } }
            .groupBy({ it.first }, { it.second })
        act {
            val failed = targets.entries.sumOf { (trip, uris) ->
                try {
                    uploads.uploadPending(uris, trip)
                } catch (e: CancellationException) {
                    throw e
                } catch (_: Exception) {
                    scans.remaining(uris)
                }
            }
            _events.send(PendingEvent.Uploaded(now.picked.size - failed, failed))
        }
    }

    fun exclude() {
        val uris = state.value.picked.toList()
        if (uris.isEmpty()) return
        act {
            mark(uris, ScanItemRow.SKIP)
            _events.send(PendingEvent.Excluded(uris))
        }
    }

    fun undoExclude(uris: List<String>) {
        viewModelScope.launch { mark(uris, ScanItemRow.ASK) }
    }

    private suspend fun mark(uris: List<String>, state: String) = uris.chunked(QUERY_SIZE).forEach { scans.setState(it, state) }

    /** 도중에 멈췄을 때 아직 넣지 못한 수 */
    private suspend fun ScanItemDao.remaining(uris: List<String>) =
        uris.chunked(QUERY_SIZE).sumOf { part -> findAll(part).count { it.state == ScanItemRow.ASK } }

    private fun act(block: suspend () -> Unit) {
        if (!working.compareAndSet(expect = false, update = true)) return
        viewModelScope.launch {
            try {
                block()
                picked.value = emptySet()
            } finally {
                working.value = false
            }
        }
    }

    private companion object {
        const val QUERY_SIZE = 500
    }
}
