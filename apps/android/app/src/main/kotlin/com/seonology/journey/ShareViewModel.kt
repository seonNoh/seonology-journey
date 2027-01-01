package com.seonology.journey

import android.content.Context
import android.graphics.Bitmap
import android.graphics.Color
import android.graphics.pdf.PdfRenderer
import android.net.Uri
import android.os.ParcelFileDescriptor
import android.provider.OpenableColumns
import androidx.core.graphics.createBitmap
import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.seonology.journey.core.database.TripDao
import com.seonology.journey.core.database.TripRow
import com.seonology.journey.core.media.ShareMediaHelper
import com.seonology.journey.core.media.ShareResult
import com.seonology.journey.core.model.Uuid7
import com.seonology.journey.feature.ledger.receipt.CaptureOptions
import com.seonology.journey.feature.ledger.receipt.ReceiptFiles
import com.seonology.journey.feature.ledger.receipt.ReceiptQueue
import com.seonology.journey.feature.ledger.receipt.ReceiptReader
import com.seonology.journey.feature.ledger.receipt.RecognizedText
import com.seonology.journey.feature.places.record.PlaceLinks
import com.seonology.journey.feature.trips.TripSelection
import dagger.hilt.android.lifecycle.HiltViewModel
import dagger.hilt.android.qualifiers.ApplicationContext
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.async
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import java.io.File
import java.io.IOException
import java.time.LocalDate
import javax.inject.Inject

/** 공유받은 파일 하나. [kind]가 null이면 아직 글자를 읽는 중이다. [text]는 사진에서 읽은 글이고, 읽지 않았으면 null이다. */
data class ShareItem(val uri: Uri, val mimeType: String, val name: String? = null, val kind: ShareKind? = null, val text: RecognizedText? = null)

/** 저장한 결과. 받지 않은 종류는 0이거나 null이다. [place]는 이어서 장소를 찾을 글이며, 읽은 글이 없으면 비어 있다. */
data class ShareOutcome(val receipts: Int = 0, val failedReceipts: Int = 0, val photos: ShareResult? = null, val place: String? = null)

data class ShareState(
    val items: List<ShareItem> = emptyList(),
    /** 사진을 넣을 여행의 이름 */
    val tripTitle: String? = null,
    val saving: Boolean = false,
    val outcome: ShareOutcome? = null,
) {
    /** 저장할 수 있는 것이 하나라도 있고, 모두 구분이 끝났을 때 저장한다. */
    val ready: Boolean get() = !saving && items.all { it.kind != null } && items.any { it.kind?.savable == true }

    fun uris(kind: ShareKind): List<Uri> = items.filter { it.kind == kind }.map { it.uri }

    /** 사람이 고른 종류. 저장하기 시작하면 바꾸지 않는다. */
    fun choose(uri: Uri, kind: ShareKind): ShareState = if (saving) this else set(uri) { it.copy(kind = kind) }

    /** 글자를 읽어 정한 종류. 그사이에 사람이 고른 값은 덮지 않는다. */
    fun recognized(uri: Uri, kind: ShareKind, text: RecognizedText? = null): ShareState = set(uri) { it.copy(kind = it.kind ?: kind, text = text) }

    private fun set(uri: Uri, edit: (ShareItem) -> ShareItem) = copy(items = items.map { if (it.uri == uri) edit(it) else it })
}

/** 공유받은 사진과 PDF의 글자를 읽는다. 줄인 사본을 만들어 읽고, 읽은 뒤에는 바로 지운다. PDF는 첫 쪽만 읽는다. */
class ShareTextReader @Inject constructor(private val files: ReceiptFiles, private val reader: ReceiptReader) {
    suspend fun read(uri: Uri): RecognizedText {
        val id = Uuid7.next()
        return try {
            val page = files.import(uri, id, 1) ?: return RecognizedText()
            val image = if (page.mimeType == ShareKind.PDF) firstPage(File(page.path)) else File(page.path)
            if (image == null) RecognizedText() else reader.read(listOf(image))
        } finally {
            withContext(NonCancellable) { files.delete(id) }
        }
    }

    /** 암호가 걸렸거나 깨진 PDF이면 null이다. */
    private suspend fun firstPage(pdf: File): File? = withContext(Dispatchers.IO) {
        try {
            ParcelFileDescriptor.open(pdf, ParcelFileDescriptor.MODE_READ_ONLY).use { descriptor ->
                PdfRenderer(descriptor).use { document ->
                    document.openPage(0).use { page ->
                        val long = maxOf(page.width, page.height)
                        val bitmap = createBitmap(maxOf(1, page.width * LONG_SIDE / long), maxOf(1, page.height * LONG_SIDE / long))
                        try {
                            bitmap.eraseColor(Color.WHITE) // PDF의 바탕은 투명하다
                            page.render(bitmap, null, null, PdfRenderer.Page.RENDER_MODE_FOR_DISPLAY)
                            File(pdf.parentFile, "preview.jpg").also { file -> file.outputStream().use { bitmap.compress(Bitmap.CompressFormat.JPEG, QUALITY, it) } }
                        } finally {
                            bitmap.recycle()
                        }
                    }
                }
            }
        } catch (_: IOException) {
            null
        } catch (_: RuntimeException) {
            null // 암호가 걸렸거나(SecurityException) 쪽이 없거나 그릴 수 없는 문서
        }
    }

    private companion object {
        const val LONG_SIDE = 2_000
        const val QUALITY = 90
    }
}

/**
 * 공유받은 파일을 종류별로 나눠 저장한다.
 * 파일을 읽을 권한은 공유받은 화면이 살아 있는 동안만 유지되므로, [ShareState.outcome]이 나온 뒤에 화면을 닫는다.
 */
@HiltViewModel
class ShareViewModel @Inject constructor(
    @param:ApplicationContext private val context: Context,
    private val text: ShareTextReader,
    private val receipts: ReceiptQueue,
    private val media: ShareMediaHelper,
    private val selection: TripSelection,
    private val trips: TripDao,
) : ViewModel() {
    private val _state = MutableStateFlow(ShareState())
    val state: StateFlow<ShareState> = _state.asStateFlow()

    private var caption: String? = null

    /** 화면이 다시 만들어져도 한 번만 읽는다. [fallbackType]은 보낸 앱이 Intent에 적은 형식, [caption]은 파일과 함께 보낸 글이다. */
    fun open(uris: List<Uri>, fallbackType: String?, caption: String? = null) {
        if (_state.value.items.isNotEmpty()) return
        this.caption = caption
        val items = uris.mapIndexed { index, uri ->
            val type = (context.contentResolver.getType(uri) ?: fallbackType).orEmpty().lowercase()
            // 사진을 수십 장 공유하면 모두 읽는 데 오래 걸린다. 앞의 몇 장만 읽고 나머지는 사진으로 둔다.
            val skip = index >= READ_LIMIT || ShareKind.choices(type).size == 1
            ShareItem(uri, type, kind = if (skip) ShareKind.of(type, RecognizedText()) else null)
        }
        _state.value = ShareState(items)
        val names = viewModelScope.async {
            val found = withContext(Dispatchers.IO) { items.associate { it.uri to name(it.uri) } }
            _state.update { state -> state.copy(items = state.items.map { it.copy(name = found[it.uri]) }) }
            found
        }
        viewModelScope.launch {
            val title = selection.active.first()?.title
            _state.update { it.copy(tripTitle = title) }
        }
        viewModelScope.launch {
            for (item in items.filter { it.kind == null }) {
                if (_state.value.items.find { it.uri == item.uri }?.kind != null) continue // 읽기 전에 사람이 골랐다
                val text = read(item.uri)
                // 지도 주소는 하나이므로 첫 사진에만 쓴다. 나머지 사진은 그대로 여행에 올린다.
                val kind = ShareKind.of(item.mimeType, text, names.await()[item.uri], caption.takeIf { item == items.first() })
                _state.update { it.recognized(item.uri, kind, text) }
            }
        }
    }

    fun choose(uri: Uri, kind: ShareKind) = _state.update { it.choose(uri, kind) }

    fun save() {
        val state = _state.value
        if (!state.ready) return
        _state.update { it.copy(saving = true) }
        viewModelScope.launch {
            val receiptUris = state.uris(ShareKind.RECEIPT)
            val photoUris = state.uris(ShareKind.PHOTO)
            val added = if (receiptUris.isEmpty()) 0 else receipts.enqueueShared(receiptUris, CaptureOptions(tripId = ongoing()?.id))
            val photos = if (photoUris.isEmpty()) null else media.receive(photoUris, selection.active.first()?.id)
            val place = place(state.items.filter { it.kind == ShareKind.PLACE })
            _state.update { it.copy(outcome = ShareOutcome(added, receiptUris.size - added, photos, place)) }
        }
    }

    /** 장소로 고른 파일에서 읽은 글. 읽기 전에 골랐으면 권한이 남아 있는 지금 읽는다. 장소로 고른 것이 없으면 null이다. */
    private suspend fun place(items: List<ShareItem>): String? {
        if (items.isEmpty()) return null
        if (caption?.let(PlaceLinks::map) != null) return SharePlace.query(caption, emptyList())
        return SharePlace.query(caption, items.map { it.text ?: read(it.uri) })
    }

    /** 영수증은 오늘이 여행 기간일 때만 여행에 넣는다. 다음 여행을 보고 있었다고 오늘 산 물건을 그 여행에 넣지 않는다. */
    private suspend fun ongoing(): TripRow? {
        val today = LocalDate.now().toString()
        return trips.observeAll().first().find { today in it.startDate..it.endDate }
    }

    private suspend fun read(uri: Uri): RecognizedText = try {
        text.read(uri)
    } catch (e: CancellationException) {
        throw e
    } catch (_: Exception) {
        RecognizedText() // 읽지 못해도 사람이 골라 저장할 수 있다
    }

    private fun name(uri: Uri): String? = try {
        context.contentResolver.query(uri, arrayOf(OpenableColumns.DISPLAY_NAME), null, null, null)?.use { if (it.moveToFirst()) it.getString(0) else null }
    } catch (_: RuntimeException) {
        null // 이름을 알려 주지 않는 앱
    }

    private companion object {
        const val READ_LIMIT = 10
    }
}
