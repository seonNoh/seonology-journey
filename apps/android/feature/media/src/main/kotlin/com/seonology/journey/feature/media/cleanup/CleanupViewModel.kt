package com.seonology.journey.feature.media.cleanup

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.seonology.journey.api.model.CleanupGroup
import com.seonology.journey.api.model.CleanupPage
import com.seonology.journey.api.model.MediaItem
import com.seonology.journey.core.database.ScanItemDao
import com.seonology.journey.core.media.UploadSummary
import com.seonology.journey.core.network.MediaApi
import com.seonology.journey.core.network.pages
import com.seonology.journey.core.sync.SyncEngine
import com.seonology.journey.feature.media.uploads.UploadControl
import dagger.assisted.Assisted
import dagger.assisted.AssistedFactory
import dagger.assisted.AssistedInject
import dagger.hilt.android.lifecycle.HiltViewModel
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Job
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.receiveAsFlow
import kotlinx.coroutines.flow.toList
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch

/**
 * 정리하기 전에 보여 주는 창. [phone]은 이 휴대폰에서 올린 원본의 수이고 null이면 세는 중이다.
 * [withPhone]은 휴대폰의 원본도 지우겠다는 선택, [check]는 지울 수 있는지 확인한 결과이며 null이면 확인하는 중이다.
 */
internal data class CleanupRequest(
    val kind: CleanupGroup.Kind,
    val items: List<MediaItem>,
    val phone: Int? = null,
    val withPhone: Boolean = false,
    val check: PhoneCheck? = null,
    val sending: Boolean = false,
) {
    val bytes: Long get() = items.sumOf { it.freedBytes }
    val checking: Boolean get() = withPhone && check == null
    val originals: List<PhoneOriginal> get() = if (withPhone) check?.ready.orEmpty() else emptyList()
}

internal data class CleanupState(
    val tab: CleanupGroup.Kind = CleanupGroup.Kind.BURST,
    val groups: List<CleanupGroup> = emptyList(),
    /** 처음 값에서 바꾼 묶음만 들어 있다. */
    val picks: Map<String, Set<String>> = emptyMap(),
    val loading: Boolean = true,
    val failed: Boolean = false,
    val asking: Int = 0,
    val uploads: UploadSummary = UploadSummary(),
    val request: CleanupRequest? = null,
) {
    val shown: List<CleanupGroup> get() = groups.filter { it.kind == tab }
    fun picksOf(group: CleanupGroup): Set<String> = picks[group.key] ?: group.defaultPicks()
    fun picked(group: CleanupGroup): List<MediaItem> = picksOf(group).let { ids -> group.removable().filter { it.id in ids } }
}

internal sealed interface CleanupEvent {
    data class Trashed(val outcome: BatchOutcome) : CleanupEvent

    /** 안드로이드의 확인 창을 띄운다. 결과는 [CleanupViewModel.answered]로 알린다. */
    data class ConfirmOriginals(val uris: List<String>) : CleanupEvent
    data class OriginalsDeleted(val count: Int) : CleanupEvent
}

@HiltViewModel(assistedFactory = CleanupViewModel.Factory::class)
internal class CleanupViewModel @AssistedInject constructor(
    @Assisted private val tripId: String?,
    private val api: MediaApi,
    private val batches: MediaBatches,
    private val originals: PhoneOriginals,
    private val engine: SyncEngine,
    scans: ScanItemDao,
    uploads: UploadControl,
) : ViewModel() {
    @AssistedFactory
    interface Factory {
        fun create(tripId: String?): CleanupViewModel
    }

    private val _state = MutableStateFlow(CleanupState())
    val state: StateFlow<CleanupState> = _state.asStateFlow()

    private val _events = Channel<CleanupEvent>(Channel.UNLIMITED)
    val events: Flow<CleanupEvent> = _events.receiveAsFlow()

    private var loading: Job? = null
    private var checking: Job? = null

    /** 확인 창에 아직 넣지 않은 원본. 창 하나에 [PhoneOriginals.DIALOG_LIMIT]개까지 넣는다. */
    private val waiting = ArrayDeque<List<String>>()
    private var asked: List<String> = emptyList()
    private var deleted = 0

    init {
        viewModelScope.launch { scans.observeAskingCount().collect { count -> _state.update { it.copy(asking = count) } } }
        viewModelScope.launch { uploads.summary.collect { summary -> _state.update { it.copy(uploads = summary) } } }
        load()
    }

    fun load() {
        loading?.cancel()
        _state.update { it.copy(loading = true, failed = false) }
        loading = viewModelScope.launch {
            try {
                val trip = tripId?.let { engine.idAliases.first()[it] ?: it } // 인터넷 없이 만든 여행은 전송한 뒤 번호가 바뀐다
                val groups = pages(CleanupPage::nextCursor) { cursor -> api.listCleanup(trip, cursor) }.toList().flatMap { it.items }
                _state.update { it.copy(groups = groups, loading = false) }
            } catch (e: CancellationException) {
                throw e
            } catch (_: Exception) {
                _state.update { it.copy(loading = false, failed = true) }
            }
        }
    }

    fun open(tab: CleanupGroup.Kind) = _state.update { it.copy(tab = tab) }

    fun toggle(group: CleanupGroup, id: String) {
        if (group.removable().none { it.id == id }) return
        _state.update { now ->
            val picks = now.picksOf(group)
            now.copy(picks = now.picks + (group.key to if (id in picks) picks - id else picks + id))
        }
    }

    /** [groups]에서 고른 사진을 정리할지 묻는다. */
    fun ask(groups: List<CleanupGroup>) {
        val now = _state.value
        val items = groups.flatMap(now::picked).distinctBy { it.id }
        if (items.isEmpty()) return
        _state.update { it.copy(request = CleanupRequest(groups.first().kind, items)) }
        checking = viewModelScope.launch {
            val sent = originals.sent(items.map { it.id }).size
            change { it.copy(phone = sent) }
        }
    }

    fun dismiss() {
        if (_state.value.request?.sending == true) return
        checking?.cancel()
        _state.update { it.copy(request = null) }
    }

    fun includePhone(on: Boolean) {
        val request = _state.value.request ?: return
        checking?.cancel()
        change { it.copy(withPhone = on, check = null) }
        if (on) {
            checking = viewModelScope.launch {
                val check = originals.check(request.items.map { it.id })
                change { it.copy(check = check) }
            }
        }
    }

    /** 휴지통으로 옮기고, 골랐으면 옮긴 사진의 휴대폰 원본도 지운다. */
    fun trash() {
        val request = _state.value.request?.takeIf { !it.sending && !it.checking } ?: return
        change { it.copy(sending = true) }
        viewModelScope.launch {
            val outcome = batches.trash(request.items)
            _state.update { it.copy(request = null, groups = it.groups.mapNotNull { group -> group.without(outcome.done) }) }
            _events.send(CleanupEvent.Trashed(outcome))
            if (outcome.changed > 0) load() // 새 버전을 받아야 다시 옮길 수 있다
            delete(request.originals.filter { it.mediaId in outcome.done })
        }
    }

    /** 서버의 사진은 그대로 두고 휴대폰의 원본만 지운다. */
    fun deletePhoneOnly() {
        val request = _state.value.request?.takeIf { !it.sending && !it.checking } ?: return
        _state.update { it.copy(request = null) }
        delete(request.originals)
    }

    private fun delete(targets: List<PhoneOriginal>) {
        waiting += targets.map { it.uri }.distinct().chunked(PhoneOriginals.DIALOG_LIMIT)
        if (asked.isEmpty()) next()
    }

    private fun next() {
        asked = waiting.removeFirstOrNull().orEmpty()
        if (asked.isNotEmpty()) {
            _events.trySend(CleanupEvent.ConfirmOriginals(asked))
        } else if (deleted > 0) {
            _events.trySend(CleanupEvent.OriginalsDeleted(deleted))
            deleted = 0
        }
    }

    /** 확인 창의 결과. 거절하면 남은 원본도 묻지 않는다. */
    fun answered(allowed: Boolean) {
        val uris = asked
        if (allowed) {
            deleted += uris.size
            viewModelScope.launch { originals.forget(uris) }
        } else {
            waiting.clear()
        }
        next()
    }

    private fun change(transform: (CleanupRequest) -> CleanupRequest) = _state.update { it.copy(request = it.request?.let(transform)) }

    /** 옮긴 사진을 뺀다. 정리할 사진이 남지 않으면 null이다. */
    private fun CleanupGroup.without(ids: Set<String>): CleanupGroup? = copy(items = items.filter { it.id !in ids }).takeIf { it.removable().isNotEmpty() }
}
