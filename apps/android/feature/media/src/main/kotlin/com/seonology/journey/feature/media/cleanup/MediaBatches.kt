package com.seonology.journey.feature.media.cleanup

import com.seonology.journey.api.model.MediaBatchRequest
import com.seonology.journey.api.model.MediaItem
import com.seonology.journey.api.model.VersionedId
import com.seonology.journey.core.database.MediaDao
import com.seonology.journey.core.network.MediaApi
import com.seonology.journey.core.sync.SyncTrigger
import kotlinx.coroutines.CancellationException
import javax.inject.Inject

/**
 * 여러 사진을 휴지통으로 옮긴 결과. [changed]는 그사이 다른 기기에서 고친 사진, [kept]는 즐겨찾기나 고른 대표라서 보내지 않은 사진,
 * [unsent]는 인터넷이 끊겨 보내지 못한 사진의 수이다.
 */
internal data class BatchOutcome(val done: Set<String> = emptySet(), val changed: Int = 0, val kept: Int = 0, val unsent: Int = 0)

internal class MediaBatches @Inject constructor(private val api: MediaApi, private val media: MediaDao, private val sync: SyncTrigger) {
    /** 이미 휴지통에 있는 사진은 옮긴 것으로 본다. 일부를 보낸 뒤 끊기면 나머지는 [BatchOutcome.unsent]로 센다. */
    suspend fun trash(items: List<MediaItem>): BatchOutcome {
        val all = items.distinctBy { it.id }
        // 목록을 받은 뒤 이 휴대폰에서 즐겨찾기한 사진도 남긴다.
        val favorites = all.map { it.id }.chunked(LIMIT).flatMap { media.findAll(it) }.filter { it.isFavorite }.mapTo(HashSet()) { it.id }
        val targets = all.filter { !it.isProtected && it.id !in favorites }
        val done = linkedSetOf<String>()
        var changed = 0
        try {
            for (part in targets.chunked(LIMIT)) {
                val result = api.batchMedia(MediaBatchRequest(MediaBatchRequest.Action.TRASH, part.map { VersionedId(it.id, it.version) }))
                done += result.succeeded
                done += result.missing
                changed += result.conflicts.size
            }
        } catch (e: CancellationException) {
            throw e
        } catch (_: Exception) {
            // 보내지 못한 수는 아래에서 센다
        } finally {
            if (done.isNotEmpty()) sync.request()
        }
        return BatchOutcome(done, changed, kept = all.size - targets.size, unsent = targets.size - done.size - changed)
    }

    companion object {
        /** 서버가 한 번에 받는 사진의 수 */
        const val LIMIT = 500
    }
}
