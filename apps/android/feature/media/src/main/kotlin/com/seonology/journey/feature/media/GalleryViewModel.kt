package com.seonology.journey.feature.media

import android.net.Uri
import androidx.lifecycle.SavedStateHandle
import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.seonology.journey.api.model.MediaItem
import com.seonology.journey.core.database.MediaDao
import com.seonology.journey.core.database.MediaRow
import com.seonology.journey.core.database.TripDao
import com.seonology.journey.core.database.TripDayDao
import com.seonology.journey.core.database.TripDayRow
import com.seonology.journey.core.database.TripRow
import com.seonology.journey.core.media.MediaUrls
import com.seonology.journey.core.media.ShareMediaHelper
import com.seonology.journey.core.media.ShareResult
import com.seonology.journey.core.media.SignedUrlExpiry
import com.seonology.journey.core.media.UploadQueue
import com.seonology.journey.core.media.UploadSummary
import com.seonology.journey.core.network.ApiJson
import com.seonology.journey.core.network.JourneyApi
import com.seonology.journey.core.network.PAGE_LIMIT
import com.seonology.journey.core.network.pages
import com.seonology.journey.core.sync.SyncEngine
import dagger.assisted.Assisted
import dagger.assisted.AssistedFactory
import dagger.assisted.AssistedInject
import dagger.hilt.android.lifecycle.HiltViewModel
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.flatMapLatest
import kotlinx.coroutines.flow.flow
import kotlinx.coroutines.flow.flowOf
import kotlinx.coroutines.flow.flowOn
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.flow.receiveAsFlow
import kotlinx.coroutines.flow.stateIn
import kotlinx.coroutines.flow.take
import kotlinx.coroutines.flow.toList
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import kotlinx.serialization.json.Json
import java.time.Instant

/** 목록 위에 띄우는 안내 */
enum class GalleryNotice { SEARCH_OFFLINE, HIGHLIGHT_FAILED }

/** [tripTitle]은 여행 하나만 볼 때 있다. */
data class GalleryState(
    val single: Boolean = false,
    val tripTitle: String? = null,
    val filter: GalleryFilter = GalleryFilter(),
    val sections: List<GallerySection> = emptyList(),
    val uploads: UploadSummary = UploadSummary(),
    val loading: Boolean = true,
    val notice: GalleryNotice? = null,
) {
    val items: List<MediaItem> get() = sections.flatMap { it.items }
}

@OptIn(ExperimentalCoroutinesApi::class)
@HiltViewModel(assistedFactory = GalleryViewModel.Factory::class)
class GalleryViewModel @AssistedInject constructor(
    /** null이면 모든 여행의 사진을 본다. */
    @Assisted private val tripId: String?,
    private val handle: SavedStateHandle,
    trips: TripDao,
    private val days: TripDayDao,
    private val media: MediaDao,
    engine: SyncEngine,
    private val api: JourneyApi,
    private val urls: MediaUrls,
    private val uploads: UploadQueue,
    private val share: ShareMediaHelper,
    private val edits: MediaEdits,
) : ViewModel() {
    @AssistedFactory
    interface Factory {
        fun create(tripId: String?): GalleryViewModel
    }

    private val filter: Flow<GalleryFilter> =
        handle.getStateFlow(FILTER, Json.encodeToString(GalleryFilter.serializer(), GalleryFilter())).map(::decodeFilter)

    private val library: Flow<GalleryLibrary> = combine(trips.observeAll(), engine.idAliases) { all, aliases ->
        val id = tripId?.let { aliases[it] ?: it } // 인터넷 없이 만든 여행은 전송한 뒤 ID가 바뀐다
        if (id == null) all else all.filter { it.id == id }
    }.distinctUntilChanged().flatMapLatest(::observeLibrary).flowOn(Dispatchers.Default)

    private val saved = library.stateIn(viewModelScope, SharingStarted.WhileSubscribed(5_000), null)

    /** 다시 시도할 때마다 바뀐다. */
    private val attempt = MutableStateFlow(0)

    private data class Results(val filter: GalleryFilter, val remote: GalleryRemote?)

    /** 보기를 바꾼 직후에 앞 보기의 결과가 섞이지 않도록 조건과 결과를 함께 흘려보낸다. */
    private val results: Flow<Results> = combine(
        filter.distinctUntilChanged(),
        saved.map { library -> library?.let { it.trips.map(TripRow::id) to it.media.mapNotNull(MediaItem::tripId).toSet() } }.distinctUntilChanged(),
        attempt,
    ) { filter, _, _ -> filter }.flatMapLatest { filter ->
        if (filter.searching || filter.highlights) {
            flow {
                emit(Results(filter, GalleryRemote.Loading))
                emit(Results(filter, load(filter)))
            }
        } else {
            flowOf(Results(filter, null))
        }
    }

    val state: StateFlow<GalleryState> = combine(saved, results, edits.hidden, uploads.summary) { saved, (filter, remote), hidden, uploads ->
        val library = saved ?: GalleryLibrary(single = tripId != null)
        GalleryState(
            single = library.single,
            tripTitle = library.trips.singleOrNull()?.title?.takeIf { library.single },
            filter = filter,
            sections = GallerySections.build(library, filter, remote, hidden),
            uploads = uploads,
            loading = saved == null || remote == GalleryRemote.Loading,
            notice = if (remote == GalleryRemote.Failed) {
                if (filter.highlights) GalleryNotice.HIGHLIGHT_FAILED else GalleryNotice.SEARCH_OFFLINE
            } else {
                null
            },
        )
    }.flowOn(Dispatchers.Default).stateIn(viewModelScope, SharingStarted.WhileSubscribed(5_000), GalleryState(single = tripId != null))

    val undoable = edits.undoable

    private val _added = Channel<ShareResult>(Channel.BUFFERED)

    /** 사진 선택기로 고른 파일을 넣은 결과 */
    val added: Flow<ShareResult> = _added.receiveAsFlow()

    fun change(transform: (GalleryFilter) -> GalleryFilter) {
        val now = decodeFilter(handle.get<String>(FILTER))
        handle[FILTER] = Json.encodeToString(GalleryFilter.serializer(), transform(now))
    }

    fun reload() = attempt.update { it + 1 }

    fun retryUploads() {
        viewModelScope.launch { uploads.retryFailed() }
    }

    fun add(uris: List<Uri>) {
        if (uris.isEmpty()) return
        viewModelScope.launch { _added.send(share.receive(uris, saved.value?.trips?.singleOrNull()?.id?.takeIf { tripId != null })) }
    }

    fun favorite(item: MediaItem) = edits.favorite(item.id, !item.isFavorite)
    fun delete(item: MediaItem) = edits.delete(item.id, item.isVideo)
    fun undo(id: String) = edits.undo(id)

    /** 새 주소를 받지 못하면 null이다. */
    suspend fun playableUrl(item: MediaItem): String? = try {
        urls.playableUrl(item)
    } catch (e: CancellationException) {
        throw e
    } catch (_: Exception) {
        null
    }

    private var refreshedAt = Instant.EPOCH

    /** 사진 주소가 만료됐으면 새로 받는다. 그림을 받지 못했을 때([failed])도 부르며, 1분에 한 번만 요청한다. */
    fun refreshUrls(failed: Boolean = false) {
        viewModelScope.launch {
            val now = Instant.now()
            if (now.isBefore(refreshedAt.plusSeconds(60))) return@launch
            val library = saved.first { it != null } ?: return@launch
            val expired = failed || library.media.any { item -> (item.thumbSmUrl ?: item.thumbLgUrl)?.let { SignedUrlExpiry.isExpired(it, now) } == true }
            if (!expired) return@launch
            refreshedAt = now
            try {
                urls.refresh(library.trips.singleOrNull()?.id?.takeIf { library.single })
            } catch (e: CancellationException) {
                throw e
            } catch (_: Exception) {
                // 인터넷이 없으면 이미 받은 그림만 보인다
            }
        }
    }

    private fun observeLibrary(trips: List<TripRow>): Flow<GalleryLibrary> {
        val empty = GalleryLibrary(trips, single = tripId != null)
        if (trips.isEmpty()) return flowOf(empty)
        val each: List<Flow<Pair<List<TripDayRow>, List<MediaItem>>>> = trips.map { trip ->
            combine(days.observe(trip.id), media.observe(trip.id).map { rows -> rows.mapNotNull(::decode) }) { days, items -> days to items }
        }
        return combine(each) { parts -> empty.copy(days = parts.flatMap { it.first }, media = parts.flatMap { it.second }) }
    }

    private suspend fun load(filter: GalleryFilter): GalleryRemote = try {
        val library = saved.first { it != null }!!
        val targets = GallerySections.tripsIn(library, filter.scope)
        if (filter.highlights) {
            val withPhotos = library.media.mapNotNull { it.tripId }.toSet()
            GalleryRemote.Highlights(targets.filter { it.id in withPhotos }.map { it.id to api.highlights(it.id) })
        } else {
            val id = targets.singleOrNull()?.id
            val found = pages({ it.nextCursor }) { cursor: String? ->
                api.listMedia(tripId = id, scene = filter.scene, q = filter.query, cursor = cursor, limit = PAGE_LIMIT)
            }.take(SEARCH_PAGES).toList().flatMap { it.items }
            GalleryRemote.Found(found)
        }
    } catch (e: CancellationException) {
        throw e
    } catch (_: Exception) {
        GalleryRemote.Failed
    }

    private companion object {
        const val FILTER = "filter"

        /** 관련이 큰 사진부터 오므로 앞의 500장까지만 받는다. */
        const val SEARCH_PAGES = 5

        fun decodeFilter(text: String?): GalleryFilter =
            text?.let { runCatching { Json.decodeFromString(GalleryFilter.serializer(), it) }.getOrNull() } ?: GalleryFilter()

        /** 읽을 수 없는 항목 하나 때문에 갤러리 전체가 멈추지 않게 한다. */
        fun decode(row: MediaRow): MediaItem? = runCatching { ApiJson.decodeFromString(MediaItem.serializer(), row.payload) }.getOrNull()
    }
}
