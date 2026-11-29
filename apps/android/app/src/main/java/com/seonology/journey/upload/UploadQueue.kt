package com.seonology.journey.upload

import android.content.Context
import android.net.Uri
import android.webkit.MimeTypeMap
import androidx.work.BackoffPolicy
import androidx.work.Constraints
import androidx.work.CoroutineWorker
import androidx.work.ExistingWorkPolicy
import androidx.work.NetworkType
import androidx.work.OneTimeWorkRequestBuilder
import androidx.work.WorkManager
import androidx.work.WorkerParameters
import com.seonology.journey.JourneyApplication
import com.seonology.journey.data.local.UploadDao
import com.seonology.journey.data.local.UploadEntity
import com.seonology.journey.data.local.UploadState
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import java.io.File
import java.util.UUID
import java.util.concurrent.TimeUnit

class RoomUploadStore(private val dao: UploadDao) : UploadStore {
    override suspend fun queued() = dao.queued()
    override suspend fun save(item: UploadEntity) = dao.upsert(item)
    override suspend fun findFinished(tripId: String, sha256: String, exceptId: String) =
        dao.findFinished(tripId, sha256, exceptId)
}

/** 앱 안 촬영과 공유 인텐트로 들어온 파일을 Room 대기열에 넣고 WorkManager 를 깨운다. */
class UploadQueue(private val context: Context, private val dao: UploadDao) {
    private val dir = File(context.filesDir, "uploads").apply { mkdirs() }

    /** 앱 카메라가 저장할 새 파일 경로. */
    fun newCaptureFile(): File = File(dir, "${UUID.randomUUID()}.jpg")

    suspend fun enqueueFile(tripId: String, file: File, mimeType: String) {
        dao.upsert(
            UploadEntity(
                id = UUID.randomUUID().toString(),
                tripId = tripId,
                localPath = file.absolutePath,
                mimeType = mimeType,
                mediaType = if (mimeType.startsWith("video/")) "video" else "photo",
                byteSize = file.length(),
                sha256 = null,
                state = UploadState.QUEUED,
                attempts = 0,
                lastError = null,
                mediaId = null,
                createdAt = System.currentTimeMillis(),
            ),
        )
        schedule(context)
    }

    /** 공유받은 content:// 항목을 앱 저장소로 복사한 뒤 대기열에 넣는다. */
    suspend fun enqueueShared(tripId: String, uri: Uri): Boolean = withContext(Dispatchers.IO) {
        val resolver = context.contentResolver
        val mime = resolver.getType(uri) ?: return@withContext false
        if (!mime.startsWith("image/") && !mime.startsWith("video/")) return@withContext false
        val ext = MimeTypeMap.getSingleton().getExtensionFromMimeType(mime) ?: "bin"
        val target = File(dir, "${UUID.randomUUID()}.$ext")
        val copied = runCatching {
            resolver.openInputStream(uri)?.use { input -> target.outputStream().use { input.copyTo(it) } } != null
        }.getOrDefault(false)
        if (!copied) return@withContext false
        enqueueFile(tripId, target, mime)
        true
    }

    suspend fun retryFailed() {
        if (dao.requeueFailed() > 0) schedule(context)
    }

    companion object {
        private const val WORK_NAME = "journey-upload"

        /**
         * 업로드 작업을 깨운다. [now] 가 true 면 재시도 대기 중인 작업을 바꿔 곧바로 실행한다
         * (로그아웃 동안 남겨 둔 대기열을 다시 로그인한 직후 올릴 때 쓴다).
         */
        fun schedule(context: Context, now: Boolean = false) {
            val request = OneTimeWorkRequestBuilder<UploadWorker>()
                .setConstraints(Constraints.Builder().setRequiredNetworkType(NetworkType.CONNECTED).build())
                .setBackoffCriteria(BackoffPolicy.EXPONENTIAL, 30, TimeUnit.SECONDS)
                .build()
            WorkManager.getInstance(context).enqueueUniqueWork(
                WORK_NAME,
                if (now) ExistingWorkPolicy.REPLACE else ExistingWorkPolicy.APPEND_OR_REPLACE,
                request,
            )
        }
    }
}

/** 네트워크가 연결되면 대기열 전체를 올린다. 실패 항목이 남으면 지수 백오프로 다시 시도한다. */
class UploadWorker(context: Context, params: WorkerParameters) : CoroutineWorker(context, params) {
    override suspend fun doWork(): Result = withContext(Dispatchers.IO) {
        val container = (applicationContext as JourneyApplication).container
        val processor = UploadProcessor(RoomUploadStore(container.db.uploads()), container.api, container.uploadClient, VideoPoster)
        when (processor.processAll()) {
            UploadOutcome.DONE -> Result.success()
            UploadOutcome.RETRY -> Result.retry()
        }
    }
}
