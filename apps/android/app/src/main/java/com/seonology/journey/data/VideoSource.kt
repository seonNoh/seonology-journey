package com.seonology.journey.data

import com.seonology.journey.api.model.MediaItem
import com.seonology.journey.api.model.MediaItemPage
import java.net.URI
import java.time.Duration
import java.time.Instant
import java.time.LocalDateTime
import java.time.ZoneOffset
import java.time.format.DateTimeFormatter

/**
 * 서버의 `original_url` 은 R2 서명 URL(SigV4, 유효 15분)이다.
 * 쿼리의 `X-Amz-Date`(서명 시각)와 `X-Amz-Expires`(초)로 만료 시각을 계산한다.
 */
object SignedUrlExpiry {
    private val amzDate = DateTimeFormatter.ofPattern("yyyyMMdd'T'HHmmss'Z'")

    /** 서명 URL 이면 만료 시각을, 서명 쿼리가 없거나 읽을 수 없으면 null 을 돌려준다. */
    fun expiresAt(url: String): Instant? = runCatching {
        val query = URI(url).rawQuery ?: return null
        val params = query.split('&').mapNotNull { part ->
            val i = part.indexOf('=')
            if (i <= 0) null else part.substring(0, i) to part.substring(i + 1)
        }.toMap()
        val signedAt = params["X-Amz-Date"] ?: return null
        val seconds = params["X-Amz-Expires"]?.toLongOrNull() ?: return null
        LocalDateTime.parse(signedAt, amzDate).toInstant(ZoneOffset.UTC).plusSeconds(seconds)
    }.getOrNull()
}

/**
 * 외부 플레이어에 넘길 동영상 원본 주소를 정한다.
 * - 들고 있는 주소가 서명 URL 이고 [margin] 이상 남았으면 그대로 쓴다.
 * - 만료가 가깝거나 지났거나 만료 시각을 모르면 목록 API 를 다시 불러 같은 항목의 새 주소를 받는다.
 *   단건 조회 API 가 없어 여정·일차·동영상 조건으로 좁힌 목록을 쪽 단위로 찾는다.
 */
class VideoSource(
    private val fetchPage: suspend (item: MediaItem, cursor: String?) -> MediaItemPage,
    private val clock: () -> Instant = Instant::now,
    private val margin: Duration = Duration.ofSeconds(60),
) {
    suspend fun playableUrl(item: MediaItem): String? {
        val held = item.originalUrl?.takeIf { it.isNotBlank() }
        val expires = held?.let { SignedUrlExpiry.expiresAt(it) }
        if (held != null && expires != null && expires.isAfter(clock().plus(margin))) return held
        var cursor: String? = null
        repeat(MAX_PAGES) {
            val page = fetchPage(item, cursor)
            page.items.firstOrNull { it.id == item.id }?.let { fresh ->
                return fresh.originalUrl?.takeIf { it.isNotBlank() }
            }
            cursor = page.nextCursor ?: return null
        }
        return null
    }

    companion object {
        const val MAX_PAGES = 10
    }
}
