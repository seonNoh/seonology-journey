package com.seonology.journey.feature.media

import androidx.paging.LoadState
import androidx.paging.LoadStates
import androidx.paging.PagingConfig
import androidx.paging.PagingData
import androidx.paging.PagingSource
import androidx.paging.PagingState
import androidx.paging.insertSeparators
import com.seonology.journey.api.model.MediaItem
import com.seonology.journey.core.database.MediaDate
import com.seonology.journey.core.database.MediaRow
import com.seonology.journey.core.network.ApiJson
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.flow

/** 격자의 한 칸. 제목은 한 줄을 모두 쓴다. */
sealed interface GalleryEntry {
    val key: String

    /** [first]는 제목 바로 아래 사진의 번호 */
    data class Header(val first: String, val title: SectionTitle) : GalleryEntry {
        override val key get() = "title-$first"
    }

    /** [title]이 null이면 묶지 않는다. [matchMs]는 문장 검색에서 맞은 동영상 장면의 시각이다. */
    data class Photo(val item: MediaItem, val title: SectionTitle? = null, val matchMs: Long? = null) : GalleryEntry {
        override val key get() = item.id
    }
}

/** 화면에서 멀어진 쪽은 메모리에서 내린다. 빠른 스크롤로 멀리 뛰면 사이의 쪽은 읽지 않는다. */
internal val GALLERY_PAGES = PagingConfig(pageSize = 60, prefetchDistance = 60, enablePlaceholders = true, initialLoadSize = 120, maxSize = 480, jumpThreshold = 240)

/** 읽을 수 없는 항목 하나 때문에 갤러리 전체가 멈추지 않게 한다. */
internal fun MediaRow.item(): MediaItem? = runCatching { ApiJson.decodeFromString(MediaItem.serializer(), payload) }.getOrNull()

/** 제목이 바뀌는 곳에 제목을 넣는다. */
internal fun PagingData<GalleryEntry.Photo>.withTitles(): PagingData<GalleryEntry> = insertSeparators { before: GalleryEntry.Photo?, after: GalleryEntry.Photo? ->
    after?.title?.takeIf { it != before?.title }?.let { GalleryEntry.Header(after.item.id, it) }
}

/** 모두 받은 목록. 상태를 함께 넣지 않으면 화면이 계속 불러오는 중으로 본다. */
internal fun <T : Any> loaded(items: List<T>): PagingData<T> {
    val done = LoadState.NotLoading(endOfPaginationReached = true)
    return PagingData.from(items, LoadStates(done, done, done))
}

/**
 * 여러 여행의 사진을 이어 붙인 목록. 순서는 [parts]의 순서이고, 키는 전체에서의 위치이다.
 * `MediaDao.page`는 여행 하나나 전체만 고를 수 있으므로, 진행 중인 여행이나 지난 여행만 볼 때 쓴다.
 */
internal class JoinedSource(private val parts: List<PagingSource<Int, MediaRow>>) : PagingSource<Int, MediaRow>() {
    private var counts: List<Int>? = null

    init {
        parts.forEach { it.registerInvalidatedCallback(::invalidate) }
        registerInvalidatedCallback { parts.forEach { it.invalidate() } }
    }

    override val jumpingSupported get() = true

    override fun getRefreshKey(state: PagingState<Int, MediaRow>): Int? = state.anchorPosition?.let { (it - state.config.initialLoadSize / 2).coerceAtLeast(0) }

    override suspend fun load(params: LoadParams<Int>): LoadResult<Int, MediaRow> {
        val sizes = counts ?: parts.map { it.size() ?: return LoadResult.Invalid() }.also { counts = it }
        val total = sizes.sum()
        val start = when (params) {
            is LoadParams.Refresh -> (params.key ?: 0).let { if (it < total) it else total - params.loadSize }
            is LoadParams.Append -> params.key
            is LoadParams.Prepend -> params.key - params.loadSize
        }.coerceAtLeast(0)
        val end = (if (params is LoadParams.Prepend) params.key else start + params.loadSize).coerceAtMost(total)
        val rows = ArrayList<MediaRow>((end - start).coerceAtLeast(0))
        var base = 0
        for ((part, size) in parts.zip(sizes)) {
            val from = maxOf(start, base) - base
            val to = minOf(end, base + size) - base
            if (from < to) {
                when (val page = part.load(LoadParams.Append(from, to - from, false))) {
                    is LoadResult.Page -> rows += page.data
                    is LoadResult.Error -> return LoadResult.Error(page.throwable)
                    is LoadResult.Invalid -> return LoadResult.Invalid()
                }
            }
            base += size
        }
        if (rows.size != end - start) return LoadResult.Invalid() // 읽는 사이에 사진 수가 바뀌었다
        return LoadResult.Page(rows, prevKey = start.takeIf { it > 0 }, nextKey = end.takeIf { it < total }, itemsBefore = start, itemsAfter = total - end)
    }
}

/** 목록의 전체 길이. 그사이에 자료가 바뀌었으면 null이다. */
internal suspend fun PagingSource<Int, MediaRow>.size(): Int? =
    (load(PagingSource.LoadParams.Refresh(null, 1, true)) as? PagingSource.LoadResult.Page)?.let { it.itemsBefore.coerceAtLeast(0) + it.data.size + it.itemsAfter.coerceAtLeast(0) }

/** 처음부터 끝까지 [chunk]개씩 읽는다. 한꺼번에 메모리에 올리지 않는다. */
internal fun PagingSource<Int, MediaRow>.chunks(chunk: Int = 200): Flow<List<MediaRow>> = flow {
    var page = load(PagingSource.LoadParams.Refresh(null, chunk, false))
    while (page is PagingSource.LoadResult.Page) {
        emit(page.data)
        page = load(PagingSource.LoadParams.Append(page.nextKey ?: break, chunk, false))
    }
}

/**
 * 최근에 찍은 것부터 늘어놓은 목록에서 [row]의 위치. 없으면 null이다.
 * 절반씩 좁히므로 5,000장에서도 13번만 한 줄씩 읽는다.
 */
internal suspend fun PagingSource<Int, MediaRow>.positionOf(row: MediaRow): Int? {
    var low = 0
    var high = size() ?: return null
    while (low < high) {
        val middle = (low + high) / 2
        val page = load(PagingSource.LoadParams.Append(middle, 1, false)) as? PagingSource.LoadResult.Page ?: return null
        val found = page.data.firstOrNull() ?: return null
        when {
            found.id == row.id -> return middle
            found.takenAtMs > row.takenAtMs || found.takenAtMs == row.takenAtMs && found.id > row.id -> low = middle + 1
            else -> high = middle
        }
    }
    return null
}

/** 사진의 [position]번째가 찍힌 날짜. 빠른 스크롤의 말풍선에 쓴다. */
internal fun dateAt(dates: List<MediaDate>, position: Int): String? {
    var passed = 0
    return dates.firstOrNull { date ->
        passed += date.count
        position < passed
    }?.date ?: dates.lastOrNull()?.date
}
