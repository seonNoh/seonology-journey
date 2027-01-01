package com.seonology.journey.feature.ledger.receipt

import android.net.Uri
import com.seonology.journey.api.model.ReceiptFileInput
import com.seonology.journey.api.model.ReceiptReviewState
import com.seonology.journey.api.model.ReceiptScan
import com.seonology.journey.api.model.ReceiptScanCreateRequest
import com.seonology.journey.api.model.ReceiptScanState
import com.seonology.journey.api.model.ReceiptSource
import com.seonology.journey.core.database.ReceiptDao
import com.seonology.journey.core.database.ReceiptScanDao
import com.seonology.journey.core.database.ReceiptUploadCounts
import com.seonology.journey.core.database.ReceiptUploadDao
import com.seonology.journey.core.database.ReceiptUploadPageRow
import com.seonology.journey.core.database.ReceiptUploadRow
import com.seonology.journey.core.database.SyncDao
import com.seonology.journey.core.database.Transactor
import com.seonology.journey.core.model.Uuid7
import com.seonology.journey.core.network.ApiJson
import com.seonology.journey.core.network.LedgerApi
import com.seonology.journey.core.sync.LedgerEdits
import com.seonology.journey.core.sync.SyncEngine
import com.seonology.journey.core.sync.SyncTrigger
import dagger.Binds
import dagger.Module
import dagger.hilt.InstallIn
import dagger.hilt.components.SingletonComponent
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.collectLatest
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.drop
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.flow.merge
import kotlinx.coroutines.launch
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.serialization.KSerializer
import kotlinx.serialization.SerializationException
import java.time.OffsetDateTime
import java.time.ZoneId
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicBoolean
import javax.inject.Inject
import javax.inject.Singleton

/** `:app`이 로그인, 로그아웃, 앱 시작에 연결하는 함수 */
interface ReceiptQueueController {
    /** 아직 다 보내지 못한 영수증. 서버가 읽는 중인 것은 넣지 않는다. */
    val counts: Flow<ReceiptUploadCounts>

    /** 로그아웃하면 없어지는 영수증의 수. 보내지 못한 것과 실패한 것을 더한다. */
    suspend fun pendingCount(): Int

    /** 로그아웃할 때 전송을 멈추고 대기열과 `files/receipts`를 모두 지운다. 여러 번 불러도 된다. */
    suspend fun clearAll()

    /** 여행의 임시 ID가 서버의 ID로 바뀌었을 때. 기다리던 영수증의 전송을 시작한다. */
    suspend fun onTripRenamed(oldId: String, newId: String)

    /** 앱이 화면에 나오거나 다시 로그인했을 때 남은 영수증을 이어서 보낸다. */
    suspend fun resume()

    /** 앱이 켜져 있는 동안 인식이 끝난 영수증의 사본을 지운다. 앱을 시작할 때 한 번 부른다. */
    fun start()
}

/** 촬영했지만 아직 저장을 누르지 않은 영수증 한 장. 긴 영수증은 여러 쪽이다. */
data class CapturedReceipt(
    val id: String,
    val capturedAt: OffsetDateTime,
    val pages: List<StoredPage>,
    val fields: DraftFields = DraftFields(),
    val source: ReceiptSource = ReceiptSource.CAMERA,
)

data class CaptureOptions(val tripId: String? = null, val private: Boolean = false)

/** 보내지 못한 영수증. [duplicateOf]가 있으면 같은 파일로 만든 영수증이 이미 있다. */
data class FailedReceipt(val id: String, val thumbnail: String?, val duplicateOf: String?)

/**
 * 영수증 전송 대기열.
 *
 * 촬영한 영수증은 「저장」을 누르기 전에도 [hold]로 등록한다. 그사이에 앱이 꺼지면 [HOLD_MS] 뒤에 읽은 값 그대로 보낸다.
 * 화면이 떠 있는 동안에는 계속 미루고, 「저장」을 누르면 바로 보낸다.
 */
@Singleton
class ReceiptQueue @Inject constructor(
    private val files: ReceiptFiles,
    private val transactor: Transactor,
    private val dao: ReceiptUploadDao,
    private val sync: SyncDao,
    private val scans: ReceiptScanDao,
    private val receipts: ReceiptDao,
    private val engine: SyncEngine,
    private val api: LedgerApi,
    private val runner: ReceiptUploadRunner,
    private val settler: ReceiptSettler,
    private val starter: ReceiptUploadStarter,
    private val trigger: SyncTrigger,
) : ReceiptQueueController {
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Default)
    private val started = AtomicBoolean()

    override val counts: Flow<ReceiptUploadCounts> = dao.counts()
    override suspend fun pendingCount(): Int = counts.first().let { it.waiting + it.failed }

    val failed: Flow<List<FailedReceipt>> = dao.observeAll().map { rows ->
        rows.filter { it.state == ReceiptUploadRow.FAILED }.map { row ->
            val duplicate = row.lastError?.takeIf { it.startsWith(ReceiptUploadRunner.DUPLICATE) }?.removePrefix(ReceiptUploadRunner.DUPLICATE)
            FailedReceipt(row.id, dao.pages(row.id).firstOrNull { it.mimeType != PDF }?.path, duplicate)
        }
    }.distinctUntilChanged()

    /** 파일을 저장한 뒤에 등록한다. 이미 보내기 시작한 영수증이면 바꾸지 않고 false를 돌려준다. */
    suspend fun hold(receipt: CapturedReceipt, options: CaptureOptions): Boolean =
        write(receipt, options, runner.clock() + HOLD_MS).also { schedule() }

    /** 「저장」. 등록과 작업 예약이 모두 저장된 뒤에 끝난다. */
    suspend fun send(all: List<CapturedReceipt>, options: CaptureOptions) {
        all.forEach { write(it, options, sendAt = 0) }
        starter.start()
    }

    /** 공유 받기. 사진과 PDF를 파일마다 영수증 하나로 등록하고 바로 보낸다. 등록한 수를 돌려준다. */
    suspend fun enqueueShared(uris: List<Uri>, options: CaptureOptions = CaptureOptions()): Int {
        val added = uris.mapNotNull { uri ->
            val id = Uuid7.next()
            files.import(uri, id, 1)?.let { CapturedReceipt(id, OffsetDateTime.now(), listOf(it), source = ReceiptSource.SHARE) }
        }
        if (added.isNotEmpty()) send(added, options)
        return added.size
    }

    /** 앱이 다시 만들어졌을 때 촬영 화면이 이어서 보여 줄 영수증. 이미 보내기 시작했으면 null이다. */
    suspend fun held(id: String): CapturedReceipt? {
        val row = dao.find(id)?.takeIf { it.editable } ?: return null
        val request = decodeOrNull(ReceiptScanCreateRequest.serializer(), row.request) ?: return null
        val sizes = request.files.associateBy { it.page }
        return CapturedReceipt(
            id = id,
            capturedAt = request.capturedAt?.let(OffsetDateTime::parse) ?: OffsetDateTime.now(),
            pages = dao.pages(id).map { StoredPage(it.page, it.path, it.mimeType, it.byteSize, it.sha256Hex, sizes[it.page]?.widthPx, sizes[it.page]?.heightPx) },
            fields = DraftFields.from(request.deviceDraft),
            source = request.source,
        )
    }

    /** 실패한 영수증을 다시 보낸다. 같은 파일이 있다고 알린 영수증은 그대로 등록한다. */
    suspend fun resend(id: String) {
        transactor.run {
            val row = dao.find(id)?.takeIf { it.state == ReceiptUploadRow.FAILED } ?: return@run
            val state = if (row.lastError.orEmpty().startsWith(ReceiptUploadRunner.DUPLICATE)) ReceiptUploadRow.REGISTERED else ReceiptUploadRow.QUEUED
            // 제출은 거절된 것이 확실하므로 새 키를 쓴다. 등록은 본문이 같으므로 키도 같다.
            dao.save(row.copy(state = state, attempts = 1, nextAttemptAt = 0, lastError = null, submitKey = Uuid7.next()))
            dao.savePages(dao.pages(id).map { it.copy(sent = false, url = null, headers = null, expiresAt = null) })
        }
        starter.start()
    }

    /** 버린다. 서버에 등록됐을 수 있으면 서버의 것도 지운다. */
    suspend fun discard(id: String) {
        val row = dao.find(id)
        dao.delete(id)
        files.delete(id)
        if (row != null && row.attempts > 0 || scans.find(id) != null) {
            engine.save(LedgerEdits.deleteScan(id))
            trigger.request()
        }
    }

    /** 서버가 읽지 못한 영수증을 다시 읽게 한다. 온라인에서만 된다. */
    suspend fun retryScan(id: String) {
        api.retryReceiptScan(id)
        trigger.request()
    }

    override suspend fun clearAll() {
        starter.cancel()
        runner.clear {
            dao.clear()
            files.deleteAll()
        }
    }

    override suspend fun onTripRenamed(oldId: String, newId: String) {
        dao.moveTrip(oldId, newId)
        starter.start()
    }

    override suspend fun resume() {
        settler.settle()
        val rows = dao.observeAll().first()
        files.prune(rows.map { it.id }.toSet(), runner.clock())
        if (rows.any { it.state in OPEN && it.nextAttemptAt <= runner.clock() }) starter.start() else schedule()
    }

    override fun start() {
        if (!started.compareAndSet(false, true)) return
        scope.launch {
            dao.observeAll().map { rows -> rows.filter { it.state == ReceiptUploadRow.SUBMITTED }.map { it.id } }.distinctUntilChanged().collectLatest { ids ->
                // 묶음과 영수증이 서로 다른 응답에 나뉘어 올 수 있으므로 둘 다 본다.
                merge(*ids.flatMap { listOf(scans.observeOne(it), receipts.observeScan(it)) }.toTypedArray()).collect { settler.settle() }
            }
        }
        // 여행을 보내면 그 여행의 영수증도 바로 보낸다.
        scope.launch { engine.idAliases.map { it.size }.distinctUntilChanged().drop(1).collect { starter.start() } }
    }

    /** 가장 이른 시각에 작업을 예약한다. 미뤄 둔 영수증이 먼저 다시 보낼 영수증을 늦추지 않는다. */
    private suspend fun schedule() {
        val now = runner.clock()
        dao.nextAttemptAt(now)?.let { starter.start(it - now) }
    }

    private suspend fun write(receipt: CapturedReceipt, options: CaptureOptions, sendAt: Long): Boolean {
        var written = false
        transactor.run {
            val old = dao.find(receipt.id)
            if (old != null && !old.editable) return@run
            // 화면이 임시 ID를 들고 있는 사이에 여행이 전송됐으면 서버의 ID로 바꾼다.
            val trip = options.tripId?.let { id -> sync.aliases(listOf(id)).firstOrNull()?.id ?: id }
            val request = request(receipt, options.copy(tripId = trip))
            dao.deletePages(receipt.id)
            dao.enqueue(
                ReceiptUploadRow(
                    id = receipt.id,
                    request = ApiJson.encodeToString(ReceiptScanCreateRequest.serializer(), request),
                    createKey = old?.createKey ?: Uuid7.next(),
                    submitKey = old?.submitKey ?: Uuid7.next(),
                    tripId = trip,
                    nextAttemptAt = sendAt,
                    createdAt = old?.createdAt ?: runner.clock(),
                ),
                receipt.pages.map { ReceiptUploadPageRow(receipt.id, it.page, it.path, it.mimeType, it.byteSize, it.sha256Hex) },
            )
            written = true
        }
        return written
    }

    private fun request(receipt: CapturedReceipt, options: CaptureOptions) = ReceiptScanCreateRequest(
        id = receipt.id,
        source = receipt.source,
        files = receipt.pages.map {
            ReceiptFileInput(it.page, ReceiptFileInput.MimeType.entries.first { type -> type.value == it.mimeType }, it.byteSize, it.sha256Hex, it.widthPx, it.heightPx)
        },
        visibility = if (options.private) ReceiptScanCreateRequest.Visibility.PRIVATE else ReceiptScanCreateRequest.Visibility.SHARED,
        tripId = options.tripId,
        capturedAt = receipt.capturedAt.toString(),
        capturedTz = ZoneId.systemDefault().id,
        deviceDraft = receipt.fields.toJson(),
    )

    /** 서버에 보낸 적이 없어 내용을 바꿔도 되는지 */
    private val ReceiptUploadRow.editable get() = state == ReceiptUploadRow.QUEUED && attempts == 0

    companion object {
        /** 촬영 화면에서 저장하지 않고 앱이 꺼졌을 때 보내기까지 기다리는 시간 */
        val HOLD_MS: Long = TimeUnit.MINUTES.toMillis(10)
        private val OPEN = setOf(ReceiptUploadRow.QUEUED, ReceiptUploadRow.REGISTERED)
    }
}

/** 서버의 인식이 끝난 영수증을 정리한다. 촬영 화면에서 고친 칸을 결과에 다시 적용한 뒤 휴대폰의 사본을 지운다. */
@Singleton
class ReceiptSettler @Inject constructor(
    private val dao: ReceiptUploadDao,
    private val scans: ReceiptScanDao,
    private val receipts: ReceiptDao,
    private val engine: SyncEngine,
    private val files: ReceiptFiles,
    private val trigger: SyncTrigger,
) {
    private val mutex = Mutex()

    suspend fun settle() = mutex.withLock {
        dao.observeAll().first().filter { it.state == ReceiptUploadRow.SUBMITTED }.forEach { settle(it) }
    }

    /** 실패(`failed`)하면 다시 읽거나 원본을 볼 수 있도록 파일을 남긴다. */
    private suspend fun settle(row: ReceiptUploadRow) {
        val expired = row.createdAt < System.currentTimeMillis() - KEPT_MS
        val scan = scans.find(row.id)
        if (scan == null || scan.state != ReceiptScanState.DONE.value) {
            if (scan == null && expired) remove(row.id) // 다른 기기에서 지운 영수증
            return
        }
        if (!applyEdits(row, scan.payload) && !expired) return
        remove(row.id)
    }

    /** 아직 영수증을 받지 못했으면 false이다. 한 묶음에서 여러 장이 나오면 어느 영수증의 값인지 알 수 없어 적용하지 않는다. */
    private suspend fun applyEdits(row: ReceiptUploadRow, scanPayload: String): Boolean {
        val request = decodeOrNull(ReceiptScanCreateRequest.serializer(), row.request) ?: return true
        val fields = DraftFields.from(request.deviceDraft)
        if (fields.edited.isEmpty()) return true
        val id = decodeOrNull(ReceiptScan.serializer(), scanPayload)?.receiptIds?.singleOrNull() ?: return true
        val saved = receipts.find(id) ?: return false
        val receipt = decodeReceipt(saved.payload) ?: return true
        // 이미 거래로 저장한 영수증은 거래와 금액이 달라지므로 바꾸지 않는다.
        if (receipt.reviewState != ReceiptReviewState.NEEDS_REVIEW) return true
        val changes = fields.changesFor(receipt)
        if (changes.isNotEmpty()) {
            engine.save(LedgerEdits.updateReceipt(id, changes))
            trigger.request()
        }
        return true
    }

    private suspend fun remove(id: String) {
        dao.delete(id)
        files.delete(id)
    }

    private companion object {
        val KEPT_MS = TimeUnit.DAYS.toMillis(30)
    }
}

/** 저장된 JSON을 읽는다. 새 서버가 보낸 모르는 값이 있어 읽지 못하면 null이다. */
internal fun <T> decodeOrNull(serializer: KSerializer<T>, json: String): T? = try {
    ApiJson.decodeFromString(serializer, json)
} catch (_: SerializationException) {
    null
} catch (_: IllegalArgumentException) {
    null
}

@Module
@InstallIn(SingletonComponent::class)
abstract class ReceiptModule {
    @Binds
    abstract fun controller(queue: ReceiptQueue): ReceiptQueueController

    @Binds
    abstract fun starter(starter: WorkManagerReceiptStarter): ReceiptUploadStarter

    @Binds
    abstract fun reader(reader: MlKitReceiptReader): ReceiptReader
}
