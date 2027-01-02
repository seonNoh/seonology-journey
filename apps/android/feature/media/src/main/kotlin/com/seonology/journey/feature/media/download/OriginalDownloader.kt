package com.seonology.journey.feature.media.download

import com.seonology.journey.api.model.OriginalState
import com.seonology.journey.core.network.MediaApi
import com.seonology.journey.core.network.PlainClient
import com.seonology.journey.core.network.StorageException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.awaitCancellation
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.delay
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import kotlinx.serialization.SerializationException
import okhttp3.Call
import okhttp3.OkHttpClient
import okhttp3.Request
import retrofit2.HttpException
import java.io.IOException
import java.io.OutputStream
import javax.inject.Inject

/** [files]와 [bytes]는 이미 있던 파일도 센다. */
internal data class DownloadProgress(val files: Int, val bytes: Long)

/** [CONNECTION]은 인터넷이 끊겼거나 서버가 계속 오류를 돌려준 것이다. */
internal enum class DownloadStop { CONNECTION, NO_SPACE }

/** [existing]은 이미 받아 둔 파일, [missing]은 그사이 지웠거나 원본이 없는 항목의 수이다. [stop]이 있으면 남은 파일을 받지 않고 멈췄다. */
internal data class DownloadResult(val saved: Int = 0, val existing: Int = 0, val missing: Int = 0, val failed: Int = 0, val stop: DownloadStop? = null)

/**
 * 원본을 하나씩 받아 갤러리에 저장한다. 원본이므로 위치와 HDR 정보가 그대로 있다.
 * 서명 주소는 15분 동안만 쓸 수 있어 파일마다 받기 직전에 새로 요청하고, 로그인 토큰이 붙지 않는 클라이언트로 연다. 주소는 저장하거나 로그에 남기지 않는다.
 */
internal class OriginalDownloader @Inject constructor(
    private val api: MediaApi,
    @param:PlainClient private val client: OkHttpClient,
    private val store: OriginalStore,
) {
    /** [UNAVAILABLE]은 서버의 일시적인 오류로 받지 못한 것이다. */
    private enum class Outcome { SAVED, EXISTING, MISSING, FAILED, UNAVAILABLE }

    private class WrongSize : IOException("받은 크기가 다름")

    suspend fun run(files: List<DownloadFile>, onProgress: suspend (DownloadProgress) -> Unit = {}): DownloadResult = withContext(Dispatchers.IO) {
        var result = DownloadResult()
        var bytes = 0L
        var unavailable = 0
        files.forEachIndexed { index, file ->
            onProgress(DownloadProgress(index, bytes))
            val outcome = if (store.exists(file)) {
                Outcome.EXISTING
            } else {
                if (!store.hasRoomFor(file.bytes)) return@withContext result.copy(stop = DownloadStop.NO_SPACE)
                try {
                    fetch(file) { onProgress(DownloadProgress(index, bytes + it)) }
                } catch (_: IOException) {
                    return@withContext result.copy(stop = if (store.hasRoomFor(0)) DownloadStop.CONNECTION else DownloadStop.NO_SPACE)
                }
            }
            bytes += file.bytes
            result = when (outcome) {
                Outcome.SAVED -> result.copy(saved = result.saved + 1)
                Outcome.EXISTING -> result.copy(existing = result.existing + 1)
                Outcome.MISSING -> result.copy(missing = result.missing + 1)
                Outcome.FAILED, Outcome.UNAVAILABLE -> result.copy(failed = result.failed + 1)
            }
            unavailable = if (outcome == Outcome.UNAVAILABLE) unavailable + 1 else 0
            if (unavailable == ATTEMPTS) return@withContext result.copy(failed = result.failed - ATTEMPTS, stop = DownloadStop.CONNECTION)
        }
        onProgress(DownloadProgress(files.size, bytes))
        result
    }

    /** 만료된 주소와 잠깐 끊긴 연결은 새 주소로 다시 받는다. 끝내 연결하지 못하면 [IOException]을 던진다. */
    private suspend fun fetch(file: DownloadFile, onBytes: suspend (Long) -> Unit): Outcome {
        var attempt = 1
        while (true) {
            try {
                val detail = api.media(file.id)
                val url = detail.originalUrl?.takeIf { it.isNotBlank() && detail.originalState == OriginalState.STORED && detail.deletedAt == null }
                    ?: return Outcome.MISSING
                return if (store.save(file) { copy(url, file, it, onBytes) }) Outcome.SAVED else Outcome.EXISTING
            } catch (e: HttpException) {
                if (e.code() == 404) return Outcome.MISSING
                if (e.code() < 500 && e.code() != 429) return Outcome.FAILED
                if (attempt == ATTEMPTS) return Outcome.UNAVAILABLE
            } catch (_: SerializationException) {
                return Outcome.FAILED
            } catch (e: StorageException) {
                if (e.permanent) return Outcome.FAILED
                if (attempt == ATTEMPTS) return Outcome.UNAVAILABLE
            } catch (_: WrongSize) {
                if (attempt == ATTEMPTS) return Outcome.FAILED // 파일 하나 때문에 나머지를 멈추지 않는다
            } catch (e: IOException) {
                if (attempt == ATTEMPTS || !store.hasRoomFor(0)) throw e
            }
            delay(RETRY_MILLIS * attempt++)
        }
    }

    private suspend fun copy(url: String, file: DownloadFile, output: OutputStream, onBytes: suspend (Long) -> Unit) = coroutineScope {
        val call = client.newCall(Request.Builder().url(url).build())
        val guard = cancelWithScope(call)
        try {
            call.execute().use { response ->
                if (!response.isSuccessful) throw StorageException(response.code)
                val input = response.body.byteStream()
                val buffer = ByteArray(BUFFER)
                var total = 0L
                var reported = 0L
                while (true) {
                    ensureActive()
                    val read = input.read(buffer)
                    if (read < 0) break
                    output.write(buffer, 0, read)
                    total += read
                    if (total - reported >= REPORT_BYTES) {
                        reported = total
                        onBytes(total)
                    }
                }
                if (total != file.bytes) throw WrongSize()
            }
        } finally {
            guard.cancel()
        }
    }

    /** 읽기를 기다리는 동안에도 취소가 바로 반영되도록 연결을 끊는다. */
    private fun CoroutineScope.cancelWithScope(call: Call) = launch(start = CoroutineStart.UNDISPATCHED) {
        try {
            awaitCancellation()
        } finally {
            call.cancel()
        }
    }

    private companion object {
        const val ATTEMPTS = 3
        const val RETRY_MILLIS = 1_000L
        const val BUFFER = 64 * 1024
        const val REPORT_BYTES = 2L * 1024 * 1024
    }
}
