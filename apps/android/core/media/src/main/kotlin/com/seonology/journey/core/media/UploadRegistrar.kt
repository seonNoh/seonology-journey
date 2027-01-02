package com.seonology.journey.core.media

import android.content.Context
import android.net.Uri
import com.seonology.journey.core.database.ScanItemDao
import com.seonology.journey.core.database.ScanItemRow
import com.seonology.journey.core.database.SyncDao
import com.seonology.journey.core.database.Transactor
import com.seonology.journey.core.database.UploadDao
import com.seonology.journey.core.database.UploadItem
import com.seonology.journey.core.media.auto.MediaFacts
import com.seonology.journey.core.media.auto.MediaInspector
import com.seonology.journey.core.media.auto.MediaPreparer
import com.seonology.journey.core.media.auto.PhotoTraits
import dagger.hilt.android.qualifiers.ApplicationContext
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.withContext
import java.security.MessageDigest
import java.time.Instant
import java.util.Optional
import javax.inject.Inject

/** 원본 파일을 읽어 대기열 항목으로 만들고 저장한다. 촬영, 공유, 자동 올리기가 함께 쓴다. */
class UploadRegistrar @Inject constructor(
    @param:ApplicationContext private val context: Context,
    private val transactor: Transactor,
    private val dao: UploadDao,
    private val sync: SyncDao,
    private val scans: ScanItemDao,
    private val inspector: MediaInspector,
    private val settings: UploadSettings,
    private val preparer: Optional<MediaPreparer>,
) {
    internal class Prepared(val item: UploadItem, val takenAt: Instant, val location: GeoPoint?) {
        /** 자동 올리기가 같은 파일을 다시 넣지 않고, 위치가 없는 사진과 비교할 수 있게 남기는 기록 */
        fun scanned(uri: String = item.uri) =
            ScanItemRow(uri, takenAt.toEpochMilli(), item.body().mimeType, item.byteSize, location?.lat, location?.lng, item.tripId, ScanItemRow.UPLOAD)
    }

    /**
     * 파일을 끝까지 읽어 SHA-256을 구한다. 올릴 수 없는 파일이면 [UploadRejectedException]을 던진다.
     * [takenAt]은 파일에서 촬영 시각을 읽지 못했을 때 쓴다. 이미 읽은 촬영 정보가 있으면 [known]으로 넘긴다.
     */
    internal suspend fun prepare(
        uri: Uri, mimeType: String, tripId: String, takenAt: Instant?, createdAt: Long, name: String? = null, known: MediaFacts? = null,
    ): Prepared = withContext(Dispatchers.IO) {
        if (UploadLimits.problem(mimeType, 1) != null) throw UploadRejectedException("unsupported_type")
        val digest = MessageDigest.getInstance("SHA-256")
        var size = 0L
        context.openOriginal(uri).use { input ->
            val buffer = ByteArray(64 * 1024)
            while (true) {
                currentCoroutineContext().ensureActive()
                val read = input.read(buffer)
                if (read < 0) break
                digest.update(buffer, 0, read)
                size += read
            }
        }
        UploadLimits.problem(mimeType, size)?.let { throw UploadRejectedException(it) }
        val read = known ?: inspector.read(uri, mimeType)
        val facts = read.copy(takenAt = read.takenAt ?: takenAt)
        val traits = if (mimeType.startsWith("image/") && preparer.isPresent) preparer.get().traits(uri, mimeType) else PhotoTraits()
        val sha256 = digest.digest().joinToString("") { "%02x".format(it) }
        val new = NewOriginal(uri, mimeType, size, sha256, tripId, createdAt, name, facts, traits.faceScore, traits.isMotionPhoto)
        Prepared(uploadItem(new, settings.state.value), facts.takenAt ?: Instant.ofEpochMilli(createdAt), facts.location)
    }

    /** 대기열과 판정 기록을 한 트랜잭션에 저장한다. 이미 넣은 파일은 건너뛴다. 전송을 시작하는 일은 부른 쪽이 한다. */
    internal suspend fun save(prepared: List<Prepared>, scanned: List<ScanItemRow> = emptyList()): List<UploadItem> {
        var saved = emptyList<UploadItem>()
        transactor.run {
            val known = dao.knownUris(prepared.map { it.item.uri }).toSet()
            // 화면이 임시 ID를 들고 있는 사이에 여행이 전송됐으면 서버의 ID로 바꾼다.
            val trips = (prepared.mapNotNull { it.item.tripId } + scanned.mapNotNull { it.tripId }).toSet()
            val aliases = sync.aliases(trips).associate { it.temporary to it.id }
            saved = prepared.map { it.item }.filter { it.uri !in known }.map { item ->
                val id = aliases[item.tripId] ?: return@map item
                item.copy(tripId = id, request = item.body().copy(tripId = id).json())
            }
            dao.saveAll(saved)
            scans.save(scanned.map { it.copy(tripId = aliases[it.tripId] ?: it.tripId) })
        }
        if (preparer.isPresent) saved.forEach { preparer.get().registered(it) }
        return saved
    }
}
