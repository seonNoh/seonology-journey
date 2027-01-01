package com.seonology.journey.core.sync

import com.seonology.journey.core.model.FieldMerge
import com.seonology.journey.core.model.Uuid7
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonObjectBuilder
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import java.time.OffsetDateTime
import java.time.ZoneOffset

/**
 * 가계부와 영수증의 저장 요청. `SyncEngine.save`에 넘긴다.
 *
 * `fields`에는 서버의 칸 이름으로 바꿀 값만 넣는다. 값을 비울 때는 `JsonNull`을 넣는다(`:core:network`의 `patchBody`).
 * 2단계의 항목과 달리 만들기 요청의 본문에 `id`가 들어가고, 서버는 그 번호를 그대로 쓴다.
 */
object LedgerEdits {
    /**
     * 거래 추가. [fields]에는 `type`, `occurred_at`(시간대 포함), `occurred_tz`, `total`이 있어야 한다.
     * 지출, 수입, 환불은 `account_id`와 `category_id`만 넣으면 계정별, 분류별 금액을 만든다. 이체는 두 계정의 `entries`를 넣는다.
     */
    fun createTransaction(fields: JsonObject, id: String = Uuid7.next()) = create(Entities.TRANSACTION, id, "ledger/transactions", fields) {
        put("status", "posted")
        put("review_state", "confirmed")
        put("scope", "shared")
        put("visibility", "shared")
        put("one_off", false)
        put("base_minor_jpy", 0)
        for (list in listOf("tags", "entries", "splits", "shares", "receipt_ids", "media_ids", "capture_ids")) put(list, JsonArray(emptyList()))
    }

    /**
     * 거래 수정. 분류가 하나인 거래의 분류는 `category_id`로 바꾼다.
     * 여러 분류로 나눴거나 나눌 거래는 `splits`를, 여러 계정으로 낸 거래는 `entries`를 통째로 보낸다. 두 형식을 한 번에 넣지 않는다.
     */
    fun updateTransaction(id: String, fields: JsonObject): LocalChange.Update {
        require(!("category_id" in fields && "splits" in fields) && !("account_id" in fields && "entries" in fields)) { "같은 내용을 두 칸에 넣음" }
        return LocalChange.Update(Entities.TRANSACTION, id, "ledger/transactions/$id", fields)
    }

    fun deleteTransaction(id: String) = LocalChange.Delete(Entities.TRANSACTION, id, "ledger/transactions/$id")

    /** [fields]에는 `name`, `kind`, `currency`가 있어야 한다. 처음 잔액은 `opening_minor`, `opening_on`이다. */
    fun createAccount(fields: JsonObject, id: String = Uuid7.next()) = create(Entities.ACCOUNT, id, "ledger/accounts", fields) {
        put("visibility", "shared")
        put("in_net_worth", true)
        put("payment_month_offset", 1)
        put("fx_fee_bps", 0)
        put("sort_order", DEFAULT_ORDER)
        put("balance_minor", fields.long("opening_minor") ?: 0)
        put("balance_on", fields.text("opening_on") ?: OffsetDateTime.now().toLocalDate().toString())
    }

    fun updateAccount(id: String, fields: JsonObject) = LocalChange.Update(Entities.ACCOUNT, id, "ledger/accounts/$id", fields)

    /** [fields]에는 `code`, `name_ko`, `name_ja`, `flow`, `icon`이 있어야 한다. */
    fun createCategory(fields: JsonObject, id: String = Uuid7.next()) = create(Entities.CATEGORY, id, "ledger/categories", fields) {
        put("cost_type", "variable")
        put("sort_order", DEFAULT_ORDER)
    }

    fun updateCategory(id: String, fields: JsonObject) = LocalChange.Update(Entities.CATEGORY, id, "ledger/categories/$id", fields)

    fun updateMerchant(id: String, fields: JsonObject) = LocalChange.Update(Entities.MERCHANT, id, "ledger/merchants/$id", fields)

    /** [fields]에는 `field`, `operator`, `value`, `category_id`가 있어야 한다. */
    fun createRule(fields: JsonObject, id: String = Uuid7.next()) = create(Entities.CATEGORY_RULE, id, "ledger/rules", fields) {
        put("priority", DEFAULT_PRIORITY)
        put("source", "user")
        put("hits", 0)
        put("enabled", true)
    }

    fun updateRule(id: String, fields: JsonObject) = LocalChange.Update(Entities.CATEGORY_RULE, id, "ledger/rules/$id", fields)
    fun deleteRule(id: String) = LocalChange.Delete(Entities.CATEGORY_RULE, id, "ledger/rules/$id")

    /** [id]는 `HouseholdSettingsRow.id`이다. */
    fun updateHousehold(id: String, fields: JsonObject) = LocalChange.Update(Entities.HOUSEHOLD_SETTINGS, id, "household/settings", fields)

    /** 인식 결과 수정. `items`는 통째로 바뀐다. */
    fun updateReceipt(id: String, fields: JsonObject) = LocalChange.Update(Entities.RECEIPT, id, "receipts/$id", fields)

    /** 확인하고 거래로 저장. [fields]는 `ReceiptConfirmRequest`에서 `version`을 뺀 칸이다. 거래는 이어지는 변경 받기에서 들어온다. */
    fun confirmReceipt(id: String, fields: JsonObject = JsonObject(emptyMap())) = review(id, "confirm", fields, "confirmed")

    /** 가계부에서 제외 */
    fun rejectReceipt(id: String) = review(id, "reject", JsonObject(emptyMap()), "rejected")

    private fun review(id: String, action: String, body: JsonObject, state: String) =
        LocalChange.Action(Entities.RECEIPT, id, "receipts/$id", action, body, shown = buildJsonObject { put("review_state", state) })

    fun deleteScan(id: String) = LocalChange.Delete(Entities.RECEIPT_SCAN, id, "receipt-scans/$id")

    /** 본문에 번호를 넣어 보내는 만들기 요청. 장소의 항목(`PlaceEdits`)도 쓴다. */
    internal fun create(entity: String, id: String, path: String, fields: JsonObject, defaults: JsonObjectBuilder.() -> Unit): LocalChange.Create {
        val now = OffsetDateTime.now(ZoneOffset.UTC).toString()
        return LocalChange.Create(
            entity, id, path, JsonObject(fields + ("id" to JsonPrimitive(id))),
            // 서버의 응답이 오기 전까지 화면에 쓸 값. API 모델의 필수 칸을 채운다.
            shown = FieldMerge.overlay(
                buildJsonObject {
                    put("created_by", "")
                    put("version", 0)
                    put("created_at", now)
                    put("updated_at", now)
                },
                buildJsonObject(defaults),
            ),
        )
    }
}
