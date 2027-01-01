package com.seonology.journey.core.sync

import com.seonology.journey.core.database.AccountDao
import com.seonology.journey.core.model.LedgerCalc
import com.seonology.journey.core.model.Money
import com.seonology.journey.core.model.Uuid7
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonObjectBuilder
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import java.time.OffsetDateTime
import java.time.ZoneId

/**
 * 휴대폰에서 고친 거래의 계정별, 분류별 금액을 다시 계산한다. 서버의 응답이 오면 서버의 값으로 바뀐다.
 *
 * - 맨 위의 `total`, `type`, `account_id`, `category_id`를 고쳤으면 그 값에 맞춰 `entries`, `splits`, `base_minor_jpy`를 바꾼다.
 * - `entries`나 `splits`에 요청 형식(엔 금액이 없음)이 들어 있으면 그 배열을 따르고 빠진 칸을 채운다.
 * - 고친 곳이 없는 서버의 값은 바꾸지 않는다. 배열을 계산할 때의 금액을 [COMPUTED]에 적어 두고 비교한다.
 *
 * 결과의 엔 금액은 `entries`의 합 + `splits`의 합 = 0이고 `shares`의 합은 `splits`의 합과 같다.
 */
internal class TransactionAmounts(private val accounts: AccountDao, private val converter: JpyConverter) {
    suspend fun complete(payload: JsonObject): JsonObject {
        val dated = withBookedOn(payload)
        val total = dated.money("total") ?: return dated
        val known = if (COMPUTED in dated || dated.children("entries").none { it.complete } && dated.children("splits").none { it.complete }) dated else stamp(dated)
        val full = when (known.text("type") ?: "expense") {
            "expense" -> spend(known, total, accountSign = -1)
            "refund", "income" -> spend(known, total, accountSign = 1)
            else -> move(known, total)
        }
        return stamp(full)
    }

    /** 월 합계의 기준 날짜는 거래한 곳의 날짜이다. 시각을 고치면 함께 바뀐다. */
    private fun withBookedOn(payload: JsonObject): JsonObject {
        val zone = payload.text("occurred_tz") ?: return payload
        val date = payload.text("occurred_at")?.let { runCatching { OffsetDateTime.parse(it).atZoneSameInstant(ZoneId.of(zone)).toLocalDate() }.getOrNull() }
        return if (date == null) payload else payload.with("booked_on" to JsonPrimitive("$date"))
    }

    /** 지출, 환불, 수입. [accountSign]은 계정 쪽의 부호이고 분류 쪽은 반대이다. */
    private suspend fun spend(payload: JsonObject, total: Money, accountSign: Int): JsonObject {
        val entries = payload.children("entries")
        val splits = payload.children("splits")
        val on = payload.text("booked_on").orEmpty()
        val changed = payload[COMPUTED] != computed(payload)
        val accountId = payload.text("account_id")
        val single = entries.singleOrNull()?.takeIf { it.complete }
        val moved = accountId != null && accountId != single?.text("account_id")
        val account = accounts.find(accountId ?: entries.firstOrNull()?.text("account_id").orEmpty())
        val jpy = when {
            !changed && !moved -> payload.long("base_minor_jpy") ?: 0
            total.currency == Money.JPY -> total.minor
            else -> foreign(payload, total, moved, if (account != null && account.currency != total.currency) account.fxFeeBps else 0)
        }

        val newEntries = when {
            entries.any { !it.complete } -> fillEntries(entries, total.currency, accountSign * jpy, on)
            accountId != null && (moved || changed) -> listOf(entry(single, accountId, account?.currency ?: total.currency, total, accountSign, jpy, on))
            changed -> scale(entries, accountSign * jpy)
            else -> entries
        }
        val yen = if (newEntries.isEmpty()) -accountSign * jpy else -newEntries.sum("base_minor_jpy") // 분류 쪽의 합
        val minor = if (changed || splits.isEmpty()) -accountSign * total.minor else splits.sum("amount_minor")
        val categoryId = payload.text("category_id")
        val newSplits = when {
            splits.any { !it.complete } -> fillSplits(splits, total.currency, yen)
            categoryId != null && (changed || splits.singleOrNull()?.text("category_id") != categoryId || splits.sum("base_minor_jpy") != yen) ->
                listOf(split(splits.singleOrNull(), categoryId, minor, total.currency, yen))
            changed || splits.sum("base_minor_jpy") != yen -> {
                val minors = LedgerCalc.distribute(minor, splits.map { it.long("amount_minor") ?: 0 })
                fillSplits(splits.mapIndexed { i, row -> row.with("amount_minor" to JsonPrimitive(minors[i])) }, total.currency, yen)
            }
            else -> splits
        }
        return payload.with(
            "base_minor_jpy" to JsonPrimitive(jpy),
            "entries" to JsonArray(newEntries),
            "splits" to JsonArray(newSplits),
            "shares" to JsonArray(shares(payload.children("shares"), yen, account?.ownerSub)),
        )
    }

    /** 금액만 고친 외화 거래는 서버가 쓴 환율을 유지한다. 통화나 계정을 바꾸면 받아 둔 환율로 다시 구하고, 환율이 없으면 0으로 둔다. */
    private suspend fun foreign(payload: JsonObject, total: Money, moved: Boolean, feeBps: Int): Long {
        val before = payload.child(COMPUTED)?.money("total")?.takeIf { it.currency == total.currency && it.minor != 0L }
        val jpy = payload.long("base_minor_jpy")?.takeIf { it != 0L } // 환율이 없어 0으로 둔 거래는 다시 구한다
        val kept = if (before == null || jpy == null) null else LedgerCalc.proportion(total.minor, jpy, before.minor)
        if (kept != null && !moved) return kept
        return converter.toJpy(total, payload.text("booked_on").orEmpty(), feeBps) ?: kept ?: 0
    }

    /** 이체, 잔액 조정, 처음 잔액. 계정과 부호를 하나로 정할 수 없어 화면이 `entries`를 만든다. */
    private suspend fun move(payload: JsonObject, total: Money): JsonObject {
        val entries = payload.children("entries")
        val splits = payload.children("splits")
        if (entries.all { it.complete } && splits.all { it.complete }) return payload
        // 이체에 붙는 분류는 수수료처럼 엔 금액뿐이다.
        val newSplits = splits.map { if (it.complete) it else split(it, it.text("category_id"), it.long("amount_minor") ?: 0, Money.JPY, it.long("amount_minor") ?: 0) }
        val newEntries = fillEntries(entries, total.currency, -newSplits.sum("base_minor_jpy"), payload.text("booked_on").orEmpty())
        val jpy = if (total.currency == Money.JPY) total.minor else newEntries.sumOf { maxOf(0, it.long("base_minor_jpy") ?: 0) }
        return payload.with("base_minor_jpy" to JsonPrimitive(jpy), "entries" to JsonArray(newEntries), "splits" to JsonArray(newSplits))
    }

    private suspend fun accountCurrency(entry: JsonObject, fallback: String) = accounts.find(entry.text("account_id").orEmpty())?.currency ?: fallback

    private suspend fun entry(old: JsonObject?, accountId: String, currency: String, total: Money, sign: Int, jpy: Long, on: String): JsonObject {
        val same = currency == total.currency
        val amount = when {
            same -> total.minor
            currency == Money.JPY -> jpy
            // 원화 카드로 달러를 낸 경우. 계정 통화 1단위의 엔 가격으로 나눈다.
            else -> converter.toJpy(Money(UNIT, currency), on)?.takeIf { it > 0 }?.let { LedgerCalc.proportion(jpy, UNIT, it) } ?: 0
        }
        return row(old) {
            put("account_id", accountId)
            put("amount_minor", sign * amount)
            put("original", if (same) JsonNull else buildJsonObject { put("minor", sign * total.minor); put("currency", total.currency) })
            put("base_minor_jpy", sign * jpy)
            put("fx_rate", JsonNull) // 서버가 정한다
            put("fx_date", JsonNull)
            put("amount_state", if (same) "final" else "estimated")
        }
    }

    /** 요청 형식의 계정별 금액에 엔 금액을 채운다. 엔 계정은 금액 그대로이고, 남는 차이는 마지막 외화 계정에 넣어 합을 [sum]에 맞춘다. */
    private suspend fun fillEntries(entries: List<JsonObject>, currency: String, sum: Long, on: String): List<JsonObject> {
        val currencies = entries.map { accountCurrency(it, currency) }
        val yens = entries.mapIndexedTo(mutableListOf()) { i, entry ->
            val amount = entry.long("amount_minor") ?: 0
            if (entry.complete) entry.long("base_minor_jpy") ?: 0 else converter.toJpy(Money(amount, currencies[i]), on) ?: 0
        }
        val foreign = currencies.indexOfLast { it != Money.JPY }
        if (foreign >= 0) yens[foreign] += sum - yens.sum()
        return entries.mapIndexed { i, entry ->
            row(entry) {
                put("base_minor_jpy", yens[i])
                put("amount_state", entry.text("amount_state") ?: if (entry.child("original") == null) "final" else "estimated")
            }
        }
    }

    private fun fillSplits(splits: List<JsonObject>, currency: String, sum: Long): List<JsonObject> {
        val minors = splits.map { it.long("amount_minor") ?: 0 }
        val yens = LedgerCalc.distribute(sum, minors)
        return splits.mapIndexed { i, row -> split(row, row.text("category_id"), minors[i], currency, yens[i]) }
    }

    /** 카드와 포인트처럼 여러 계정으로 낸 거래의 금액만 고쳤을 때. 비율을 유지한다. */
    private fun scale(entries: List<JsonObject>, sum: Long): List<JsonObject> {
        val olds = entries.map { it.long("base_minor_jpy") ?: 0 }
        val yens = LedgerCalc.distribute(sum, olds)
        return entries.mapIndexed { i, entry ->
            val amount = entry.long("amount_minor") ?: 0
            row(entry) {
                put("base_minor_jpy", yens[i])
                put("amount_minor", if (amount == olds[i] || olds[i] == 0L) yens[i] else LedgerCalc.proportion(yens[i], amount, olds[i]))
            }
        }
    }

    private fun split(old: JsonObject?, categoryId: String?, minor: Long, currency: String, jpy: Long) = row(old) {
        put("category_id", categoryId)
        put("amount_minor", minor)
        put("currency", currency)
        put("base_minor_jpy", jpy)
    }

    /** 부담액. 거래에 저장된 비율로 나누고 나머지는 낸 사람이 부담한다. */
    private fun shares(rows: List<JsonObject>, sum: Long, payer: String?): List<JsonObject> {
        if (rows.isEmpty() || rows.all { "owed_minor_jpy" in it } && rows.sum("owed_minor_jpy") == sum) return rows
        val bps = rows.associate { it.text("user_sub").orEmpty() to (it.int("share_bps") ?: 0) }
        val owed = if (payer in bps && bps.values.sum() == FULL && bps.values.all { it >= 0 }) {
            LedgerCalc.computeShares(sum, bps, payer!!).values.toList()
        } else {
            LedgerCalc.distribute(sum, bps.values.map { it.toLong() })
        }
        return rows.distinctBy { it.text("user_sub") }.mapIndexed { i, row -> row.with("owed_minor_jpy" to JsonPrimitive(owed[i])) }
    }

    private fun List<JsonObject>.sum(key: String) = sumOf { it.long(key) ?: 0 }
    private fun JsonObject.money(key: String): Money? = child(key)?.let { value -> value.text("currency")?.let { Money(value.long("minor") ?: 0, it) } }
    private val JsonObject.complete get() = "base_minor_jpy" in this

    /** API 모델의 필수 칸인 `id`는 있던 것을 쓰고, 없으면 화면에서만 쓸 번호를 만든다. */
    private fun row(old: JsonObject?, values: JsonObjectBuilder.() -> Unit) =
        JsonObject(mapOf("id" to JsonPrimitive(old?.text("id") ?: Uuid7.next())) + old.orEmpty() + buildJsonObject(values))

    private fun JsonObject.with(vararg values: Pair<String, JsonElement>) = JsonObject(this + values)

    companion object {
        /** 지금의 `entries`, `splits`, `base_minor_jpy`를 계산할 때 쓴 종류와 금액. 휴대폰에만 있는 칸이며 서버에 보내지 않는다. */
        const val COMPUTED = "computed_for"

        fun stamp(payload: JsonObject) = JsonObject(payload + (COMPUTED to computed(payload)))
        private fun computed(payload: JsonObject) = JsonObject(mapOf("type" to (payload["type"] ?: JsonNull), "total" to (payload["total"] ?: JsonNull)))

        private const val FULL = 10_000
        private const val UNIT = 1_000_000L // 엔 가격의 반올림 오차를 줄이려고 한 번에 바꾸는 금액
    }
}
