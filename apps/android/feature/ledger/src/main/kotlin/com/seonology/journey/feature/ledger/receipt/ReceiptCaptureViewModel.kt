package com.seonology.journey.feature.ledger.receipt

import android.net.Uri
import androidx.lifecycle.SavedStateHandle
import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.seonology.journey.api.model.ReceiptSource
import com.seonology.journey.core.database.MerchantDao
import com.seonology.journey.core.model.Uuid7
import dagger.assisted.Assisted
import dagger.assisted.AssistedFactory
import dagger.assisted.AssistedInject
import dagger.hilt.android.lifecycle.HiltViewModel
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Job
import kotlinx.coroutines.cancelAndJoin
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.stateIn
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import java.io.File
import java.io.IOException
import java.time.OffsetDateTime

data class CaptureUiState(
    val receipts: List<CapturedReceipt> = emptyList(),
    /** 휴대폰이 글자를 읽는 중인 영수증 */
    val reading: Set<String> = emptySet(),
    val importing: Boolean = false,
    /** 열 수 없던 사진의 수. 다음 사진을 더하면 0으로 돌아간다. */
    val unreadable: Int = 0,
    val private: Boolean = false,
    val saving: Boolean = false,
    /** 앞서 촬영했지만 보내지 못한 영수증 */
    val failed: List<FailedReceipt> = emptyList(),
) {
    val canSave get() = receipts.isNotEmpty() && !importing && !saving
}

/**
 * 촬영한 영수증을 모으고 임시 값을 보여 준다.
 * 사진을 더하거나 값을 고칠 때마다 파일과 대기열에 저장하므로 앱이 꺼져도 사라지지 않는다([ReceiptQueue.hold]).
 */
@HiltViewModel(assistedFactory = ReceiptCaptureViewModel.Factory::class)
class ReceiptCaptureViewModel @AssistedInject constructor(
    @Assisted private val tripId: String?,
    private val saved: SavedStateHandle,
    private val files: ReceiptFiles,
    private val queue: ReceiptQueue,
    private val reader: ReceiptReader,
    private val merchants: MerchantDao,
) : ViewModel() {
    @AssistedFactory
    interface Factory {
        fun create(tripId: String?): ReceiptCaptureViewModel
    }

    private val capture = MutableStateFlow(CaptureUiState(private = saved[PRIVATE] ?: false))
    val state: StateFlow<CaptureUiState> = combine(capture, queue.failed) { state, failed -> state.copy(failed = failed) }
        .stateIn(viewModelScope, SharingStarted.WhileSubscribed(5_000), capture.value)

    /** 사진을 더하고 합치는 일은 한 번에 하나씩 한다. 쪽 번호가 겹치지 않는다. */
    private val editing = Mutex()

    /** 나중에 저장한 값이 먼저 저장한 값으로 덮이지 않게 한다. */
    private val writing = Mutex()
    private val readers = mutableMapOf<String, Job>()

    init {
        viewModelScope.launch {
            editing.withLock {
                val restored = saved.get<ArrayList<String>>(IDS).orEmpty().mapNotNull { queue.held(it) }
                capture.update { it.copy(receipts = restored) }
                restored.filter { it.fields == DraftFields() }.forEach { read(it.id) }
            }
        }
        viewModelScope.launch {
            while (true) {
                delay(ReceiptQueue.HOLD_MS / 2)
                capture.value.receipts.forEach { hold(it.id) }
            }
        }
    }

    private val options get() = CaptureOptions(tripId, capture.value.private)

    /**
     * 찍거나 고른 사진을 더한다. 한 장마다 새 영수증이 되고, [continued]이면 마지막 영수증의 다음 쪽이 된다.
     */
    fun add(uris: List<Uri>, source: ReceiptSource, continued: Boolean = false) {
        if (uris.isEmpty()) return
        capture.update { it.copy(importing = true, unreadable = 0) }
        viewModelScope.launch {
            editing.withLock {
                try {
                    uris.forEach { add(it, source, continued) }
                } finally {
                    capture.update { it.copy(importing = false) }
                }
            }
        }
    }

    private suspend fun add(uri: Uri, source: ReceiptSource, continued: Boolean) {
        val last = capture.value.receipts.lastOrNull().takeIf { continued }
        val id = last?.id ?: Uuid7.next()
        val page = files.import(uri, id, (last?.pages?.size ?: 0) + 1)
        if (page == null) {
            capture.update { it.copy(unreadable = it.unreadable + 1) }
            return
        }
        if (last == null) {
            setReceipts(capture.value.receipts + CapturedReceipt(id, OffsetDateTime.now(), listOf(page), source = source))
        } else {
            replace(id) { it.copy(pages = it.pages + page) }
        }
        hold(id)
        read(id)
    }

    /** 따로 찍은 사진을 앞 영수증에 잇는다. 스캐너에서 긴 영수증을 여러 장으로 찍은 경우에 쓴다. */
    fun joinPrevious(id: String) = edit {
        val receipts = capture.value.receipts
        val at = receipts.indexOfFirst { it.id == id }
        if (at < 1) return@edit
        val previous = receipts[at - 1]
        val moved = receipts[at].pages.mapIndexed { index, page -> files.copy(page, previous.id, previous.pages.size + index + 1) }
        val joined = previous.copy(pages = previous.pages + moved)
        setReceipts(receipts.filter { it.id != id }.map { if (it.id == previous.id) joined else it })
        hold(previous.id)
        readers.remove(id)?.cancel()
        writing.withLock { queue.discard(id) }
        read(previous.id)
    }

    fun remove(id: String) = edit {
        readers.remove(id)?.cancel()
        setReceipts(capture.value.receipts.filter { it.id != id })
        writing.withLock { queue.discard(id) }
    }

    /** 사용자가 고친 칸은 [field]로 기록해 두고, 뒤에 읽은 값으로 바꾸지 않는다. */
    fun editField(id: String, field: DraftField, edited: DraftFields.() -> DraftFields) {
        replace(id) { it.copy(fields = it.fields.edit(field, edited)) }
        viewModelScope.launch { hold(id) }
    }

    fun setPrivate(private: Boolean) {
        saved[PRIVATE] = private
        capture.update { it.copy(private = private) }
        viewModelScope.launch { capture.value.receipts.forEach { hold(it.id) } }
    }

    fun resend(id: String) {
        viewModelScope.launch { queue.resend(id) }
    }

    fun discardFailed(id: String) {
        viewModelScope.launch { queue.discard(id) }
    }

    /** 대기열 등록과 작업 예약이 끝난 뒤에 [onSaved]를 부른다. 그 뒤에는 화면과 앱을 닫아도 전송이 이어진다. */
    fun save(onSaved: () -> Unit) {
        if (!capture.value.canSave) return
        capture.update { it.copy(saving = true) }
        viewModelScope.launch {
            try {
                editing.withLock {
                    readers.values.forEach { it.cancel() }
                    writing.withLock { queue.send(capture.value.receipts, options) }
                    setReceipts(emptyList())
                }
                onSaved()
            } finally {
                capture.update { it.copy(saving = false) }
            }
        }
    }

    /** 저장하지 않고 닫는다. */
    fun discardAll(onDone: () -> Unit) = edit {
        val ids = capture.value.receipts.map { it.id }
        readers.values.forEach { it.cancel() }
        setReceipts(emptyList())
        writing.withLock { ids.forEach { queue.discard(it) } }
        onDone()
    }

    private fun edit(block: suspend () -> Unit) {
        viewModelScope.launch {
            editing.withLock {
                try {
                    block()
                } catch (e: CancellationException) {
                    throw e
                } catch (_: IOException) {
                    capture.update { it.copy(unreadable = it.unreadable + 1) } // 저장 공간이 모자라 복사하지 못했다. 원래 영수증은 그대로이다
                }
            }
        }
    }

    private fun setReceipts(receipts: List<CapturedReceipt>) {
        saved[IDS] = ArrayList(receipts.map { it.id })
        capture.update { it.copy(receipts = receipts) }
    }

    private fun replace(id: String, change: (CapturedReceipt) -> CapturedReceipt) =
        capture.update { state -> state.copy(receipts = state.receipts.map { if (it.id == id) change(it) else it }) }

    private suspend fun hold(id: String) = writing.withLock {
        capture.value.receipts.find { it.id == id }?.let { queue.hold(it, options) }
    }

    /** 글자를 읽어 임시 값을 채운다. 읽지 못해도 저장할 수 있다. */
    private fun read(id: String) {
        val previous = readers.remove(id)
        readers[id] = viewModelScope.launch {
            previous?.cancelAndJoin() // 앞의 읽기가 끝나면서 「읽는 중」을 지우지 않게 한다
            capture.update { it.copy(reading = it.reading + id) }
            try {
                val pages = capture.value.receipts.find { it.id == id }?.pages.orEmpty().filter { it.mimeType != PDF }
                val fields = ReceiptTextFields.read(reader.read(pages.map { File(it.path) }))
                val named = fields.copy(merchantName = fields.regNo?.let { regNo -> merchants.observeAll().first().find { it.regNo == regNo }?.name })
                replace(id) { it.copy(fields = it.fields.fill(named)) }
                hold(id)
            } finally {
                capture.update { it.copy(reading = it.reading - id) }
            }
        }
    }

    private companion object {
        const val IDS = "receipt_ids"
        const val PRIVATE = "receipt_private"
    }
}
