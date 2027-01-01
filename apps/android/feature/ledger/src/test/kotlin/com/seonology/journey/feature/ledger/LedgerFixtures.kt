package com.seonology.journey.feature.ledger

import com.seonology.journey.api.model.LedgerSummary
import com.seonology.journey.api.model.Transaction
import com.seonology.journey.core.database.AccountRow
import com.seonology.journey.core.database.BudgetRow
import com.seonology.journey.core.database.CategoryRow
import com.seonology.journey.core.database.CategoryRuleRow
import com.seonology.journey.core.database.HouseholdSettingsRow
import com.seonology.journey.core.database.TransactionRow
import com.seonology.journey.core.database.TripRow

/** 시험에 쓰는 지어낸 자료. 내 식별자는 `a`, 상대는 `b`이다. */
internal class LedgerFixtures(private val ja: Boolean = false) {
    fun t(ko: String, japanese: String) = if (ja) japanese else ko

    val categories = listOf(
        category("food", "식비", "食費", "utensils"), category("grocery", "장보기", "食料品", "shopping-basket", parent = "food"),
        category("move", "교통", "交通", "train-front"), category("rent", "주거", "住まい", "house", cost = "fixed"),
        category("tax", "세금", "税金", "landmark", flow = "non_consumption"), category("salary", "급여", "給与", "banknote", flow = "income"),
        category("old", "옛 분류", "古いカテゴリ", "circle", archived = true),
    )
    val accounts = listOf(
        account("bank", t("생활비 통장", "生活費の口座"), "bank"), account("card", t("내 카드", "自分のカード"), "credit_card", owner = "a", fee = 220),
        account("won", t("원화 통장", "ウォン口座"), "bank", currency = "KRW", owner = "a"),
        account("secret", t("비상금", "へそくり"), "cash", owner = "a", visibility = "private"),
        account("hers", t("상대 카드", "相手のカード"), "credit_card", owner = "b"),
    )
    val trip = TripRow("t1", t("겨울 온천 여행", "冬の温泉旅行"), "ongoing", "2020-12-12", "2020-12-16", "Asia/Tokyo", "{}")
    val household = household()
    val book = LedgerBook("a", categories, accounts, household, listOf(trip))

    fun household(mode: String = "equal", mine: Int = 5_000, startDay: Int = 1) = HouseholdSettingsRow(
        "h", "JPY", startDay, mode,
        """{"base_currency":"JPY","month_start_day":$startDay,"share_mode":"$mode","share_bps":{"a":$mine,"b":${10_000 - mine}},"income_gross":false,"version":1}""",
    )

    /** 맨 위의 `account_id`, `category_id`는 Room에 넣을 때 붙는 칸이다. [payload]의 칸은 덧붙인다. */
    fun row(
        id: String, merchant: String?, minor: Long, category: String = "food", on: String = "2020-12-14", type: String = "expense", currency: String = "JPY",
        jpy: Long = minor, trip: String? = null, account: String = "card", private: Boolean = false, more: String = "", splits: String? = null, shares: String = "[]",
    ): TransactionRow {
        val sign = if (type == "expense") 1 else -1
        val tripJson = trip?.let { "\"$it\"" }
        val name = merchant?.let { "\"$it\"" }
        val estimated = currency != "JPY"
        val state = if (estimated) "estimated" else "final"
        val payload = """{"id":"$id","type":"$type","status":"posted","review_state":"confirmed","occurred_at":"${on}T12:10:00+09:00","occurred_tz":"Asia/Tokyo",
            "booked_on":"$on","total":{"minor":$minor,"currency":"$currency"},"base_minor_jpy":$jpy,"scope":"${if (private) "personal" else "shared"}",
            "visibility":"${if (private) "private" else "shared"}","one_off":false,"tags":[],
            "entries":[{"id":"e","account_id":"$account","amount_minor":${-sign * jpy},"base_minor_jpy":${-sign * jpy},"amount_state":"$state"$more}],
            "splits":${splits ?: """[{"id":"s","category_id":"$category","amount_minor":${sign * minor},"currency":"$currency","base_minor_jpy":${sign * jpy}}]"""},
            "shares":$shares,"receipt_ids":[],"media_ids":[],"capture_ids":[],"created_by":"a","version":1,"created_at":"2020-12-14T03:10:00Z",
            "updated_at":"2020-12-14T03:10:00Z","merchant_name":$name,"trip_id":$tripJson,"account_id":"$account","category_id":"$category"}"""
        return TransactionRow(
            id, type, "posted", on, jpy, merchant, category, trip, private, payload, currency, minor, estimated = estimated,
            occurredAt = "${on}T12:10:00+09:00",
        )
    }

    fun transaction(row: TransactionRow): Transaction = decode<Transaction>(row.payload) ?: error("거래를 읽지 못했습니다: ${row.id}")

    companion object {
        fun category(
            id: String, ko: String, ja: String, icon: String, parent: String? = null, flow: String = "expense", cost: String = "variable", archived: Boolean = false,
        ) = CategoryRow(id, parent, id, ko, ja, flow, cost, icon, 0, archived, "{}")

        fun account(
            id: String, name: String, kind: String, currency: String = "JPY", owner: String? = null, visibility: String = "shared", fee: Int = 0, closed: String? = null,
        ) = AccountRow(
            id, name, kind, currency, owner, visibility, true, fee, 0, closed, 120_000, "2020-12-14",
            """{"name":"$name","visibility":"$visibility","in_net_worth":true,"fx_fee_bps":$fee,"payment_month_offset":1}""",
        )

        fun rule(id: String, value: String, category: String, operator: String = "contains", source: String = "user", priority: Int = 100, enabled: Boolean = true) =
            CategoryRuleRow(id, "merchant", operator, value, category, null, priority, source, enabled, """{"hits":3}""")

        fun budget(category: String?, minor: Long, owner: String? = null, carried: Long = 0, rollover: String = "none") =
            BudgetRow("b-$category-$owner", "monthly", "2020-12-01", null, category, owner, minor, "JPY", rollover, carried, "{}")

        /** 정기 지출과 예약금이 [fixedLeft]만큼 남은 서버의 요약 */
        fun summary(expense: Long = 150_000, budget: Long? = 300_000, fixedLeft: Long = 30_000, hidden: Int = 3): LedgerSummary = decode<LedgerSummary>(
            """{"month":"2020-12","from":"2020-12-01","to":"2020-12-31","income_minor_jpy":0,"expense_minor_jpy":$expense,"fixed_minor_jpy":0,"variable_minor_jpy":$expense,
            "spent_today_minor_jpy":0,"forecast_minor_jpy":0,"categories":[],"days":[],"people":[],"upcoming":[],"review_count":0,"hidden_count":$hidden
            ${if (budget == null) "" else ""","budget_minor_jpy":$budget,"remaining_minor_jpy":${budget - expense - fixedLeft}"""}}""",
        )!!
    }
}
