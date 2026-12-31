package com.seonology.journey.core.designsystem

import androidx.compose.foundation.text.TextAutoSize
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.compositionLocalOf
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.sp
import com.seonology.journey.core.model.Money
import java.math.BigDecimal
import java.text.NumberFormat
import java.util.Locale

/** 금액 숨김 설정. 앱의 바깥쪽에서 한 번 넣으면 모든 [AmountText]에 적용된다. */
val LocalAmountsHidden = compositionLocalOf { false }

const val HIDDEN_AMOUNT = "•••••"

/** 3,482엔과 3,482円, 48,000원과 48,000ウォン, 그 밖의 통화는 12.50 USD로 쓴다. */
fun Money.format(locale: Locale = Locale.getDefault()): String {
    val digits = Money.exponent(currency)
    val number = NumberFormat.getNumberInstance(locale).apply {
        minimumFractionDigits = digits
        maximumFractionDigits = digits
    }.format(BigDecimal.valueOf(minor, digits))
    val japanese = locale.language == "ja"
    return when (currency) {
        "JPY" -> number + if (japanese) "円" else "엔"
        "KRW" -> number + if (japanese) "ウォン" else "원"
        else -> "$number $currency"
    }
}

/**
 * 같은 폭 숫자로 쓰고 오른쪽을 맞춘 금액. 지출은 기본 글자색, 수입([income])은 `+`와 `successText`로 쓴다.
 * 추정 금액([approximate])에는 「약」을 붙인다. 제목 크기 이상의 금액은 자리가 모자라면 글자를 줄인다.
 */
@Composable
fun AmountText(
    money: Money,
    modifier: Modifier = Modifier,
    style: TextStyle = JourneyType.bodyStrong,
    color: Color = JourneyTheme.colors.text,
    income: Boolean = false,
    approximate: Boolean = false,
    hidden: Boolean = LocalAmountsHidden.current,
) {
    val hiddenLabel = stringResource(R.string.amount_hidden)
    val amount = (if (income && money.minor > 0) "+" else "") + money.format(LocalConfiguration.current.locales[0])
    Text(
        text = when {
            hidden -> HIDDEN_AMOUNT
            approximate -> stringResource(R.string.amount_about, amount)
            else -> amount
        },
        modifier = if (hidden) modifier.clearAndSetSemantics { contentDescription = hiddenLabel } else modifier,
        color = if (income && !hidden) JourneyTheme.colors.successText else color,
        autoSize = if (style.fontSize.value > 20f) {
            TextAutoSize.StepBased(minFontSize = 20.sp, maxFontSize = style.fontSize, stepSize = 1.sp)
        } else {
            null
        },
        textAlign = TextAlign.End,
        softWrap = false,
        maxLines = 1,
        style = style,
    )
}
