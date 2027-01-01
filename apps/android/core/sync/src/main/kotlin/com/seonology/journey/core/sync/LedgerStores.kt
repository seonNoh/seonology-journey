package com.seonology.journey.core.sync

import com.seonology.journey.core.database.AccountDao
import com.seonology.journey.core.database.AccountRow
import com.seonology.journey.core.database.BudgetDao
import com.seonology.journey.core.database.BudgetRow
import com.seonology.journey.core.database.CategoryDao
import com.seonology.journey.core.database.CategoryRow
import com.seonology.journey.core.database.CategoryRuleDao
import com.seonology.journey.core.database.CategoryRuleRow
import com.seonology.journey.core.database.HouseholdSettingsDao
import com.seonology.journey.core.database.HouseholdSettingsRow
import com.seonology.journey.core.database.MerchantDao
import com.seonology.journey.core.database.MerchantRow
import com.seonology.journey.core.database.ReceiptDao
import com.seonology.journey.core.database.ReceiptRow
import com.seonology.journey.core.database.ReceiptScanDao
import com.seonology.journey.core.database.ReceiptScanRow
import com.seonology.journey.core.model.LedgerCalc
import com.seonology.journey.core.model.Money
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.contentOrNull
import javax.inject.Inject

/* 3단계의 항목. 거래는 `TransactionStore.kt`에 있다. */

/** 가구 설정의 JSON에는 번호가 없다. 변경 목록의 `id`를 그대로 쓴다. */
class HouseholdSettingsStore @Inject constructor(private val dao: HouseholdSettingsDao) : EntityStore {
    override val entity = Entities.HOUSEHOLD_SETTINGS
    override suspend fun get(id: String) = dao.find(id)?.let { parse(it.payload) }
    override suspend fun delete(id: String) = dao.delete(id)
    override suspend fun put(id: String, payload: JsonObject) = dao.save(
        HouseholdSettingsRow(
            id = id,
            baseCurrency = payload.text("base_currency") ?: Money.JPY,
            monthStartDay = payload.int("month_start_day") ?: 1,
            shareMode = payload.text("share_mode") ?: "equal",
            payload = payload.toString(),
        ),
    )
}

class LedgerAccountStore @Inject constructor(private val dao: AccountDao) : EntityStore {
    override val entity = Entities.ACCOUNT
    override suspend fun get(id: String) = dao.find(id)?.let { parse(it.payload) }
    override suspend fun delete(id: String) = dao.delete(id)
    override suspend fun put(id: String, payload: JsonObject) = dao.save(
        AccountRow(
            id = id,
            name = payload.text("name").orEmpty(),
            kind = payload.text("kind") ?: "cash",
            currency = payload.text("currency") ?: Money.JPY,
            ownerSub = payload.text("owner_sub"),
            visibility = payload.text("visibility") ?: "shared",
            inNetWorth = payload.flag("in_net_worth"),
            fxFeeBps = payload.int("fx_fee_bps") ?: 0,
            sortOrder = payload.int("sort_order") ?: DEFAULT_ORDER,
            closedAt = payload.text("closed_at"),
            balanceMinor = payload.long("balance_minor") ?: 0,
            balanceOn = payload.text("balance_on").orEmpty(),
            payload = payload.toString(),
        ),
    )
}

class CategoryStore @Inject constructor(private val dao: CategoryDao) : EntityStore {
    override val entity = Entities.CATEGORY
    override suspend fun get(id: String) = dao.find(id)?.let { parse(it.payload) }
    override suspend fun delete(id: String) = dao.delete(id)
    override suspend fun put(id: String, payload: JsonObject) = dao.save(
        CategoryRow(
            id = id,
            parentId = payload.text("parent_id"),
            code = payload.text("code").orEmpty(),
            nameKo = payload.text("name_ko").orEmpty(),
            nameJa = payload.text("name_ja").orEmpty(),
            flow = payload.text("flow") ?: "expense",
            costType = payload.text("cost_type") ?: "variable",
            icon = payload.text("icon").orEmpty(),
            sortOrder = payload.int("sort_order") ?: DEFAULT_ORDER,
            archived = payload.text("archived_at") != null,
            payload = payload.toString(),
        ),
    )

    /** 응답은 보관한 시각(`archived_at`)을, 요청은 `archived`를 쓴다. */
    override fun normalize(payload: JsonObject) = JsonObject(payload + ("archived" to JsonPrimitive(payload.text("archived_at") != null)))
}

class MerchantStore @Inject constructor(private val dao: MerchantDao) : EntityStore {
    override val entity = Entities.MERCHANT
    override suspend fun get(id: String) = dao.find(id)?.let { parse(it.payload) }
    override suspend fun delete(id: String) = dao.delete(id)
    override suspend fun put(id: String, payload: JsonObject) {
        val aliases = (payload["aliases"] as? JsonArray).orEmpty().mapNotNull { (it as? JsonPrimitive)?.contentOrNull }
        val names = listOfNotNull(payload.text("name"), payload.text("name_ko")) + aliases
        dao.save(
            MerchantRow(
                id = id,
                name = payload.text("name").orEmpty(),
                nameKo = payload.text("name_ko"),
                searchText = names.map(LedgerCalc::normalizeMerchant).filter { it.isNotEmpty() }.distinct().joinToString("\n"),
                regNo = payload.text("reg_no"),
                defaultCategoryId = payload.text("default_category_id"),
                payload = payload.toString(),
            ),
        )
    }
}

class CategoryRuleStore @Inject constructor(private val dao: CategoryRuleDao) : EntityStore {
    override val entity = Entities.CATEGORY_RULE
    override suspend fun get(id: String) = dao.find(id)?.let { parse(it.payload) }
    override suspend fun delete(id: String) = dao.delete(id)
    override suspend fun put(id: String, payload: JsonObject) = dao.save(
        CategoryRuleRow(
            id = id,
            field = payload.text("field") ?: "merchant",
            operator = payload.text("operator") ?: "equals",
            value = payload.text("value").orEmpty(),
            categoryId = payload.text("category_id").orEmpty(),
            scope = payload.text("scope"),
            priority = payload.int("priority") ?: DEFAULT_PRIORITY,
            source = payload.text("source") ?: "user",
            enabled = payload.flag("enabled"),
            payload = payload.toString(),
        ),
    )
}

/** 예산. 한 달이나 한 여행을 통째로 바꾸는 주소만 있어 대기열로 고치지 않고 `LedgerApi.replaceBudgets`를 부른다. */
class BudgetStore @Inject constructor(private val dao: BudgetDao) : EntityStore {
    override val entity = Entities.BUDGET
    override suspend fun get(id: String) = dao.find(id)?.let { parse(it.payload) }
    override suspend fun delete(id: String) = dao.delete(id)
    override suspend fun put(id: String, payload: JsonObject) = dao.save(
        BudgetRow(
            id = id,
            kind = payload.text("kind") ?: "monthly",
            month = payload.text("month"),
            tripId = payload.text("trip_id"),
            categoryId = payload.text("category_id"),
            ownerSub = payload.text("owner_sub"),
            amountMinor = payload.child("amount")?.long("minor") ?: 0,
            currency = payload.child("amount")?.text("currency") ?: Money.JPY,
            rollover = payload.text("rollover") ?: "none",
            carriedMinor = payload.long("carried_minor") ?: 0,
            payload = payload.toString(),
        ),
    )
}

class ReceiptScanStore @Inject constructor(private val dao: ReceiptScanDao) : EntityStore {
    override val entity = Entities.RECEIPT_SCAN
    override suspend fun get(id: String) = dao.find(id)?.let { parse(it.payload) }
    override suspend fun delete(id: String) = dao.delete(id)
    override suspend fun put(id: String, payload: JsonObject) = dao.save(
        ReceiptScanRow(
            id = id,
            state = payload.text("state") ?: "uploading",
            tripId = payload.text("trip_id"),
            private = payload.text("visibility") == "private",
            failureCode = payload.text("failure_code"),
            createdAtMs = payload.millis("created_at") ?: 0,
            payload = payload.toString(),
        ),
    )
}

/** 영수증. `payload`에 든 사진의 서명 주소는 만료되므로 상세 화면은 `LedgerApi.receipt`로 다시 읽는다. */
class ReceiptStore @Inject constructor(private val dao: ReceiptDao) : EntityStore {
    override val entity = Entities.RECEIPT
    override suspend fun get(id: String) = dao.find(id)?.let { parse(it.payload) }
    override suspend fun delete(id: String) = dao.delete(id)
    override suspend fun put(id: String, payload: JsonObject) = dao.save(
        ReceiptRow(
            id = id,
            scanId = payload.text("scan_id").orEmpty(),
            seq = payload.int("seq") ?: 0,
            transactionId = payload.text("transaction_id"),
            kind = payload.text("kind") ?: "sale",
            reviewState = payload.text("review_state") ?: "needs_review",
            merchantName = payload.text("merchant_name"),
            issuedOn = payload.text("issued_on"),
            totalMinor = payload.long("total_minor"),
            currency = payload.text("currency"),
            private = payload.text("visibility") == "private",
            createdAtMs = payload.millis("created_at") ?: 0,
            payload = payload.toString(),
        ),
    )
}

internal const val DEFAULT_ORDER = 1000
internal const val DEFAULT_PRIORITY = 100
