package com.seonology.journey.core.media.convert

import android.content.Context
import android.net.Uri
import android.util.Log
import androidx.core.net.toUri
import com.seonology.journey.api.model.MediaItem
import com.seonology.journey.api.model.MediaItemPage
import com.seonology.journey.api.model.MediaVariant
import com.seonology.journey.api.model.OriginalState
import com.seonology.journey.api.model.UploadRole
import com.seonology.journey.core.database.UploadDao
import com.seonology.journey.core.database.UploadItem
import com.seonology.journey.core.media.UploadQueue
import com.seonology.journey.core.media.body
import com.seonology.journey.core.media.motion.MotionPhotos
import com.seonology.journey.core.network.JourneyApi
import com.seonology.journey.core.network.MediaApi
import com.seonology.journey.core.network.StorageException
import com.seonology.journey.core.network.pages
import dagger.hilt.android.qualifiers.ApplicationContext
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.flow.toList
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext
import retrofit2.HttpException
import java.io.File
import java.io.FileNotFoundException
import java.io.IOException
import javax.inject.Inject
import javax.inject.Singleton

/** 동영상을 한 번에 하나씩 변환한다. 원본은 읽기만 한다. */
@Singleton
class ConvertRunner @Inject constructor(
    @param:ApplicationContext private val context: Context,
    private val dao: UploadDao,
    private val store: ConvertStore,
    private val files: ConvertFiles,
    private val clips: ClipMaker,
    private val motions: MotionPhotos,
    private val uploads: DerivedUploads,
    private val queue: UploadQueue,
    private val api: JourneyApi,
    private val media: MediaApi,
    private val downloads: OriginalDownload,
) {
    private val mutex = Mutex()

    /**
     * 이 휴대폰의 원본을 변환한다. [enterForeground]는 변환할 파일이 있을 때 한 번 부르며, 화면을 꺼도 계속할 수 있으면 true를 돌려준다.
     * 나중에 다시 실행해야 하면 false를 돌려준다.
     */
    suspend fun local(enterForeground: suspend () -> Boolean): Boolean = mutex.withLock {
        files.clean()
        if (store.all(ConvertKind.LOCAL).isEmpty()) return true
        val foreground = enterForeground()
        val tried = mutableSetOf<String>()
        while (true) {
            // 변환하는 동안 새로 등록한 파일도 이어서 처리한다.
            val job = store.all(ConvertKind.LOCAL).firstOrNull { it.id !in tried && it.canRun(foreground) } ?: break
            tried += job.id
            val finished = attempt(job) { convert(job.id) }
            if (finished || store.find(job.kind, job.id)?.gaveUp == true) release(job, failed = !finished)
        }
        store.all(ConvertKind.LOCAL).none { it.canRun(foreground = false) }
    }

    /** 웹에서 올린 동영상 가운데 재생본이 없는 것을 변환한다. 와이파이에서 충전하는 동안에만 부른다. */
    suspend fun web(enterForeground: suspend () -> Boolean): Unit = mutex.withLock {
        files.clean()
        val items = waiting()
        files.cleanDownloads(keep = items.map { it.id }.toSet())
        // 다른 휴대폰이 변환한 파일의 기록은 지운다.
        store.all(ConvertKind.WEB).filter { job -> items.none { it.id == job.id } }.forEach(store::remove)
        val jobs = items.map { it to (store.find(ConvertKind.WEB, it.id) ?: ConvertJob(ConvertKind.WEB, it.id)) }.filterNot { (_, job) -> job.gaveUp }
        if (jobs.isEmpty()) return
        val foreground = enterForeground()
        for ((item, job) in jobs) {
            if (!job.canRun(foreground)) continue
            if (attempt(job) { convertWeb(item) }) store.remove(job)
            if (store.find(job.kind, job.id)?.gaveUp == true) files.download(item.id).delete()
        }
    }

    /** 로그아웃할 때 부른다. 진행 중인 변환이 멈춘 뒤에 지운다. */
    suspend fun clear() = mutex.withLock {
        store.clear()
        withContext(Dispatchers.IO) { files.dir.deleteRecursively() }
    }

    /** 나중에 다시 하면 되는 상태. 실패로 세지 않는다. */
    private class PostponedException(reason: String) : Exception(reason)

    /** 먼저 중단된 것으로 적어 두고 끝나면 고친다. 앱이 갑자기 꺼져도 횟수가 남는다. */
    private suspend fun attempt(job: ConvertJob, convert: suspend () -> Unit): Boolean {
        store.save(job.copy(interruptions = job.interruptions + 1))
        try {
            convert()
            return true
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            // 오류의 문구에는 파일의 주소나 서명이 들어 있을 수 있으므로 종류만 남긴다.
            Log.w("ConvertRunner", "변환하지 못함: ${e.javaClass.simpleName}")
            store.save(if (e.isTemporary()) job else job.copy(failures = job.failures + 1))
            return false
        }
    }

    private fun Exception.isTemporary() = when (this) {
        is PostponedException, is DownloadBrokenException -> true
        is StorageException -> !permanent
        is HttpException -> code() in setOf(401, 408, 429) || code() >= 500
        else -> false
    }

    private suspend fun convert(originalId: String) {
        val original = dao.find(originalId) ?: return // 사람이 취소했다
        if (original.body().mimeType.startsWith("video/")) convertVideo(original) else convertMotion(original)
    }

    private suspend fun convertVideo(original: UploadItem) {
        val source = original.uri.toUri()
        val size = length(source) ?: return // 원본이 휴대폰에서 지워졌다
        if (files.free() < size) throw PostponedException("공간이 부족함")
        make(original, UploadRole.POSTER) { if (clips.poster(source, it)) Made(null) else null }
        make(original, UploadRole.PLAYBACK) { Made(clips.playback(source, it)) }
        make(original, UploadRole.PREVIEW) { Made(clips.preview(source, it)) }
    }

    /** 꺼낸 동영상에는 위치가 남아 있을 수 있으므로 재생본과 같은 방법으로 새로 만든다. */
    private suspend fun convertMotion(original: UploadItem) {
        val cut = files.cut(original.id)
        if (!cut.exists()) {
            val source = original.uri.toUri()
            val clip = motions.find(source) ?: return
            motions.copy(source, clip, cut)
        }
        make(original, UploadRole.MOTION) { Made(clips.playback(Uri.fromFile(cut), it)) }
    }

    /** 파일이 없거나 읽을 권한이 없으면 null이다. */
    private suspend fun length(source: Uri): Long? = withContext(Dispatchers.IO) {
        try {
            context.contentResolver.openAssetFileDescriptor(source, "r")?.use { it.length }
        } catch (_: FileNotFoundException) {
            null
        } catch (_: SecurityException) {
            null
        }
    }

    private class Made(val size: ClipSize?)

    /** 앞선 시도에서 이미 만든 종류는 건너뛴다. 사진의 번호는 변환하는 동안 바뀔 수 있으므로 그때마다 다시 읽는다. */
    private suspend fun make(original: UploadItem, role: UploadRole, block: suspend (File) -> Made?) {
        val current = dao.find(original.id) ?: return
        make(current.mediaId, role, block) { file, size -> uploads.add(original, role, file, size) }
    }

    private suspend fun make(mediaId: String, role: UploadRole, block: suspend (File) -> Made?, add: suspend (File, ClipSize?) -> Unit) {
        if (uploads.has(mediaId, role)) return
        val target = files.create(if (role == UploadRole.POSTER) "jpg" else "mp4")
        try {
            val made = block(target) ?: return
            add(target, made.size)
        } finally {
            target.delete()
        }
    }

    /** 원본이 더 필요하지 않다고 전송 쪽에 알린다. 재생본이 없는 동영상은 보관하지 않기로 했어도 원본을 올린다. */
    private suspend fun release(job: ConvertJob, failed: Boolean) {
        files.cut(job.id).delete()
        val original = dao.find(job.id)
        if (failed && original != null && !uploads.has(original.mediaId, UploadRole.PLAYBACK)) queue.sendOriginals(listOf(original.mediaId))
        queue.releaseOriginal(job.id)
        store.remove(job)
    }

    private suspend fun waiting(): List<MediaItem> =
        pages(MediaItemPage::nextCursor) { cursor -> api.listMedia(needsPlayback = true, cursor = cursor) }.toList().flatMap { it.items }
            // `needs_playback`을 모르는 서버는 모든 사진을 돌려준다. 그 서버는 original_state를 보내지 않는다.
            .filter { it.mimeType.startsWith("video/") && it.originalState == OriginalState.STORED && !it.hasPlayback() }
            .filterNot { uploads.has(it.id, UploadRole.PLAYBACK) || isLocal(it.id) }

    /** 이 휴대폰의 원본으로 변환할 차례를 기다리고 있으면 내려받지 않는다. */
    private suspend fun isLocal(mediaId: String) =
        dao.ofMedia(mediaId).any { it.role == UploadRole.ORIGINAL.value && store.find(ConvertKind.LOCAL, it.id) != null }

    private fun MediaItem.hasPlayback() = variants.orEmpty().any { it.kind == MediaVariant.Kind.PLAYBACK }

    private suspend fun makeWeb(item: MediaItem, role: UploadRole, block: suspend (File) -> Made?) =
        make(item.id, role, block) { file, size -> uploads.add(item.id, item.tripId, role, file, size) }

    private suspend fun convertWeb(item: MediaItem) {
        val part = files.download(item.id)
        if (files.free() < item.byteSize * 2 - part.length()) throw PostponedException("공간이 부족함")
        // 목록을 받은 뒤 다른 휴대폰이 먼저 변환했을 수 있다. 원본의 주소도 15분 동안만 유효하므로 새로 받는다.
        val detail = try {
            media.media(item.id)
        } catch (_: IOException) {
            throw PostponedException("연결이 끊김")
        }
        if (detail.deletedAt == null && detail.variants.none { it.kind == MediaVariant.Kind.PLAYBACK }) {
            downloads.save(detail.originalUrl ?: throw IOException("원본의 주소가 없음"), part, item.byteSize)
            val source = Uri.fromFile(part)
            // 브라우저가 읽지 못하는 동영상에는 포스터가 없고, 서버는 포스터로만 썸네일을 만든다.
            if (detail.variants.none { it.kind == MediaVariant.Kind.POSTER }) makeWeb(item, UploadRole.POSTER) { if (clips.poster(source, it)) Made(null) else null }
            makeWeb(item, UploadRole.PLAYBACK) { Made(clips.playback(source, it)) }
        }
        part.delete()
    }
}
