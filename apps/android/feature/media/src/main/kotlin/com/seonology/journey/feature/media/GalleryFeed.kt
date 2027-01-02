package com.seonology.journey.feature.media

import androidx.paging.Pager
import androidx.paging.PagingData
import androidx.paging.cachedIn
import androidx.paging.filter
import androidx.paging.flatMap
import com.seonology.journey.api.model.MediaItem
import com.seonology.journey.api.model.MediaType
import com.seonology.journey.core.database.MediaDao
import com.seonology.journey.core.database.MediaDate
import com.seonology.journey.core.database.MediaRow
import com.seonology.journey.core.database.TripDao
import com.seonology.journey.core.database.TripDayDao
import com.seonology.journey.core.database.TripRow
import com.seonology.journey.core.media.SignedUrlExpiry
import com.seonology.journey.core.network.JourneyApi
import com.seonology.journey.core.network.PAGE_LIMIT
import com.seonology.journey.core.network.pages
import java.time.Instant
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.filterNotNull
import kotlinx.coroutines.flow.firstOrNull
import kotlinx.coroutines.flow.flatMapLatest
import kotlinx.coroutines.flow.flow
import kotlinx.coroutines.flow.flowOf
import kotlinx.coroutines.flow.flowOn
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.flow.stateIn
import kotlinx.coroutines.flow.take
import kotlinx.coroutines.flow.toList
import kotlinx.coroutines.flow.update

/** 화면에 보이는 사진 가운데 주소가 만료됐거나 그림을 받지 못한 것만 새로 받는다. 같은 사진은 1분에 한 번만 묻는다. */
internal class VisibleUrls(private val refresh: suspend (List<MediaItem>) -> Unit, private val clock: () -> Instant = Instant::now) {
    private val asked = mutableMapOf<String, Instant>()

    suspend fun check(visible: List<MediaItem>, failed: Boolean = false) {
        val now = clock()
        asked.values.removeAll { !now.isBefore(it.plusSeconds(WAIT_SECONDS)) }
        val targets = visible.filter { item -> item.id !in asked && (failed || item.gridSource()?.let { SignedUrlExpiry.isExpired(it.second, now) } == true) }
        if (targets.isEmpty()) return
        targets.forEach { asked[it.id] = now }
        try {
            refresh(targets)
        } catch (e: CancellationException) {
            targets.forEach { asked.remove(it.id) }
            throw e
        } catch (_: Exception) {
            // 인터넷이 없으면 이미 받은 그림만 보인다
        }
    }

    private companion object {
        const val WAIT_SECONDS = 60L
    }
}

/**
 * 격자의 사진과 묶음. 조건([filter])이 바뀌면 처음부터 다시 읽는다.
 * 저장된 사진은 보이는 곳의 앞뒤만 읽고, 문장 검색과 하이라이트는 서버의 순서를 지킨다.
 */
@OptIn(ExperimentalCoroutinesApi::class)
internal class GalleryFeed(
    private val tripId: String?,
    trips: TripDao,
    private val days: TripDayDao,
    private val media: MediaDao,
    private val api: JourneyApi,
    aliases: Flow<Map<String, String>>,
    filter: Flow<GalleryFilter>,
    private val hidden: StateFlow<Set<String>>,
    scope: CoroutineScope,
) {
    val library: StateFlow<GalleryLibrary?> = combine(trips.observeAll(), aliases) { all, aliases ->
        val id = tripId?.let { aliases[it] ?: it } // 인터넷 없이 만든 여행은 전송한 뒤 ID가 바뀐다
        if (id == null) all else all.filter { it.id == id }
    }.distinctUntilChanged().flatMapLatest(::observeLibrary).distinctUntilChanged()
        .flowOn(Dispatchers.Default).stateIn(scope, SharingStarted.WhileSubscribed(5_000), null)

    /** 다시 시도할 때마다 바뀐다. */
    private val attempt = MutableStateFlow(0)

    /** 보기를 바꾼 직후에 앞 보기의 결과가 섞이지 않도록 조건과 결과를 함께 흘려보낸다. 저장된 사진만 보면 [remote]가 null이다. */
    private data class View(val library: GalleryLibrary, val filter: GalleryFilter, val remote: GalleryRemote?)

    private val view: StateFlow<View?> = combine(library.filterNotNull(), filter, attempt) { library, filter, attempt -> Triple(library, filter, attempt) }
        .flatMapLatest { (library, filter) ->
            if (!filter.remote) return@flatMapLatest flowOf(View(library, filter, null))
            flow {
                emit(View(library, filter, GalleryRemote.Loading))
                emit(View(library, filter, load(library, filter)))
            }
        }.stateIn(scope, SharingStarted.WhileSubscribed(5_000), null)

    /** 격자의 사진. 최근에 찍은 것부터이며, 문장 검색과 하이라이트는 서버의 순서이다. */
    val photos: Flow<PagingData<GalleryEntry>> = combine(
        view.filterNotNull().flatMapLatest { if (it.remote == null) stored(it.library, it.filter) else received(it, it.remote) }.cachedIn(scope),
        hidden,
    ) { data, hidden -> data.filter { it.item.id !in hidden }.withTitles() }

    /** 조건과 사진을 뺀 화면의 상태 */
    val state: Flow<GalleryState> = combine(
        library, view, view.map { it?.takeIf { view -> view.remote == null } }.distinctUntilChanged().flatMapLatest(::observeDates),
    ) { library, view, dates ->
        val now = library ?: GalleryLibrary(single = tripId != null)
        GalleryState(
            single = now.single,
            tripTitle = now.trips.singleOrNull()?.title?.takeIf { now.single },
            loading = view == null || view.remote == GalleryRemote.Loading,
            notice = if (view?.remote == GalleryRemote.Failed) {
                if (view.filter.highlights) GalleryNotice.HIGHLIGHT_FAILED else GalleryNotice.SEARCH_OFFLINE
            } else {
                null
            },
            dates = dates,
        )
    }

    fun reload() = attempt.update { it + 1 }

    private fun observeLibrary(trips: List<TripRow>): Flow<GalleryLibrary> {
        val empty = GalleryLibrary(trips, single = tripId != null)
        if (trips.isEmpty()) return flowOf(empty)
        return combine(trips.map { days.observe(it.id) }) { parts -> empty.copy(days = parts.flatMap { it }) }
    }

    /** 휴대폰에 저장된 사진. 보이는 곳의 앞뒤만 읽는다. */
    private fun stored(library: GalleryLibrary, filter: GalleryFilter): Flow<PagingData<GalleryEntry.Photo>> {
        val title = GallerySections.titles(library, filter)
        return Pager(GALLERY_PAGES) { source(library, filter) }.flow.map { data ->
            data.flatMap { row -> listOfNotNull(row.photo()?.let { GalleryEntry.Photo(it, title(it)) }) }
        }
    }

    private fun source(library: GalleryLibrary, filter: GalleryFilter) = JoinedSource(
        GallerySections.tripsIn(library, filter.scope)
            .map { media.page(tripId = it.id, scene = filter.storedScene, favorite = filter.favorite, collapse = filter.collapse) },
    )

    /** 서버의 결과. 사진이 바뀔 때마다(즐겨찾기, 새 주소) 저장된 내용을 다시 반영한다. */
    private fun received(view: View, remote: GalleryRemote): Flow<PagingData<GalleryEntry.Photo>> {
        if (remote == GalleryRemote.Failed && view.filter.searching) return flow { emit(loaded(searchStored(view.library, view.filter))) }
        val ids = when (remote) {
            is GalleryRemote.Found -> remote.items.map { it.id }
            is GalleryRemote.Highlights -> remote.byTrip.flatMap { (_, items) -> items.map { it.id } }
            else -> return flowOf(loaded(emptyList()))
        }.toSet()
        return combine(media.observeCount(), hidden) { _, hidden ->
            loaded(GallerySections.remote(view.library, view.filter, remote, saved(ids), hidden))
        }.flowOn(Dispatchers.Default)
    }

    /** 서버에 연결되지 않을 때 저장된 설명에서 찾는다. 200장씩 읽고 맞는 사진만 남긴다. */
    private suspend fun searchStored(library: GalleryLibrary, filter: GalleryFilter): List<GalleryEntry.Photo> {
        val found = mutableListOf<GalleryEntry.Photo>()
        source(library, filter).chunks().firstOrNull { rows ->
            rows.mapNotNull { it.photo() }.filter { GallerySections.describes(it, filter.query.orEmpty()) }.mapTo(found) { GalleryEntry.Photo(it) }
            found.size >= SEARCH_PAGES * PAGE_LIMIT
        }
        return found
    }

    private fun observeDates(view: View?): Flow<List<MediaDate>> {
        val trips = view?.let { GallerySections.tripsIn(it.library, it.filter.scope) }.orEmpty()
        if (view == null || trips.isEmpty()) return flowOf(emptyList())
        val each = trips.map { media.observeDates(it.id, scene = view.filter.storedScene, favorite = view.filter.favorite, collapse = view.filter.collapse) }
        return combine(each) { parts -> parts.flatMap { it } }.distinctUntilChanged()
    }

    /** 휴대폰에 저장된 사진. 한 번에 500장까지 조회한다. */
    suspend fun saved(ids: Collection<String>): Map<String, MediaItem> =
        ids.chunked(QUERY).flatMap { media.findAll(it) }.mapNotNull(MediaRow::item).associateBy { it.id }

    private suspend fun load(library: GalleryLibrary, filter: GalleryFilter): GalleryRemote = try {
        val targets = GallerySections.tripsIn(library, filter.scope)
        if (filter.highlights) {
            GalleryRemote.Highlights(targets.filter { media.page(it.id).size() != 0 }.map { it.id to api.highlights(it.id) })
        } else {
            val id = targets.singleOrNull()?.id?.takeIf { library.single }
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
        /** 관련이 큰 사진부터 오므로 앞의 500장까지만 받는다. */
        const val SEARCH_PAGES = 5

        /** SQLite의 인자 수 제한 */
        const val QUERY = 500
    }
}

/** 예약표는 사진으로 보지 않는다. */
private fun MediaRow.photo(): MediaItem? = item()?.takeIf { it.mediaType != MediaType.VOUCHER }
