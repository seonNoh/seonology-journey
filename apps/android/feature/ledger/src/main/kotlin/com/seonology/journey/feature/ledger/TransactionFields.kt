package com.seonology.journey.feature.ledger

import com.seonology.journey.core.model.Money
import com.seonology.journey.core.sync.LedgerEdits
import com.seonology.journey.core.sync.LocalChange
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import java.time.LocalDate
import java.time.LocalTime
import java.time.ZoneId
import java.time.format.DateTimeFormatter

/** 나눈 분류 한 줄. [minor]는 거래의 통화이며 양수이다. */
data class SplitPart(val categoryId: String?, val minor: Long, val receiptItemId: String? = null, val memo: String? = null)

/** 거래의 저장 요청에 넣을 칸. 금액의 부호는 서버의 규칙과 같다. 계정에서 나간 돈은 음수, 지출 분류는 양수이다. */
object TransactionFields {
    private fun accountSign(type: String) = if (type == "expense") -1 else 1

    fun total(money: Money): JsonElement = moneyJson(money.minor, money.currency)

    /**
     * 한 계정으로 낸 금액. 보통은 계정만 보내고 서버가 환산한다.
     * 환율이 없는 통화는 엔 금액([yen])과 원래 금액을 함께 보낸다.
     */
    fun paidFrom(type: String, money: Money, accountId: String, yen: Long?): Map<String, JsonElement> {
        if (yen == null) return mapOf("account_id" to JsonPrimitive(accountId))
        val sign = accountSign(type)
        return mapOf(
            "entries" to JsonArray(
                listOf(
                    buildJsonObject {
                        put("account_id", accountId)
                        put("amount_minor", sign * yen)
                        put("original", moneyJson(sign * money.minor, money.currency))
                    },
                ),
            ),
        )
    }

    /** 이미 나눈 거래는 `splits`로 고쳐야 상대가 나눈 금액을 고친 충돌을 찾는다. [money]는 거래의 금액이다. */
    fun category(type: String, money: Money, categoryId: String, wasSplit: Boolean): JsonObject =
        if (wasSplit) splits(type, listOf(SplitPart(categoryId, money.minor))) else JsonObject(mapOf("category_id" to JsonPrimitive(categoryId)))

    fun splits(type: String, parts: List<SplitPart>): JsonObject = JsonObject(
        mapOf(
            "splits" to JsonArray(
                parts.map { part ->
                    buildJsonObject {
                        put("category_id", part.categoryId)
                        put("amount_minor", -accountSign(type) * part.minor)
                        part.receiptItemId?.let { put("receipt_item_id", it) }
                        part.memo?.let { put("memo", it) }
                    }
                },
            ),
        ),
    )

    /** 우리 지출. [bps]가 비어 있으면 비율을 보내지 않고 서버가 가구 설정을 쓴다. */
    fun ours(bps: Map<String, Int>): JsonObject = JsonObject(
        buildMap {
            put("scope", JsonPrimitive("shared"))
            put("beneficiary_sub", JsonNull)
            if (bps.isNotEmpty()) put("shares", shares(bps))
        },
    )

    /** 한 사람의 개인 지출. [sub]는 물건을 쓰는 사람이다. */
    fun personal(sub: String?): JsonObject =
        JsonObject(mapOf("scope" to JsonPrimitive("personal"), "beneficiary_sub" to (sub?.let { JsonPrimitive(it) } ?: JsonNull)))

    fun shares(bps: Map<String, Int>): JsonArray =
        JsonArray(bps.map { (sub, share) -> buildJsonObject { put("user_sub", sub); put("share_bps", share) } })

    /** 나만 보는 거래는 나누지 않는다. */
    fun visibility(private: Boolean): JsonObject = JsonObject(
        if (private) {
            mapOf("visibility" to JsonPrimitive("private"), "scope" to JsonPrimitive("personal"), "beneficiary_sub" to JsonNull)
        } else {
            mapOf("visibility" to JsonPrimitive("shared"))
        },
    )

    /** 거래한 곳의 시각. 없는 시각(서머타임이 시작되는 때)은 뒤로 민다. */
    fun occurred(date: LocalDate, time: LocalTime, zone: String): JsonObject = JsonObject(
        mapOf(
            "occurred_at" to JsonPrimitive(date.atTime(time).atZone(ZoneId.of(zone)).format(DateTimeFormatter.ISO_OFFSET_DATE_TIME)),
            "occurred_tz" to JsonPrimitive(zone),
        ),
    )
}

/** 지출 입력에서 저장할 값. 기본값까지 모두 정해진 상태이다. */
data class NewExpense(
    val money: Money,
    val accountId: String,
    val categoryId: String,
    val date: LocalDate,
    val time: LocalTime,
    val zone: String,
    val merchantId: String? = null,
    val merchant: String? = null,
    val tripId: String? = null,
    val shared: Boolean = true,
    val private: Boolean = false,
    val note: String? = null,
    /** 환율이 없는 통화의 엔 금액 */
    val yen: Long? = null,
) {
    /** [bps]는 응답이 오기 전에 부담액을 보여 주는 데만 쓴다. 실제 비율은 서버가 가구 설정에서 정한다. */
    fun change(bps: Map<String, Int> = emptyMap()): LocalChange.Create {
        val total = TransactionFields.total(money)
        val type = JsonPrimitive("expense")
        val fields = buildMap<String, JsonElement> {
            put("type", type)
            putAll(TransactionFields.occurred(date, time, zone))
            put("total", total)
            putAll(TransactionFields.paidFrom("expense", money, accountId, yen))
            put("category_id", JsonPrimitive(categoryId))
            if (merchantId != null) put("merchant_id", JsonPrimitive(merchantId)) else put("merchant_name", text(merchant))
            put("trip_id", tripId?.let { JsonPrimitive(it) } ?: JsonNull)
            put("scope", JsonPrimitive(if (shared && !private) "shared" else "personal"))
            put("visibility", JsonPrimitive(if (private) "private" else "shared"))
            put("note", text(note))
        }
        val created = LedgerEdits.createTransaction(JsonObject(fields))
        return created.copy(
            shown = JsonObject(
                created.shown + buildMap<String, JsonElement> {
                    if (merchantId != null) put("merchant_name", text(merchant))
                    if (shared && !private && bps.isNotEmpty()) put("shares", TransactionFields.shares(bps))
                    if (yen != null) {
                        // 휴대폰은 이 통화를 환산하지 못한다. 직접 넣은 엔 금액으로 이미 계산한 거래로 표시한다(`TransactionAmounts`).
                        put("base_minor_jpy", JsonPrimitive(yen))
                        put("computed_for", JsonObject(mapOf("type" to type, "total" to total)))
                    }
                },
            ),
        )
    }
}
