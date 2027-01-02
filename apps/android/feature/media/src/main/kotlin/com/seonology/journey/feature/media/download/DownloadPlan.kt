package com.seonology.journey.feature.media.download

import android.content.Context
import com.seonology.journey.api.model.MediaItem
import com.seonology.journey.api.model.MediaType
import com.seonology.journey.api.model.OriginalState
import com.seonology.journey.core.database.AlbumDao
import com.seonology.journey.core.database.MediaDao
import com.seonology.journey.core.database.MediaRow
import com.seonology.journey.core.database.TripDao
import com.seonology.journey.core.network.ApiJson
import com.seonology.journey.core.sync.SyncEngine
import com.seonology.journey.feature.media.R
import com.seonology.journey.feature.media.TimeOrder
import com.seonology.journey.feature.media.isVideo
import dagger.hilt.android.qualifiers.ApplicationContext
import kotlinx.coroutines.flow.first
import java.security.MessageDigest
import javax.inject.Inject

/** 무엇을 내려받을지. 여행과 앨범은 예약표를 빼고, 직접 고른 사진([Photos])은 모두 받는다. */
sealed interface DownloadTarget {
    /** 작업을 구분하는 이름. 같은 대상을 두 번 누르면 이미 실행 중인 작업을 보여 준다. */
    val key: String

    data class Trip(val id: String) : DownloadTarget {
        override val key get() = "trip-$id"
    }

    data class Album(val id: String) : DownloadTarget {
        override val key get() = "album-$id"
    }

    data class Photos(val ids: List<String>) : DownloadTarget {
        override val key
            get() = "photos-" + MessageDigest.getInstance("SHA-256").digest(ids.sorted().joinToString(",").toByteArray())
                .take(12).joinToString("") { "%02x".format(it) }
    }
}

/** 저장할 파일 하나. [folder]는 `/`로 끝난다. */
internal data class DownloadFile(val id: String, val folder: String, val name: String, val mimeType: String, val bytes: Long) {
    val isVideo get() = mimeType.startsWith("video/")
}

/** [pending]은 원본을 아직 올리는 중인 항목, [skipped]는 원본을 서버에 보관하지 않는 동영상의 수이다. 둘 다 받지 않는다. */
internal data class DownloadPlan(val files: List<DownloadFile>, val pending: Int, val skipped: Int) {
    val bytes: Long get() = files.sumOf { it.bytes }
}

/** 휴대폰에 저장된 목록으로 받을 파일을 정한다. 인터넷이 필요 없다. */
internal class DownloadPlanner @Inject constructor(
    @param:ApplicationContext private val context: Context,
    private val trips: TripDao,
    private val media: MediaDao,
    private val albums: AlbumDao,
    private val engine: SyncEngine,
) {
    suspend fun plan(target: DownloadTarget): DownloadPlan {
        val (wanted, unknown) = when (target) {
            is DownloadTarget.Trip -> tripItems(current(target.id)).filter { it.mediaType != MediaType.VOUCHER } to 0
            is DownloadTarget.Album ->
                albums.observeMedia(current(target.id)).first().mapNotNull(::decode).filter { it.mediaType != MediaType.VOUCHER } to 0

            is DownloadTarget.Photos -> {
                val ids = target.ids.distinct()
                val found = ids.chunked(CHUNK).flatMap { media.findAll(it) }.mapNotNull(::decode)
                found to ids.size - found.size // 올리는 중인 사진은 아직 서버에 없다
            }
        }
        val stored = wanted.filter { it.originalState == null || it.originalState == OriginalState.STORED }
        val places = stored.groupBy { it.tripId }.flatMap { (tripId, items) -> places(tripId, items) }.toMap()
        return DownloadPlan(
            files = stored.sortedWith(compareBy(TimeOrder::millis, MediaItem::id)).map { item ->
                val (folder, name) = places.getValue(item.id)
                DownloadFile(item.id, folder, name, item.mimeType, item.byteSize)
            },
            pending = unknown + wanted.count { it.originalState == OriginalState.PENDING },
            skipped = wanted.count { it.originalState == OriginalState.SKIPPED },
        )
    }

    /** 사진 번호마다 폴더와 이름. 여행에 넣지 않은 사진은 따로 모은다. */
    private suspend fun places(tripId: String?, items: List<MediaItem>): List<Pair<String, Pair<String, String>>> {
        val folder = DownloadNames.folder(tripId?.let { trips.find(it)?.title }, context.getString(R.string.download_no_trip))
        val names = DownloadNames.assign(if (tripId == null) items else (tripItems(tripId) + items).distinctBy { it.id })
        return items.map { it.id to (folder to names.getValue(it.id)) }
    }

    private suspend fun tripItems(id: String) = media.observe(id).first().mapNotNull(::decode)
    private suspend fun current(id: String) = engine.idAliases.first()[id] ?: id

    private companion object {
        const val CHUNK = 500

        fun decode(row: MediaRow): MediaItem? = runCatching { ApiJson.decodeFromString(MediaItem.serializer(), row.payload) }.getOrNull()
    }
}
