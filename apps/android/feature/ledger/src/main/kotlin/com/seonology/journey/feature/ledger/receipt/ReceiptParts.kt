package com.seonology.journey.feature.ledger.receipt

import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.border
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.interaction.collectIsFocusedAsState
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.DatePicker
import androidx.compose.material3.DatePickerDialog
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.material3.rememberDatePickerState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.text.input.VisualTransformation
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import com.seonology.journey.core.database.CategoryRow
import com.seonology.journey.core.designsystem.AmountText
import com.seonology.journey.core.designsystem.JourneyButton
import com.seonology.journey.core.designsystem.JourneyButtonStyle
import com.seonology.journey.core.designsystem.JourneyChip
import com.seonology.journey.core.designsystem.JourneyIcon
import com.seonology.journey.core.designsystem.JourneyIconButton
import com.seonology.journey.core.designsystem.JourneyIcons
import com.seonology.journey.core.designsystem.JourneyShape
import com.seonology.journey.core.designsystem.JourneySheet
import com.seonology.journey.core.designsystem.JourneyTheme
import com.seonology.journey.core.designsystem.JourneyType
import com.seonology.journey.core.designsystem.ListRow
import com.seonology.journey.core.designsystem.LocalAmountsHidden
import com.seonology.journey.core.designsystem.StatusPill
import com.seonology.journey.core.designsystem.StatusTone
import com.seonology.journey.core.model.Money
import com.seonology.journey.feature.ledger.R
import java.time.Instant
import java.time.LocalDate
import java.time.ZoneOffset
import java.time.format.DateTimeFormatter
import java.time.format.DateTimeParseException
import java.time.format.FormatStyle
import com.seonology.journey.core.designsystem.R as Design

/** 글자를 크게 쓰는 기기. 나란히 두던 것을 위아래로 놓는다. */
@Composable
internal fun isLargeText(): Boolean = LocalDensity.current.fontScale >= 1.5f

@Composable
internal fun isJapanese(): Boolean = LocalConfiguration.current.locales[0].language == "ja"

@Composable
internal fun CategoryRow.label(): String = if (isJapanese()) nameJa else nameKo

/** 연도까지 쓴 날짜. 형식이 맞지 않으면 받은 글 그대로 쓴다. */
@Composable
internal fun dateText(date: String): String {
    val locale = LocalConfiguration.current.locales[0]
    return remember(date, locale) {
        try {
            LocalDate.parse(date).format(DateTimeFormatter.ofLocalizedDate(FormatStyle.LONG).withLocale(locale))
        } catch (_: DateTimeParseException) {
            date
        }
    }
}

@Composable
internal fun SectionTitle(text: String, modifier: Modifier = Modifier) =
    Text(text, modifier.semantics { heading() }, color = JourneyTheme.colors.text, style = JourneyType.title)

/**
 * 확인할 칸의 노란 테두리. 색만으로 알리지 않도록 「확인 필요」를 함께 쓴다.
 * 값을 고쳐 테두리가 없어져도 입력하던 칸이 새로 만들어지지 않도록 [content]의 자리를 바꾸지 않는다.
 */
@Composable
internal fun Suspect(on: Boolean, modifier: Modifier = Modifier, content: @Composable () -> Unit) {
    val frame = if (on) Modifier.border(BorderStroke(2.dp, JourneyTheme.colors.warning), JourneyShape.button).padding(8.dp) else Modifier
    Column(modifier.then(frame), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        if (on) StatusPill(stringResource(R.string.receipt_check_this), Modifier.testTag("suspect"), StatusTone.Warning)
        content()
    }
}

/** 설명과 금액. 금액을 문장에 넣지 않고 따로 그려 금액 숨김이 적용되게 한다. */
@Composable
internal fun AmountRow(
    label: String,
    minor: Long?,
    currency: String,
    modifier: Modifier = Modifier,
    strong: Boolean = false,
    style: TextStyle = if (strong) JourneyType.bodyStrong else JourneyType.sub,
) {
    val c = JourneyTheme.colors
    val amount: @Composable () -> Unit = {
        if (minor == null) Text("-", color = c.textSub, style = style) else AmountText(Money(minor, currency), style = style)
    }
    if (isLargeText()) {
        Column(modifier.fillMaxWidth()) {
            Text(label, color = if (strong) c.text else c.textSub, style = style)
            Box(Modifier.align(Alignment.End)) { amount() }
        }
    } else {
        Row(modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(12.dp), verticalAlignment = Alignment.CenterVertically) {
            Text(label, Modifier.weight(1f), color = if (strong) c.text else c.textSub, style = style)
            amount()
        }
    }
}

@Composable
internal fun Chips(modifier: Modifier = Modifier, content: @Composable RowScope.() -> Unit) =
    FlowRow(modifier, horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp), content = { content() })

/** 입력 칸. [provisional]이면 휴대폰이 읽은 값이라는 「임시」를 붙인다. */
@Composable
internal fun ReceiptField(
    label: String,
    value: String,
    onChange: (String) -> Unit,
    modifier: Modifier = Modifier,
    provisional: Boolean = false,
    error: Boolean = false,
    keyboard: KeyboardType = KeyboardType.Text,
    hint: String? = null,
    amount: Boolean = false,
    trailing: (@Composable () -> Unit)? = null,
) {
    val source = remember { MutableInteractionSource() }
    val focused by source.collectIsFocusedAsState()
    // 금액 숨김을 켰으면 누르기 전까지 가린다.
    val masked = amount && LocalAmountsHidden.current && !focused
    Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
        if (provisional) StatusPill(stringResource(R.string.receipt_provisional), Modifier.testTag("provisional"))
        OutlinedTextField(
            value = value,
            onValueChange = onChange,
            modifier = modifier.fillMaxWidth(),
            textStyle = if (amount) JourneyType.bodyStrong.copy(textAlign = TextAlign.End) else JourneyType.body,
            label = { Text(label, style = JourneyType.sub) },
            placeholder = hint?.let { { Text(it, color = JourneyTheme.colors.textSub, style = JourneyType.body) } },
            trailingIcon = trailing,
            isError = error,
            visualTransformation = if (masked) PasswordVisualTransformation() else VisualTransformation.None,
            keyboardOptions = KeyboardOptions(keyboardType = keyboard),
            singleLine = true,
            interactionSource = source,
            shape = JourneyShape.input,
        )
    }
}

/**
 * 최소 단위 정수를 입력하는 칸. 읽을 수 없는 글자를 넣으면 오류로 표시하고 null을 알린다.
 * 밖에서 값이 바뀌면(품목 나누기, 통화 변경, 서버의 결과) 글자도 바꾼다.
 */
@Composable
internal fun MinorField(
    label: String,
    value: Long?,
    currency: String,
    onChange: (Long?) -> Unit,
    modifier: Modifier = Modifier,
    provisional: Boolean = false,
    required: Boolean = false,
) {
    var text by rememberSaveable { mutableStateOf(value?.let { MinorText.format(it, currency) }.orEmpty()) }
    var shown by rememberSaveable { mutableStateOf(value) }
    var shownCurrency by rememberSaveable { mutableStateOf(currency) }
    if (shown != value || shownCurrency != currency) {
        shown = value
        shownCurrency = currency
        text = value?.let { MinorText.format(it, currency) }.orEmpty()
    }
    ReceiptField(
        label, text,
        onChange = {
            text = it
            shown = MinorText.parse(it, currency)
            onChange(shown)
        },
        modifier = modifier,
        provisional = provisional,
        error = if (text.isBlank()) required else value == null,
        keyboard = if (Money.exponent(currency) == 0) KeyboardType.Number else KeyboardType.Decimal,
        amount = true,
    )
}

/** `2027-01-05` 형식으로 쓰거나 달력에서 고른다. 날짜가 아니면 알리지 않는다. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun ReceiptDateField(label: String, value: String?, onChange: (String) -> Unit, modifier: Modifier = Modifier, provisional: Boolean = false, required: Boolean = true) {
    var picking by rememberSaveable { mutableStateOf(false) }
    var text by rememberSaveable(value) { mutableStateOf(value.orEmpty()) }
    ReceiptField(
        label, text,
        onChange = {
            text = it
            if (it != value && isDate(it)) onChange(it)
        },
        modifier = modifier,
        provisional = provisional,
        error = if (text.isEmpty()) required else !isDate(text),
        keyboard = KeyboardType.Number,
        hint = "2027-01-05",
        trailing = { JourneyIconButton(JourneyIcons.Calendar, stringResource(R.string.receipt_pick_date), onClick = { picking = true }) },
    )
    if (!picking) return
    val state = rememberDatePickerState(
        initialSelectedDateMillis = text.takeIf(::isDate)?.let { LocalDate.parse(it).atStartOfDay(ZoneOffset.UTC).toInstant().toEpochMilli() },
    )
    DatePickerDialog(
        onDismissRequest = { picking = false },
        confirmButton = {
            JourneyButton(stringResource(Design.string.action_confirm), onClick = {
                state.selectedDateMillis?.let { onChange(Instant.ofEpochMilli(it).atZone(ZoneOffset.UTC).toLocalDate().toString()) }
                picking = false
            })
        },
        dismissButton = { JourneyButton(stringResource(Design.string.action_cancel), { picking = false }, style = JourneyButtonStyle.Ghost) },
    ) { DatePicker(state) }
}

private fun isDate(text: String): Boolean = try {
    LocalDate.parse(text)
    true
} catch (_: DateTimeParseException) {
    false
}

/** 목록에서 하나를 고르는 행. 누르면 시트가 열린다. [none]을 주면 고르지 않을 수 있다. */
@Composable
internal fun PickerRow(
    label: String,
    selected: String?,
    options: List<Pair<String, String>>,
    onSelect: (String?) -> Unit,
    icon: Int,
    empty: String,
    modifier: Modifier = Modifier,
    none: String? = null,
) {
    var open by rememberSaveable { mutableStateOf(false) }
    val name = options.find { it.first == selected }?.second ?: empty
    ListRow(
        name, modifier, subtitle = label, icon = icon,
        trailing = { JourneyIcon(JourneyIcons.ChevronRight, null, size = 20.dp, tint = JourneyTheme.colors.iconSoft) },
        onClick = { open = true },
    )
    if (!open) return
    JourneySheet(onDismiss = { open = false }, title = label) {
        fun pick(value: String?) {
            onSelect(value)
            open = false
        }
        LazyColumn(Modifier.heightIn(max = 480.dp)) {
            if (none != null) item { ListRow(none, selected = selected == null, onClick = { pick(null) }) }
            items(options, key = { it.first }) { (id, text) -> ListRow(text, selected = id == selected, onClick = { pick(id) }) }
        }
    }
}

/** 통화 고르기 */
@Composable
internal fun CurrencyChips(selected: String, options: List<String>, onSelect: (String) -> Unit, modifier: Modifier = Modifier) = Chips(modifier) {
    options.forEach { JourneyChip(it, it == selected, onClick = { if (it != selected) onSelect(it) }) }
}
