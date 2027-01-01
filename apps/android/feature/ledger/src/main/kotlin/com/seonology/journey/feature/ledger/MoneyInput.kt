package com.seonology.journey.feature.ledger

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import com.seonology.journey.core.designsystem.AmountText
import com.seonology.journey.core.designsystem.JourneyChip
import com.seonology.journey.core.designsystem.JourneyIcon
import com.seonology.journey.core.designsystem.JourneyIcons
import com.seonology.journey.core.designsystem.JourneyShape
import com.seonology.journey.core.designsystem.JourneyTheme
import com.seonology.journey.core.designsystem.JourneyType
import com.seonology.journey.core.model.Money

private const val BACKSPACE = "back"

/**
 * 큰 숫자판. 계산은 [MoneyPad]가 정수로만 한다. [text]는 `1200+300`처럼 누른 순서의 글자이다.
 * 입력하는 금액은 금액 숨김을 켜도 보여 준다.
 */
@Composable
internal fun MoneyInput(
    text: String,
    currency: String,
    onText: (String) -> Unit,
    onCurrency: (String) -> Unit,
    modifier: Modifier = Modifier,
    currencies: List<String> = Currencies.ALL,
    /** 금액 바로 아래의 환산액 */
    note: @Composable () -> Unit = {},
) {
    val c = JourneyTheme.colors
    val locale = LocalConfiguration.current.locales[0]
    Column(modifier.fillMaxWidth(), Arrangement.spacedBy(12.dp)) {
        Column(
            Modifier.fillMaxWidth().semantics { liveRegion = LiveRegionMode.Polite }.testTag("amount"),
            Arrangement.spacedBy(4.dp), Alignment.CenterHorizontally,
        ) {
            Text(
                MoneyPad.display(text, locale), color = if (text.isEmpty()) c.textSub else c.text,
                style = if (text.length > LONG) JourneyType.titleLg else JourneyType.display, textAlign = TextAlign.Center,
            )
            val sum = MoneyPad.value(text, currency)
            if (sum != null && text.any { it == MoneyPad.PLUS || it == MoneyPad.MINUS }) {
                AmountText(Money(sum, currency), Modifier.testTag("amount-sum"), style = JourneyType.title, hidden = false)
            }
            note()
        }
        ChipRow {
            // 고른 통화를 맨 앞에 두어 칩을 넘기지 않아도 보이게 한다.
            (listOf(currency) + currencies.filter { it != currency }).forEach { code ->
                JourneyChip(code, code == currency, { onCurrency(code) }, Modifier.testTag("currency-$code"))
            }
        }
        val point = if (Money.exponent(currency) == 0) "000" else "${MoneyPad.POINT}"
        listOf(
            listOf("7", "8", "9", BACKSPACE), listOf("4", "5", "6", "${MoneyPad.MINUS}"), listOf("1", "2", "3", "${MoneyPad.PLUS}"), listOf("0", "00", point),
        ).forEach { keys ->
            Row(Modifier.fillMaxWidth(), Arrangement.spacedBy(8.dp)) {
                keys.forEach { key ->
                    // 마지막 줄은 세 칸이므로 0을 두 칸 너비로 둔다.
                    PadKey(key, Modifier.weight(if (key == "0") 2f else 1f)) {
                        onText(if (key == BACKSPACE) text.dropLast(1) else MoneyPad.press(text, key, currency))
                    }
                }
            }
        }
    }
}

@Composable
private fun PadKey(key: String, modifier: Modifier, onClick: () -> Unit) {
    val c = JourneyTheme.colors
    val name = when (key) {
        BACKSPACE -> stringResource(R.string.ledger_key_back)
        "${MoneyPad.PLUS}" -> stringResource(R.string.ledger_key_plus)
        "${MoneyPad.MINUS}" -> stringResource(R.string.ledger_key_minus)
        "${MoneyPad.POINT}" -> stringResource(R.string.ledger_key_point)
        else -> key
    }
    Box(
        modifier.heightIn(min = 56.dp).clip(JourneyShape.button).background(c.bgWeak).clickable(role = Role.Button, onClick = onClick)
            .semantics { contentDescription = name }.testTag("key-$key").padding(4.dp),
        contentAlignment = Alignment.Center,
    ) {
        when (key) {
            BACKSPACE -> JourneyIcon(JourneyIcons.ArrowBack, contentDescription = null, tint = c.text)
            "${MoneyPad.MINUS}" -> Text("−", color = c.text, style = JourneyType.title)
            else -> Text(key, color = c.text, style = JourneyType.title)
        }
    }
}

/** 이보다 길면 글자를 줄인다. */
private const val LONG = 10
