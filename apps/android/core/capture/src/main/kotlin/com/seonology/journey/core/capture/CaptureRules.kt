package com.seonology.journey.core.capture

import com.seonology.journey.core.model.Money
import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import java.time.Instant
import java.time.LocalDateTime
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import java.util.regex.Pattern

/** 서버의 `capture_rules`에서 받는 규칙. 문구가 바뀌면 앱을 다시 배포하지 않고 이 값만 고친다. */
@Serializable
data class CaptureRule(@SerialName("package_name") val packageName: String, val issuer: String, val spec: Spec) {
    @Serializable
    data class Spec(
        val title: String,
        val body: String,
        @SerialName("at_format") val atFormat: String? = null,
        val timezone: String = "Asia/Tokyo",
        val currency: String,
        val kind: String = "payment",
    )
}

data class ParsedPayment(val amount: Money, val at: Instant, val merchant: String?, val last4: String?, val kind: String)

object CaptureParser {
    /** 규칙에 맞지 않으면 null. 시각이 없는 문구는 알림을 받은 시각을 쓴다. */
    fun parse(rules: List<CaptureRule>, packageName: String, title: String, body: String, postedAt: Instant): ParsedPayment? =
        rules.asSequence().filter { it.packageName == packageName && it.spec.title in title }.firstNotNullOfOrNull { rule ->
            val spec = rule.spec
            val match = Pattern.compile(spec.body).matcher(body).takeIf { it.find() } ?: return@firstNotNullOfOrNull null
            fun group(name: String): String? = if ("(?<$name>" in spec.body) match.group(name)?.trim()?.ifEmpty { null } else null
            val digits = Money.exponent(spec.currency)
            val amount = group("amount")?.replace(",", "")?.toBigDecimalOrNull()?.movePointRight(digits)?.toLong() ?: return@firstNotNullOfOrNull null
            val at = group("at")?.let { text ->
                LocalDateTime.parse(text, DateTimeFormatter.ofPattern(spec.atFormat ?: return@let null)).atZone(ZoneId.of(spec.timezone)).toInstant()
            }
            ParsedPayment(Money(amount, spec.currency), at ?: postedAt, group("merchant"), group("last4"), spec.kind)
        }

    /** 읽지 못한 문구를 보낼 때 카드 번호와 이름으로 보이는 부분을 가린다. */
    fun mask(text: String): String = text
        .replace(Regex("""\d(?:[ -]?\d){9,18}"""), "[번호]")
        .replace(Regex("""[^\s]{1,12}\s?(?:様|さま|님)"""), "[이름]")
}
