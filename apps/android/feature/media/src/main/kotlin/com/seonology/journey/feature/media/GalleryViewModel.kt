package com.seonology.journey.feature.media

import android.net.Uri
import androidx.lifecycle.SavedStateHandle
import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import androidx.paging.PagingData
import androidx.paging.filter
import com.seonology.journey.api.model.MediaItem
import com.seonology.journey.api.model.VersionedId
import com.seonology.journey.core.database.MediaDao
import com.seonology.journey.core.database.MediaDate
import com.seonology.journey.core.database.TripDao
import com.seonology.journey.core.database.TripDayDao
import com.seonology.journey.core.media.MediaUrls
import com.seonology.journey.core.media.ShareMediaHelper
import com.seonology.journey.core.media.ShareResult
import com.seonology.journey.core.media.UploadQueue
import com.seonology.journey.core.media.UploadSummary
import com.seonology.journey.core.network.JourneyApi
import com.seonology.journey.core.sync.SyncEngine
import com.seonology.journey.feature.media.player.PlaybackCache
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
import kotlinx.coroutines.flow.flowOn
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.flow.receiveAsFlow
import kotlinx.coroutines.flow.stateIn
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import kotlinx.serialization.json.Json

/** 목록 위에 띄우는 안내 */
enum class GalleryNotice { SEARCH_OFFLINE, HIGHLIGHT_FAILED }

/** 사진을 뺀 갤러리의 상태. 사진은 [GalleryViewModel.photos]로 쪽마다 온다. [tripTitle]은 여행 하나만 볼 때 있다. */
data class GalleryState(
    val single: Boolean = false,
    val tripTitle: String? = null,
    val filter: GalleryFilter = GalleryFilter(),
    val uploads: UploadSummary = UploadSummary(),
    val loading: Boolean = true,
    val notice: GalleryNotice? = null,
    /** 날짜별 사진 수. 빠른 스크롤에 쓴다. 서버의 순서로 볼 때는 비어 있다. */
    val dates: List<MediaDate> = emptyList(),
    /** 고른 사진의 번호 */
    val selected: Set<String> = emptySet(),
)

/** 여러 장을 지우거나 복원한 결과. 화면이 문장으로 바꿔 알린다. */
sealed interface GalleryEvent {
    data class Trashed(val done: List<VersionedId>, val kept: Int) : GalleryEvent
    data object TrashFailed : GalleryEvent
    data object RestoreFailed : GalleryEvent
}

@OptIn(ExperimentalCoroutinesApi::class)
@HiltViewModel(assistedFactory = GalleryViewModel.Factory::class)
class GalleryViewModel @AssistedInject constructor(
    /** null이면 모든 여행의 사진을 본다. */
    @Assisted private val tripId: String?,
    private val handle: SavedStateHandle,
    trips: TripDao,
    days: TripDayDao,
    media: MediaDao,
    engine: SyncEngine,
    api: JourneyApi,
    urls: MediaUrls,
    private val uploads: UploadQueue,
    private val share: ShareMediaHelper,
    private val edits: MediaEdits,
    internal val playback: PlaybackCache,
) : ViewModel() {
    @AssistedFactory
    interface Factory {
        fun create(tripId: String?): GalleryViewModel
    }

    private val filter: Flow<GalleryFilter> =
        handle.getStateFlow(FILTER, Json.encodeToString(GalleryFilter.serializer(), GalleryFilter())).map(::decodeFilter).distinctUntilChanged()

    private val feed = GalleryFeed(tripId, trips, days, media, api, engine.idAliases, filter, edits.hidden, viewModelScope)
    val photos: Flow<PagingData<GalleryEntry>> = feed.photos

    private val selected = MutableStateFlow(emptyMap<String, MediaItem>())

    val state: StateFlow<GalleryState> = combine(feed.state, filter, uploads.summary, selected, edits.hidden) { shown, filter, uploads, selected, hidden ->
        shown.copy(filter = filter, uploads = uploads, selected = selected.keys - hidden)
    }.flowOn(Dispatchers.Default).stateIn(viewModelScope, SharingStarted.WhileSubscribed(5_000), GalleryState(single = tripId != null))

    val undoable = edits.undoable

    private val _added = Channel<ShareResult>(Channel.BUFFERED)

    /** 사진 선택기로 고른 파일을 넣은 결과 */
    val added: Flow<ShareResult> = _added.receiveAsFlow()

    private val _events = Channel<GalleryEvent>(Channel.BUFFERED)
    val events: Flow<GalleryEvent> = _events.receiveAsFlow()

    private val visible = VisibleUrls(urls::refreshVisible)

    fun change(transform: (GalleryFilter) -> GalleryFilter) {
        val now = decodeFilter(handle.get<String>(FILTER))
        handle[FILTER] = Json.encodeToString(GalleryFilter.serializer(), transform(now))
        clearSelection() // 보이지 않는 사진을 지우지 않게 한다
    }

    fun reload() = feed.reload()

    fun retryUploads() {
        viewModelScope.launch { uploads.retryFailed() }
    }

    fun add(uris: List<Uri>) {
        if (uris.isEmpty()) return
        viewModelScope.launch { _added.send(share.receive(uris, feed.library.value?.trips?.singleOrNull()?.id?.takeIf { tripId != null })) }
    }

    fun undo(id: String) = edits.undo(id)

    /** 고르거나 고른 것을 뺀다. */
    fun select(item: MediaItem) = selected.update { if (item.id in it) it - item.id else it + (item.id to item) }

    fun clearSelection() {
        selected.value = emptyMap()
    }

    /** 고른 사진을 휴지통에 넣는다. */
    fun trashSelected() {
        val chosen = selected.value.filterKeys { it in state.value.selected }
        if (chosen.isEmpty()) return
        clearSelection()
        viewModelScope.launch {
            // 고른 뒤에 바뀐 사진은 새 버전으로 보낸다. 오래된 버전을 보내면 서버가 지우지 않는다.
            val now = feed.saved(chosen.keys)
            val outcome = edits.trash(chosen.values.map { now[it.id] ?: it })
            _events.send(if (outcome == null) GalleryEvent.TrashFailed else GalleryEvent.Trashed(outcome.done, outcome.kept))
        }
    }

    fun restore(items: List<VersionedId>) {
        viewModelScope.launch { if (!edits.restore(items)) _events.send(GalleryEvent.RestoreFailed) }
    }

    /** 화면에 보이는 사진. 스크롤이 멈출 때마다 부른다. */
    fun onVisible(items: List<MediaItem>) {
        viewModelScope.launch { visible.check(items) }
    }

    /** 그림을 받지 못한 사진 */
    fun onImageFailed(item: MediaItem) {
        viewModelScope.launch { visible.check(listOf(item), failed = true) }
    }

    private companion object {
        const val FILTER = "filter"

        fun decodeFilter(text: String?): GalleryFilter =
            text?.let { runCatching { Json.decodeFromString(GalleryFilter.serializer(), it) }.getOrNull() } ?: GalleryFilter()
    }
}
