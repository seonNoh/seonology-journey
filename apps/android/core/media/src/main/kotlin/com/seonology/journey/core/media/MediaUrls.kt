package com.seonology.journey.core.media

import com.seonology.journey.api.model.MediaItem
import com.seonology.journey.api.model.MediaItemPage
import com.seonology.journey.core.network.JourneyApi
import com.seonology.journey.core.network.PAGE_LIMIT
import com.seonology.journey.core.network.pages
import kotlinx.coroutines.flow.firstOrNull
import kotlinx.coroutines.flow.mapNotNull
import kotlinx.coroutines.flow.onEach
import kotlinx.coroutines.flow.take
import java.net.URI
import java.time.Duration
import java.time.Instant
import java.time.LocalDateTime
import java.time.ZoneOffset
import java.time.format.DateTimeFormatter
import javax.inject.Inject

/** 사진 주소는 15분 동안 쓸 수 있는 R2 서명 주소이다. 서명한 시각과 유효 시간이 주소에 들어 있다. */
object SignedUrlExpiry {
    private val amzDate = DateTimeFormatter.ofPattern("yyyyMMdd'T'HHmmss'Z'")

    /** 서명 주소가 아니거나 읽을 수 없으면 null이다. */
    fun expiresAt(url: String): Instant? = runCatching {
        val query = URI(url).rawQuery ?: return null
        val values = query.split('&').associate { it.substringBefore('=') to it.substringAfter('=', "") }
        val signedAt = values["X-Amz-Date"] ?: return null
        val seconds = values["X-Amz-Expires"]?.toLongOrNull() ?: return null
        LocalDateTime.parse(signedAt, amzDate).toInstant(ZoneOffset.UTC).plusSeconds(seconds)
    }.getOrNull()

    fun isExpired(url: String, now: Instant): Boolean = expiresAt(url)?.isBefore(now) == true
}

/** 새로 받은 주소를 화면 자료에 저장한다. */
fun interface FreshMedia {
    suspend fun save(items: List<MediaItem>)
}

/** 목록 요청을 되풀이하는 최대 횟수 */
private const val MAX_PAGES = 10

/**
 * 다른 앱으로 재생할 동영상의 주소를 정한다.
 *
 * 저장된 주소가 [margin] 이상 남았으면 그대로 쓰고, 아니면 목록 API에서 같은 동영상을 찾는다.
 * `GET media/{id}`는 서버가 501을 돌려주므로 여행, 일차, 종류로 좁힌 목록을 쪽 단위로 읽는다.
 */
class VideoSource(
    private val fetch: suspend (item: MediaItem, cursor: String?) -> MediaItemPage,
    private val fresh: FreshMedia = FreshMedia {},
    private val clock: () -> Instant = Instant::now,
    private val margin: Duration = Duration.ofSeconds(60),
) {
    suspend fun playableUrl(item: MediaItem): String? {
        val held = item.originalUrl?.takeIf { it.isNotBlank() }
        val expires = held?.let(SignedUrlExpiry::expiresAt)
        if (held != null && expires != null && expires.isAfter(clock().plus(margin))) return held
        return pages(MediaItemPage::nextCursor) { cursor -> fetch(item, cursor) }
            .take(MAX_PAGES)
            .onEach { fresh.save(it.items) }
            .mapNotNull { page -> page.items.find { it.id == item.id } }
            .firstOrNull()?.originalUrl?.takeIf { it.isNotBlank() }
    }
}

/** 만료된 사진 주소를 새로 받는다. */
class MediaUrls @Inject constructor(private val api: JourneyApi, private val fresh: FreshMedia) {
    private val videos = VideoSource(
        fetch = { item, cursor -> api.listMedia(tripId = item.tripId, dayId = item.dayId, mediaType = "video", cursor = cursor, limit = PAGE_LIMIT) },
        fresh = fresh,
    )

    suspend fun playableUrl(item: MediaItem): String? = videos.playableUrl(item)

    /** 여행 하나, 또는 [tripId]가 null이면 모든 여행 */
    suspend fun refresh(tripId: String?) =
        pages(MediaItemPage::nextCursor) { cursor -> api.listMedia(tripId = tripId, cursor = cursor, limit = PAGE_LIMIT) }
            .take(MAX_PAGES).collect { fresh.save(it.items) }
}
