package com.seonology.journey.feature.media.album

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import androidx.paging.Pager
import androidx.paging.PagingConfig
import androidx.paging.PagingData
import androidx.paging.cachedIn
import androidx.paging.flatMap
import com.seonology.journey.api.model.MediaItem
import com.seonology.journey.api.model.MediaType
import com.seonology.journey.core.database.AlbumDao
import com.seonology.journey.core.database.AlbumSummary
import com.seonology.journey.core.database.MediaDao
import com.seonology.journey.core.database.TripDao
import com.seonology.journey.core.network.ApiJson
import dagger.assisted.Assisted
import dagger.assisted.AssistedFactory
import dagger.assisted.AssistedInject
import dagger.hilt.android.lifecycle.HiltViewModel
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.filterNotNull
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.flatMapLatest
import kotlinx.coroutines.flow.flowOf
import kotlinx.coroutines.flow.flowOn
import kotlinx.coroutines.flow.getAndUpdate
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.flow.receiveAsFlow
import kotlinx.coroutines.flow.stateIn
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import javax.inject.Inject

/** 앨범 목록의 한 칸 */
internal data class AlbumTile(val id: String, val title: String, val count: Int, val cover: MediaItem?)

/** 앨범을 넣을 여행 */
internal data class TripChoice(val id: String, val title: String)

/** [tripTitle]은 여행 하나의 앨범만 볼 때 있다. */
internal data class AlbumsState(
    val loading: Boolean = true,
    val tripTitle: String? = null,
    val tiles: List<AlbumTile> = emptyList(),
    val trips: List<TripChoice> = emptyList(),
    val problems: List<AlbumProblem> = emptyList(),
)

internal fun AlbumSummary.tile() = AlbumTile(album.id, album.title, count, coverPayload?.let(::decodeMedia))

/** 읽을 수 없는 항목 하나 때문에 앨범 전체가 멈추지 않게 한다. */
internal fun decodeMedia(payload: String): MediaItem? = runCatching { ApiJson.decodeFromString(MediaItem.serializer(), payload) }.getOrNull()

/** 최근 여행부터 */
private fun TripDao.choices(): Flow<List<TripChoice>> = observeAll().map { rows -> rows.asReversed().map { TripChoice(it.id, it.title) } }.distinctUntilChanged()

@OptIn(ExperimentalCoroutinesApi::class)
@HiltViewModel(assistedFactory = AlbumsViewModel.Factory::class)
internal class AlbumsViewModel @AssistedInject constructor(
    /** null이면 모든 앨범 */
    @Assisted private val tripId: String?,
    albums: AlbumDao,
    trips: TripDao,
    private val editor: AlbumEditor,
    private val urls: AlbumUrls,
) : ViewModel() {
    @AssistedFactory
    interface Factory {
        fun create(tripId: String?): AlbumsViewModel
    }

    private val trip: Flow<String?> = tripId?.let(editor::current) ?: flowOf(null)
    private val tiles = trip.flatMapLatest { if (it == null) albums.observeAll() else albums.observeTrip(it) }.map { rows -> rows.map { it.tile() } }

    val state: StateFlow<AlbumsState> = combine(trip, tiles, trips.choices(), editor.problems) { trip, tiles, trips, problems ->
        // 삭제가 거절된 앨범은 목록에 없으므로 여기에서 알린다.
        val shown = tiles.map { it.id }.toSet()
        AlbumsState(false, trip?.let { id -> trips.find { it.id == id }?.title }, tiles, trips, problems.filter { it.albumId !in shown })
    }.flowOn(Dispatchers.Default).stateIn(viewModelScope, SharingStarted.WhileSubscribed(5_000), AlbumsState())

    private val _opened = Channel<String>(Channel.BUFFERED)

    /** 방금 만든 앨범 */
    val opened: Flow<String> = _opened.receiveAsFlow()

    fun create(title: String, tripId: String?) {
        viewModelScope.launch { _opened.send(editor.create(title, tripId).first) }
    }

    fun dismiss(problem: AlbumProblem) {
        viewModelScope.launch { editor.dismiss(problem) }
    }

    fun refresh(failed: Boolean = false) {
        viewModelScope.launch { urls.refreshCovers(state.first { !it.loading }.tiles.mapNotNull { it.cover }, failed) }
    }
}

/** 편집 중인 순서. [base]는 편집을 시작할 때의 전체 순서이고, 저장할 때까지 [order]만 바꾼다. */
internal data class AlbumDraft(val base: List<String>, val order: List<String> = base, val selected: Set<String> = emptySet()) {
    val reordered get() = order != base
}

internal data class AlbumState(
    val loading: Boolean = true,
    /** 지웠거나 상대가 지운 앨범 */
    val gone: Boolean = false,
    val id: String = "",
    val title: String = "",
    val tripId: String? = null,
    val tripTitle: String? = null,
    val cover: MediaItem? = null,
    val items: List<MediaItem> = emptyList(),
    val draft: AlbumDraft? = null,
    val problem: AlbumProblem? = null,
) {
    val photos get() = items.count { it.mediaType != MediaType.VIDEO }
    val videos get() = items.size - photos
}

/** 화면 아래에 한 번 띄우는 안내 */
internal sealed interface AlbumEvent {
    data class Added(val result: AddResult) : AlbumEvent
    data class Removed(val ids: Set<String>, val before: List<String>) : AlbumEvent
    data object CoverSaved : AlbumEvent

    /** 편집하는 사이 앨범이 바뀌어 편집을 멈췄다. */
    data object Changed : AlbumEvent
}

@OptIn(ExperimentalCoroutinesApi::class)
@HiltViewModel(assistedFactory = AlbumViewModel.Factory::class)
internal class AlbumViewModel @AssistedInject constructor(
    @Assisted albumId: String,
    private val albums: AlbumDao,
    private val media: MediaDao,
    trips: TripDao,
    private val editor: AlbumEditor,
    private val urls: AlbumUrls,
) : ViewModel() {
    @AssistedFactory
    interface Factory {
        fun create(albumId: String): AlbumViewModel
    }

    private data class Saved(val summary: AlbumSummary?, val items: List<MediaItem>)

    private val draft = MutableStateFlow<AlbumDraft?>(null)
    private val id = editor.current(albumId)
    private val saved: Flow<Saved> = id.flatMapLatest { id ->
        combine(albums.observe(id), albums.observeMedia(id).map { rows -> rows.mapNotNull { decodeMedia(it.payload) } }, ::Saved)
    }

    val state: StateFlow<AlbumState> = combine(saved, trips.choices(), draft, editor.problems) { saved, trips, draft, problems ->
        val album = saved.summary?.album ?: return@combine AlbumState(loading = false, gone = true)
        val items = if (draft == null) saved.items else saved.items.associateBy { it.id }.let { byId -> draft.order.mapNotNull(byId::get) }
        AlbumState(
            loading = false, id = album.id, title = album.title, tripId = album.tripId, tripTitle = trips.find { it.id == album.tripId }?.title,
            cover = saved.summary.coverPayload?.let(::decodeMedia), items = items, draft = draft, problem = problems.find { it.albumId == album.id },
        )
    }.flowOn(Dispatchers.Default).stateIn(viewModelScope, SharingStarted.WhileSubscribed(5_000), AlbumState())

    private val _events = Channel<AlbumEvent>(Channel.BUFFERED)
    val events: Flow<AlbumEvent> = _events.receiveAsFlow()

    init {
        // 상대가 사진이나 순서를 바꾸면 최신 순서를 보여 주고 다시 고르게 한다.
        viewModelScope.launch {
            combine(id.flatMapLatest { id -> albums.observeMedia(id).map { id } }, draft) { id, draft -> id to draft }.collect { (id, editing) ->
                if (editing != null && albums.mediaIds(id) != editing.base && draft.compareAndSet(editing, null)) _events.send(AlbumEvent.Changed)
            }
        }
    }

    /** 길게 누른 사진([selected])을 고른 채로 편집을 시작한다. */
    fun edit(selected: String? = null) {
        viewModelScope.launch { draft.value = AlbumDraft(albums.mediaIds(id.first()), selected = setOfNotNull(selected)) }
    }

    fun toggle(mediaId: String) = draft.update { it?.copy(selected = if (mediaId in it.selected) it.selected - mediaId else it.selected + mediaId) }

    fun move(move: AlbumMove) {
        val visible = state.value.items.map { it.id }.toSet()
        draft.update { it?.copy(order = AlbumOrder.move(it.order, visible, it.selected, move)) }
    }

    /** 바꾼 순서를 버린다. */
    fun cancelEdit() {
        draft.value = null
    }

    /** 바꾼 순서를 한 번에 저장한다. */
    fun finishEdit() {
        viewModelScope.launch { finish() }
    }

    fun removeSelected() {
        viewModelScope.launch {
            val selected = finish() ?: return@launch
            _events.send(AlbumEvent.Removed(selected, editor.remove(id.first(), selected)))
        }
    }

    fun coverSelected() {
        viewModelScope.launch {
            val mediaId = finish()?.singleOrNull() ?: return@launch
            editor.setCover(id.first(), mediaId)
            _events.send(AlbumEvent.CoverSaved)
        }
    }

    /** 편집을 끝내고 골라 둔 사진을 돌려준다. 그사이 앨범이 바뀌었으면 아무것도 저장하지 않고 null이다. */
    private suspend fun finish(): Set<String>? {
        val done = draft.getAndUpdate { null } ?: return null
        if (editor.reorder(id.first(), done.base, done.order)) return done.selected
        _events.send(AlbumEvent.Changed)
        return null
    }

    fun restore(removed: AlbumEvent.Removed) {
        viewModelScope.launch { editor.restore(id.first(), removed.ids, removed.before) }
    }

    fun rename(title: String) {
        viewModelScope.launch { editor.rename(id.first(), title) }
    }

    fun delete() {
        viewModelScope.launch { editor.delete(id.first()) }
    }

    fun add(mediaIds: Set<String>) {
        viewModelScope.launch { _events.send(AlbumEvent.Added(editor.add(id.first(), mediaIds.toList()))) }
    }

    fun dismiss(problem: AlbumProblem) {
        viewModelScope.launch { editor.dismiss(problem) }
    }

    fun chooseTitle(problem: AlbumProblem, keepMine: Boolean) {
        viewModelScope.launch { editor.chooseTitle(problem, keepMine) }
    }

    fun refresh(failed: Boolean = false) {
        viewModelScope.launch {
            val shown = state.first { !it.loading }
            if (!shown.gone) urls.refreshAlbum(shown.id, shown.items, failed)
        }
    }

    private data class Source(val tripId: String?)

    private val source = MutableStateFlow<Source?>(null)

    /** 사진 추가 화면의 여행. null이면 모든 여행이다. */
    val pickedTrip: StateFlow<String?> = source.map { it?.tripId }.stateIn(viewModelScope, SharingStarted.Eagerly, null)
    val tripChoices: StateFlow<List<TripChoice>> = trips.choices().stateIn(viewModelScope, SharingStarted.WhileSubscribed(5_000), emptyList())
    val uploading: StateFlow<Int> = editor.uploading.stateIn(viewModelScope, SharingStarted.WhileSubscribed(5_000), 0)

    /** 앨범에 더할 수 있는 사진. 서버에서 받은 사진만 나오고 예약표는 뺀다. */
    val candidates: Flow<PagingData<MediaItem>> = source.filterNotNull().flatMapLatest { source ->
        Pager(PagingConfig(pageSize = 90, enablePlaceholders = false)) { media.page(tripId = source.tripId) }.flow
    }.map { page -> page.flatMap { row -> listOfNotNull(decodeMedia(row.payload)?.takeIf { it.mediaType != MediaType.VOUCHER }) } }.cachedIn(viewModelScope)

    fun pickFrom(tripId: String?) {
        source.value = Source(tripId)
    }
}

internal data class AddToAlbumState(val loading: Boolean = true, val tiles: List<AlbumTile> = emptyList())

/** 갤러리와 크게 보기에서 고른 사진을 앨범에 넣는다. */
@HiltViewModel
internal class AddToAlbumViewModel @Inject constructor(albums: AlbumDao, private val editor: AlbumEditor) : ViewModel() {
    val state: StateFlow<AddToAlbumState> = albums.observeAll().map { rows -> AddToAlbumState(false, rows.map { it.tile() }) }
        .flowOn(Dispatchers.Default).stateIn(viewModelScope, SharingStarted.WhileSubscribed(5_000), AddToAlbumState())

    private val _done = Channel<AddResult>(Channel.BUFFERED)
    val done: Flow<AddResult> = _done.receiveAsFlow()

    fun add(albumId: String, mediaIds: List<String>) {
        viewModelScope.launch { _done.send(editor.add(albumId, mediaIds)) }
    }

    fun create(title: String, tripId: String?, mediaIds: List<String>) {
        viewModelScope.launch { _done.send(editor.create(title, tripId, mediaIds).second) }
    }
}
