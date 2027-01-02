package com.seonology.journey.feature.media.album

import com.seonology.journey.api.model.MediaItem
import com.seonology.journey.core.media.FreshMedia
import com.seonology.journey.core.media.SignedUrlExpiry
import com.seonology.journey.core.network.JourneyApi
import com.seonology.journey.core.network.MediaApi
import com.seonology.journey.core.network.pages
import kotlinx.coroutines.CancellationException
import java.time.Instant
import javax.inject.Inject

/** 만료된 사진 주소를 새로 받는다. 그림은 사진 번호로 캐시하므로 인터넷이 없어도 이미 본 사진은 보인다. */
internal class AlbumUrls @Inject constructor(private val api: JourneyApi, private val media: MediaApi, private val fresh: FreshMedia) {
    private var refreshedAt = Instant.EPOCH

    /** 앨범 하나의 사진. [failed]이면 그림을 받지 못한 것이고, 1분에 한 번만 요청한다. */
    suspend fun refreshAlbum(albumId: String, items: List<MediaItem>, failed: Boolean) = once(items, failed) {
        pages({ it.nextCursor }) { cursor: String? -> api.listMedia(albumId = albumId, cursor = cursor) }.collect { fresh.save(it.items) }
    }

    /** 앨범 목록의 표지. 앨범마다 한 장이므로 하나씩 받는다. */
    suspend fun refreshCovers(covers: List<MediaItem>, failed: Boolean) = once(covers, failed) {
        val now = Instant.now()
        covers.filter { failed || it.expired(now) }.take(MAX_COVERS).forEach { fresh.save(listOf(media.media(it.id).media)) }
    }

    private suspend fun once(items: List<MediaItem>, failed: Boolean, load: suspend () -> Unit) {
        val now = Instant.now()
        if (now.isBefore(refreshedAt.plusSeconds(60)) || !failed && items.none { it.expired(now) }) return
        refreshedAt = now
        try {
            load()
        } catch (e: CancellationException) {
            throw e
        } catch (_: Exception) {
            // 인터넷이 없으면 이미 받은 그림만 보인다
        }
    }

    private fun MediaItem.expired(now: Instant) = (thumbSmUrl ?: thumbLgUrl)?.let { SignedUrlExpiry.isExpired(it, now) } == true

    private companion object {
        const val MAX_COVERS = 30
    }
}
