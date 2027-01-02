package com.seonology.journey.core.media

import android.content.Context
import android.content.res.AssetFileDescriptor
import android.net.Uri
import androidx.core.net.toUri
import com.seonology.journey.api.model.UploadRole
import com.seonology.journey.core.database.UploadDao
import com.seonology.journey.core.database.UploadItem
import com.seonology.journey.core.database.UploadLane
import com.seonology.journey.core.media.auto.MediaPreparer
import com.seonology.journey.core.network.StorageException
import com.seonology.journey.core.sync.SyncTrigger
import dagger.hilt.android.qualifiers.ApplicationContext
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.Deferred
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.async
import kotlinx.coroutines.awaitAll
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext
import kotlinx.serialization.SerializationException
import retrofit2.HttpException
import java.io.EOFException
import java.io.File
import java.io.FileNotFoundException
import java.io.IOException
import java.io.InputStream
import java.util.Optional
import java.util.concurrent.ConcurrentHashMap
import javax.inject.Inject
import javax.inject.Singleton

/**
 * 대기 중인 파일을 조건별로 차례로 올린다. WorkManager와 「지금 올리기」가 함께 쓴다.
 * 조건마다 잠금이 따로 있어, 큰 동영상 원본을 보내는 동안에도 사진을 보낸다.
 */
@Singleton
class UploadRunner @Inject constructor(
    @param:ApplicationContext private val context: Context,
    private val dao: UploadDao,
    private val transport: UploadTransport,
    private val posters: PosterMaker,
    private val sync: SyncTrigger,
    private val preparer: Optional<MediaPreparer> = Optional.empty(),
) {
    private val locks = LANES.associateWith { Mutex() }
    private val files = UploadFiles(context)

    /** 지금 보내고 있는 파일. 보내는 사이에 조건이 바뀌어 다른 작업의 차례가 되어도 두 번 보내지 않는다. */
    private val sending = ConcurrentHashMap<String, Deferred<Result>>()

    /**
     * 「지금 올리기」. 와이파이와 충전을 기다리지 않는다. 모두 보냈으면 true, 나중에 다시 실행해야 하면 false이다.
     * [metered]이면 모바일 데이터이므로, 와이파이를 기다리지 않는 사진과 「이번만 허용」한 파일만 보낸다. 동영상 원본은 보내지 않는다.
     */
    suspend fun run(metered: Boolean = false, onProgress: (UploadItem, Long) -> Unit = { _, _ -> }): Boolean {
        dao.wake()
        val lanes = if (metered) listOf(ANY_CONNECTION) else LANES
        return coroutineScope { lanes.map { async { runLane(it, onProgress) } }.awaitAll().all { it } }
    }

    /** 기다리는 조건이 [lane]인 파일만 보낸다. 조건은 부르는 작업이 확인한다. */
    suspend fun runLane(lane: UploadLane, onProgress: (UploadItem, Long) -> Unit = { _, _ -> }): Boolean =
        locks.getValue(lane).withLock { sendAll(lane, onProgress) }

    /** 로그아웃할 때 자료를 지운다. 전송이 모두 멈춘 뒤에 지우므로 앞사람의 항목이 다시 저장되지 않는다. */
    suspend fun clear(wipe: suspend () -> Unit) = locked(LANES, wipe)

    private suspend fun locked(left: List<UploadLane>, block: suspend () -> Unit) {
        if (left.isEmpty()) block() else locks.getValue(left.first()).withLock { locked(left.drop(1), block) }
    }

    /** 보내는 중인 파일을 멈춘다. 다시 보내지 않게 하려면 먼저 대기열에서 멈추거나 지운다. */
    suspend fun stop(ids: Collection<String>) = ids.mapNotNull(sending::get).forEach {
        it.cancel()
        it.join()
    }

    private suspend fun sendAll(lane: UploadLane, onProgress: (UploadItem, Long) -> Unit): Boolean {
        var finished = true
        var added = false
        try {
            while (true) {
                val item = dao.nextInLane(lane.wifi, lane.charging, System.currentTimeMillis()) ?: return finished
                when (val result = sendOnce(item, onProgress)) {
                    Result.Sent -> added = true
                    is Result.Later -> {
                        finished = false
                        if (result.stop) return false
                    }
                    else -> Unit
                }
            }
        } finally {
            if (added) sync.request() // 올린 사진을 화면 자료로 받는다
        }
    }

    /** 결과를 저장한 뒤에 [sending]에서 빼므로, 기다리던 다른 작업은 바뀐 상태를 보고 다음 파일로 넘어간다. */
    private suspend fun sendOnce(item: UploadItem, onProgress: (UploadItem, Long) -> Unit): Result = coroutineScope {
        val transfer = async(start = CoroutineStart.LAZY) { send(item, onProgress).also { settle(item, it) } }
        sending.putIfAbsent(item.id, transfer)?.let { other ->
            transfer.cancel()
            other.join()
            return@coroutineScope Result.Skipped
        }
        try {
            transfer.await()
        } catch (e: CancellationException) {
            currentCoroutineContext().ensureActive()
            Result.Skipped // 사람이 이 파일만 멈췄다
        } finally {
            sending.remove(item.id, transfer)
        }
    }

    /** 보내는 사이에 사람이 바꾼 조건과 멈춤을 되돌리지 않도록 결과만 바꾼다. */
    private suspend fun settle(item: UploadItem, result: Result) {
        when (result) {
            Result.Sent -> {
                dao.markDone(item.id)
                discard(item)
            }

            is Result.Rejected -> {
                dao.markFailed(item.id, result.reason)
                files.poster(item.id).delete()
            }

            is Result.Later -> {
                val wait = backoff(item.attempts).let { if (result.stop) it.coerceAtMost(OFFLINE_MILLIS) else it }
                dao.retryLater(item.id, System.currentTimeMillis() + wait, result.reason)
            }

            Result.Skipped -> Unit
        }
    }

    /** 보낸 파일의 사본과 포스터를 지운다. */
    private fun discard(item: UploadItem) {
        files.poster(item.id).delete()
        if (!needed(item)) files.discard(item.uri.toUri())
        files.released(item.id).delete()
    }

    /** 변환이 끝나지 않은 동영상의 사본은 남긴다. 변환을 마친 쪽이 [UploadQueue.releaseOriginal]로 지운다. */
    private fun needed(item: UploadItem) = preparer.isPresent && item.isOriginal && item.body().mimeType.startsWith("video/") &&
        !files.released(item.id).exists()

    private sealed interface Result {
        data object Sent : Result

        /** 대기열에서 없어졌거나 다른 작업이 보냈다. */
        data object Skipped : Result
        data class Rejected(val reason: String) : Result

        /** [stop]이면 다음 파일도 보낼 수 없는 상태이다. */
        data class Later(val reason: String, val stop: Boolean = false) : Result
    }

    /** 같은 사진의 같은 종류가 대기열에 이미 있어 이 항목을 지웠다. */
    private class DuplicateException : Exception()

    private suspend fun send(item: UploadItem, onProgress: (UploadItem, Long) -> Unit): Result = try {
        val original = if (item.isOriginal) null else dao.ofMedia(item.mediaId).find { it.isOriginal }
        if (item.role == UploadRole.MOTION.value && original != null && original.state != UploadItem.DONE) {
            Result.Later("waiting_original") // 서버는 사진을 먼저 받아야 움직이는 부분을 받는다
        } else {
            val request = item.body()
            val source = source(item)
            // 파일이 없거나 바뀌었으면 서버에 묻지 않는다. 등록할 때의 SHA-256과 달라 서버가 거절한다.
            if (withContext(Dispatchers.IO) { length(item.uri.toUri()) }.let { it >= 0 && it != item.byteSize }) throw UploadRejectedException("file_changed")
            // 원본을 다 보냈으면 서버에 사진이 있다. 보내지 않기로 한 원본은 끝난 것으로 표시되어 있어도 서버에 사진이 없을 수 있다.
            val first = original?.takeIf { it.state != UploadItem.DONE || it.body().originalSkipped == true }?.body()
            transport.send(UploadJob(item.tripId, request, source, first, { assign(item, original, it) }) { poster(item) }) { sent ->
                dao.progress(item.id, sent)
                onProgress(item, sent)
            }
            Result.Sent
        }
    } catch (e: CancellationException) {
        throw e
    } catch (_: DuplicateException) {
        Result.Skipped
    } catch (_: FileNotFoundException) {
        Result.Rejected("file_missing")
    } catch (_: SecurityException) {
        Result.Rejected("file_denied")
    } catch (_: UnsupportedOperationException) {
        Result.Rejected("file_denied") // 사진 위치 권한을 거둬 위치가 든 원본을 열 수 없다
    } catch (e: UploadRejectedException) {
        Result.Rejected(e.reason)
    } catch (e: UploadUnavailableException) {
        Result.Later("http_501")
    } catch (e: UploadIncompleteException) {
        // 파일의 내용이 형식과 다르면 매번 처음부터 다시 보내게 되므로 한 번만 더 시도한다. 409는 서버가 아직 합치는 중이다.
        val reason = e.message.orEmpty()
        if (item.lastError == reason && (e.code != 409 || item.attempts >= BUSY_ATTEMPTS)) Result.Rejected(reason) else Result.Later(reason)
    } catch (e: HttpException) {
        http(e.code(), item)
    } catch (e: StorageException) {
        // 403은 서명 주소의 만료이다. 다시 시도할 때 새 주소를 받는다.
        if (e.permanent) Result.Rejected("storage_${e.code}") else Result.Later("storage_${e.code}")
    } catch (_: SerializationException) {
        Result.Later("malformed") // 와이파이 로그인 화면처럼 JSON이 아닌 응답
    } catch (e: IOException) {
        Result.Later(e.message ?: "offline", stop = true)
    }

    private fun http(code: Int, item: UploadItem): Result = when {
        code == 401 -> Result.Later("http_401", stop = true)
        // 다른 기기가 같은 파일을 보내는 중이면 기다렸다가 그 사진의 번호를 받는다.
        code == 409 && (item.lastError != "http_409" || item.attempts < BUSY_ATTEMPTS) -> Result.Later("http_409")
        code in 400..499 && code != 408 && code != 429 -> Result.Rejected("http_$code")
        else -> Result.Later("http_$code")
    }

    /**
     * 서버가 정한 번호로 이 사진의 모든 파일을 옮긴다. 원본이 이미 서버에 있으면 원본은 끝난 것으로 표시한다.
     * 여러 파일이 같은 번호를 받으면 앞의 것만 남으므로, 지워진 파일의 사본도 함께 지운다.
     */
    private suspend fun assign(item: UploadItem, original: UploadItem?, answer: AssignedMedia) {
        val current = dao.find(item.id) ?: throw DuplicateException() // 보내는 사이에 사람이 취소했다
        val removed = dao.moveMedia(current.mediaId, answer.mediaId)
        if (answer.originalStored && original != null) {
            dao.markDone(original.id)
            discard(original)
        }
        val kept = dao.ofMedia(answer.mediaId).map { it.uri }.toSet()
        removed.filter { it.uri !in kept }.forEach { files.discard(it.uri.toUri()) }
        if (removed.any { it.id == item.id }) throw DuplicateException()
    }

    /** 앞선 시도에서 만든 포스터가 있으면 다시 쓴다. 만들지 못하면 포스터 없이 올린다. */
    private suspend fun poster(item: UploadItem): File? = withContext(Dispatchers.IO) {
        val target = files.poster(item.id)
        fun usable() = target.exists() && target.length() in 1..PosterMaker.MAX_BYTES
        if (usable()) return@withContext target
        files.dir.mkdirs()
        val made = try {
            posters.make(item.uri.toUri(), target)
        } catch (_: IOException) {
            false
        }
        target.takeIf { made && usable() } ?: null.also { target.delete() }
    }

    private fun source(item: UploadItem) = UploadSource { offset ->
        AssetFileDescriptor.AutoCloseInputStream(open(item.uri.toUri())).apply { skipFully(offset) }
    }

    private fun open(uri: Uri) = context.contentResolver.openAssetFileDescriptor(originalUri(uri), "r") ?: throw FileNotFoundException(uri.toString())

    /** 크기를 알 수 없으면 -1이다. */
    private fun length(uri: Uri): Long = open(uri).use { it.length }

    /** 표준 함수 `skipNBytes`는 안드로이드 14부터 있다. */
    private fun InputStream.skipFully(count: Long) {
        var left = count
        while (left > 0) {
            val skipped = skip(left)
            if (skipped > 0) {
                left -= skipped
            } else {
                if (read() < 0) throw EOFException()
                left--
            }
        }
    }

    companion object {
        /** 모바일 데이터로도 보내는 파일의 조건 */
        val ANY_CONNECTION = UploadLane(wifi = false, charging = false)

        /** 사진 원본, 재생본과 포스터, 동영상 원본. 마지막은 동영상 원본에 「이번만 허용」을 켠 경우이다. */
        val LANES = listOf(ANY_CONNECTION, UploadLane(true, false), UploadLane(true, true), UploadLane(false, true))

        private const val BUSY_ATTEMPTS = 10

        /** 연결이 돌아온 뒤 오래 기다리지 않게 한다. */
        private const val OFFLINE_MILLIS = 300_000L

        /** 30초부터 두 배씩, 1시간까지 */
        fun backoff(attempts: Int): Long = (30_000L shl attempts.coerceIn(0, 7)).coerceAtMost(3_600_000)
    }
}
