package com.seonology.journey.feature.media.cleanup

import androidx.room3.Room
import androidx.sqlite.driver.AndroidSQLiteDriver
import com.seonology.journey.api.model.AlbumPage
import com.seonology.journey.api.model.BatchResult
import com.seonology.journey.api.model.CleanupGroup
import com.seonology.journey.api.model.CleanupPage
import com.seonology.journey.api.model.DownloadCreateRequest
import com.seonology.journey.api.model.DownloadResult
import com.seonology.journey.api.model.MediaBatchRequest
import com.seonology.journey.api.model.MediaClusterPage
import com.seonology.journey.api.model.MediaDatePage
import com.seonology.journey.api.model.MediaDetail
import com.seonology.journey.api.model.MediaItem
import com.seonology.journey.api.model.MediaUploadCreateRequest
import com.seonology.journey.api.model.OriginalState
import com.seonology.journey.api.model.ProcessingStatus
import com.seonology.journey.api.model.ShareLink
import com.seonology.journey.api.model.ShareLinkCreateRequest
import com.seonology.journey.api.model.ShareLinkPage
import com.seonology.journey.api.model.TrackPage
import com.seonology.journey.api.model.UploadRole
import com.seonology.journey.core.database.JourneyDatabase
import com.seonology.journey.core.database.MediaRow
import com.seonology.journey.core.database.UploadItem
import com.seonology.journey.core.media.UploadSummary
import com.seonology.journey.core.network.ApiJson
import com.seonology.journey.core.network.MediaApi
import com.seonology.journey.core.sync.SyncApi
import com.seonology.journey.core.sync.SyncEngine
import com.seonology.journey.feature.media.photo
import com.seonology.journey.feature.media.uploads.UploadControl
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.serialization.json.JsonObject
import org.robolectric.RuntimeEnvironment
import retrofit2.Response
import java.io.IOException
import java.lang.reflect.Proxy

/* 지도, 정리할 사진, 올리는 중 화면의 시험에 쓰는 자료. 좌표와 이름은 모두 지어낸 값이다. */

internal fun memoryDatabase(): JourneyDatabase =
    Room.inMemoryDatabaseBuilder<JourneyDatabase>(RuntimeEnvironment.getApplication()).setDriver(AndroidSQLiteDriver()).build()

/** 번호만 바꿔 읽는 데 쓴다. 서버에는 요청하지 않는다. */
internal fun engine(db: JourneyDatabase): SyncEngine {
    val api = Proxy.newProxyInstance(SyncApi::class.java.classLoader, arrayOf(SyncApi::class.java)) { _, _, _ -> throw UnsupportedOperationException() } as SyncApi
    return SyncEngine({ it() }, db.outbox(), db.sync(), api, emptySet())
}

internal fun MediaItem.row(lat: Double? = null, lng: Double? = null, at: Long = 0) = MediaRow(
    id, tripId, dayId, cardId, mediaType.value, at, isFavorite, burstGroupId, isGroupPrimary, null,
    ApiJson.encodeToString(MediaItem.serializer(), this), lat = lat, lng = lng,
)

internal fun group(kind: CleanupGroup.Kind, items: List<MediaItem>, keep: List<String> = emptyList()) =
    CleanupGroup(kind, items.map { it.id }, keep, items.filter { it.id !in keep }.sumOf { it.byteSize }, items)

internal fun detail(
    id: String, sha: String = "0", processing: ProcessingStatus = ProcessingStatus.READY, original: OriginalState = OriginalState.STORED,
    backedUpAt: String? = "2027-01-11T00:00:00Z",
) = MediaDetail(
    media = photo(id).copy(sha256Hex = sha), variants = emptyList(), originalState = original, isMotionPhoto = false, processingStatus = processing,
    transactionIds = emptyList(), burst = emptyList(), backedUpAt = backedUpAt,
)

internal fun upload(
    id: String, mediaId: String = id, role: UploadRole = UploadRole.ORIGINAL, uri: String = "content://media/external_primary/images/media/1", sha: String = "0",
    size: Long = 100, state: String = UploadItem.DONE, mime: String = "image/jpeg", name: String? = null, wifi: Boolean = false, charging: Boolean = false,
) = UploadItem(
    id = id, mediaId = mediaId, role = role.value, uri = uri, byteSize = size, needsWifi = wifi, needsCharging = charging, state = state, createdAt = 1,
    request = ApiJson.encodeToString(MediaUploadCreateRequest.serializer(), MediaUploadCreateRequest(id, mediaId, role, mime, size, sha, originalName = name)),
)

/** 시험하는 요청만 바꿔 쓴다. 나머지는 인터넷이 없는 것처럼 실패한다. */
internal class FakeMediaApi : MediaApi {
    val boxes = mutableListOf<String>()
    val batches = mutableListOf<MediaBatchRequest>()
    val keys = mutableListOf<String>()
    val asked = mutableListOf<String>()
    var onMap: (String) -> MediaClusterPage = { throw IOException() }
    var onMedia: (String) -> MediaDetail = { throw IOException() }
    var onCleanup: (String?) -> CleanupPage = { throw IOException() }
    var onBatch: (MediaBatchRequest) -> BatchResult = { BatchResult(it.items.map { item -> item.id }, emptyList(), emptyList()) }

    override suspend fun mediaMap(bbox: String, zoom: Int, trip: String?, from: String?, to: String?): MediaClusterPage {
        boxes += bbox
        return onMap(bbox)
    }

    override suspend fun batchMedia(body: MediaBatchRequest, key: String): BatchResult {
        batches += body
        keys += key
        return onBatch(body)
    }

    override suspend fun media(id: String): MediaDetail {
        synchronized(asked) { asked += id }
        return onMedia(id)
    }

    override suspend fun listCleanup(trip: String?, cursor: String?, limit: Int): CleanupPage = onCleanup(cursor)

    override suspend fun mediaDates(
        tripId: String?, dayId: String?, cardId: String?, mediaType: String?, scene: String?, collapseBursts: Boolean?, favorite: Boolean?,
        albumId: String?, visitId: String?, from: String?, to: String?, deleted: Boolean?,
    ): MediaDatePage = throw IOException()
    override suspend fun listAlbums(trip: String?, cursor: String?, limit: Int): AlbumPage = throw IOException()
    override suspend fun listShares(cursor: String?, limit: Int): ShareLinkPage = throw IOException()
    override suspend fun createShare(body: ShareLinkCreateRequest, key: String): ShareLink = throw IOException()
    override suspend fun revokeShare(id: String, key: String): Response<Unit> = throw IOException()
    override suspend fun uploadTracks(tripId: String, body: JsonObject, key: String): Response<Unit> = throw IOException()
    override suspend fun listTracks(tripId: String, cursor: String?, limit: Int): TrackPage = throw IOException()
    override suspend fun createDownload(body: DownloadCreateRequest): DownloadResult = throw IOException()
}

internal class FakeControl : UploadControl {
    val calls = mutableListOf<String>()
    var onUpload: suspend (List<String>, String) -> Int = { _, _ -> 0 }
    override val summary = MutableStateFlow(UploadSummary())
    override suspend fun retry(ids: List<String>) { calls += "retry $ids" }
    override suspend fun setPaused(ids: List<String>, paused: Boolean) { calls += "paused=$paused $ids" }
    override suspend fun allowMetered(ids: List<String>, allow: Boolean) { calls += "metered=$allow $ids" }
    override suspend fun sendNow(metered: Boolean) { calls += "now=$metered" }
    override suspend fun cancel(mediaId: String) { calls += "cancel $mediaId" }
    override suspend fun uploadPending(uris: List<String>, tripId: String): Int {
        calls += "upload $tripId ${uris.sorted()}"
        return onUpload(uris, tripId)
    }
}
