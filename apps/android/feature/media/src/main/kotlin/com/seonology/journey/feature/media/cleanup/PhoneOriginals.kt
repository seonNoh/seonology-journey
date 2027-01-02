package com.seonology.journey.feature.media.cleanup

import android.content.ContentResolver
import android.content.Context
import android.content.IntentSender
import android.net.Uri
import android.provider.MediaStore
import androidx.core.net.toUri
import com.seonology.journey.core.database.ScanItemDao
import com.seonology.journey.core.database.UploadDao
import com.seonology.journey.core.database.UploadItem
import com.seonology.journey.core.network.MediaApi
import dagger.hilt.android.qualifiers.ApplicationContext
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.async
import kotlinx.coroutines.awaitAll
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.sync.Semaphore
import kotlinx.coroutines.sync.withPermit
import kotlinx.coroutines.withContext
import java.io.InputStream
import java.security.MessageDigest
import javax.inject.Inject

/** 지울 수 있는 휴대폰의 원본 하나 */
internal data class PhoneOriginal(val mediaId: String, val uri: String, val byteSize: Long)

/** [blocked]는 이 휴대폰에서 올렸지만 아직 지울 수 없는 원본의 수이다. */
internal data class PhoneCheck(val ready: List<PhoneOriginal> = emptyList(), val blocked: Int = 0)

/** 이 휴대폰에서 올린 원본을 찾고, 서버와 NAS에 모두 있는 것만 지운다. */
internal class PhoneOriginals(
    private val uploads: UploadDao,
    private val scans: ScanItemDao,
    private val api: MediaApi,
    private val open: (Uri) -> InputStream?,
) {
    /** 위치가 빠지면 SHA-256이 달라지므로 위치가 든 원본을 요청한다. */
    @Inject
    constructor(@ApplicationContext context: Context, uploads: UploadDao, scans: ScanItemDao, api: MediaApi) :
        this(uploads, scans, api, { uri -> context.contentResolver.openInputStream(MediaStore.setRequireOriginal(uri)) })

    /** [mediaIds] 가운데 이 휴대폰의 갤러리에서 올린 원본. 서버에는 묻지 않는다. */
    suspend fun sent(mediaIds: List<String>): List<UploadItem> =
        mediaIds.distinct().chunked(QUERY_SIZE).flatMap { uploads.sentOriginals(it) }.filter { isGallery(it.uri.toUri()) }

    /**
     * 지울 수 있는 원본. 서버의 값을 확인하고, 휴대폰의 파일이 올린 파일과 같은지도 다시 계산한다.
     * 올린 뒤에 편집한 사진은 서버에 없는 내용이므로 지우지 않는다. 확인하지 못한 원본은 모두 [PhoneCheck.blocked]로 센다.
     */
    suspend fun check(mediaIds: List<String>): PhoneCheck = coroutineScope {
        val sent = sent(mediaIds)
        val gate = Semaphore(PARALLEL)
        val stored = sent.map { item -> async { gate.withPermit { item.takeIf { stored(it) } } } }.awaitAll().filterNotNull()
        val ready = stored.filter { unchanged(it) }.map { PhoneOriginal(it.mediaId, it.uri, it.byteSize) }
        PhoneCheck(ready, blocked = sent.size - ready.size)
    }

    private suspend fun stored(item: UploadItem): Boolean = try {
        PhoneOriginalRule.allows(item, api.media(item.mediaId))
    } catch (e: CancellationException) {
        throw e
    } catch (_: Exception) {
        false
    }

    private suspend fun unchanged(item: UploadItem): Boolean = withContext(Dispatchers.IO) {
        try {
            val sent = PhoneOriginalRule.sha256(item)
            sent != null && open(item.uri.toUri())?.use { digest(it) }.equals(sent, ignoreCase = true)
        } catch (e: CancellationException) {
            throw e
        } catch (_: Exception) { // 이미 지웠거나 위치를 읽을 권한이 없다
            false
        }
    }

    private suspend fun digest(input: InputStream): String {
        val digest = MessageDigest.getInstance("SHA-256")
        val buffer = ByteArray(64 * 1024)
        while (true) {
            currentCoroutineContext().ensureActive() // 큰 동영상을 읽는 중에도 창을 닫으면 멈춘다
            val read = input.read(buffer)
            if (read < 0) break
            digest.update(buffer, 0, read)
        }
        return digest.digest().joinToString("") { "%02x".format(it) }
    }

    /** 갤러리에서 지운 사진은 자동 올리기의 기록에서도 뺀다. */
    suspend fun forget(uris: List<String>) = uris.chunked(QUERY_SIZE).forEach { scans.delete(it) }

    companion object {
        private const val QUERY_SIZE = 500
        private const val PARALLEL = 4

        /** 확인 창 하나에 넣는 수 */
        const val DIALOG_LIMIT = 500

        /** `createDeleteRequest`는 `content://media/{볼륨}/{images|video}/media/{번호}`만 받는다. 사진 선택기의 주소는 지울 수 없다. */
        fun isGallery(uri: Uri): Boolean {
            val parts = uri.pathSegments
            return uri.scheme == ContentResolver.SCHEME_CONTENT && uri.authority == MediaStore.AUTHORITY && parts.size == 4 &&
                parts[1] in setOf("images", "video") && parts[2] == "media" && parts[3].toLongOrNull() != null
        }

        /** 안드로이드의 확인 창. 사람이 허용해야 지워진다. */
        fun confirm(context: Context, uris: List<String>): IntentSender =
            MediaStore.createDeleteRequest(context.contentResolver, uris.map { it.toUri() }).intentSender
    }
}
