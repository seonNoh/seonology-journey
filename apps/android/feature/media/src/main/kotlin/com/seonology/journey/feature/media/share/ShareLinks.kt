package com.seonology.journey.feature.media.share

import com.seonology.journey.api.model.ShareLink
import com.seonology.journey.api.model.ShareLinkCreateRequest
import com.seonology.journey.core.database.OutboxDao
import com.seonology.journey.core.model.Uuid7
import com.seonology.journey.core.network.ApiFailure
import com.seonology.journey.core.network.MediaApi
import com.seonology.journey.core.network.pages
import com.seonology.journey.core.sync.SyncEngine
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.toList
import retrofit2.HttpException
import java.time.Instant
import java.time.OffsetDateTime
import javax.inject.Inject

/** 무엇을 공유할지. [title]은 링크 제목의 처음 값이다. */
sealed interface ShareTarget {
    val id: String
    val title: String

    data class Trip(override val id: String, override val title: String) : ShareTarget
    data class Album(override val id: String, override val title: String) : ShareTarget
}

/** 기본은 14일이고 일정과 원본은 공개하지 않는다. */
internal data class ShareOptions(val title: String, val days: Int = DEFAULT_DAYS, val includePlan: Boolean = false, val allowOriginal: Boolean = false) {
    companion object {
        const val DEFAULT_DAYS = 14
        const val MAX_DAYS = 90
        const val MAX_TITLE = 200
        val DAYS = listOf(1, 7, DEFAULT_DAYS, 30, MAX_DAYS)
    }
}

/**
 * 방금 만든 링크의 주소. 주소를 아는 사람은 누구나 볼 수 있고 서버도 다시 알려 주지 않는다.
 * 메모리에만 두고 복사하거나 공유할 때만 꺼낸다. 로그와 오류 보고에 섞여도 주소가 남지 않는다.
 */
internal class ShareUrl(private val value: String) {
    fun reveal(): String = value
    override fun toString() = "ShareUrl"
}

/** [url]이 null이면 서버가 주소를 돌려주지 않은 것이다. 다시 받을 수 없으므로 중지하고 새로 만들어야 한다. */
internal class CreatedLink(val link: ShareLink, val url: ShareUrl?)

internal enum class ShareFailure { OFFLINE, UNSENT, GONE, SERVER }

internal class ShareException(val reason: ShareFailure) : Exception(reason.name)

/** 공유 링크의 목록, 만들기, 중지. 인터넷이 있어야 하며 휴대폰에 저장하지 않는다. */
internal class ShareLinks @Inject constructor(private val api: MediaApi, private val engine: SyncEngine, private val outbox: OutboxDao) {
    /** 두 사람이 만든 링크. 최근에 만든 것부터 */
    suspend fun list(): List<ShareLink> = request {
        pages({ it.nextCursor }) { cursor: String? -> api.listShares(cursor) }.toList().flatMap { it.items }.map { it.copy(url = null) }
    }

    suspend fun create(target: ShareTarget, options: ShareOptions): CreatedLink = request {
        val id = current(target.id)
        if (id in outbox.unsentCreates()) throw ShareException(ShareFailure.UNSENT) // 서버가 아직 모르는 여행이나 앨범
        val trip = target is ShareTarget.Trip
        // 답을 받지 못한 요청과 같은 번호를 다시 쓰면 주소 없는 응답이 오므로 누를 때마다 새 번호를 쓴다.
        val made = api.createShare(
            ShareLinkCreateRequest(
                id = Uuid7.next(), kind = if (trip) ShareLinkCreateRequest.Kind.TRIP else ShareLinkCreateRequest.Kind.ALBUM, title = options.title.trim(),
                tripId = id.takeIf { trip }, albumId = id.takeIf { !trip }, includePlan = options.includePlan.takeIf { trip },
                allowOriginal = options.allowOriginal, expiresInDays = options.days.coerceIn(1, ShareOptions.MAX_DAYS),
            ),
        )
        CreatedLink(made.copy(url = null), made.url?.takeIf { it.isNotBlank() }?.let(::ShareUrl))
    }

    /** 이미 중지했거나 없어진 링크이면 성공으로 본다. */
    suspend fun revoke(id: String) = request {
        val response = api.revokeShare(id)
        if (!response.isSuccessful && response.code() != 404) throw HttpException(response)
    }

    suspend fun current(id: String): String = engine.idAliases.first()[id] ?: id

    private suspend fun <T> request(block: suspend () -> T): T = try {
        block()
    } catch (e: CancellationException) {
        throw e
    } catch (e: ShareException) {
        throw e
    } catch (e: Exception) {
        // 원래 오류는 넘기지 않는다. 응답의 일부가 오류 문구에 들어 있을 수 있다.
        throw ShareException(
            when (val failure = ApiFailure.from(e)) {
                ApiFailure.Offline -> ShareFailure.OFFLINE
                is ApiFailure.Http if failure.code == 400 || failure.code == 404 -> ShareFailure.GONE
                else -> ShareFailure.SERVER
            },
        )
    }
}

internal enum class LinkStatus { ACTIVE, EXPIRED, REVOKED }

internal fun ShareLink.status(now: Instant): LinkStatus = when {
    revokedAt != null -> LinkStatus.REVOKED
    runCatching { OffsetDateTime.parse(expiresAt).toInstant() }.getOrNull()?.isAfter(now) == false -> LinkStatus.EXPIRED
    else -> LinkStatus.ACTIVE
}

internal fun ShareLink.belongsTo(target: ShareTarget, id: String) = when (target) {
    is ShareTarget.Trip -> kind == ShareLink.Kind.TRIP && tripId == id
    is ShareTarget.Album -> kind == ShareLink.Kind.ALBUM && albumId == id
}
