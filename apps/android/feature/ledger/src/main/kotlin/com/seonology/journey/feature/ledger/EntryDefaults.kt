package com.seonology.journey.feature.ledger

import com.seonology.journey.core.database.AccountRow
import com.seonology.journey.core.database.CategoryRuleRow
import com.seonology.journey.core.database.MerchantRow
import com.seonology.journey.core.database.TransactionRow
import com.seonology.journey.core.database.TripRow
import com.seonology.journey.core.model.LedgerCalc
import com.seonology.journey.core.model.Money
import com.seonology.journey.core.model.TripStatus
import java.time.Instant
import java.time.ZoneId

/** 기본값을 고를 때 참고하는 지난 지출. 최근 것부터 넣는다. */
data class PastSpending(
    val merchant: String?,
    val merchantId: String?,
    /** 여러 분류나 계정으로 나눈 거래는 null이다. */
    val categoryId: String?,
    val accountId: String?,
    val currency: String,
    val tripId: String?,
) {
    companion object {
        fun of(rows: List<TransactionRow>): List<PastSpending> = rows.filter { it.type == "expense" && it.status != "voided" }.map { row ->
            val payload = json(row.payload)
            PastSpending(row.merchant, payload.string("merchant_id"), payload.string("category_id"), payload.string("account_id"), row.currency, row.tripId)
        }
    }
}

/** 지출 입력의 기본값. 사용자가 고른 값이 없을 때만 쓴다. 웹의 `entry.ts`와 같은 순서이다. */
object EntryDefaults {
    /** 지금 여행 중인 여행. 날짜는 여행지의 시간대로 본다. */
    fun tripAt(now: Instant, trips: List<TripRow>): TripRow? = trips.filter { trip ->
        val today = runCatching { now.atZone(ZoneId.of(trip.timezone)).toLocalDate().toString() }.getOrNull()
        today != null && trip.startDate <= today && today <= trip.endDate
    }.minWithOrNull(compareBy({ it.status != TripStatus.ONGOING.value }, { it.startDate }, { it.id }))

    /** 여행지의 통화. 시간대로 알 수 없으면 그 여행에서 마지막에 쓴 통화이다. 여행이 아니면 휴대폰이 있는 나라의 통화이다. */
    fun currency(trip: TripRow?, past: List<PastSpending>, deviceZone: String, base: String?): String =
        trip?.let { Currencies.of(it.timezone) ?: past.find { spent -> spent.tripId == trip.id }?.currency }
            ?: Currencies.of(deviceZone) ?: base ?: Money.JPY

    /** 사람이 만든 규칙, 배운 규칙, 가게의 기본 분류, 같은 가게, 최근에 쓴 분류의 순서 */
    fun category(name: String, merchant: MerchantRow?, rules: List<CategoryRuleRow>, past: List<PastSpending>, book: LedgerBook): String? {
        val wanted = LedgerCalc.normalizeMerchant(merchant?.name ?: name)
        val rule = rules.takeIf { wanted.isNotEmpty() }.orEmpty().filter { it.enabled && it.field == "merchant" && matches(it, wanted) }
            .minWithOrNull(compareBy({ it.source != "user" }, { it.priority }, { it.id }))
        val same = if (wanted.isEmpty()) emptyList() else past.filter { LedgerCalc.normalizeMerchant(it.merchant.orEmpty()) == wanted }
        return (sequenceOf(rule?.categoryId, merchant?.defaultCategoryId) + same.asSequence().map { it.categoryId } + past.asSequence().map { it.categoryId })
            .firstOrNull { id -> book.category(id)?.let { !it.archived && it.flow in SPENDING_FLOWS } == true }
    }

    private fun matches(rule: CategoryRuleRow, name: String): Boolean {
        val value = LedgerCalc.normalizeMerchant(rule.value)
        return value.isNotEmpty() && when (rule.operator) {
            "equals" -> name == value
            "prefix" -> name.startsWith(value)
            else -> value in name
        }
    }

    /** 고를 수 있는 계정. 환율이 없는 통화는 엔 계정에만 저장할 수 있다. */
    fun accounts(currency: String, book: LedgerBook): List<AccountRow> =
        if (Currencies.needsYen(currency)) book.payable.filter { it.currency == Money.JPY } else book.payable

    /** 같은 가게, 같은 통화에서 마지막에 쓴 계정. 없으면 그 통화의 첫 계정이다. */
    fun account(name: String, currency: String, past: List<PastSpending>, choices: List<AccountRow>): String? {
        val ids = choices.map { it.id }.toSet()
        val wanted = LedgerCalc.normalizeMerchant(name)
        fun last(list: List<PastSpending>) = list.firstOrNull { it.accountId in ids }?.accountId
        return wanted.takeIf { it.isNotEmpty() }?.let { last(past.filter { spent -> LedgerCalc.normalizeMerchant(spent.merchant.orEmpty()) == it }) }
            ?: last(past.filter { it.currency == currency })
            ?: choices.find { it.currency == currency }?.id
            ?: choices.firstOrNull()?.id
    }

    /** 자주 간 가게. 많이 간 순서이고 같으면 최근 순서이다. */
    fun merchants(past: List<PastSpending>, limit: Int = 5): List<Pair<String?, String>> = past.filter { !it.merchant.isNullOrBlank() }
        .groupBy { it.merchantId ?: it.merchant.orEmpty() }.values
        .sortedByDescending { it.size }.take(limit)
        .map { visits -> visits.first().let { it.merchantId to it.merchant.orEmpty() } }
}
