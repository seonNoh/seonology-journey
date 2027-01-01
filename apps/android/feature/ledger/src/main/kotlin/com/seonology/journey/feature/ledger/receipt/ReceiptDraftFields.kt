package com.seonology.journey.feature.ledger.receipt

import com.seonology.journey.api.model.Receipt
import com.seonology.journey.core.model.Money
import com.seonology.journey.core.model.ReceiptPreRead
import com.seonology.journey.core.network.ApiJson
import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import kotlinx.serialization.SerializationException
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.put
import java.text.Normalizer
import java.time.DateTimeException
import java.time.LocalDate
import java.time.OffsetDateTime
import java.time.ZoneId

@Serializable
enum class DraftField {
    /** 합계와 통화. 통화가 다르면 같은 숫자도 다른 금액이므로 함께 다룬다. */
    @SerialName("total_minor")
    TOTAL,

    @SerialName("issued_on")
    DATE,

    @SerialName("phone")
    PHONE,

    @SerialName("merchant_name")
    MERCHANT,
}

/**
 * 촬영 직후 휴대폰이 읽은 값. `device_draft`로 보낸다.
 * [edited]에 든 칸은 사용자가 고친 값이다. 휴대폰이나 서버가 다시 읽은 값으로 바꾸지 않는다.
 */
@Serializable
data class DraftFields(
    @SerialName("total_minor") val totalMinor: Long? = null,
    val currency: String = Money.JPY,
    @SerialName("issued_on") val issuedOn: String? = null,
    val phone: String? = null,
    @SerialName("reg_no") val regNo: String? = null,
    @SerialName("merchant_name") val merchantName: String? = null,
    val edited: Set<DraftField> = emptySet(),
) {
    fun isProvisional(field: DraftField) = field !in edited && when (field) {
        DraftField.TOTAL -> totalMinor != null
        DraftField.DATE -> issuedOn != null
        DraftField.PHONE -> phone != null
        DraftField.MERCHANT -> merchantName != null
    }

    /** 새로 읽은 값으로 채운다. 고친 칸과, 이번에 읽지 못한 칸은 그대로 둔다. */
    fun fill(read: DraftFields): DraftFields {
        val total = DraftField.TOTAL !in edited && read.totalMinor != null
        return copy(
            totalMinor = if (total) read.totalMinor else totalMinor,
            currency = if (total) read.currency else currency,
            issuedOn = if (DraftField.DATE in edited) issuedOn else read.issuedOn ?: issuedOn,
            phone = if (DraftField.PHONE in edited) phone else read.phone ?: phone,
            regNo = read.regNo ?: regNo,
            merchantName = if (DraftField.MERCHANT in edited) merchantName else read.merchantName ?: merchantName,
        )
    }

    fun edit(field: DraftField, change: DraftFields.() -> DraftFields): DraftFields = change().let { it.copy(edited = edited + field) }

    /** 서버의 인식 결과에 다시 적용할 칸. 고친 값과 서버의 값이 같으면 넣지 않는다. 비운 칸은 서버의 값을 쓴다. */
    fun changesFor(receipt: Receipt): JsonObject = buildJsonObject {
        if (DraftField.TOTAL in edited && totalMinor != null) {
            if (totalMinor != receipt.totalMinor) put("total_minor", totalMinor)
            if (currency != receipt.currency) put("currency", currency)
        }
        if (DraftField.DATE in edited && issuedOn != null && issuedOn != receipt.issuedOn) {
            dateChange(receipt, issuedOn).forEach { (key, value) -> put(key, value) }
        }
        if (DraftField.PHONE in edited && !phone.isNullOrBlank() && digits(phone) != digits(receipt.phone)) put("phone", phone)
        if (DraftField.MERCHANT in edited && !merchantName.isNullOrBlank() && merchantName != receipt.merchantName) put("merchant_name", merchantName)
    }

    fun toJson(): JsonObject = ApiJson.encodeToJsonElement(serializer(), this).jsonObject

    /** 금액이 로그에 남지 않게 가린다. */
    override fun toString() = "DraftFields(***, edited=$edited)"

    companion object {
        /** 웹이나 다른 버전이 보낸 형식을 읽지 못하면 빈 값이다. */
        fun from(json: JsonObject?): DraftFields = try {
            json?.let { ApiJson.decodeFromJsonElement(serializer(), it) }
        } catch (_: SerializationException) {
            null
        } catch (_: IllegalArgumentException) {
            null
        } ?: DraftFields()

        private fun digits(text: String?) = text.orEmpty().filter { it in '0'..'9' }
    }
}

/** 날짜를 고칠 때 보낼 칸. 인쇄된 시각은 그대로 두고 날짜만 옮긴다. */
internal fun dateChange(receipt: Receipt, date: String): Map<String, String> {
    val zone = receipt.issuedTz
    val at = receipt.issuedAt
    if (!receipt.timeKnown || zone == null || at == null) return mapOf("issued_on" to date)
    return try {
        val id = ZoneId.of(zone)
        val moved = LocalDate.parse(date).atTime(OffsetDateTime.parse(at).atZoneSameInstant(id).toLocalTime()).atZone(id)
        mapOf("issued_on" to date, "issued_at" to moved.toOffsetDateTime().toString(), "issued_tz" to zone)
    } catch (_: DateTimeException) {
        mapOf("issued_on" to date)
    }
}

/** 두 인식기가 읽은 글. 모듈이 없거나 실패한 쪽은 비어 있다. */
data class RecognizedText(val japanese: String = "", val korean: String = "") {
    val all: String get() = "$japanese\n$korean"
}

/** 인식한 글에서 임시 값을 뽑는다. 합계, 날짜, 등록번호는 [ReceiptPreRead]의 정규식을 쓴다. */
object ReceiptTextFields {
    /**
     * 전화번호. `docs/04.md`의 「휴대폰의 먼저 읽기」에는 전화번호를 읽는다고만 적혀 있고 정규식이 없어 여기서 정했다.
     * 한국 사업자등록번호(3-2-5자리)와 겹치지 않도록 0으로 시작하고 4자리로 끝나는 번호만 찾는다.
     */
    private val PHONE = Regex("""(?<![\d-])0\d{1,4}-\d{1,4}-\d{4}(?![\d-])""")
    private val FAX = Regex("""fax|ファックス|ファクス|팩스""", RegexOption.IGNORE_CASE)
    private val JAPANESE_NO = Regex("""T\d{13}""")
    private val KANA = Regex("""[\u3041-\u30fa]""")
    private val HANGUL = Regex("""[\uac00-\ud7a3]""")

    fun read(text: RecognizedText, fallbackCurrency: String = Money.JPY): DraftFields {
        val draft = ReceiptPreRead.read(text.all)
        return DraftFields(
            totalMinor = draft.totalMinor,
            currency = currency(text, draft.regNo) ?: fallbackCurrency,
            issuedOn = draft.issuedOn?.toString(),
            phone = phone(text.all),
            regNo = draft.regNo,
        )
    }

    internal fun phone(text: String): String? = Normalizer.normalize(text, Normalizer.Form.NFKC).lineSequence()
        .filterNot { FAX.containsMatchIn(it) }.firstNotNullOfOrNull { PHONE.find(it)?.value }

    /** 등록번호가 없으면 인식된 글자의 종류로 정한다. 각 인식기는 다른 언어의 글자를 비슷한 모양으로 잘못 읽으므로 개수를 비교한다. */
    private fun currency(text: RecognizedText, regNo: String?): String? {
        if (regNo != null) return if (JAPANESE_NO.matches(regNo)) Money.JPY else "KRW"
        val kana = KANA.findAll(text.japanese).count()
        val hangul = HANGUL.findAll(text.korean).count()
        return when {
            kana == 0 && hangul == 0 -> null
            hangul > kana -> "KRW"
            else -> Money.JPY
        }
    }
}
