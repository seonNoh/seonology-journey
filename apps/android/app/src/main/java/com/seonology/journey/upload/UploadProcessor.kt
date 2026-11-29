package com.seonology.journey.upload

import com.seonology.journey.api.model.MediaConfirmRequest
import com.seonology.journey.api.model.MediaType
import com.seonology.journey.api.model.PresignUploadRequest
import com.seonology.journey.api.poly.PresignUploadResponse
import com.seonology.journey.data.local.UploadEntity
import com.seonology.journey.data.local.UploadState
import com.seonology.journey.data.remote.JourneyApi
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.RequestBody.Companion.asRequestBody
import retrofit2.HttpException
import java.io.File
import java.io.IOException
import java.security.MessageDigest

/** 업로드 대기열 저장소. Room DAO 를 감싼다(단위 시험에서는 메모리 구현을 쓴다). */
interface UploadStore {
    suspend fun queued(): List<UploadEntity>
    suspend fun save(item: UploadEntity)
    suspend fun findFinished(tripId: String, sha256: String, exceptId: String): UploadEntity?
}

enum class UploadOutcome { DONE, RETRY }

/**
 * 대기열의 파일을 SHA-256 → presign → PUT → confirm 순서로 올린다(설계서 6.6).
 * - 같은 여정에 같은 해시로 이미 끝난 항목이 있으면 서버에 묻지 않고 건너뛴다.
 * - 서버가 presign 에서 기존 항목을 돌려주면(중복) PUT·confirm 없이 끝낸다.
 * - 네트워크·5xx 오류는 항목을 대기열에 남기고 RETRY 를 돌려줘 WorkManager 가 다시 시도하게 한다.
 * - 4xx 오류는 다시 보내도 같으므로 실패로 표시한다.
 */
class UploadProcessor(
    private val store: UploadStore,
    private val api: JourneyApi,
    private val uploadClient: OkHttpClient,
) {
    suspend fun processAll(): UploadOutcome {
        var retry = false
        for (item in store.queued()) {
            when (processOne(item)) {
                UploadOutcome.RETRY -> retry = true
                UploadOutcome.DONE -> Unit
            }
        }
        return if (retry) UploadOutcome.RETRY else UploadOutcome.DONE
    }

    suspend fun processOne(initial: UploadEntity): UploadOutcome {
        var item = initial.copy(attempts = initial.attempts + 1)
        val file = File(item.localPath)
        if (!file.exists()) {
            store.save(item.copy(state = UploadState.FAILED, lastError = "파일이 없습니다"))
            return UploadOutcome.DONE
        }
        val sha = item.sha256 ?: sha256Hex(file)
        item = item.copy(sha256 = sha, byteSize = file.length())
        store.save(item)

        store.findFinished(item.tripId, sha, item.id)?.let { previous ->
            store.save(item.copy(state = UploadState.DUPLICATE, mediaId = previous.mediaId, lastError = null))
            return UploadOutcome.DONE
        }

        val mediaType = MediaType.decode(item.mediaType) ?: MediaType.PHOTO
        return try {
            val presign = api.presignMediaUpload(
                item.tripId,
                PresignUploadRequest(mediaType, sha, item.mimeType, item.byteSize),
            )
            when (presign) {
                is PresignUploadResponse.Existing -> {
                    store.save(item.copy(state = UploadState.DUPLICATE, mediaId = presign.media.id, lastError = null))
                }
                is PresignUploadResponse.Upload -> {
                    val upload = presign.upload
                    val request = Request.Builder()
                        .url(upload.uploadUrl)
                        .put(file.asRequestBody(item.mimeType.toMediaType()))
                        .apply { upload.headers.forEach { (k, v) -> header(k, v) } }
                        .build()
                    uploadClient.newCall(request).execute().use { res ->
                        if (!res.isSuccessful) throw UploadHttpException(res.code)
                    }
                    val confirmed = api.confirmMediaUpload(
                        item.tripId,
                        MediaConfirmRequest(upload.mediaId, upload.objectKey, mediaType, sha, item.mimeType, item.byteSize),
                    )
                    store.save(item.copy(state = UploadState.DONE, mediaId = confirmed.id, lastError = null))
                }
            }
            UploadOutcome.DONE
        } catch (e: HttpException) {
            handleHttp(item, e.code())
        } catch (e: UploadHttpException) {
            handleHttp(item, e.code)
        } catch (e: IOException) {
            store.save(item.copy(lastError = e.message ?: "네트워크 오류"))
            UploadOutcome.RETRY
        }
    }

    private suspend fun handleHttp(item: UploadEntity, code: Int): UploadOutcome =
        if (code in 400..499 && code != 401 && code != 408 && code != 429) {
            store.save(item.copy(state = UploadState.FAILED, lastError = "HTTP $code"))
            UploadOutcome.DONE
        } else {
            store.save(item.copy(lastError = "HTTP $code"))
            UploadOutcome.RETRY
        }

    private class UploadHttpException(val code: Int) : IOException("HTTP $code")
}

fun sha256Hex(file: File): String {
    val digest = MessageDigest.getInstance("SHA-256")
    file.inputStream().use { input ->
        val buffer = ByteArray(64 * 1024)
        while (true) {
            val read = input.read(buffer)
            if (read < 0) break
            digest.update(buffer, 0, read)
        }
    }
    return digest.digest().joinToString("") { "%02x".format(it) }
}
