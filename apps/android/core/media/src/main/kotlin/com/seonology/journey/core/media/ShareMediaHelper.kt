package com.seonology.journey.core.media

import android.content.Context
import android.content.Intent
import android.net.Uri
import androidx.core.content.IntentCompat
import com.seonology.journey.core.database.TripDao
import com.seonology.journey.core.model.ActiveTrip
import kotlinx.coroutines.flow.first
import java.time.LocalDate
import javax.inject.Inject

sealed interface ShareResult {
    /** 넣을 여행이 없다 */
    data object NoTrip : ShareResult

    /** 받은 파일이 없다 */
    data object Empty : ShareResult

    /** 대기열에 넣은 수와 넣지 못한 수 */
    data class Added(val added: Int, val failed: Int) : ShareResult

    fun message(context: Context): String = when (this) {
        NoTrip -> context.getString(R.string.share_no_trip)
        Empty -> context.getString(R.string.share_empty)
        is Added -> when {
            added == 0 -> context.getString(R.string.share_unreadable)
            failed == 0 -> context.getString(R.string.share_added, added)
            else -> context.getString(R.string.share_added_partly, added, failed)
        }
    }
}

/** 다른 앱의 「공유」나 사진 선택기로 받은 사진과 동영상을 대기열에 넣는다. */
class ShareMediaHelper @Inject constructor(private val queue: UploadQueue, private val trips: TripDao) {
    /** `ACTION_SEND`와 `ACTION_SEND_MULTIPLE`에 든 파일 */
    fun uris(intent: Intent?): List<Uri> = when (intent?.action) {
        Intent.ACTION_SEND -> listOfNotNull(IntentCompat.getParcelableExtra(intent, Intent.EXTRA_STREAM, Uri::class.java))
        Intent.ACTION_SEND_MULTIPLE -> IntentCompat.getParcelableArrayListExtra(intent, Intent.EXTRA_STREAM, Uri::class.java).orEmpty()
        else -> emptyList()
    }.distinct()

    /**
     * [tripId]가 없으면 진행 중이거나 가장 가까운 여행에 넣는다.
     * 파일을 읽을 권한은 공유받은 화면이 살아 있는 동안만 유지되므로, 이 함수가 끝난 뒤에 화면을 닫는다.
     */
    suspend fun receive(uris: List<Uri>, tripId: String? = null): ShareResult {
        if (uris.isEmpty()) return ShareResult.Empty
        val target = tripId ?: ActiveTrip.select(trips.observeAll().first(), LocalDate.now())?.id ?: return ShareResult.NoTrip
        val added = uris.count { queue.enqueueShared(target, it) }
        return ShareResult.Added(added, uris.size - added)
    }
}
