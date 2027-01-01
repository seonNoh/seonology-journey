package com.seonology.journey.feature.ledger.receipt

import com.seonology.journey.api.model.ReceiptScanCreateRequest
import com.seonology.journey.api.model.ReceiptScanState
import com.seonology.journey.core.database.ReceiptUploadDao
import com.seonology.journey.core.database.ReceiptUploadPageRow
import com.seonology.journey.core.database.ReceiptUploadRow
import com.seonology.journey.core.database.Transactor
import com.seonology.journey.core.network.ApiJson
import com.seonology.journey.core.network.LedgerApi
import com.seonology.journey.core.network.ReceiptStorage
import com.seonology.journey.core.network.ReceiptStorageException
import com.seonology.journey.core.sync.SyncTrigger
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.serialization.SerializationException
import kotlinx.serialization.builtins.MapSerializer
import kotlinx.serialization.builtins.serializer
import retrofit2.HttpException
import java.io.File
import java.io.IOException
import java.time.OffsetDateTime
import java.util.concurrent.TimeUnit
import javax.inject.Inject
import javax.inject.Singleton

/**
 * 대기 중인 영수증을 등록, 쪽마다 전송, 제출의 순서로 보낸다.
 *
 * 단계가 끝날 때마다 DB에 기록하므로 어디서 꺼져도 다음 실행이 남은 단계부터 이어 간다.
 * 다시 등록할 때는 저장해 둔 본문과 키를 그대로 보낸다. 서버는 영수증을 새로 만들지 않고 업로드 주소만 새로 발급한다.
 */
@Singleton
class ReceiptUploadRunner @Inject constructor(
    private val dao: ReceiptUploadDao,
    private val transactor: Transactor,
    private val api: LedgerApi,
    private val storage: ReceiptStorage,
    private val sync: SyncTrigger,
) {
    private val mutex = Mutex()
    internal var clock: () -> Long = System::currentTimeMillis

    /** 보낼 수 있는 영수증을 모두 보낸다. 나중에 다시 실행해야 하면 기다릴 시간(밀리초)을 돌려준다. */
    suspend fun run(): Long? = mutex.withLock { sendAll() }

    /** 로그아웃할 때 자료를 지운다. 전송이 멈춘 뒤에 지우므로 앞사람의 항목이 다시 저장되지 않는다. */
    suspend fun clear(wipe: suspend () -> Unit) = mutex.withLock { wipe() }

    private suspend fun sendAll(): Long? {
        while (true) {
            val row = claim() ?: return waitTime()
            when (val result = send(row)) {
                Result.Sent -> {
                    update(row.id) { it.copy(state = ReceiptUploadRow.SUBMITTED, nextAttemptAt = 0, lastError = null) }
                    sync.request()
                }

                is Result.Rejected -> update(row.id) { it.copy(state = ReceiptUploadRow.FAILED, nextAttemptAt = 0, lastError = result.reason) }

                is Result.Later -> {
                    val wait = (30_000L shl (row.attempts - 1).coerceIn(0, 7)).coerceAtMost(TimeUnit.HOURS.toMillis(1))
                    update(row.id) { it.copy(nextAttemptAt = clock() + wait, lastError = result.reason) }
                    if (result.stop) return wait
                }

                Result.SignedOut -> return null // 다시 로그인하면 `ReceiptQueue.resume`이 이어서 보낸다
            }
        }
    }

    /** 보내기 전에 시도 횟수부터 올린다. 0이 아니면 서버가 이 본문을 받았을 수 있으므로 촬영 화면이 내용을 바꾸지 않는다. */
    private suspend fun claim(): ReceiptUploadRow? {
        var claimed: ReceiptUploadRow? = null
        transactor.run { claimed = dao.next(clock())?.let { it.copy(attempts = it.attempts + 1) }?.also { dao.save(it) } }
        return claimed
    }

    /** 전송하는 사이에 사용자가 버린 영수증은 다시 저장하지 않는다. */
    private suspend fun update(id: String, change: (ReceiptUploadRow) -> ReceiptUploadRow) =
        transactor.run { dao.find(id)?.let { dao.save(change(it)) } }

    private suspend fun waitTime(): Long? {
        val now = clock()
        val retry = dao.nextAttemptAt(now)?.let { it - now }
        // 여행을 먼저 보내야 하는 영수증. 보통은 여행을 보낸 직후에 `ReceiptQueue`가 전송을 시작하고, 이 시간은 그 신호를 놓쳤을 때 쓴다.
        val blocked = dao.observeAll().first().any { it.state in OPEN && it.nextAttemptAt <= now }
        return listOfNotNull(retry, BLOCKED_MS.takeIf { blocked }).minOrNull()
    }

    private sealed interface Result {
        data object Sent : Result

        /** 다시 보내도 결과가 같다. 사용자가 고르게 한다. */
        data class Rejected(val reason: String) : Result

        /** [stop]이면 다음 영수증도 보낼 수 없는 상태이다. */
        data class Later(val reason: String, val stop: Boolean = false) : Result
        data object SignedOut : Result
    }

    private suspend fun send(row: ReceiptUploadRow): Result = try {
        val pages = dao.pages(row.id)
        if (pages.isEmpty() || pages.any { !it.sent && !File(it.path).exists() }) {
            Result.Rejected(MISSING)
        } else {
            val stopped = if (row.state == ReceiptUploadRow.QUEUED || pages.any { !it.sent && it.expired() }) register(row) else null
            stopped ?: upload(row) ?: submit(row)
        }
    } catch (e: CancellationException) {
        throw e
    } catch (e: HttpException) {
        failure("http_${e.code()}", e.code())
    } catch (e: ReceiptStorageException) {
        // 새로 받은 주소도 거절되면(403) 휴대폰의 시각이 틀렸거나 저장소의 일시적인 문제이다.
        if (e.code in 400..499 && e.code !in setOf(403, 408, 429)) Result.Rejected("storage_${e.code}") else Result.Later("storage_${e.code}")
    } catch (_: SerializationException) {
        Result.Later("malformed") // 와이파이 로그인 화면처럼 JSON이 아닌 응답
    } catch (_: IOException) {
        Result.Later("offline", stop = true)
    }

    /** 409는 같은 키의 앞선 요청이 처리되는 중일 때도 나온다. */
    private fun failure(reason: String, code: Int): Result = when {
        code == 401 -> Result.SignedOut
        code == 501 || code in 400..499 && code !in setOf(408, 409, 425, 429) -> Result.Rejected(reason)
        else -> Result.Later(reason)
    }

    private fun ReceiptUploadPageRow.expired() = url == null || (expiresAt ?: 0) <= clock() + EXPIRY_MARGIN_MS

    /** 업로드 주소를 받는다. 더 진행할 필요가 없을 때만 결과를 돌려준다. */
    private suspend fun register(row: ReceiptUploadRow): Result? {
        val request = ApiJson.decodeFromString(ReceiptScanCreateRequest.serializer(), row.request)
        val created = api.createReceiptScan(request, row.createKey)
        if (created.scan.state != ReceiptScanState.UPLOADING) return Result.Sent // 제출까지 끝났지만 응답을 받지 못했다
        transactor.run {
            for (upload in created.uploads) {
                val headers = ApiJson.encodeToString(HEADERS, upload.target.headers)
                dao.setTarget(row.id, upload.page, upload.target.url, headers, OffsetDateTime.parse(upload.target.expiresAt).toInstant().toEpochMilli())
            }
            dao.find(row.id)?.let { dao.save(it.copy(state = ReceiptUploadRow.REGISTERED)) }
        }
        // 같은 파일이 이미 있으면 올리기 전에 알린다. 사용자가 그래도 보내기로 한 영수증은 등록된 상태로 다시 들어온다.
        val duplicate = created.duplicateReceiptIds.firstOrNull()
        return if (duplicate != null && row.state == ReceiptUploadRow.QUEUED) Result.Rejected(DUPLICATE + duplicate) else null
    }

    private suspend fun upload(row: ReceiptUploadRow): Result? {
        var renewed = false
        while (true) {
            val page = dao.pages(row.id).firstOrNull { !it.sent } ?: return null
            val url = page.url ?: return Result.Later("no_target")
            try {
                storage.put(url, page.headers?.let { ApiJson.decodeFromString(HEADERS, it) }.orEmpty(), File(page.path), page.mimeType)
                dao.markSent(row.id, page.page)
            } catch (e: ReceiptStorageException) {
                if (e.code != 403 || renewed) throw e
                renewed = true // 주소가 만료됐다
                register(row.copy(state = ReceiptUploadRow.REGISTERED))?.let { return it }
            }
        }
    }

    private suspend fun submit(row: ReceiptUploadRow): Result {
        // 전송하는 사이에 버린 영수증은 인식을 시작하지 않는다.
        if (dao.find(row.id) == null) return Result.Rejected(MISSING)
        api.submitReceiptScan(row.id, row.submitKey)
        return Result.Sent
    }

    companion object {
        /** `lastError`의 값. 뒤에 같은 파일로 만든 영수증의 번호가 붙는다. */
        internal const val DUPLICATE = "duplicate_"
        internal const val MISSING = "file_missing"

        private val OPEN = setOf(ReceiptUploadRow.QUEUED, ReceiptUploadRow.REGISTERED)
        private val HEADERS = MapSerializer(String.serializer(), String.serializer())
        private val EXPIRY_MARGIN_MS = TimeUnit.MINUTES.toMillis(1)
        private val BLOCKED_MS = TimeUnit.MINUTES.toMillis(15)
    }
}
