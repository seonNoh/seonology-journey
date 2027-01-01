package com.seonology.journey.feature.ledger.receipt

import androidx.lifecycle.SavedStateHandle
import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.seonology.journey.api.model.Receipt
import com.seonology.journey.api.model.ReceiptScan
import com.seonology.journey.api.model.ReceiptScanCreateRequest
import com.seonology.journey.api.model.ReceiptScanState
import com.seonology.journey.api.model.TransactionType
import com.seonology.journey.core.database.AccountDao
import com.seonology.journey.core.database.AccountRow
import com.seonology.journey.core.database.CategoryDao
import com.seonology.journey.core.database.CategoryRow
import com.seonology.journey.core.database.OutboxDao
import com.seonology.journey.core.database.OutboxEntry
import com.seonology.journey.core.database.ReceiptDao
import com.seonology.journey.core.database.ReceiptRow
import com.seonology.journey.core.database.ReceiptScanDao
import com.seonology.journey.core.database.ReceiptScanRow
import com.seonology.journey.core.database.ReceiptUploadDao
import com.seonology.journey.core.database.ReceiptUploadRow
import com.seonology.journey.core.database.TripDao
import com.seonology.journey.core.database.TripRow
import com.seonology.journey.core.network.ApiJson
import com.seonology.journey.core.network.LedgerApi
import com.seonology.journey.core.sync.Entities
import com.seonology.journey.core.sync.LedgerEdits
import com.seonology.journey.core.sync.LocalChange
import com.seonology.journey.core.sync.SyncEngine
import com.seonology.journey.core.sync.SyncTrigger
import dagger.assisted.Assisted
import dagger.assisted.AssistedFactory
import dagger.assisted.AssistedInject
import dagger.hilt.android.lifecycle.HiltViewModel
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.filterNotNull
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.flatMapLatest
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.flow.receiveAsFlow
import kotlinx.coroutines.flow.stateIn
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.jsonObject
import java.io.IOException

/** 분류, 계정, 여행의 이름을 고르는 목록 */
data class ReceiptChoices(
    val categories: List<CategoryRow> = emptyList(),
    val accounts: List<AccountRow> = emptyList(),
    val trips: List<TripRow> = emptyList(),
)

/** 저장하기 전의 화면 상태. 앱이 다시 만들어져도 이어서 고칠 수 있도록 보관한다. */
@Serializable
data class ReceiptForm(val edit: ReceiptEdit, val choice: ConfirmChoice) {
    override fun toString() = "ReceiptForm(***)"

    companion object {
        fun of(receipt: Receipt) = ReceiptForm(ReceiptEdit.of(receipt), ConfirmChoice.of(receipt))
    }
}

data class ReceiptView(
    /** 저장된 최신 값. 확정하거나 제외한 상태도 먼저 반영되어 있다. */
    val receipt: Receipt,
    val form: ReceiptForm,
    /** 이 가게에 간 횟수. 연결이 없거나 가게를 모르면 null이다. */
    val visits: Int? = null,
    val duplicate: Receipt? = null,
    /** 연결되면 보낼 변경이 있다. */
    val waiting: Boolean = false,
)

/** 아직 영수증이 되지 않은 사진 묶음 */
data class ScanView(
    val id: String,
    val status: ScanStatus,
    val failureCode: String? = null,
    val draft: DraftFields = DraftFields(),
    /** 휴대폰에 남아 있는 사진 */
    val photos: List<String> = emptyList(),
    val receiptIds: List<String> = emptyList(),
    val booking: Boolean = false,
    val duplicateOf: String? = null,
)

enum class ScanStatus { WAITING, READING, DONE, READ_FAILED, SEND_FAILED }

sealed interface ReceiptContent {
    data object Loading : ReceiptContent

    /** 지웠거나 볼 수 없는 영수증 */
    data object Missing : ReceiptContent
    data class Scan(val scan: ScanView) : ReceiptContent
    data class Loaded(val view: ReceiptView) : ReceiptContent
}

data class ReceiptUiState(val content: ReceiptContent = ReceiptContent.Loading, val choices: ReceiptChoices = ReceiptChoices(), val busy: Boolean = false)

/** 저장한 뒤에 알림 막대로 알릴 결과 */
enum class ReceiptMessage { SAVED, SAVED_TOTAL, DETACHED, EXCLUDED, WAITING, EDITS_WAITING, CONFLICT, FAILED, OFFLINE }

/**
 * 영수증 확인. [id]는 영수증의 번호이다. 사진 묶음의 번호를 받으면 전송과 인식의 상태를 보여 준다.
 *
 * 고친 칸을 먼저 보내고, 서버가 새 버전을 준 뒤에 확정한다. 확정은 버전이 맞아야 하므로 두 요청을 한꺼번에 대기열에 넣지 않는다.
 */
@OptIn(ExperimentalCoroutinesApi::class)
@HiltViewModel(assistedFactory = ReceiptViewModel.Factory::class)
class ReceiptViewModel @AssistedInject constructor(
    @Assisted private val id: String,
    private val saved: SavedStateHandle,
    private val receipts: ReceiptDao,
    private val scans: ReceiptScanDao,
    private val uploads: ReceiptUploadDao,
    private val outbox: OutboxDao,
    categories: CategoryDao,
    accounts: AccountDao,
    trips: TripDao,
    private val engine: SyncEngine,
    private val api: LedgerApi,
    private val queue: ReceiptQueue,
    private val trigger: SyncTrigger,
) : ViewModel() {
    @AssistedFactory
    interface Factory {
        fun create(id: String): ReceiptViewModel
    }

    /** 서버에서 따로 읽어 오는 값 */
    private data class Extra(val visits: Int? = null, val duplicate: Receipt? = null)

    /** 처음 동기화가 끝날 때까지는 없는 영수증이라고 하지 않는다. */
    private val searched = MutableStateFlow(false)
    private val busy = MutableStateFlow(false)
    private val extra = MutableStateFlow(Extra())
    private val form = MutableStateFlow(saved.get<String>(FORM)?.let { decodeOrNull(ReceiptForm.serializer(), it) })

    /** 고치기 시작할 때의 서버 값 */
    private var base: Receipt? = null

    private val messagesOut = Channel<ReceiptMessage>(Channel.BUFFERED)
    val messages: Flow<ReceiptMessage> = messagesOut.receiveAsFlow()

    private val receipt: Flow<Receipt?> = receipts.observeOne(id).map { row -> row?.let { decodeReceipt(it.payload) } }

    private val content: Flow<ReceiptContent> = receipt.distinctUntilChanged().flatMapLatest { receipt ->
        if (receipt == null) return@flatMapLatest scanContent()
        combine(form, extra, outbox.observeWaiting()) { form, extra, _ ->
            val shown = form ?: ReceiptForm.of(receipt)
            ReceiptContent.Loaded(ReceiptView(receipt, shown, extra.visits, extra.duplicate, waiting = outbox.forEntity(id).isNotEmpty()))
        }
    }

    private val choices = combine(categories.observeAll(), accounts.observeAll(), trips.observeAll()) { categories, accounts, trips ->
        ReceiptChoices(categories.filter { !it.archived }, accounts.filter { it.closedAt == null }, trips.sortedByDescending { it.startDate })
    }

    val state: StateFlow<ReceiptUiState> = combine(content, choices, busy, ::ReceiptUiState)
        .stateIn(viewModelScope, SharingStarted.WhileSubscribed(5_000), ReceiptUiState())

    init {
        viewModelScope.launch {
            // 다른 기기에서 고친 내용이 오면 최신 값으로 바꾼다. 내가 고치는 중이면 저장할 때 알린다.
            receipt.filterNotNull().distinctUntilChanged().collect { latest ->
                val current = form.value
                if (current != null && latest.version > current.edit.version && !busy.value && !dirty(current)) setForm(null)
            }
        }
        viewModelScope.launch { load() }
    }

    /** 저장된 값을 먼저 보여 주고, 사진의 주소와 방문 횟수처럼 서버에만 있는 값을 읽는다. */
    private suspend fun load() {
        if (receipts.find(id) == null && scans.find(id) == null) engine.run()
        searched.value = true
        val first = receipt.filterNotNull().first() // 묶음의 번호로 열었으면 여기서 기다린다
        refresh()
        val duplicate = first.duplicateOf?.let { attempt { api.receipt(it) } }
        extra.update { it.copy(duplicate = duplicate) }
        val visits = attempt { visits(first) }
        extra.update { it.copy(visits = visits) }
    }

    /** 사진의 서명 주소는 만료되므로 새로 읽는다. */
    fun reloadImages() {
        viewModelScope.launch { refresh() }
    }

    private suspend fun refresh() {
        val latest = attempt { api.receipt(id) } ?: return
        engine.refresh(Entities.RECEIPT, listOf(ApiJson.encodeToJsonElement(Receipt.serializer(), latest).jsonObject))
    }

    /** 영수증 응답에는 횟수가 없어 같은 가게의 지출을 센다. 한 쪽을 넘게 많으면 정확하지 않으므로 표시하지 않는다. */
    private suspend fun visits(receipt: Receipt): Int? {
        val merchant = receipt.merchantId ?: return null
        val name = receipt.merchantName ?: return null
        val date = receipt.issuedOn ?: return null
        if (receipt.kind != Receipt.Kind.SALE) return null
        val page = api.listTransactions(q = name, type = TransactionType.EXPENSE, to = date)
        if (page.nextCursor != null) return null
        return page.items.count { it.merchantId == merchant && it.id != receipt.transactionId } + 1
    }

    fun edit(change: (ReceiptEdit) -> ReceiptEdit) = changeForm { it.copy(edit = change(it.edit)) }
    fun choose(change: (ConfirmChoice) -> ConfirmChoice) = changeForm { it.copy(choice = change(it.choice)) }

    private fun changeForm(change: (ReceiptForm) -> ReceiptForm) {
        if (busy.value) return
        val shown = (state.value.content as? ReceiptContent.Loaded)?.view ?: return
        if (form.value == null) base = shown.receipt
        setForm(change(form.value ?: shown.form))
    }

    private fun setForm(next: ReceiptForm?) {
        form.value = next
        saved[FORM] = next?.let { ApiJson.encodeToString(ReceiptForm.serializer(), it) }
    }

    /** 서버의 칸을 고쳤는지. 앱이 다시 만들어져 처음 값을 모르면 고친 것으로 본다. */
    private fun dirty(form: ReceiptForm) = base?.let { form.edit.changes(it).isNotEmpty() } ?: true

    fun save(mode: SaveMode) = work {
        if (!flushed()) return@work ReceiptMessage.EDITS_WAITING
        val before = current() ?: return@work ReceiptMessage.FAILED
        val form = form.value ?: ReceiptForm.of(before)
        val changes = form.edit.changes(before, items = mode != SaveMode.TOTAL_ONLY || form.edit.linesReady)
        if (changes.isNotEmpty()) {
            if (before.version != form.edit.version) return@work conflict()
            when (deliver(LedgerEdits.updateReceipt(id, changes))) {
                Delivery.SENT -> rebase(form)
                Delivery.WAITING -> {
                    rebase(form)
                    return@work ReceiptMessage.EDITS_WAITING
                }

                Delivery.CONFLICT -> return@work conflict()
                Delivery.REJECTED -> return@work ReceiptMessage.FAILED
            }
        }
        val latest = current() ?: return@work ReceiptMessage.FAILED
        // 품목마다 고른 우리 부담은 서버에 없는 값이다. 고친 칸을 저장한 뒤에도 화면에서 고른 값으로 계산한다.
        val share = form.choice.ourShareMinor ?: form.edit.totalMinor?.let { ReceiptConfirm.shareOf(it, form.edit.lines) }
        when (deliver(LedgerEdits.confirmReceipt(id, ReceiptConfirm.body(latest, form.choice, share, mode)))) {
            Delivery.SENT -> {
                setForm(null)
                when (mode) {
                    SaveMode.ITEMS -> ReceiptMessage.SAVED
                    SaveMode.TOTAL_ONLY -> ReceiptMessage.SAVED_TOTAL
                    SaveMode.DETACH -> ReceiptMessage.DETACHED
                }
            }

            Delivery.WAITING -> ReceiptMessage.WAITING.also { setForm(null) }
            Delivery.CONFLICT -> conflict()
            Delivery.REJECTED -> ReceiptMessage.FAILED
        }
    }

    /** 가계부에서 제외 */
    fun exclude() = work {
        if (!flushed()) return@work ReceiptMessage.EDITS_WAITING
        when (deliver(LedgerEdits.rejectReceipt(id))) {
            Delivery.SENT -> ReceiptMessage.EXCLUDED.also { setForm(null) }
            Delivery.WAITING -> ReceiptMessage.WAITING
            Delivery.CONFLICT -> conflict()
            Delivery.REJECTED -> ReceiptMessage.FAILED
        }
    }

    /** 「다시 읽기」 */
    fun retryScan() = work {
        try {
            queue.retryScan(id)
            null
        } catch (e: CancellationException) {
            throw e
        } catch (_: IOException) {
            ReceiptMessage.OFFLINE
        } catch (_: Exception) {
            ReceiptMessage.FAILED
        }
    }

    /** 보내지 못한 영수증을 다시 보낸다. 같은 파일이 있다고 알린 영수증은 그래도 보낸다. */
    fun resend() = work {
        queue.resend(id)
        null
    }

    fun discardScan(onDone: () -> Unit) = work {
        queue.discard(id)
        onDone()
        null
    }

    /** 앞서 연결이 없어 보내지 못한 수정이 남아 있으면 먼저 보낸다. 수정보다 먼저 만든 버전으로 확정하면 서버가 거절한다. */
    private suspend fun flushed(): Boolean {
        if (outbox.forEntity(id).isEmpty()) return true
        engine.run()
        return outbox.forEntity(id).none { it.state == OutboxEntry.PENDING || it.state == OutboxEntry.SENDING }
    }

    /** 고친 칸을 저장한 뒤의 값을 새 기준으로 삼는다. 품목마다 고른 우리 부담은 서버에 없으므로 옮겨 온다. */
    private suspend fun rebase(form: ReceiptForm) {
        val latest = current() ?: return
        base = latest
        setForm(form.copy(edit = ReceiptEdit.of(latest).withOursFrom(form.edit)))
    }

    private fun conflict(): ReceiptMessage {
        setForm(null)
        return ReceiptMessage.CONFLICT
    }

    private fun work(block: suspend () -> ReceiptMessage?) {
        if (busy.value) return
        busy.value = true
        viewModelScope.launch {
            try {
                block()?.let { messagesOut.send(it) }
            } finally {
                busy.value = false
            }
        }
    }

    private suspend fun current(): Receipt? = receipts.find(id)?.let { decodeReceipt(it.payload) }

    private enum class Delivery { SENT, WAITING, CONFLICT, REJECTED }

    /** 저장하고 바로 보낸다. 연결이 없으면 대기열에 남아 나중에 전송된다. 거절된 변경은 남겨 두지 않고 화면을 되돌린다. */
    private suspend fun deliver(change: LocalChange): Delivery {
        engine.save(change)
        engine.run()
        val left = outbox.forEntity(id)
        if (left.isEmpty()) return Delivery.SENT
        val stopped = left.filter { it.state == OutboxEntry.CONFLICT || it.state == OutboxEntry.REJECTED }
        if (stopped.isEmpty()) {
            trigger.request() // 연결되면 이어서 보낸다
            return Delivery.WAITING
        }
        val conflict = stopped.any { it.state == OutboxEntry.CONFLICT || it.lastError in CHANGED }
        for (entry in stopped) {
            if (entry.state == OutboxEntry.CONFLICT) engine.choose(entry.opId, id, keepMine = false) else engine.discard(entry.opId, id)
        }
        if (conflict) refresh()
        return if (conflict) Delivery.CONFLICT else Delivery.REJECTED
    }

    private suspend fun <T> attempt(call: suspend () -> T): T? = try {
        call()
    } catch (e: CancellationException) {
        throw e
    } catch (_: Exception) {
        null // 연결이 없으면 저장된 값만 보여 준다
    }

    private fun scanContent(): Flow<ReceiptContent> =
        combine(scans.observeOne(id), uploads.observeAll(), receipts.observeScan(id), searched) { scan, uploads, receipts, searched ->
            val upload = uploads.find { it.id == id }
            if (scan == null && upload == null) return@combine if (searched) ReceiptContent.Missing else ReceiptContent.Loading
            ReceiptContent.Scan(scanView(scan, upload, receipts))
        }

    private suspend fun scanView(row: ReceiptScanRow?, upload: ReceiptUploadRow?, receipts: List<ReceiptRow>): ScanView {
        val scan = row?.let { decodeOrNull(ReceiptScan.serializer(), it.payload) }
        val draft = upload?.let { decodeOrNull(ReceiptScanCreateRequest.serializer(), it.request) }?.deviceDraft ?: scan?.deviceDraft
        return ScanView(
            id = id,
            status = when {
                row?.state == ReceiptScanState.DONE.value -> ScanStatus.DONE
                row?.state == ReceiptScanState.FAILED.value -> ScanStatus.READ_FAILED
                upload?.state == ReceiptUploadRow.FAILED -> ScanStatus.SEND_FAILED
                upload == null || upload.state == ReceiptUploadRow.SUBMITTED -> ScanStatus.READING
                else -> ScanStatus.WAITING
            },
            failureCode = row?.failureCode,
            draft = DraftFields.from(draft),
            photos = uploads.pages(id).filter { it.mimeType != PDF }.map { it.path },
            receiptIds = receipts.map { it.id },
            booking = scan?.docType == "booking",
            duplicateOf = upload?.lastError?.takeIf { it.startsWith(ReceiptUploadRunner.DUPLICATE) }?.removePrefix(ReceiptUploadRunner.DUPLICATE),
        )
    }

    private companion object {
        const val FORM = "receipt_form"

        /** `SyncEngine`이 버전 충돌로 거절한 요청에 남기는 이유 */
        val CHANGED = setOf("changed", "conflict")
    }
}
