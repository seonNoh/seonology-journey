package com.seonology.journey.feature.ledger.receipt

import com.seonology.journey.api.model.LedgerScope
import com.seonology.journey.api.model.Receipt
import com.seonology.journey.api.model.ReceiptCheck
import com.seonology.journey.api.model.ReceiptItem
import com.seonology.journey.api.model.ReceiptPayment
import com.seonology.journey.core.model.LedgerCalc
import com.seonology.journey.core.model.Money
import com.seonology.journey.core.model.Uuid7
import com.seonology.journey.core.network.ApiJson
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.put
import java.math.BigDecimal
import java.math.BigInteger
import java.text.Normalizer
import kotlin.math.abs

/*
 * 영수증 확인 화면에서 고치는 값과 계산. 웹의 `features/receipts/check.ts`, `draft.ts`와 결과가 같다.
 * 금액은 최소 단위 정수이고, 수량과 비율은 `BigDecimal`과 `LedgerCalc`의 분수로 계산한다. 저장한 뒤의 판정은 서버의 `checks`이다.
 */

/** 고치는 품목 한 줄. 나눈 품목은 아직 서버의 [id]가 없고 [line]은 나누기 전의 줄을 가리킨다. */
@Serializable
data class EditLine(
    val key: String,
    val id: String? = null,
    val line: Int,
    val nameRaw: String,
    val nameKo: String? = null,
    val quantity: String? = null,
    val unitPriceMinor: Long? = null,
    val amountMinor: Long? = null,
    val discountMinor: Long? = 0,
    val taxRate: String? = null,
    val categoryId: String? = null,
    /** 우리 부담에 넣는지. 서버에는 합친 금액(`our_share_minor`)만 보낸다. */
    val ours: Boolean = true,
) {
    /** 할인을 뺀 금액 */
    val net: Long get() = Math.subtractExact(amountMinor ?: 0, discountMinor ?: 0)

    override fun toString() = "EditLine(***, line=$line)"
}

@Serializable
data class ReceiptEdit(
    /** 고치기 시작한 서버의 버전 */
    val version: Int,
    val merchantName: String,
    val issuedOn: String?,
    val currency: String,
    val totalMinor: Long?,
    val private: Boolean,
    val lines: List<EditLine>,
) {
    val itemsNet: Long get() = lines.fold(0L) { sum, line -> Math.addExact(sum, line.net) }

    /** 이름이나 금액이 빈 품목이 있으면 품목을 저장할 수 없다. */
    val linesReady: Boolean get() = lines.all { it.amountMinor != null && it.nameRaw.isNotBlank() }

    fun line(key: String, change: (EditLine) -> EditLine) = copy(lines = lines.map { if (it.key == key) change(it) else it })
    fun remove(key: String) = copy(lines = lines.filter { it.key != key })

    /** 한 품목을 두 줄로 나눈다. 금액의 합은 그대로이고 홀수이면 앞줄이 1 크다. */
    fun split(key: String) = copy(
        lines = lines.flatMap { line ->
            val amount = line.amountMinor
            if (line.key != key || amount == null) return@flatMap listOf(line)
            val discount = line.discountMinor ?: 0
            // 나눈 뒤에는 인쇄된 수량과 단가가 금액과 맞지 않는다.
            val part = line.copy(quantity = null, unitPriceMinor = null)
            listOf(
                part.copy(amountMinor = amount - amount / 2, discountMinor = discount - discount / 2),
                part.copy(key = Uuid7.next(), id = null, amountMinor = amount / 2, discountMinor = discount / 2),
            )
        },
    )

    /** 읽지 못한 품목을 더한다. [amount]에는 합계와의 차이를 미리 넣는다. */
    fun add(name: String, amount: Long?) =
        copy(lines = lines + EditLine(key = Uuid7.next(), line = lines.maxOfOrNull { it.line } ?: 0, nameRaw = name, amountMinor = amount))

    /** 통화만 바꾼다. 1,200엔을 달러로 바꾸면 12.00이 아니라 1,200.00이다. */
    fun withCurrency(to: String): ReceiptEdit {
        fun move(minor: Long?) = minor?.let { MinorText.move(it, currency, to) }
        return copy(
            currency = to,
            totalMinor = move(totalMinor),
            lines = lines.map { it.copy(unitPriceMinor = move(it.unitPriceMinor), amountMinor = move(it.amountMinor), discountMinor = move(it.discountMinor)) },
        )
    }

    /** 저장하면 품목의 번호가 바뀔 수 있어 순서로 맞춘다. */
    fun withOursFrom(before: ReceiptEdit) =
        if (before.lines.size != lines.size) this else copy(lines = lines.mapIndexed { index, line -> line.copy(ours = before.lines[index].ours) })

    /** 바뀐 칸만 모은 `PATCH` 본문. [items]가 false이면 품목은 보내지 않는다. */
    fun changes(receipt: Receipt, items: Boolean = true): JsonObject {
        val before = of(receipt)
        return buildJsonObject {
            val name = merchantName.trim()
            if (name != before.merchantName) put("merchant_name", if (name.isEmpty()) JsonNull else JsonPrimitive(name))
            if (issuedOn != null && issuedOn != before.issuedOn) dateChange(receipt, issuedOn).forEach { (key, value) -> put(key, value) }
            if (currency != receipt.currency) put("currency", currency)
            if (totalMinor != null && totalMinor != before.totalMinor) put("total_minor", totalMinor)
            if (private != before.private) put("visibility", if (private) "private" else "shared")
            val next = lines.map { it.toJson() }
            if (items && next != before.lines.map { it.toJson() }) put("items", JsonArray(next))
        }
    }

    override fun toString() = "ReceiptEdit(***, version=$version)"

    companion object {
        fun of(receipt: Receipt) = ReceiptEdit(
            version = receipt.version,
            merchantName = receipt.merchantName.orEmpty(),
            issuedOn = receipt.issuedOn,
            currency = receipt.currency ?: Money.JPY,
            totalMinor = receipt.totalMinor,
            private = receipt.visibility == Receipt.Visibility.PRIVATE,
            lines = receipt.items.map {
                EditLine(
                    key = it.id, id = it.id.takeUnless { id -> id.startsWith(LOCAL_ID) }, line = it.line, nameRaw = it.nameRaw, nameKo = it.nameKo, quantity = it.quantity, unitPriceMinor = it.unitPriceMinor,
                    amountMinor = it.amountMinor, discountMinor = it.discountMinor, taxRate = it.taxRate, categoryId = it.categoryId,
                )
            },
        )

        /** `ReceiptItemInput`. 비운 칸은 null로 보내야 서버의 값이 지워진다. */
        private fun EditLine.toJson() = buildJsonObject {
            id?.let { put("id", it) }
            put("name_raw", nameRaw)
            put("name_ko", nameKo)
            put("quantity", quantity)
            put("unit_price_minor", unitPriceMinor)
            put("amount_minor", amountMinor ?: 0)
            put("discount_minor", discountMinor ?: 0)
            put("tax_rate", taxRate)
            put("category_id", categoryId)
        }
    }
}

private const val LOCAL_ID = "local-"

/**
 * 저장된 영수증을 읽는다. 읽지 못하면 null이다.
 *
 * 품목을 고치고 아직 보내지 못했으면 `items`가 요청의 형식(`ReceiptItemInput`)이다. 응답에만 있는 `line`과,
 * 새 품목에는 없는 `id`를 채워야 읽을 수 있다.
 */
internal fun decodeReceipt(payload: String): Receipt? = try {
    val json = ApiJson.parseToJsonElement(payload).jsonObject
    val items = (json["items"] as? JsonArray)?.mapIndexed { index, item ->
        JsonObject(mapOf("id" to JsonPrimitive("$LOCAL_ID$index"), "line" to JsonPrimitive(index + 1)) + item.jsonObject)
    }
    ApiJson.decodeFromJsonElement(Receipt.serializer(), if (items == null) json else JsonObject(json + ("items" to JsonArray(items))))
} catch (_: IllegalArgumentException) {
    null
}

/** 저장할 때 고르는 값. 인식 결과의 `suggested`로 시작한다. */
@Serializable
data class ConfirmChoice(
    val scope: LedgerScope,
    val accountId: String?,
    /** 품목에 분류가 없거나 합계만 저장할 때 쓰는 분류 */
    val categoryId: String?,
    val tripId: String?,
    /** 붙일 거래. null이면 새 거래를 만든다. */
    val matchId: String?,
    /** 직접 적은 우리 부담. null이면 고른 품목으로 계산한다. */
    val ourShareMinor: Long? = null,
) {
    override fun toString() = "ConfirmChoice(***)"

    companion object {
        fun of(receipt: Receipt) = ConfirmChoice(
            scope = receipt.suggested.scope,
            accountId = receipt.suggested.accountId,
            categoryId = receipt.suggested.categoryId,
            tripId = receipt.suggested.tripId,
            matchId = receipt.suggested.matches.firstOrNull()?.transactionId,
        )
    }
}

enum class SaveMode {
    /** 「저장하기」. 품목의 분류마다 금액을 나눈다. */
    ITEMS,

    /** 「합계만 저장」 */
    TOTAL_ONLY,

    /** 「거래 분리」 */
    DETACH,
}

object ReceiptConfirm {
    /**
     * 확정 요청의 본문. `version`은 전송할 때 붙는다.
     * 이미 거래에 연결된 영수증은 그 거래의 번호를 함께 보낸다. 번호 없이 보내면 서버가 연결을 끊고 새 거래를 만들기 때문이다(D6).
     * 「거래 분리」는 이 동작을 써서 일부러 번호를 빼고 보낸다.
     */
    fun body(receipt: Receipt, choice: ConfirmChoice, share: Long?, mode: SaveMode): JsonObject {
        val target = if (mode == SaveMode.DETACH) null else receipt.transactionId ?: choice.matchId
        val split = mode != SaveMode.TOTAL_ONLY && receipt.items.isNotEmpty()
        val private = receipt.visibility == Receipt.Visibility.PRIVATE
        return buildJsonObject {
            put("scope", if (private) LedgerScope.PERSONAL.value else choice.scope.value)
            put("split_by_item", split)
            if (choice.categoryId != null && (!split || receipt.items.any { it.categoryId == null })) put("category_id", choice.categoryId)
            if (target != null) {
                put("transaction_id", target)
            } else {
                put("trip_id", choice.tripId)
                choice.accountId?.let { put("account_id", it) }
                if (share != null && !private) put("our_share_minor", share)
            }
        }
    }

    /** 고른 품목의 몫. 전체 할인과 외세는 품목 금액의 비율로 나눈다. 모두 우리 부담이면 null이고 거래 금액은 합계 그대로이다. */
    fun shareOf(total: Long, lines: List<EditLine>): Long? {
        if (lines.all { it.ours }) return null
        val all = lines.sumOf { it.net }
        if (all <= 0) return null
        return LedgerCalc.proportion(total, lines.filter { it.ours }.sumOf { it.net }, all).coerceIn(0, maxOf(0, total))
    }
}

enum class CheckStatus { OK, OFF, UNKNOWN }

/**
 * 고치는 동안 보여 줄 검산 결과. [gap]은 품목으로 계산한 합계에서 적힌 합계를 뺀 값이며, 비교할 수 없으면 null이다.
 * [badLines]는 수량과 단가의 곱이 금액과 다른 품목의 키이다.
 */
data class CheckResult(val status: CheckStatus, val gap: Long?, val failed: Set<ReceiptCheck.Code>, val badLines: Set<String>)

object ReceiptChecks {
    fun check(receipt: Receipt, edit: ReceiptEdit): CheckResult {
        val badLines = edit.lines.filterNot(::matches).mapTo(mutableSetOf()) { it.key }
        val total = edit.totalMinor ?: return CheckResult(CheckStatus.OFF, null, emptySet(), badLines)
        val byCode = receipt.checks.associateBy { it.code }
        val failed = linkedSetOf<ReceiptCheck.Code>()
        if (badLines.isNotEmpty()) failed += ReceiptCheck.Code.ITEMS

        val items = edit.itemsNet
        if (ReceiptCheck.Code.SUBTOTAL in byCode && receipt.subtotalMinor != null && edit.lines.isNotEmpty() && items != receipt.subtotalMinor) {
            failed += ReceiptCheck.Code.SUBTOTAL
        }
        if (byCode[ReceiptCheck.Code.RATES]?.passed == false) failed += ReceiptCheck.Code.RATES
        // 품목과 관계없이 합계와 비교하는 식. 합계를 고치면 서버가 계산한 다른 쪽 값과 다시 비교한다.
        for (code in listOf(ReceiptCheck.Code.RATE_TOTAL, ReceiptCheck.Code.PAYMENTS, ReceiptCheck.Code.KOREA)) {
            val check = byCode[code] ?: continue
            val actual = check.actualMinor
            val cash = code == ReceiptCheck.Code.PAYMENTS && edit.currency == "KRW" && receipt.payments.any { it.method == ReceiptPayment.Method.CASH }
            val passed = if (total != receipt.totalMinor && actual != null) distance(total, actual) <= (if (cash) 9 else 0) else check.passed
            if (!passed) failed += code
        }

        var gap: Long? = null
        if (edit.lines.isNotEmpty()) {
            val net = items - receipt.discounts.sumOf { it.amountMinor }
            val inclusive = net - total
            val exclusive = receipt.taxMinor?.let { net + it - total }
            val mode = receipt.taxMode
            // 내세와 외세 가운데 하나만 맞으면 된다. 둘 다 다르면 인쇄된 방식의 차이를 보여 준다.
            gap = when {
                inclusive == 0L || exclusive == 0L -> 0L
                exclusive == null || mode == Receipt.TaxMode.INCLUDED -> inclusive
                mode == Receipt.TaxMode.EXCLUDED -> exclusive
                else -> listOf(inclusive, exclusive).minBy { abs(it) }
            }
            // 세금을 포함한 품목과 아닌 품목이 섞이면 세율별 합계만 본다.
            if (mode == Receipt.TaxMode.MIXED && ReceiptCheck.Code.RATE_TOTAL in byCode) {
                if (ReceiptCheck.Code.RATE_TOTAL !in failed) gap = 0L
            } else if (gap != 0L) {
                failed += if (mode == Receipt.TaxMode.EXCLUDED) ReceiptCheck.Code.EXCLUDED else ReceiptCheck.Code.INCLUDED
            }
        }
        val status = when {
            failed.isNotEmpty() -> CheckStatus.OFF
            edit.lines.isNotEmpty() || byCode.isNotEmpty() -> CheckStatus.OK
            else -> CheckStatus.UNKNOWN
        }
        return CheckResult(status, gap, failed, badLines)
    }

    /** 수량 × 단가 = 금액. 1까지 다를 수 있고, 무게로 파는 품목(정수가 아닌 수량)은 보지 않는다. */
    private fun matches(line: EditLine): Boolean {
        val quantity = wholeQuantity(line.quantity) ?: return true
        val price = line.unitPriceMinor ?: return true
        val amount = line.amountMinor ?: return true
        return (quantity * price.toBigInteger() - amount.toBigInteger()).abs() <= BigInteger.ONE
    }

    private fun wholeQuantity(text: String?): BigInteger? = text?.let { quantity(it) }?.let {
        try {
            it.toBigIntegerExact()
        } catch (_: ArithmeticException) {
            null
        }
    }

    fun quantity(text: String): BigDecimal? = Normalizer.normalize(text, Normalizer.Form.NFKC).trim().takeIf { QUANTITY.matches(it) }?.toBigDecimal()

    /** 지난번 개당 가격과의 차이. 양수이면 이번이 비싸다. 통화가 다르거나 수량이 정수가 아니면 비교하지 않는다. */
    fun priceChange(line: EditLine, item: ReceiptItem?, currency: String): Long? {
        val last = item?.lastPrice?.unitPrice?.takeIf { it.currency == currency } ?: return null
        if (line.amountMinor == null) return null
        val quantity = (if (line.quantity.isNullOrBlank()) BigInteger.ONE else wholeQuantity(line.quantity))?.takeIf { it.signum() > 0 } ?: return null
        return LedgerCalc.proportion(line.net, 1, quantity.longValueExact()) - last.minor
    }

    private fun distance(a: Long, b: Long) = abs(Math.subtractExact(a, b))

    private val QUANTITY = Regex("""\d{1,9}(\.\d{1,6})?""")
}

/** 서버가 읽기 어려웠다고 알린 칸. 이름은 `total`이나 `items[3].amount`처럼 온다. 품목의 번호는 0부터이다. */
data class UnsureFields(
    val merchant: Boolean = false,
    val date: Boolean = false,
    val total: Boolean = false,
    val items: Boolean = false,
    val lines: Set<Int> = emptySet(),
) {
    companion object {
        private val ITEM = Regex("""^items\[(\d{1,4})]""")

        fun of(paths: List<String>): UnsureFields {
            val lines = paths.mapNotNull { ITEM.find(it)?.groupValues?.get(1)?.toInt() }.toSet()
            return UnsureFields(
                merchant = paths.any { it.startsWith("merchant") || it.startsWith("branch") },
                date = paths.any { it.startsWith("issued") },
                total = paths.any { it == "total" || it == "total_minor" || it.startsWith("currency") },
                items = paths.any { it.startsWith("items") && !ITEM.containsMatchIn(it) },
                lines = lines,
            )
        }
    }
}

/** 입력 칸의 글자와 최소 단위 정수를 서로 바꾼다. */
object MinorText {
    fun format(minor: Long, currency: String): String = BigDecimal.valueOf(minor, Money.exponent(currency)).toPlainString()

    /** `3,482`, 전각 숫자, 소수점이 있는 달러를 읽는다. 통화의 소수 자리를 넘으면 null이다. */
    fun parse(text: String, currency: String): Long? {
        val exponent = Money.exponent(currency)
        val plain = Normalizer.normalize(text, Normalizer.Form.NFKC).replace(",", "").trim()
        if (!NUMBER.matches(plain)) return null
        val value = plain.toBigDecimal()
        return if (value.scale() > exponent) null else value.movePointRight(exponent).longValueExact()
    }

    /** 인쇄된 숫자를 지키고 최소 단위만 바꾼다. 새 통화에 소수 자리가 없으면 버린다. */
    fun move(minor: Long, from: String, to: String): Long =
        BigDecimal.valueOf(minor, Money.exponent(from)).movePointRight(Money.exponent(to)).toBigInteger().longValueExact()

    private val NUMBER = Regex("""-?\d{1,12}(\.\d{1,2})?""")
}
