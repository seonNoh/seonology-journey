package com.seonology.journey.core.media

import android.content.Context
import android.net.Uri
import android.provider.OpenableColumns
import android.util.Log
import androidx.core.net.toUri
import androidx.paging.PagingSource
import com.seonology.journey.api.model.MediaUploadCreateRequest
import com.seonology.journey.api.model.UploadRole
import com.seonology.journey.core.database.MediaDao
import com.seonology.journey.core.database.ScanItemDao
import com.seonology.journey.core.database.ScanItemRow
import com.seonology.journey.core.database.SyncDao
import com.seonology.journey.core.database.UploadDao
import com.seonology.journey.core.database.UploadItem
import com.seonology.journey.core.database.UploadLane
import com.seonology.journey.core.media.auto.CaptureStore
import com.seonology.journey.core.media.auto.MediaPreparer
import com.seonology.journey.core.model.Uuid7
import com.seonology.journey.core.network.MEDIA_UPLOAD_TYPES
import dagger.hilt.android.qualifiers.ApplicationContext
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancelChildren
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.drop
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import retrofit2.HttpException
import java.io.File
import java.io.FileNotFoundException
import java.io.IOException
import java.time.Instant
import java.util.Optional
import javax.inject.Inject
import javax.inject.Singleton

/** 아직 올리지 못한 파일의 수 */
data class UploadSummary(val waiting: Int = 0, val failed: Int = 0)

/** 원본으로 만든 파일. [file]은 [UploadQueue.newDerivedFile]로 만든 것이어야 올린 뒤에 지워진다. */
class DerivedFile(val role: UploadRole, val file: File, val mimeType: String, val width: Int? = null, val height: Int? = null)

/** 사람이 취소한 업로드를 서버에서도 지운다. */
fun interface UploadCanceller {
    suspend fun cancel(uploadId: String)
}

/** 촬영하거나 공유받은 파일을 대기열에 넣고 전송을 시작한다. 전송 화면의 멈춤, 재시도, 취소도 맡는다. */
@Singleton
class UploadQueue @Inject constructor(
    @param:ApplicationContext private val context: Context,
    private val dao: UploadDao,
    private val scans: ScanItemDao,
    private val sync: SyncDao,
    private val media: MediaDao,
    private val runner: UploadRunner,
    private val starter: UploadStarter,
    private val registrar: UploadRegistrar,
    private val settings: UploadSettings,
    private val captures: CaptureStore,
    private val canceller: UploadCanceller,
    private val preparer: Optional<MediaPreparer>,
) {
    private val files = UploadFiles(context)

    /** 촬영 화면을 바로 닫아도 등록을 마친다. */
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)

    val summary: Flow<UploadSummary> = dao.observeActive().map { all ->
        val failed = all.count { it.state == UploadItem.FAILED }
        UploadSummary(waiting = all.size - failed, failed = failed)
    }.distinctUntilChanged()

    /** 앱 카메라가 저장할 새 파일. 등록하면서 갤러리로 옮긴다. */
    fun newCaptureFile(): File = files.create("jpg")

    /** 방금 찍은 사진을 넣는다. */
    fun addCaptured(tripId: String, file: File, mimeType: String = "image/jpeg") {
        scope.launch {
            try {
                enqueueCaptured(tripId, file, mimeType)
            } catch (e: IOException) {
                Log.w("UploadQueue", "촬영 파일을 등록하지 못함", e)
            } catch (e: UploadRejectedException) {
                Log.w("UploadQueue", "촬영 파일을 올릴 수 없음: ${e.reason}")
            }
        }
    }

    /** `Pictures/Journey`에 저장하고 그 파일을 올린다. 갤러리에 저장하지 못하면 이 앱의 사본을 올린다. */
    internal suspend fun enqueueCaptured(tripId: String, file: File, mimeType: String) = withContext(Dispatchers.IO) {
        val takenAt = Instant.ofEpochMilli(file.lastModified())
        val saved = captures.save(file, mimeType, MEDIA_UPLOAD_TYPES[mimeType] ?: "jpg", takenAt) ?: return@withContext enqueueFile(tripId, file, mimeType)
        val prepared = registrar.prepare(saved, mimeType, tripId, takenAt, System.currentTimeMillis())
        // 판정 기록에도 남겨, 새 사진 찾기가 같은 파일을 다시 넣지 않게 한다.
        registrar.save(listOf(prepared), listOf(prepared.scanned()))
        file.delete()
        starter.start()
    }

    /** 이 앱의 폴더에 있는 파일을 넣는다. 올릴 수 없는 파일이면 [UploadRejectedException]을 던진다. */
    suspend fun enqueueFile(tripId: String, file: File, mimeType: String, name: String? = null) = withContext(Dispatchers.IO) {
        registrar.save(listOf(registrar.prepare(file.toUri(), mimeType, tripId, null, System.currentTimeMillis(), name)))
        starter.start()
    }

    /** 다른 앱의 파일을 이 앱의 폴더로 복사해 넣는다. 읽을 수 없거나 서버가 받지 않는 파일이면 false이다. */
    suspend fun enqueueShared(tripId: String, uri: Uri): Boolean = withContext(Dispatchers.IO) {
        val type = context.contentResolver.getType(uri)?.lowercase()?.let { if (it == "image/jpg") "image/jpeg" else it }
        val extension = MEDIA_UPLOAD_TYPES[type] ?: return@withContext false
        val target = files.create(extension)
        val added = try {
            val input = context.contentResolver.openInputStream(uri) ?: throw FileNotFoundException()
            input.use { from -> target.outputStream().use { from.copyTo(it) } }
            enqueueFile(tripId, target, type!!, name(uri))
            true
        } catch (_: IOException) {
            false
        } catch (_: SecurityException) {
            false
        } catch (_: UploadRejectedException) {
            false
        }
        if (!added) target.delete()
        added
    }

    private fun name(uri: Uri): String? = try {
        context.contentResolver.query(uri, arrayOf(OpenableColumns.DISPLAY_NAME), null, null, null)?.use { if (it.moveToFirst()) it.getString(0) else null }
    } catch (_: RuntimeException) {
        null
    }

    /** 변환한 결과를 저장할 새 파일 */
    fun newDerivedFile(extension: String): File = files.create(extension)

    /**
     * 원본으로 만든 포스터, 재생본, 미리보기, 모션 포토의 동영상을 넣는다. 위치를 지운 파일만 넘긴다.
     * 그사이 사람이 원본을 취소했으면 파일을 지우고 false를 돌려준다. 이미 있는 종류는 넣지 않는다.
     */
    suspend fun addDerived(original: UploadItem, made: List<DerivedFile>): Boolean {
        val current = dao.find(original.id) // 기다리는 사이에 서버가 번호를 바꿨을 수 있다
        if (current == null) {
            made.forEach { it.file.delete() }
            return false
        }
        addDerived(current.mediaId, current.tripId, made, current.allowMetered)
        return true
    }

    /** 이 휴대폰의 대기열에 원본이 없는, 이미 서버에 있는 동영상에 붙일 파일을 넣는다. */
    suspend fun addDerived(mediaId: String, tripId: String?, made: List<DerivedFile>, allowMetered: Boolean = false) = withContext(Dispatchers.IO) {
        val known = dao.ofMedia(mediaId).map { it.role }.toSet()
        val (existing, new) = made.partition { it.role.value in known }
        existing.forEach { it.file.delete() }
        val now = System.currentTimeMillis()
        dao.saveAll(
            new.map { derived ->
                val id = Uuid7.next()
                val size = derived.file.length()
                val body = MediaUploadCreateRequest(
                    id, mediaId, derived.role, derived.mimeType, size, sha256Hex(derived.file), tripId = tripId, widthPx = derived.width, heightPx = derived.height,
                )
                UploadItem(
                    id = id, mediaId = mediaId, role = derived.role.value, uri = derived.file.toUri().toString(), request = body.json(), byteSize = size,
                    needsWifi = true, needsCharging = false, createdAt = now, tripId = tripId, allowMetered = allowMetered,
                    priority = when (derived.role) {
                        UploadRole.PLAYBACK -> UploadItem.PRIORITY_PLAYBACK
                        UploadRole.PREVIEW, UploadRole.MOTION -> UploadItem.PRIORITY_PREVIEW
                        else -> UploadItem.PRIORITY_NORMAL
                    },
                )
            },
        )
        starter.start()
    }

    /** 원본으로 만들 파일을 모두 만들었거나 만들 수 없을 때 반드시 부른다. 공유받은 사본은 이때와 원본을 보낸 때 가운데 나중에 지운다. */
    suspend fun releaseOriginal(originalId: String) = withContext(Dispatchers.IO) {
        val item = dao.find(originalId) ?: return@withContext
        if (item.state == UploadItem.DONE) {
            files.discard(item.uri.toUri())
        } else {
            files.dir.mkdirs()
            files.released(originalId).createNewFile()
        }
        Unit
    }

    /** 멈춘 파일을 다시 보낸다. 기다리던 파일도 함께 보낸다. */
    suspend fun retryFailed() {
        dao.retryFailed()
        dao.wake()
        starter.start()
    }

    suspend fun retry(ids: Collection<String>) {
        ids.forEach { dao.retry(it) }
        starter.start()
    }

    /** 「이번만 허용」. 고른 파일만 모바일 데이터로도 보낸다. */
    suspend fun allowMetered(ids: Collection<String>, allow: Boolean = true) {
        ids.chunked(QUERY_SIZE).forEach { dao.setAllowMetered(it, allow) }
        starter.start()
    }

    /** 보내는 중인 파일도 바로 멈춘다. 다시 켜면 남은 조각부터 보낸다. */
    suspend fun setPaused(ids: Collection<String>, paused: Boolean) {
        ids.forEach { dao.setPaused(it, paused) }
        if (paused) runner.stop(ids) else starter.start()
    }

    /**
     * 「지금 올리기」. 충전과 다시 보낼 시각을 기다리지 않는다. 앱이 화면에 보일 때 부른다.
     * [metered]가 false이면 와이파이에서만 보내고, 도중에 끊기면 모바일 데이터로 넘어가지 않고 기다린다.
     * true이면 모바일 데이터로도 보낸다. 와이파이를 기다리는 파일은 사람이 확인한 뒤 [allowMetered]를 먼저 부른다. 동영상 원본은 보내지 않는다.
     */
    suspend fun sendNow(metered: Boolean) {
        val bytes = dao.observeActive().first()
            .filter { it.state == UploadItem.QUEUED && !it.paused && (!metered || !it.needsCharging && (!it.needsWifi || it.allowMetered)) }
            .sumOf { it.byteSize - it.sentBytes }
        if (bytes > 0) UploadNow.start(context, bytes, metered)
    }

    /** 사진에 딸린 모든 파일의 전송을 취소한다. 갤러리의 원본은 그대로 두고, 자동 올리기가 다시 넣지 않게 한다. */
    suspend fun cancel(mediaIds: Collection<String>) = withContext(Dispatchers.IO) {
        val items = mediaIds.flatMap { dao.ofMedia(it) }.filter { it.state != UploadItem.DONE }
        items.forEach { dao.setPaused(it.id, true) }
        runner.stop(items.map { it.id })
        items.forEach { item ->
            dao.delete(item.id)
            files.poster(item.id).delete()
            files.released(item.id).delete()
            files.discard(item.uri.toUri())
        }
        items.map { it.uri }.chunked(QUERY_SIZE).forEach { scans.setState(it, ScanItemRow.SKIP) }
        for (item in items) {
            try {
                canceller.cancel(item.id)
            } catch (_: IOException) {
                break // 서버는 3일 뒤에 스스로 지운다
            } catch (_: HttpException) {
                continue
            }
        }
    }

    /** 보관하지 않기로 했던 동영상의 원본을 올린다. 즐겨찾기했거나 재생본을 만들지 못했을 때 쓴다. */
    suspend fun sendOriginals(mediaIds: Collection<String>) {
        val skipped = mediaIds.flatMap { dao.ofMedia(it) }.filter { it.isOriginal && it.body().originalSkipped == true }
        skipped.forEach {
            dao.save(
                it.copy(
                    request = it.body().copy(originalSkipped = null).json(), state = UploadItem.QUEUED, sentBytes = 0, attempts = 0, nextAttemptAt = 0,
                    lastError = null, needsWifi = true, needsCharging = true, priority = UploadItem.PRIORITY_VIDEO_ORIGINAL,
                ),
            )
        }
        if (skipped.isNotEmpty()) starter.start()
    }

    /** 앱을 시작하거나 다시 로그인했을 때 남은 파일을 이어서 보낸다. 변환하지 못한 동영상도 다시 맡긴다. */
    suspend fun resume() {
        if (settings.state.value.auto) MediaScanWorker.start(context)
        if (preparer.isPresent) {
            dao.observeActive().first().filter { it.isOriginal && it.body().mimeType.startsWith("video/") }
                .filterNot { files.released(it.id).exists() }
                .forEach { preparer.get().registered(it) }
        }
        dao.wake()
        starter.start()
    }

    /**
     * 앱이 켜져 있는 동안 대기열을 지켜본다. 화면이나 변환 작업이 대기열을 직접 바꿔도 조건에 맞는 작업을 등록하고,
     * 임시 번호의 여행이 서버에 저장되면 기다리던 사진을 보낸다. 로그아웃해도 계속 둔다.
     */
    suspend fun watch(): Unit = coroutineScope {
        launch {
            dao.observeActive().map { all ->
                all.filter { it.state == UploadItem.QUEUED && !it.paused }.map { it.id to UploadLane(it.needsWifi && !it.allowMetered, it.needsCharging) }.toSet()
            }.distinctUntilChanged().collect { if (it.isNotEmpty()) starter.start() }
        }
        launch { sync.observeAliases().map { it.size }.distinctUntilChanged().drop(1).collect { starter.start() } }
        launch { media.observeDates(mediaType = VIDEO, favorite = true).distinctUntilChanged().collect { sendFavorites() } }
    }

    internal suspend fun sendFavorites() {
        if (settings.state.value.originals != OriginalPolicy.FAVORITES) return
        var key: Int? = null
        do {
            val page = media.page(mediaType = VIDEO, favorite = true).load(PagingSource.LoadParams.Refresh(key, QUERY_SIZE, false)) as? PagingSource.LoadResult.Page ?: return
            sendOriginals(page.data.filter { it.originalState == SKIPPED }.map { it.id })
            key = page.nextKey
        } while (key != null)
    }

    /** 로그아웃할 때 부른다. 자동 올리기와 전송을 멈추고 [wipe]로 DB를 비운 뒤 남은 사본을 지운다. */
    suspend fun clear(wipe: suspend () -> Unit) {
        scope.coroutineContext.cancelChildren()
        settings.clear()
        MediaUploadWorker.cancel(context)
        UploadNow.cancel(context)
        runner.clear {
            wipe()
            withContext(Dispatchers.IO) { files.dir.deleteRecursively() }
        }
    }

    private companion object {
        const val QUERY_SIZE = 500
        const val VIDEO = "video"
        const val SKIPPED = "skipped"
    }
}
