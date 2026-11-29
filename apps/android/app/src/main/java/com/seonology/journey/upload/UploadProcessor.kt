package com.seonology.journey.upload

import com.seonology.journey.api.model.MediaConfirmRequest
import com.seonology.journey.api.model.MediaType
import com.seonology.journey.api.model.PosterUploadRequest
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

/** 동영상 첫 프레임으로 포스터(WebP, 긴 변 1600px 이하, 2MiB 이하)를 [target] 에 만든다. 만들었으면 true. */
fun interface PosterMaker {
    fun make(video: File, target: File): Boolean
}

/**
 * 대기열의 파일을 SHA-256 → presign → PUT → confirm 순서로 올린다(설계서 6.6).
 * - 같은 여정에 같은 해시로 이미 끝난 항목이 있으면 서버에 묻지 않고 건너뛴다.
 * - 서버가 presign 에서 기존 항목을 돌려주면(중복) PUT·confirm 없이 끝낸다.
 * - 네트워크·5xx 오류는 항목을 대기열에 남기고 RETRY 를 돌려줘 WorkManager 가 다시 시도하게 한다.
 * - 4xx 오류는 다시 보내도 같으므로 실패로 표시한다.
 * - 동영상은 기기가 만든 첫 프레임 포스터를 presign `poster` 로 알리고 `poster_upload` 로 올린 뒤
 *   confirm 에 `poster_object_key` 를 보낸다. 포스터 파일은 항목 ID 로 정한 경로에 두어 재시도 때 다시 쓴다.
 */
class UploadProcessor(
    private val store: UploadStore,
    private val api: JourneyApi,
    private val uploadClient: OkHttpClient,
    private val posters: PosterMaker = PosterMaker { _, _ -> false },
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
        val poster = if (mediaType == MediaType.VIDEO) {
            preparePoster(item, file) ?: run {
                store.save(item.copy(state = UploadState.FAILED, lastError = "동영상 포스터를 만들지 못했습니다"))
                return UploadOutcome.DONE
            }
        } else {
            null
        }
        return try {
            val presign = api.presignMediaUpload(
                item.tripId,
                PresignUploadRequest(
                    mediaType,
                    sha,
                    item.mimeType,
                    item.byteSize,
                    poster = poster?.let { PosterUploadRequest(PosterUploadRequest.MimeType.IMAGE_SLASH_WEBP, it.length()) },
                ),
            )
            when (presign) {
                is PresignUploadResponse.Existing -> {
                    store.save(item.copy(state = UploadState.DUPLICATE, mediaId = presign.media.id, lastError = null))
                }
                is PresignUploadResponse.Upload -> {
                    val upload = presign.upload
                    val posterUpload = upload.posterUpload
                    if (poster != null && posterUpload == null) {
                        store.save(item.copy(state = UploadState.FAILED, lastError = "presign 응답에 poster_upload 가 없습니다"))
                        return UploadOutcome.DONE
                    }
                    if (poster != null && posterUpload != null) {
                        put(posterUpload.uploadUrl, posterUpload.headers, poster, POSTER_MIME)
                    }
                    put(upload.uploadUrl, upload.headers, file, item.mimeType)
                    val confirmed = api.confirmMediaUpload(
                        item.tripId,
                        MediaConfirmRequest(
                            upload.mediaId,
                            upload.objectKey,
                            mediaType,
                            sha,
                            item.mimeType,
                            item.byteSize,
                            posterObjectKey = posterUpload?.objectKey,
                        ),
                    )
                    store.save(item.copy(state = UploadState.DONE, mediaId = confirmed.id, lastError = null))
                }
            }
            poster?.delete()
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

    /** 서명 URL 로 바로 올린다. 인증 헤더는 붙이지 않는다. */
    private fun put(url: String, headers: Map<String, String>, body: File, mime: String) {
        val request = Request.Builder()
            .url(url)
            .put(body.asRequestBody(mime.toMediaType()))
            .apply { headers.forEach { (k, v) -> header(k, v) } }
            .build()
        uploadClient.newCall(request).execute().use { res ->
            if (!res.isSuccessful) throw UploadHttpException(res.code)
        }
    }

    /** 앞선 시도에서 만든 포스터가 있으면 다시 쓰고, 없으면 새로 만든다. */
    private fun preparePoster(item: UploadEntity, video: File): File? {
        val target = posterFile(item, video)
        if (target.exists() && target.length() in 1..MAX_POSTER_BYTES) return target
        target.delete()
        val made = runCatching { posters.make(video, target) }.getOrDefault(false)
        return target.takeIf { made && it.exists() && it.length() in 1..MAX_POSTER_BYTES }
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

    companion object {
        const val POSTER_MIME = "image/webp"

        /** openapi.yaml PosterUploadRequest.byte_size 최댓값(2MiB). */
        const val MAX_POSTER_BYTES = 2L * 1024 * 1024

        /** 재시도 때도 같은 파일을 쓰도록 업로드 항목 ID 로 정한 포스터 경로. */
        fun posterFile(item: UploadEntity, video: File): File = File(video.parentFile, "${item.id}.poster.webp")
    }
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
