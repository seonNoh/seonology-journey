package com.seonology.journey.feature.media.player

import androidx.lifecycle.SavedStateHandle
import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import androidx.paging.Pager
import androidx.paging.PagingConfig
import androidx.paging.PagingData
import androidx.paging.PagingSource
import androidx.paging.cachedIn
import androidx.paging.filter
import androidx.paging.flatMap
import com.seonology.journey.api.model.MediaDetail
import com.seonology.journey.api.model.MediaItem
import com.seonology.journey.api.model.MediaType
import com.seonology.journey.core.database.AlbumDao
import com.seonology.journey.core.database.MediaDao
import com.seonology.journey.core.database.MediaRow
import com.seonology.journey.core.database.VisitDao
import com.seonology.journey.core.media.FreshMedia
import com.seonology.journey.core.media.MediaUrls
import com.seonology.journey.core.media.SignedUrlExpiry
import com.seonology.journey.core.network.MediaApi
import com.seonology.journey.core.sync.SyncEngine
import com.seonology.journey.feature.media.MediaEdits
import com.seonology.journey.feature.media.MediaViewerKey
import com.seonology.journey.feature.media.VisibleUrls
import com.seonology.journey.feature.media.chunks
import com.seonology.journey.feature.media.isVideo
import com.seonology.journey.feature.media.item
import com.seonology.journey.feature.media.loaded
import com.seonology.journey.feature.media.positionOf
import dagger.assisted.Assisted
import dagger.assisted.AssistedFactory
import dagger.assisted.AssistedInject
import dagger.hilt.android.lifecycle.HiltViewModel
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.Job
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.filterNotNull
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.firstOrNull
import kotlinx.coroutines.flow.flatMapLatest
import kotlinx.coroutines.flow.flowOf
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import java.time.Instant

/** 사진에 연결된 것. 지출은 번호만 있으며 금액은 어느 경우에도 넣지 않는다. 금액은 가계부 잠금을 거치는 거래 화면에서만 보인다. */
data class MediaLinks(val placeId: String? = null, val transactionIds: List<String> = emptyList())

/** 크게 보기의 목록. [start]는 처음 보여 줄 위치이다. */
internal sealed interface ViewerList {
    data object Loading : ViewerList
    data class Ready(val start: Int) : ViewerList

    /** 다른 기기에서 지웠거나 찾을 수 없는 사진 */
    data object Gone : ViewerList
}

@OptIn(ExperimentalCoroutinesApi::class)
@HiltViewModel(assistedFactory = MediaViewerViewModel.Factory::class)
internal class MediaViewerViewModel @AssistedInject constructor(
    @Assisted private val key: MediaViewerKey,
    private val handle: SavedStateHandle,
    private val media: MediaDao,
    private val albums: AlbumDao,
    private val visits: VisitDao,
    private val engine: SyncEngine,
    private val api: MediaApi,
    private val urls: MediaUrls,
    private val fresh: FreshMedia,
    private val edits: MediaEdits,
    cache: PlaybackCache,
) : ViewModel() {
    @AssistedFactory
    interface Factory {
        fun create(key: MediaViewerKey): MediaViewerViewModel
    }

    private val _list = MutableStateFlow<ViewerList>(ViewerList.Loading)
    val list: StateFlow<ViewerList> = _list.asStateFlow()

    private val source = MutableStateFlow<Flow<PagingData<MediaItem>>?>(null)

    /** 좌우로 넘길 사진. 앞뒤 몇 장만 읽는다. */
    val photos: Flow<PagingData<MediaItem>> = combine(
        source.filterNotNull().flatMapLatest { it }.cachedIn(viewModelScope), edits.hidden,
    ) { data, hidden -> data.filter { it.id !in hidden } }

    private val _links = MutableStateFlow<Pair<String, MediaLinks>?>(null)

    /** 보고 있는 사진의 번호와 연결된 것 */
    val links: StateFlow<Pair<String, MediaLinks>?> = _links.asStateFlow()

    private val player = VideoPlayer(viewModelScope, { cache.player() }, cache::release, ::playable)
    val playback = player.state
    val surface = player.player

    private val visible = VisibleUrls({ items -> items.forEach { detail(it.id) } })
    private var loading: Job? = null

    init {
        viewModelScope.launch { open() }
    }

    /** 이 사진이 화면에 나왔다. 앞의 동영상을 멈추고, 연결된 것과 새 주소를 받는다. */
    fun onShown(item: MediaItem) {
        if (handle.get<String>(CURRENT) != item.id || loading == null) {
            handle[CURRENT] = item.id
            loading?.cancel()
            loading = viewModelScope.launch { _links.value = item.id to linksOf(item) }
        }
        if (playback.value.id.let { it != null && it != item.id }) player.leave()
        // 문장 검색에서 맞은 장면은 열자마자 그 시각부터 한 번 재생한다.
        val scene = key.startMs?.takeIf { item.id == key.mediaId && item.isVideo && handle.get<Boolean>(JUMPED) != true } ?: return
        handle[JUMPED] = true
        player.play(item, scene)
    }

    fun toggle(item: MediaItem) = player.toggle(item)
    fun seek(item: MediaItem, ms: Long) = player.seek(item, ms)
    fun pause() = player.pause()

    fun favorite(item: MediaItem) = edits.favorite(item.id, !item.isFavorite)

    fun delete(item: MediaItem) {
        if (playback.value.id == item.id) player.leave()
        edits.delete(item.id, item.isVideo)
    }

    val undoable = edits.undoable
    fun undo(id: String) = edits.undo(id)

    fun onImageFailed(item: MediaItem) {
        viewModelScope.launch { visible.check(listOf(item), failed = true) }
    }

    override fun onCleared() = player.release()

    private suspend fun open() {
        val id = handle.get<String>(CURRENT) ?: key.mediaId
        val tripId = key.tripId?.let { engine.idAliases.first()[it] ?: it } // 인터넷 없이 만든 여행은 전송한 뒤 ID가 바뀐다
        val pages: () -> PagingSource<Int, MediaRow> = { key.albumId?.let(albums::pageMedia) ?: media.page(tripId = tripId) }
        val row = media.find(id)
        val start = row?.let { withContext(Dispatchers.Default) { if (key.albumId == null) pages().positionOf(it) else pages().positionInAlbum(id) } }
        if (start != null) {
            source.value = Pager(CONFIG, initialKey = start, pagingSourceFactory = pages).flow
                .map { data -> data.flatMap { row -> listOfNotNull(row.item()?.takeIf { it.mediaType != MediaType.VOUCHER || it.id == id }) } }
            _list.value = ViewerList.Ready(start)
            return
        }
        // 아직 동기화되지 않은 검색 결과는 그 사진만 보여 준다.
        val only = row?.item() ?: detail(id)?.media
        if (only == null) {
            _list.value = ViewerList.Gone
        } else {
            source.value = flowOf(loaded(listOf(only)))
            _list.value = ViewerList.Ready(0)
        }
    }

    private suspend fun linksOf(item: MediaItem): MediaLinks {
        suspend fun place(placeId: String?, visitId: String?) = placeId ?: visitId?.let { visits.find(it)?.placeId }
        val saved = MediaLinks(place(item.placeId, item.visitId))
        _links.value = item.id to saved
        val detail = detail(item.id) ?: return saved
        return MediaLinks(place(detail.placeId, detail.visitId) ?: saved.placeId, detail.transactionIds)
    }

    /** 상세. 함께 온 새 주소는 저장한다. 인터넷이 없으면 null이다. */
    private suspend fun detail(id: String): MediaDetail? = try {
        api.media(id).let { it.copy(media = it.media.copy(variants = it.variants, originalUrl = it.originalUrl ?: it.media.originalUrl)) }
            .also { fresh.save(listOf(it.media)) }
    } catch (e: CancellationException) {
        throw e
    } catch (_: Exception) {
        null
    }

    /** 재생할 주소. 새로 받지 못하면 만료된 주소라도 돌려준다. 캐시에 있는 동영상은 인터넷 없이 재생된다. */
    private suspend fun playable(item: MediaItem, renew: Boolean): PlaybackSource? {
        val held = item.playbackSource()
        if (!renew && held != null && !SignedUrlExpiry.isExpired(held.url, Instant.now().plusSeconds(MARGIN_SECONDS))) return held
        return detail(item.id)?.media?.playbackSource() ?: listed(item) ?: held
    }

    /** 상세를 주지 않는 3.7.0 서버에서는 목록에서 원본의 주소를 찾는다. */
    private suspend fun listed(item: MediaItem): PlaybackSource? = try {
        urls.playableUrl(item)?.let { PlaybackSource(PlaybackSource.ORIGINAL, it) }
    } catch (e: CancellationException) {
        throw e
    } catch (_: Exception) {
        null
    }

    private companion object {
        const val CURRENT = "current"
        const val JUMPED = "jumped"
        const val MARGIN_SECONDS = 60L
        val CONFIG = PagingConfig(pageSize = 20, prefetchDistance = 10, enablePlaceholders = true, initialLoadSize = 20, maxSize = 200, jumpThreshold = 60)
    }
}

/** 앨범의 순서는 사용자가 정하므로 처음부터 찾는다. */
private suspend fun PagingSource<Int, MediaRow>.positionInAlbum(id: String): Int? {
    var passed = 0
    var found: Int? = null
    chunks().firstOrNull { rows ->
        found = rows.indexOfFirst { it.id == id }.takeIf { it >= 0 }?.plus(passed)
        passed += rows.size
        found != null
    }
    return found
}
