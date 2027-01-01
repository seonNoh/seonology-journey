package com.seonology.journey.feature.today.review

import com.seonology.journey.api.model.CountryCode
import com.seonology.journey.api.model.PlaceCandidate
import com.seonology.journey.api.model.Receipt
import com.seonology.journey.api.model.ReceiptCheck
import com.seonology.journey.api.model.ReviewItem
import com.seonology.journey.api.model.SavedPlace
import com.seonology.journey.api.model.Visit
import com.seonology.journey.core.database.CategoryRow
import com.seonology.journey.core.database.MerchantRow
import com.seonology.journey.core.database.PlanCardRow
import com.seonology.journey.core.database.ReceiptRow
import com.seonology.journey.core.database.ReceiptScanRow
import com.seonology.journey.core.database.ReceiptUploadPageRow
import com.seonology.journey.core.database.TransactionRow
import com.seonology.journey.core.database.VisitRow
import com.seonology.journey.core.model.Money
import com.seonology.journey.core.model.PlaceCategory
import com.seonology.journey.core.model.TimeText
import com.seonology.journey.core.model.VisitSource
import com.seonology.journey.core.network.ApiJson
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.intOrNull
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.put
import java.io.File
import java.time.OffsetDateTime
import java.time.ZoneId
import java.util.Base64
import kotlin.math.abs

/** 확인함의 종류. [CARD_PLACE]는 장소를 확실하게 찾지 못한 일정 카드이다. 결제 알림(`capture`)은 뒤 단계에서 추가한다. */
enum class ReviewType { RECEIPT, FAILED, TRANSACTION, VISIT, CARD_PLACE }

/** 읽기 어려웠거나 계산이 맞지 않아 사람이 볼 칸 */
enum class Suspect { MERCHANT, DATE, CURRENCY, TOTAL, ITEMS, TAX, PAYMENT }

/** 영수증의 첫 쪽. [data]는 서명 주소나 휴대폰에 있는 파일이다. 서명 주소는 바뀌므로 캐시는 [cacheKey]로 찾는다. */
data class ReviewImage(val data: Any, val cacheKey: String)

/** 같은 결제로 보이는 거래. 연결하지 않고 확정하면 거래가 둘이 된다. */
data class ReviewMatch(val transactionId: String, val merchant: String?, val date: String)

/** 방문한 곳의 후보 */
data class ReviewPlace(
    val id: String,
    val name: String,
    val nameKo: String? = null,
    val nameJa: String? = null,
    val address: String? = null,
    /** 휴대폰에 없는 장소의 행. 확정할 때 함께 저장하지 않으면 동기화될 때까지 방문에 이전 이름이 남는다. */
    val row: JsonObject? = null,
)

/** 확인할 방문. [time]은 방문한 곳의 시각이다. */
data class ReviewVisit(val time: String?, val source: VisitSource?, val placeId: String?, val places: List<ReviewPlace>)

data class ReviewEntry(
    val type: ReviewType,
    val id: String,
    val version: Int,
    val createdAt: Long,
    val title: String? = null,
    val titleKo: String? = null,
    val titleJa: String? = null,
    val amount: Money? = null,
    /** 외화 거래의 엔 금액 */
    val jpy: Money? = null,
    val jpyEstimated: Boolean = false,
    val income: Boolean = false,
    val refund: Boolean = false,
    val date: String? = null,
    val image: ReviewImage? = null,
    /** 분류 후보. 앞의 [ownCategories]개는 이 항목에서 읽은 분류이고 나머지는 자주 쓰는 분류이다. */
    val categories: List<String> = emptyList(),
    val ownCategories: Int = 0,
    /** 분류를 고르지 않으면 품목마다 나눠 저장한다. */
    val splitByItem: Boolean = false,
    val suspects: Set<Suspect> = emptySet(),
    /** 계산한 값과 적힌 값의 차이 */
    val gap: Money? = null,
    val itemCount: Int = 0,
    val totalOnly: Boolean = false,
    val duplicate: Boolean = false,
    val match: ReviewMatch? = null,
    val failureCode: String? = null,
    val tripId: String? = null,
    /** 상대에게 물을 수 있으면 상대의 식별자 */
    val partner: String? = null,
    /** 상대가 나에게 물어본 거래 */
    val askedMe: Boolean = false,
    val visit: ReviewVisit? = null,
) {
    val key: String = "${type.name}:$id"

    /** 합계나 통화를 읽지 못한 영수증은 고친 뒤에 확정한다. 방문은 장소까지 골라야 한다([place]). */
    val canConfirm: Boolean get() = type == ReviewType.TRANSACTION || type == ReviewType.RECEIPT && amount != null || type == ReviewType.VISIT

    /** 확정할 방문의 장소. 고르지 않았으면 첫 후보이고, 후보가 없으면 null이다. */
    fun place(choice: ReviewChoice): ReviewPlace? = choice.place ?: visit?.places?.firstOrNull()

    /** 분류를 고르지 않았을 때 저장될 분류 */
    val defaultCategory: String? get() = categories.firstOrNull().takeIf { ownCategories > 0 && !splitByItem }
}

/** 카드에서 고른 값. [categoryId]가 없으면 제안한 분류를, [place]가 없으면 방문의 첫 후보를 쓴다. */
data class ReviewChoice(val categoryId: String? = null, val link: Boolean = true, val place: ReviewPlace? = null)

/** 확인함을 만드는 데 쓰는 휴대폰의 자료 */
class ReviewSource(
    val receipts: List<ReceiptRow> = emptyList(),
    val scans: List<ReceiptScanRow> = emptyList(),
    val transactions: List<TransactionRow> = emptyList(),
    val categories: List<CategoryRow> = emptyList(),
    val merchants: List<MerchantRow> = emptyList(),
    /** 최근에 자주 쓴 분류 */
    val frequent: List<String> = emptyList(),
    val me: String? = null,
    val members: Set<String> = emptySet(),
    /** 이 휴대폰에서 찍은 영수증의 파일. 인식이 끝날 때까지 남아 있다. */
    val files: Map<String, List<ReceiptUploadPageRow>> = emptyMap(),
    /** `/review`가 알려 준 인식 실패와 사진 주소. 인터넷이 없으면 비어 있다. */
    val failures: Map<String, String?> = emptyMap(),
    /** 확인 전(`suggested`)인 방문 */
    val visits: List<VisitRow> = emptyList(),
    /** `/review`가 알려 준 일정 카드와 휴대폰에 저장된 그 카드. 인터넷이 없으면 비어 있다. */
    val cards: List<ReviewCardPlace> = emptyList(),
)

/** 장소를 확실하게 찾지 못한 일정 카드. 이 종류는 휴대폰의 자료로 구분할 수 없어 `/review?kind=card_place`로 받는다. */
data class ReviewCardPlace(val item: ReviewItem, val card: PlanCardRow)

object ReviewModel {
    const val CANDIDATES = 3

    /** 오래된 것부터. 금액의 계산과 공개 범위는 서버가 정한 결과를 그대로 쓴다. */
    fun entries(source: ReviewSource): List<ReviewEntry> {
        val expense = source.categories.filter { !it.archived && it.flow == "expense" }.map { it.id }.toSet()
        val income = source.categories.filter { !it.archived && it.flow == "income" }.map { it.id }.toSet()
        val receipts = source.receipts.map { receipt(it, expense, source.frequent) }
        // 영수증이 확인함에 있으면 그 영수증이 붙은 거래는 따로 보여 주지 않는다.
        val attached = source.receipts.mapNotNull { it.transactionId }.toSet()
        val merchants = source.merchants.associateBy { it.id }
        val transactions = source.transactions.filter { it.id !in attached }.mapNotNull { row ->
            transaction(row, if (row.type == "income") income else expense, merchants, source)
        }
        val failed = source.scans.filter { it.state == "failed" || it.id in source.failures }.map { failure(it, source) }
        val visits = source.visits.map(::visit)
        val cards = source.cards.filter { it.card.lat == null }.map(::cardPlace) // 그사이에 장소를 정한 카드는 뺀다
        return (receipts + transactions + failed + visits + cards).sortedWith(compareBy({ it.createdAt }, { it.id }))
    }

    private fun receipt(row: ReceiptRow, usable: Set<String>, frequent: List<String>): ReviewEntry {
        val receipt = decode(row.payload)
        val currency = row.currency
        val saved = receipt?.let(::savedCategories).orEmpty()
        val own = (saved + listOfNotNull(receipt?.suggested?.categoryId)).distinct().filter { it in usable }
        val failed = if (receipt == null) emptyList() else failedChecks(receipt)
        return ReviewEntry(
            type = ReviewType.RECEIPT,
            id = row.id,
            version = receipt?.version ?: 0,
            createdAt = row.createdAtMs,
            title = row.merchantName,
            titleKo = receipt?.merchantKo,
            amount = row.totalMinor?.let { minor -> currency?.let { Money(minor, it) } },
            refund = row.kind == "refund",
            date = row.issuedOn,
            image = receipt?.images?.minByOrNull { it.page }?.let { ReviewImage(it.url, "receipt:${row.id}:${it.page}") },
            categories = candidates(own, frequent, usable),
            ownCategories = own.size.coerceAtMost(CANDIDATES),
            splitByItem = saved.size > 1,
            suspects = suspects(row, receipt, failed),
            gap = failed.firstNotNullOfOrNull { check ->
                val expected = check.expectedMinor ?: return@firstNotNullOfOrNull null
                val actual = check.actualMinor ?: return@firstNotNullOfOrNull null
                val difference = abs(Math.subtractExact(expected, actual))
                currency?.takeIf { difference != 0L }?.let { Money(difference, it) }
            },
            itemCount = receipt?.items?.size ?: 0,
            totalOnly = row.reviewState == "total_only",
            duplicate = receipt?.duplicateOf != null,
            match = receipt?.takeIf { it.transactionId == null }?.suggested?.matches?.firstOrNull()
                ?.let { ReviewMatch(it.transactionId, it.merchantName, it.bookedOn) },
            tripId = receipt?.suggested?.tripId,
        )
    }

    private fun transaction(row: TransactionRow, usable: Set<String>, merchants: Map<String, MerchantRow>, source: ReviewSource): ReviewEntry? {
        val json = parse(row.payload)
        val reviewer = json.text("reviewer_sub")
        if (source.me != null && reviewer != null && reviewer != source.me) return null // 상대에게 물어본 거래
        val splits = json.children("splits").mapNotNull { it.text("category_id") }.distinct()
        val shopCategory = json.text("merchant_id")?.let { merchants[it] }?.defaultCategoryId
        val own = splits.filter { it in usable }
        val members = source.members + json.children("shares").mapNotNull { it.text("user_sub") }
        return ReviewEntry(
            type = ReviewType.TRANSACTION,
            id = row.id,
            version = json.version(),
            createdAt = json.text("created_at")?.let(::millis) ?: 0,
            title = row.merchant ?: json.text("note"),
            titleKo = json.text("merchant_name_ko"),
            amount = Money(row.totalMinor, row.currency),
            jpy = Money(row.baseMinorJpy, Money.JPY).takeIf { row.currency != Money.JPY },
            jpyEstimated = row.estimated,
            income = row.type == "income",
            refund = row.type == "refund",
            date = row.bookedOn,
            categories = candidates(own, listOfNotNull(shopCategory) + source.frequent, usable),
            ownCategories = own.size.coerceAtMost(CANDIDATES),
            splitByItem = splits.size > 1,
            tripId = row.tripId,
            // 개인 거래는 상대에게 보이지 않으므로 물을 수 없다.
            partner = members.firstOrNull { it.isNotBlank() && it != source.me }.takeIf { source.me != null && !row.private },
            askedMe = reviewer != null && reviewer == source.me,
        )
    }

    private fun failure(row: ReceiptScanRow, source: ReviewSource): ReviewEntry {
        val file = source.files[row.id].orEmpty().filter { it.mimeType.startsWith("image/") }.minByOrNull { it.page }
        val url = source.failures[row.id]
        return ReviewEntry(
            type = ReviewType.FAILED,
            id = row.id,
            version = parse(row.payload).version(),
            createdAt = row.createdAtMs,
            image = when {
                file != null -> ReviewImage(File(file.path), "scan-file:${row.id}:${file.page}")
                url != null -> ReviewImage(url, "scan:${row.id}")
                else -> null
            },
            failureCode = row.failureCode,
            tripId = row.tripId,
        )
    }

    /** 이미 정해진 장소가 있으면 첫 후보로 둔다. Google에만 있는 후보는 저장할 수 없으므로 뺀다. */
    private fun visit(row: VisitRow): ReviewEntry {
        val visit = runCatching { ApiJson.decodeFromString(Visit.serializer(), row.payload) }.getOrNull()
        val known = row.placeId?.takeIf { row.placeName.isNotBlank() }?.let { ReviewPlace(it, row.placeName) }
        val candidates = visit?.candidates.orEmpty().mapNotNull { place(it, row.areaCode) }
        val places = (listOfNotNull(known) + candidates).distinctBy { it.id }.take(CANDIDATES)
        return ReviewEntry(
            type = ReviewType.VISIT,
            id = row.id,
            version = visit?.version ?: 0,
            createdAt = row.arrivedAtMs,
            title = row.placeName.ifBlank { null },
            date = row.visitedOn,
            tripId = row.tripId,
            visit = ReviewVisit(visit?.let { TimeText.hourMinute(it.arrivedAt, it.timezone) }, VisitSource.of(row.source), row.placeId, places),
        )
    }

    /** 장소 자료에 있는 후보. [areaCode]는 방문한 시·군·구이며 나라를 정하는 데 쓴다. */
    fun place(candidate: PlaceCandidate, areaCode: String? = null): ReviewPlace? {
        val id = candidate.catalogId ?: return null
        val country = when {
            areaCode == null -> CountryCode.OTHER
            areaCode.startsWith("KR-") -> CountryCode.KR
            else -> CountryCode.JP
        }
        // 버전이 0이므로 서버가 보낸 장소로 바뀐다. 후보에는 자료의 출처가 없어 `source`는 자리를 채우는 값이다.
        val row = candidate.geom?.let { geom ->
            SavedPlace(
                id = id, source = SavedPlace.Source.OVERTURE, name = candidate.name, category = candidate.category ?: PlaceCategory.OTHER, countryCode = country, geom = geom,
                tags = emptyList(), hidden = false, visitCount = 0, againBy = emptyList(), wished = false, version = 0, address = candidate.address,
            )
        }
        return ReviewPlace(
            id, candidate.name.original, candidate.name.ko, candidate.name.ja, candidate.address, row?.let { ApiJson.encodeToJsonElement(SavedPlace.serializer(), it).jsonObject },
        )
    }

    private fun cardPlace(source: ReviewCardPlace) = ReviewEntry(
        type = ReviewType.CARD_PLACE,
        id = source.card.id,
        version = source.item.version,
        createdAt = millis(source.item.createdAt) ?: 0,
        title = source.card.title.ifBlank { source.item.title },
        date = source.card.startAt?.let { start -> runCatching { OffsetDateTime.parse(start).atZoneSameInstant(ZoneId.of(source.card.timezone)).toLocalDate().toString() }.getOrNull() },
        tripId = source.card.tripId,
    )

    /** 품목마다 나눠 저장할 때의 분류. 분류가 없는 품목은 제안한 분류로 저장한다. */
    private fun savedCategories(receipt: Receipt): List<String> {
        val suggested = receipt.suggested.categoryId
        if (receipt.items.isEmpty()) return listOfNotNull(suggested)
        return receipt.items.sortedBy { it.line }.mapNotNull { it.categoryId ?: suggested }.distinct()
    }

    private fun candidates(own: List<String>, frequent: List<String>, usable: Set<String>) =
        (own + frequent.filter { it in usable }).distinct().take(CANDIDATES)

    /** 서버의 `CheckReport.Failures`와 같다. 내세와 외세는 하나만 맞으면 되고, 둘이 섞인 영수증은 세율별 합계만 본다. */
    internal fun failedChecks(receipt: Receipt): List<ReceiptCheck> {
        val either = setOf(ReceiptCheck.Code.INCLUDED, ReceiptCheck.Code.EXCLUDED)
        val byRate = setOf(ReceiptCheck.Code.RATE_TOTAL, ReceiptCheck.Code.KOREA)
        val matched = receipt.checks.any { it.code in either && it.passed }
        val mixed = receipt.taxMode == Receipt.TaxMode.MIXED
        return receipt.checks.filterNot { it.passed || it.code in either && matched || mixed && it.code !in byRate }
    }

    private fun suspects(row: ReceiptRow, receipt: Receipt?, failed: List<ReceiptCheck>): Set<Suspect> = buildSet {
        receipt?.unsure?.mapNotNullTo(this, ::suspect)
        failed.mapTo(this) {
            when (it.code) {
                ReceiptCheck.Code.ITEMS, ReceiptCheck.Code.SUBTOTAL -> Suspect.ITEMS
                ReceiptCheck.Code.INCLUDED, ReceiptCheck.Code.EXCLUDED -> Suspect.TOTAL
                ReceiptCheck.Code.RATES, ReceiptCheck.Code.RATE_TOTAL, ReceiptCheck.Code.KOREA -> Suspect.TAX
                ReceiptCheck.Code.PAYMENTS -> Suspect.PAYMENT
            }
        }
        if (row.totalMinor == null) add(Suspect.TOTAL)
        if (row.currency == null) add(Suspect.CURRENCY)
        if (row.issuedOn == null) add(Suspect.DATE)
    }.sorted().toSet()

    /** 모델이 읽기 어렵다고 적은 칸의 경로. 예: `total`, `receipts[0].issued_date`, `items[3].amount` */
    private fun suspect(path: String): Suspect? {
        val field = path.trim().replace(RECEIPT_PATH, "")
        return when {
            field.startsWith("item") -> Suspect.ITEMS
            field.startsWith("merchant") || field.startsWith("branch") -> Suspect.MERCHANT
            field.startsWith("issued") -> Suspect.DATE
            field.startsWith("currency") -> Suspect.CURRENCY
            field == "total" || field == "total_minor" -> Suspect.TOTAL
            field.startsWith("tax") -> Suspect.TAX
            field.startsWith("payment") -> Suspect.PAYMENT
            else -> null
        }
    }

    /**
     * 확정 요청의 본문. 버전은 전송 대기열이 붙인다.
     *
     * 이미 거래에 연결된 영수증에 `transaction_id`를 빼고 보내면 서버가 새 거래로 나누므로 항상 넣는다.
     * [byItem]이 false이면 품목으로 나누지 않고 합계만 저장한다. 분류를 직접 골라도 나누지 않는다.
     */
    fun confirmation(receipt: Receipt, choice: ReviewChoice, byItem: Boolean): JsonObject {
        val target = receipt.transactionId ?: receipt.suggested.matches.firstOrNull()?.transactionId?.takeIf { choice.link }
        val split = byItem && choice.categoryId == null && receipt.items.isNotEmpty()
        val saved = savedCategories(receipt)
        val single = choice.categoryId ?: saved.singleOrNull() ?: receipt.suggested.categoryId ?: saved.firstOrNull()
        val category = single.takeIf { !split || receipt.items.any { it.categoryId == null } }
        return buildJsonObject {
            put("scope", if (receipt.visibility == Receipt.Visibility.PRIVATE) "personal" else receipt.suggested.scope.value)
            put("split_by_item", split)
            category?.let { put("category_id", it) }
            if (target != null) {
                put("transaction_id", target)
            } else {
                receipt.suggested.accountId?.let { put("account_id", it) }
                receipt.suggested.tripId?.let { put("trip_id", it) }
            }
        }
    }

    /**
     * 저장된 영수증을 읽는다. 품목을 고치고 아직 보내지 못했으면 `items`가 요청의 형식이라 `id`나 `line`이 없으므로 채운다.
     * 채우지 않으면 읽지 못해 버전과 사진이 빠지고, 내가 고친 영수증을 상대가 고친 것으로 안내한다.
     */
    fun decode(payload: String): Receipt? = runCatching {
        val json = ApiJson.parseToJsonElement(payload).jsonObject
        val items = (json["items"] as? JsonArray)?.mapIndexed { index, item ->
            JsonObject(mapOf("id" to JsonPrimitive("local-$index"), "line" to JsonPrimitive(index + 1)) + item.jsonObject)
        }
        ApiJson.decodeFromJsonElement(Receipt.serializer(), if (items == null) json else JsonObject(json + ("items" to JsonArray(items))))
    }.getOrNull()

    private fun millis(text: String): Long? = runCatching { OffsetDateTime.parse(text).toInstant().toEpochMilli() }.getOrNull()

    private val RECEIPT_PATH = Regex("""^receipts\[\d+]\.""")
}

/** 토큰의 `sub`. 거래의 확인할 사람과 비교하는 데만 쓰고 검증은 서버가 한다. */
internal fun subjectOf(token: String?): String? = runCatching {
    val claims = token?.split('.')?.getOrNull(1) ?: return null
    parse(String(Base64.getUrlDecoder().decode(claims))).text("sub")
}.getOrNull()

internal fun parse(text: String): JsonObject = runCatching { ApiJson.parseToJsonElement(text).jsonObject }.getOrDefault(JsonObject(emptyMap()))
internal fun JsonObject.text(key: String): String? = (this[key] as? JsonPrimitive)?.contentOrNull
internal fun JsonObject.version(): Int = (this["version"] as? JsonPrimitive)?.intOrNull ?: 0
internal fun JsonObject.children(key: String): List<JsonObject> = (this[key] as? JsonArray)?.filterIsInstance<JsonObject>().orEmpty()
