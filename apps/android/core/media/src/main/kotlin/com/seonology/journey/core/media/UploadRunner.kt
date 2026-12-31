package com.seonology.journey.core.media

import android.content.Context
import android.content.res.AssetFileDescriptor
import android.net.ConnectivityManager
import android.net.NetworkCapabilities
import android.net.Uri
import android.os.BatteryManager
import android.provider.MediaStore
import androidx.core.net.toUri
import com.seonology.journey.api.model.MediaUploadCreateRequest
import com.seonology.journey.core.database.UploadDao
import com.seonology.journey.core.database.UploadItem
import com.seonology.journey.core.network.ApiJson
import com.seonology.journey.core.sync.SyncTrigger
import dagger.hilt.android.qualifiers.ApplicationContext
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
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
import javax.inject.Inject
import javax.inject.Singleton

/** 대기 중인 파일을 차례로 올린다. WorkManager와 사용자가 시작한 전송이 함께 쓴다. */
@Singleton
class UploadRunner @Inject constructor(
    @param:ApplicationContext private val context: Context,
    private val dao: UploadDao,
    private val transport: UploadTransport,
    private val posters: PosterMaker,
    private val sync: SyncTrigger,
) {
    private val mutex = Mutex()
    private val files = UploadFiles(context)

    /** 보낼 파일이 없으면 true, 나중에 다시 실행해야 하면 false이다. */
    suspend fun run(onProgress: (UploadItem, Long) -> Unit = { _, _ -> }): Boolean = mutex.withLock { sendAll(onProgress) }

    /** 로그아웃할 때 자료를 지운다. 전송이 멈춘 뒤에 지우므로 앞사람의 항목이 다시 저장되지 않는다. */
    suspend fun clear(wipe: suspend () -> Unit) = mutex.withLock { wipe() }

    private suspend fun sendAll(onProgress: (UploadItem, Long) -> Unit): Boolean {
        val tried = mutableSetOf<String>()
        var added = false
        try {
            while (true) {
                val item = dao.next(wifi = onWifi(), charging = charging()) ?: return true
                if (!tried.add(item.id)) return false // 나머지를 모두 보내고 이번에 실패한 항목만 남았다
                when (val result = send(item, onProgress)) {
                    Result.Sent -> {
                        dao.save(item.copy(state = UploadItem.DONE, sentBytes = item.byteSize, lastError = null))
                        files.discard(item.uri.toUri())
                        files.poster(item.id).delete()
                        added = true
                    }

                    is Result.Rejected -> {
                        dao.save(item.copy(state = UploadItem.FAILED, sentBytes = 0, lastError = result.reason))
                        files.poster(item.id).delete()
                    }

                    is Result.Later -> {
                        // 맨 뒤로 보낸다. 파일 하나의 오류가 다른 사진의 전송을 막지 않는다.
                        val last = maxOf(System.currentTimeMillis(), item.createdAt + 1)
                        dao.save(item.copy(attempts = item.attempts + 1, sentBytes = 0, lastError = result.reason, createdAt = last))
                        if (result.stop) return false
                    }
                }
            }
        } finally {
            if (added) sync.request() // 올린 사진을 화면 자료로 받는다
        }
    }

    private sealed interface Result {
        data object Sent : Result
        data class Rejected(val reason: String) : Result

        /** [stop]이면 다음 파일도 보낼 수 없는 상태이다. */
        data class Later(val reason: String, val stop: Boolean) : Result
    }

    private suspend fun send(item: UploadItem, onProgress: (UploadItem, Long) -> Unit): Result = try {
        val source = source(item)
        withContext(Dispatchers.IO) { source.open(0).close() } // 파일이 없으면 서버에 묻지 않는다
        val request = ApiJson.decodeFromString(MediaUploadCreateRequest.serializer(), item.request)
        transport.send(UploadJob(item.tripId, request, source) { poster(item) }) { sent ->
            dao.progress(item.id, sent)
            onProgress(item, sent)
        }
        Result.Sent
    } catch (e: CancellationException) {
        throw e
    } catch (_: FileNotFoundException) {
        Result.Rejected("file_missing")
    } catch (_: SecurityException) {
        Result.Rejected("file_denied")
    } catch (e: UploadRejectedException) {
        Result.Rejected(e.reason)
    } catch (e: HttpException) {
        val code = e.code()
        val permanent = code == 501 || code in 400..499 && code !in setOf(401, 408, 429)
        if (permanent) Result.Rejected("http_$code") else Result.Later("http_$code", stop = code == 401)
    } catch (e: StorageException) {
        // 403은 서명 주소의 만료이다. 다시 시도할 때 새 주소를 받는다.
        if (e.code in 400..499 && e.code !in setOf(403, 408, 429)) Result.Rejected("storage_${e.code}") else Result.Later("storage_${e.code}", stop = false)
    } catch (_: SerializationException) {
        Result.Later("malformed", stop = false) // 와이파이 로그인 화면처럼 JSON이 아닌 응답
    } catch (e: IOException) {
        Result.Later(e.message ?: "offline", stop = true)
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
        val file = context.contentResolver.openAssetFileDescriptor(original(item.uri.toUri()), "r") ?: throw FileNotFoundException(item.uri)
        AssetFileDescriptor.AutoCloseInputStream(file).apply { skipFully(offset) }
    }

    /** 위치가 든 원본을 연다. 그냥 열면 위치가 빠진 파일이 올라간다. */
    private fun original(uri: Uri) = if (uri.authority == MediaStore.AUTHORITY) MediaStore.setRequireOriginal(uri) else uri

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

    private fun onWifi(): Boolean {
        val manager = context.getSystemService(ConnectivityManager::class.java)
        return manager.getNetworkCapabilities(manager.activeNetwork)?.hasCapability(NetworkCapabilities.NET_CAPABILITY_NOT_METERED) == true
    }

    private fun charging() = context.getSystemService(BatteryManager::class.java).isCharging
}
