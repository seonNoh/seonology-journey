package com.seonology.journey.core.media

import android.content.Context
import android.net.Uri
import android.util.Log
import com.seonology.journey.core.database.SyncDao
import com.seonology.journey.core.database.Transactor
import com.seonology.journey.core.database.UploadDao
import com.seonology.journey.core.database.UploadItem
import dagger.hilt.android.qualifiers.ApplicationContext
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import java.io.File
import java.io.FileNotFoundException
import java.io.IOException
import javax.inject.Inject
import javax.inject.Singleton

/** 아직 올리지 못한 파일의 수 */
data class UploadSummary(val waiting: Int = 0, val failed: Int = 0)

/** 촬영하거나 공유받은 파일을 대기열에 넣고 전송을 시작한다. */
@Singleton
class UploadQueue @Inject constructor(
    @param:ApplicationContext private val context: Context,
    private val transactor: Transactor,
    private val dao: UploadDao,
    private val sync: SyncDao,
    private val runner: UploadRunner,
    private val starter: UploadStarter,
) {
    private val files = UploadFiles(context)

    /** 촬영 화면을 바로 닫아도 등록을 마친다. */
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)

    val summary: Flow<UploadSummary> = dao.observeActive().map { all ->
        val failed = all.count { it.state == UploadItem.FAILED }
        UploadSummary(waiting = all.size - failed, failed = failed)
    }.distinctUntilChanged()

    /** 앱 카메라가 저장할 새 파일 */
    fun newCaptureFile(): File = files.create("jpg")

    /** 방금 찍은 사진을 넣는다. */
    fun addCaptured(tripId: String, file: File) {
        scope.launch {
            try {
                enqueueFile(tripId, file, "image/jpeg")
            } catch (e: IOException) {
                Log.w("UploadQueue", "촬영 파일을 등록하지 못함", e)
            }
        }
    }

    suspend fun enqueueFile(tripId: String, file: File, mimeType: String) = withContext(Dispatchers.IO) {
        val item = uploadItem(tripId, file, mimeType, sha256Hex(file), System.currentTimeMillis())
        transactor.run {
            // 화면이 임시 ID를 들고 있는 사이에 여행이 전송됐으면 서버의 ID로 바꾼다.
            val id = sync.aliases(listOf(tripId)).firstOrNull()?.id ?: tripId
            dao.save(item.copy(tripId = id))
        }
        starter.start(item.byteSize)
    }

    /** 다른 앱의 파일을 이 앱의 폴더로 복사해 넣는다. 읽을 수 없거나 서버가 받지 않는 형식이면 false이다. */
    suspend fun enqueueShared(tripId: String, uri: Uri): Boolean = withContext(Dispatchers.IO) {
        val type = context.contentResolver.getType(uri)?.lowercase()?.let { if (it == "image/jpg") "image/jpeg" else it }
        val extension = UPLOAD_TYPES[type] ?: return@withContext false
        val target = files.create(extension)
        val copied = try {
            val input = context.contentResolver.openInputStream(uri) ?: throw FileNotFoundException()
            input.use { from -> target.outputStream().use { from.copyTo(it) } } > 0
        } catch (_: IOException) {
            false
        } catch (_: SecurityException) {
            false
        }
        if (copied) enqueueFile(tripId, target, type!!) else target.delete()
        copied
    }

    /** 멈춘 파일을 다시 보낸다. 기다리던 파일도 함께 보낸다. */
    suspend fun retryFailed() {
        var bytes = 0L
        transactor.run {
            val all = dao.observeActive().first()
            all.filter { it.state == UploadItem.FAILED }.forEach {
                dao.save(it.copy(state = UploadItem.QUEUED, attempts = 0, sentBytes = 0, lastError = null))
            }
            bytes = all.sumOf { it.byteSize }
        }
        if (bytes > 0) starter.start(bytes)
    }

    /** 앱을 시작하거나 다시 로그인했을 때 남은 파일을 이어서 보낸다. */
    suspend fun resume() {
        if (dao.observeActive().first().any { it.state == UploadItem.QUEUED }) MediaUploadWorker.request(context)
    }

    /** 로그아웃할 때 부른다. 전송을 멈추고 [wipe]로 DB를 비운 뒤 남은 사본을 지운다. */
    suspend fun clear(wipe: suspend () -> Unit) {
        MediaUploadWorker.cancel(context)
        UploadNow.cancel(context)
        runner.clear {
            wipe()
            withContext(Dispatchers.IO) { files.dir.deleteRecursively() }
        }
    }
}
