package com.seonology.journey.feature.today.review

import com.seonology.journey.api.model.ReviewItem
import com.seonology.journey.api.model.ReviewKind
import com.seonology.journey.core.database.CategoryDao
import com.seonology.journey.core.database.CategoryRow
import com.seonology.journey.core.database.HouseholdSettingsDao
import com.seonology.journey.core.database.MerchantDao
import com.seonology.journey.core.database.MerchantRow
import com.seonology.journey.core.database.PlanCardDao
import com.seonology.journey.core.database.ReceiptDao
import com.seonology.journey.core.database.ReceiptScanDao
import com.seonology.journey.core.database.ReceiptUploadDao
import com.seonology.journey.core.database.TransactionDao
import com.seonology.journey.core.database.VisitDao
import com.seonology.journey.core.network.LedgerApi
import com.seonology.journey.core.network.TokenSource
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.emitAll
import kotlinx.coroutines.flow.flatMapLatest
import kotlinx.coroutines.flow.flow
import kotlinx.coroutines.flow.flowOf
import kotlinx.coroutines.flow.flowOn
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.flow.update
import kotlinx.serialization.json.JsonObject
import java.time.LocalDate
import javax.inject.Inject
import javax.inject.Singleton

/** 분류의 한국어와 일본어 이름 */
data class CategoryName(val ko: String, val ja: String)

data class ReviewList(val entries: List<ReviewEntry>, val names: Map<String, CategoryName>)

/** 오늘 화면에 보여 줄 종류별 건수. 미룬 것도 센다. */
data class ReviewCounts(val receipts: Int = 0, val transactions: Int = 0, val failed: Int = 0, val visits: Int = 0, val cards: Int = 0) {
    val total: Int get() = receipts + transactions + failed + visits + cards
}

/** 휴대폰에 저장된 자료로 확인함을 만든다. 인터넷이 없어도 장소를 못 찾은 일정 카드를 빼면 같은 목록이 나온다. */
@OptIn(ExperimentalCoroutinesApi::class)
@Singleton
class ReviewInbox @Inject constructor(
    receipts: ReceiptDao,
    scans: ReceiptScanDao,
    transactions: TransactionDao,
    categories: CategoryDao,
    merchants: MerchantDao,
    household: HouseholdSettingsDao,
    visits: VisitDao,
    cards: PlanCardDao,
    private val uploads: ReceiptUploadDao,
    private val tokens: TokenSource,
    private val api: LedgerApi,
    queue: ReviewQueue,
) {
    private class Reference(val categories: List<CategoryRow>, val merchants: List<MerchantRow>, val members: Set<String>, val frequent: List<String>)

    private val failures = MutableStateFlow<Map<String, String?>>(emptyMap())
    private val me = MutableStateFlow<String?>(null)
    private val cardItems = MutableStateFlow<List<ReviewItem>>(emptyList())

    /** 서버가 알려 준 카드를 휴대폰의 카드와 짝짓는다. 여행 번호가 휴대폰에만 있고, 장소를 정하면 바로 빠져야 한다. */
    private val placeless: Flow<List<ReviewCardPlace>> = cardItems.flatMapLatest { items ->
        if (items.isEmpty()) return@flatMapLatest flowOf(emptyList())
        combine(items.map { item -> cards.observeOne(item.id).map { card -> card?.let { ReviewCardPlace(item, it) } } }) { found -> found.filterNotNull() }
    }

    private val reference = flow {
        val today = LocalDate.now()
        val used = transactions.observeCategoryTotals(today.minusDays(RECENT_DAYS).toString(), today.toString())
        val known = combine(categories.observeAll(), merchants.observeAll(), household.observe(), used) { rows, shops, settings, totals ->
            Reference(
                rows, shops,
                members = (settings?.let { parse(it.payload)["share_bps"] } as? JsonObject)?.keys.orEmpty(),
                frequent = totals.sortedByDescending { it.count }.map { it.categoryId },
            )
        }
        emitAll(known)
    }

    private val all: Flow<ReviewList> = combine(
        combine(receipts.observeNeedsReview(), scans.observeOpen(), transactions.observeNeedsReview()) { a, b, c -> Triple(a, b, c) },
        reference,
        failures,
        combine(visits.observeSuggested(), placeless, me) { a, b, c -> Triple(a, b, c) },
    ) { (receiptRows, scanRows, transactionRows), known, failed, (visitRows, cardRows, subject) ->
        val source = ReviewSource(
            receipts = receiptRows,
            scans = scanRows,
            transactions = transactionRows,
            categories = known.categories,
            merchants = known.merchants,
            frequent = known.frequent,
            me = subject,
            members = known.members,
            files = scanRows.filter { it.state == "failed" || it.id in failed }.associate { it.id to uploads.pages(it.id) },
            failures = failed,
            visits = visitRows,
            cards = cardRows,
        )
        ReviewList(ReviewModel.entries(source), known.categories.associate { it.id to CategoryName(it.nameKo, it.nameJa) })
    }

    /** 처리하는 중인 카드는 뺀다. */
    val list: Flow<ReviewList> = combine(all, queue.hidden) { list, hidden ->
        list.copy(entries = list.entries.filter { it.key !in hidden })
    }.distinctUntilChanged().flowOn(Dispatchers.Default)

    val counts: Flow<ReviewCounts> = list.map { list ->
        ReviewCounts(
            receipts = list.entries.count { it.type == ReviewType.RECEIPT },
            transactions = list.entries.count { it.type == ReviewType.TRANSACTION },
            failed = list.entries.count { it.type == ReviewType.FAILED },
            visits = list.entries.count { it.type == ReviewType.VISIT },
            cards = list.entries.count { it.type == ReviewType.CARD_PLACE },
        )
    }.distinctUntilChanged()

    /**
     * 로그인한 사람의 식별자를 읽는다. 토큰을 새로 받느라 오래 걸릴 수 있어 목록은 기다리지 않는다.
     * 알기 전에는 상대에게 물어본 거래도 목록에 나오고, 「상대에게 묻기」는 나오지 않는다.
     */
    suspend fun identify() {
        val token = try {
            tokens.current()
        } catch (e: CancellationException) {
            throw e
        } catch (_: Exception) {
            return // 인터넷이 없어 토큰을 새로 받지 못했다
        }
        me.value = subjectOf(token)
    }

    /**
     * 다른 기기에서 올린 영수증의 사진 주소와 10분 넘게 끝나지 않은 인식, 장소를 못 찾은 일정 카드를 서버에서 받는다.
     * 실패하면 받은 값을 그대로 쓴다.
     */
    suspend fun refresh() {
        listed(ReviewKind.RECEIPT_FAILED)?.let { items -> failures.value = items.associate { it.id to it.imageUrl } }
        // `card_place`를 모르는 API 모델로 빌드했으면 null이고, 그 종류는 받지 않는다.
        ReviewKind.decode(CARD_PLACE)?.let { listed(it) }?.let { cardItems.value = it }
    }

    private suspend fun listed(kind: ReviewKind): List<ReviewItem>? = try {
        api.listReview(kind = kind).items
    } catch (e: CancellationException) {
        throw e
    } catch (_: Exception) {
        null
    }

    /** 다시 읽기 시작한 인식을 실패 목록에서 뺀다. */
    fun reading(scanId: String) {
        failures.update { it - scanId }
    }

    private companion object {
        const val RECENT_DAYS = 90L
        const val CARD_PLACE = "card_place"
    }
}
