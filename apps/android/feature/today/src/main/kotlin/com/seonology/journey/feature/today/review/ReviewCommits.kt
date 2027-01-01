package com.seonology.journey.feature.today.review

import com.seonology.journey.api.model.BatchResult
import com.seonology.journey.api.model.Receipt
import com.seonology.journey.api.model.ReceiptScan
import com.seonology.journey.api.model.Transaction
import com.seonology.journey.api.model.TransactionBatchRequest
import com.seonology.journey.api.model.VersionedId
import com.seonology.journey.core.database.OutboxDao
import com.seonology.journey.core.database.OutboxEntry
import com.seonology.journey.core.database.ReceiptDao
import com.seonology.journey.core.database.ReceiptScanDao
import com.seonology.journey.core.database.TransactionDao
import com.seonology.journey.core.database.VisitDao
import com.seonology.journey.core.database.VisitRow
import com.seonology.journey.core.model.VisitState
import com.seonology.journey.core.network.ApiJson
import com.seonology.journey.core.network.LedgerApi
import com.seonology.journey.core.network.patchBody
import com.seonology.journey.core.sync.Entities
import com.seonology.journey.core.sync.LedgerEdits
import com.seonology.journey.core.sync.PlaceEdits
import com.seonology.journey.core.sync.PlaceStore
import com.seonology.journey.core.sync.SyncEngine
import com.seonology.journey.core.sync.SyncTrigger
import kotlinx.coroutines.CancellationException
import kotlinx.serialization.KSerializer
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.jsonObject
import retrofit2.HttpException
import java.io.IOException
import javax.inject.Inject

enum class ReviewProblem {
    /** 인터넷이 있어야 하는 일 */
    OFFLINE,

    /** 카드를 본 뒤에 상대가 고쳤다. 최신 내용을 보고 다시 고르게 한다. */
    CHANGED,

    /** 먼저 저장한 수정을 아직 보내지 못했다. */
    UNSENT,
    FAILED,
    ;

    companion object {
        fun of(error: Exception): ReviewProblem = when (error) {
            is ReviewException -> error.problem
            is HttpException -> if (error.code() == 409) CHANGED else FAILED
            is IOException -> OFFLINE
            else -> FAILED
        }
    }
}

class ReviewException(val problem: ReviewProblem) : Exception(problem.name)

/**
 * 되돌리기 시간이 지난 뒤에 실제로 저장하는 일.
 * 영수증과 방문의 확정과 제외, 상대에게 묻기, 거래 삭제는 전송 대기열에 넣으므로 인터넷이 없어도 된다.
 * 거래의 확정은 여러 건 처리 주소로만 보낼 수 있어 인터넷이 있어야 한다.
 */
class ReviewCommits @Inject constructor(
    private val engine: SyncEngine,
    private val trigger: SyncTrigger,
    private val outbox: OutboxDao,
    private val receipts: ReceiptDao,
    private val scans: ReceiptScanDao,
    private val transactions: TransactionDao,
    private val visits: VisitDao,
    private val places: PlaceStore,
    private val api: LedgerApi,
) {
    /** [byItem]이 false이면 합계만 저장한다. */
    suspend fun confirm(entry: ReviewEntry, choice: ReviewChoice, byItem: Boolean) = when (entry.type) {
        ReviewType.RECEIPT -> confirmReceipt(entry, choice, byItem)
        ReviewType.TRANSACTION -> confirmTransaction(entry, choice)
        ReviewType.VISIT -> confirmVisit(entry, choice)
        ReviewType.FAILED, ReviewType.CARD_PLACE -> throw ReviewException(ReviewProblem.FAILED)
    }

    /** 고른 곳으로 방문을 확정한다. 처음 보는 장소는 휴대폰에 먼저 넣어 방문에 이전 이름이 남지 않게 한다. */
    private suspend fun confirmVisit(entry: ReviewEntry, choice: ReviewChoice) {
        val place = entry.place(choice) ?: throw ReviewException(ReviewProblem.FAILED)
        val visit = suggested(entry)
        place.row?.let { places.remember(it) }
        engine.save(PlaceEdits.confirmVisit(entry.id, place.id.takeIf { it != visit.placeId }))
        trigger.request()
    }

    /** 카드를 본 뒤에 상대가 확정했거나 제외했거나 사진이 합쳐진 방문이면 다시 확인하게 한다. */
    private suspend fun suggested(entry: ReviewEntry): VisitRow =
        visits.find(entry.id)?.takeIf { it.state == VisitState.SUGGESTED.value && parse(it.payload).version() == entry.version } ?: throw ReviewException(ReviewProblem.CHANGED)

    private suspend fun confirmReceipt(entry: ReviewEntry, choice: ReviewChoice, byItem: Boolean) {
        val receipt = unchanged(entry)
        requireSent(entry.id)
        engine.save(LedgerEdits.confirmReceipt(entry.id, ReviewModel.confirmation(receipt, choice, byItem)))
        trigger.request()
    }

    private suspend fun confirmTransaction(entry: ReviewEntry, choice: ReviewChoice) {
        val row = transactions.find(entry.id) ?: return
        if (parse(row.payload).version() != entry.version) throw ReviewException(ReviewProblem.CHANGED)
        requireSent(entry.id)
        var version = entry.version
        if (choice.categoryId != null && choice.categoryId != entry.defaultCategory) {
            batch(TransactionBatchRequest.Action.SET_CATEGORY, entry.id, version, choice.categoryId)
            version = api.transaction(entry.id).version
        }
        batch(TransactionBatchRequest.Action.CONFIRM, entry.id, version)
        // 이미 확정됐다. 새 내용을 바로 읽지 못해도 이어지는 동기화에서 들어온다.
        try {
            store(Entities.TRANSACTION, Transaction.serializer(), api.transaction(entry.id))
        } catch (e: CancellationException) {
            throw e
        } catch (_: Exception) {
            // 아래의 동기화가 대신한다
        }
        trigger.request()
    }

    private suspend fun batch(action: TransactionBatchRequest.Action, id: String, version: Int, categoryId: String? = null) {
        val result: BatchResult = api.batchTransactions(TransactionBatchRequest(action, listOf(VersionedId(id, version)), categoryId = categoryId))
        if (id !in result.succeeded) {
            trigger.request()
            throw ReviewException(ReviewProblem.CHANGED)
        }
    }

    /** 영수증은 가계부에서 빼고, 실패한 인식은 지우고, 거래는 휴지통으로 보낸다. 방문은 「방문 아님」으로 남겨 같은 신호로 다시 제안하지 않게 한다. */
    suspend fun reject(entry: ReviewEntry) {
        when (entry.type) {
            ReviewType.RECEIPT -> {
                val _ = unchanged(entry)
                requireSent(entry.id)
                engine.save(LedgerEdits.rejectReceipt(entry.id))
            }

            // 그사이에 로그아웃해 자료가 비었으면 아무것도 보내지 않는다.
            ReviewType.FAILED -> if (scans.find(entry.id) != null) engine.save(LedgerEdits.deleteScan(entry.id))
            ReviewType.TRANSACTION -> {
                val row = transactions.find(entry.id) ?: return
                if (parse(row.payload).version() != entry.version) throw ReviewException(ReviewProblem.CHANGED)
                engine.save(LedgerEdits.deleteTransaction(entry.id))
            }

            ReviewType.VISIT -> {
                val _ = suggested(entry)
                engine.save(PlaceEdits.rejectVisit(entry.id))
            }

            ReviewType.CARD_PLACE -> throw ReviewException(ReviewProblem.FAILED)
        }
        trigger.request()
    }

    /** 확인할 사람을 상대로 바꾼다. 영수증에는 이 칸이 없어 거래만 물을 수 있다. */
    suspend fun ask(entry: ReviewEntry) {
        val partner = entry.partner ?: throw ReviewException(ReviewProblem.FAILED)
        engine.save(LedgerEdits.updateTransaction(entry.id, patchBody("reviewer_sub" to JsonPrimitive(partner))))
        trigger.request()
    }

    /** 다시 인식한다. 결과를 기다리지 않는다. */
    suspend fun retry(entry: ReviewEntry) {
        store(Entities.RECEIPT_SCAN, ReceiptScan.serializer(), api.retryReceiptScan(entry.id))
        trigger.request()
    }

    /** 15분 뒤 만료되는 사진 주소를 새로 받는다. */
    suspend fun reloadImage(entry: ReviewEntry) = store(Entities.RECEIPT, Receipt.serializer(), api.receipt(entry.id))

    private suspend fun <T> store(entity: String, serializer: KSerializer<T>, item: T) =
        engine.refresh(entity, listOf(ApiJson.encodeToJsonElement(serializer, item).jsonObject))

    /** 카드를 본 뒤에 바뀐 영수증을 모르고 확정하지 않는다. */
    private suspend fun unchanged(entry: ReviewEntry): Receipt {
        val row = receipts.find(entry.id)?.takeIf { it.reviewState in OPEN }
        val receipt = row?.let { ReviewModel.decode(it.payload) }?.takeIf { it.version == entry.version }
        return receipt ?: throw ReviewException(ReviewProblem.CHANGED)
    }

    /**
     * 앞선 수정이 대기열에 있으면 그 수정을 보낸 뒤에 버전이 올라가 확정이 거절된다. 먼저 보내고 다시 누르게 한다.
     * 거절된 확정과 제외는 `SyncEngine.save`가 새 입력으로 바꾸므로 기다리지 않는다.
     */
    private suspend fun requireSent(id: String) {
        val waiting = outbox.forEntity(id).any { it.state != OutboxEntry.REJECTED || it.resource == null || it.resource == it.path }
        if (!waiting) return
        trigger.request()
        throw ReviewException(ReviewProblem.UNSENT)
    }

    private companion object {
        val OPEN = setOf("needs_review", "total_only")
    }
}
