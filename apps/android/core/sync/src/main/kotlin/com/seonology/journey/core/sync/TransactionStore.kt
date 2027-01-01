package com.seonology.journey.core.sync

import com.seonology.journey.core.database.AccountDao
import com.seonology.journey.core.database.TransactionDao
import com.seonology.journey.core.database.TransactionEntryRow
import com.seonology.journey.core.database.TransactionRow
import com.seonology.journey.core.database.TransactionSplitRow
import com.seonology.journey.core.model.FieldMerge
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import javax.inject.Inject
import kotlin.math.abs

/**
 * 거래. 요청은 `account_id`와 `category_id`를, 응답은 `entries`와 `splits`를 쓴다.
 * 두 형식을 비교할 수 있도록 서버의 값에 `account_id`와 `category_id`를 채우고([normalize]), 휴대폰에서 고친 값은
 * `entries`, `splits`, `base_minor_jpy`에 반영해 저장한다([put]). 합계가 서버의 응답을 기다리지 않고 바뀐다.
 */
class TransactionStore @Inject constructor(
    private val dao: TransactionDao,
    accounts: AccountDao,
    converter: JpyConverter,
) : EntityStore {
    private val amounts = TransactionAmounts(accounts, converter)

    override val entity = Entities.TRANSACTION

    override suspend fun get(id: String): JsonObject? = dao.find(id)?.let { parse(it.payload) }

    override suspend fun put(id: String, payload: JsonObject) {
        val full = withSingles(amounts.complete(payload))
        val entries = full.children("entries")
        val splits = full.children("splits")
        val total = full.child("total")
        val original = entries.singleOrNull()?.child("original")
        dao.replace(
            TransactionRow(
                id = id,
                type = full.text("type") ?: "expense",
                status = full.text("status") ?: "posted",
                bookedOn = full.text("booked_on").orEmpty(),
                baseMinorJpy = full.long("base_minor_jpy") ?: 0,
                merchant = full.text("merchant_name"),
                categoryId = splits.maxByOrNull { abs(it.long("base_minor_jpy") ?: 0) }?.text("category_id"),
                tripId = full.text("trip_id"),
                private = full.text("visibility") == "private",
                payload = full.toString(),
                currency = total?.text("currency") ?: "JPY",
                totalMinor = total?.long("minor") ?: full.long("base_minor_jpy") ?: 0,
                originalMinor = original?.long("minor")?.let(::abs),
                originalCurrency = original?.text("currency"),
                estimated = entries.any { it.text("amount_state") == "estimated" },
                reviewState = full.text("review_state") ?: "confirmed",
                occurredAt = full.text("occurred_at").orEmpty(),
                occurredTz = full.text("occurred_tz") ?: DEFAULT_ZONE,
                scope = full.text("scope") ?: "shared",
                oneOff = full.flag("one_off"),
                refundOf = full.text("refund_of"),
                hidden = full.text("deleted_at") != null,
            ),
            entries.mapIndexedNotNull { i, entry ->
                TransactionEntryRow(
                    transactionId = id,
                    position = i,
                    accountId = entry.text("account_id") ?: return@mapIndexedNotNull null,
                    amountMinor = entry.long("amount_minor") ?: 0,
                    baseMinorJpy = entry.long("base_minor_jpy") ?: 0,
                    originalMinor = entry.child("original")?.long("minor"),
                    originalCurrency = entry.child("original")?.text("currency"),
                    estimated = entry.text("amount_state") == "estimated",
                )
            },
            splits.mapIndexedNotNull { i, split ->
                TransactionSplitRow(
                    transactionId = id,
                    position = i,
                    categoryId = split.text("category_id") ?: return@mapIndexedNotNull null,
                    amountMinor = split.long("amount_minor") ?: 0,
                    currency = split.text("currency") ?: "JPY",
                    baseMinorJpy = split.long("base_minor_jpy") ?: 0,
                    receiptItemId = split.text("receipt_item_id"),
                    memo = split.text("memo"),
                )
            },
        )
    }

    override suspend fun delete(id: String) = dao.delete(id)

    override fun normalize(payload: JsonObject): JsonObject = TransactionAmounts.stamp(withSingles(payload))

    /** 계정이나 분류가 하나면 그 번호를, 여럿이거나 없으면 null을 맨 위에 둔다. */
    private fun withSingles(payload: JsonObject): JsonObject {
        fun single(list: String, key: String) = payload.children(list).singleOrNull()?.get(key) ?: JsonNull
        return JsonObject(
            payload + buildMap {
                if ("entries" in payload) put("account_id", single("entries", "account_id"))
                if ("splits" in payload) put("category_id", single("splits", "category_id"))
            },
        )
    }

    /** 분류 하나와 나눈 분류는 함께 보낼 수 없다. 나중에 고른 쪽만 남긴다. 계정도 같다. */
    override fun join(earlier: JsonObject, later: JsonObject): JsonObject =
        FieldMerge.overlay(JsonObject(earlier - later.keys.mapNotNull(ALTERNATIVES::get).toSet()), later)

    /** 금액, 계정, 분류를 고치면 다시 계산한 칸도 함께 되돌린다. */
    override fun baseKeys(fields: Set<String>): Set<String> = if (fields.any { it in AMOUNT_KEYS }) fields + AMOUNT_KEYS else fields

    private companion object {
        val ALTERNATIVES = mapOf("splits" to "category_id", "category_id" to "splits", "entries" to "account_id", "account_id" to "entries")
        val AMOUNT_KEYS = setOf("type", "total", "account_id", "category_id", "entries", "splits", "shares", "base_minor_jpy", TransactionAmounts.COMPUTED)
    }
}
