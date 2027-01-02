package com.seonology.journey.core.media.convert

import com.seonology.journey.core.network.PlainClient
import com.seonology.journey.core.network.StorageException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.suspendCancellableCoroutine
import kotlinx.coroutines.withContext
import okhttp3.Call
import okhttp3.Callback
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.Response
import java.io.File
import java.io.FileOutputStream
import java.io.IOException
import javax.inject.Inject
import kotlin.coroutines.resume
import kotlin.coroutines.resumeWithException

/** 내려받기가 끊겼다. 받은 부분은 남아 있으므로 다음에 이어 받는다. */
class DownloadBrokenException : IOException("내려받기가 끊김")

/** 서명 주소(R2)에서 원본을 내려받는다. [client]는 로그인 토큰을 붙이지 않는다. */
class OriginalDownload @Inject constructor(@param:PlainClient private val client: OkHttpClient) {
    /** [part]에 이미 받은 부분이 있으면 그 뒤부터 받는다. 다 받으면 크기가 [byteSize]와 같다. */
    suspend fun save(url: String, part: File, byteSize: Long) = withContext(Dispatchers.IO) {
        if (part.length() > byteSize) part.delete()
        if (part.length() == byteSize) return@withContext
        val from = part.length()
        val request = Request.Builder().url(url).apply { if (from > 0) header("Range", "bytes=$from-") }.build()
        try {
            client.newCall(request).await().use { response ->
                if (!response.isSuccessful) throw StorageException(response.code)
                // 저장소가 구간을 무시하고 처음부터 보내면 새로 쓴다.
                FileOutputStream(part, response.code == PARTIAL).use { output ->
                    val input = response.body.byteStream()
                    val buffer = ByteArray(BUFFER)
                    while (true) {
                        ensureActive()
                        val read = input.read(buffer)
                        if (read < 0) break
                        output.write(buffer, 0, read)
                    }
                }
            }
        } catch (e: StorageException) {
            throw e
        } catch (_: IOException) {
            throw DownloadBrokenException()
        }
        if (part.length() != byteSize) throw DownloadBrokenException()
    }

    private suspend fun Call.await(): Response = suspendCancellableCoroutine { continuation ->
        continuation.invokeOnCancellation { cancel() }
        enqueue(
            object : Callback {
                override fun onFailure(call: Call, e: IOException) = continuation.resumeWithException(e)
                override fun onResponse(call: Call, response: Response) = continuation.resume(response) { _, unused, _ -> unused.close() }
            },
        )
    }

    private companion object {
        const val PARTIAL = 206
        const val BUFFER = 64 * 1024
    }
}
