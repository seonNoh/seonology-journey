package com.seonology.journey.feature.ledger

import androidx.compose.foundation.background
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.toggleable
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.DatePicker
import androidx.compose.material3.DatePickerDialog
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.material3.TimeInput
import androidx.compose.material3.adaptive.currentWindowAdaptiveInfoV2
import androidx.compose.material3.rememberDatePickerState
import androidx.compose.material3.rememberTimePickerState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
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
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import com.seonology.journey.core.database.TransactionRow
import com.seonology.journey.core.designsystem.AmountText
import com.seonology.journey.core.designsystem.HIDDEN_AMOUNT
import com.seonology.journey.core.designsystem.JourneyButton
import com.seonology.journey.core.designsystem.JourneyButtonStyle
import com.seonology.journey.core.designsystem.JourneyCard
import com.seonology.journey.core.designsystem.JourneyChip
import com.seonology.journey.core.designsystem.JourneyIcon
import com.seonology.journey.core.designsystem.JourneyIconButton
import com.seonology.journey.core.designsystem.JourneyIcons
import com.seonology.journey.core.designsystem.JourneyShape
import com.seonology.journey.core.designsystem.JourneySheet
import com.seonology.journey.core.designsystem.JourneySnackbarHost
import com.seonology.journey.core.designsystem.JourneySpace
import com.seonology.journey.core.designsystem.JourneyTheme
import com.seonology.journey.core.designsystem.JourneyType
import com.seonology.journey.core.designsystem.ListRow
import com.seonology.journey.core.designsystem.LocalAmountsHidden
import com.seonology.journey.core.designsystem.LocalFloatingSpace
import com.seonology.journey.core.designsystem.format
import com.seonology.journey.core.designsystem.showUndo
import com.seonology.journey.core.model.Money
import kotlinx.serialization.json.JsonArray
import java.time.Instant
import java.time.LocalDate
import java.time.LocalTime
import java.time.ZoneId
import java.time.ZoneOffset
import java.time.format.DateTimeFormatter
import com.seonology.journey.core.designsystem.R as Design

/** 두 칸으로 나누는 폭. 접는 폰을 펼친 화면부터이다. */
@Composable
internal fun isWide(): Boolean = currentWindowAdaptiveInfoV2().windowSizeClass.isWidthAtLeastBreakpoint(600)

/** 글자를 크게 쓰는 기기. 나란히 두던 것을 위아래로 놓는다. */
@Composable
internal fun isLargeText(): Boolean = LocalDensity.current.fontScale >= 1.5f

/** 제목, 뒤로 가기, 오른쪽 버튼, 아래의 알림을 갖춘 화면 틀 */
@Composable
internal fun ScreenFrame(
    title: String,
    snackbar: SnackbarHostState,
    modifier: Modifier = Modifier,
    onBack: (() -> Unit)? = null,
    actions: @Composable RowScope.() -> Unit = {},
    content: @Composable ColumnScope.() -> Unit,
) {
    val c = JourneyTheme.colors
    Box(modifier.fillMaxSize().background(c.bg)) {
        Column(Modifier.fillMaxSize()) {
            Row(
                Modifier.fillMaxWidth().heightIn(min = 64.dp).padding(start = if (onBack == null) JourneySpace.page else 4.dp, end = 4.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                if (onBack != null) JourneyIconButton(JourneyIcons.ArrowBack, stringResource(Design.string.action_back), onBack, tint = c.text)
                Text(title, Modifier.weight(1f).padding(vertical = 8.dp).semantics { heading() }, color = c.text, style = JourneyType.title)
                actions()
            }
            content()
        }
        JourneySnackbarHost(snackbar, Modifier.align(Alignment.BottomCenter).padding(bottom = LocalFloatingSpace.current))
    }
}

/** 옆으로 넘기는 칩 한 줄 */
@Composable
internal fun ChipRow(modifier: Modifier = Modifier, content: @Composable RowScope.() -> Unit) {
    Row(
        modifier.fillMaxWidth().horizontalScroll(rememberScrollState()),
        horizontalArrangement = Arrangement.spacedBy(8.dp),
        verticalAlignment = Alignment.CenterVertically,
        content = content,
    )
}

/** 문장 안에 넣는 금액. 금액만 따로 둘 수 있는 곳에는 [AmountText]를 쓴다. 금액 숨김이 똑같이 적용된다. */
@Composable
internal fun moneyText(money: Money, approximate: Boolean = false): String {
    if (LocalAmountsHidden.current) return HIDDEN_AMOUNT
    val amount = money.format(LocalConfiguration.current.locales[0])
    return if (approximate) stringResource(Design.string.amount_about, amount) else amount
}

@Composable
internal fun yenText(minor: Long): String = moneyText(Money(minor, Money.JPY))

/** 한 줄 또는 여러 줄 입력 칸. 둥글기 12 */
@Composable
internal fun LedgerField(
    label: String,
    value: String,
    onChange: (String) -> Unit,
    modifier: Modifier = Modifier,
    hint: String? = null,
    error: String? = null,
    keyboard: KeyboardType = KeyboardType.Text,
    lines: Int = 1,
    trailing: (@Composable () -> Unit)? = null,
) {
    OutlinedTextField(
        value = value,
        onValueChange = onChange,
        modifier = modifier.fillMaxWidth(),
        textStyle = JourneyType.body,
        label = { Text(label, style = JourneyType.sub) },
        placeholder = hint?.let { { Text(it, color = JourneyTheme.colors.textSub, style = JourneyType.body) } },
        trailingIcon = trailing,
        supportingText = error?.let { { Text(it, color = JourneyTheme.colors.error, style = JourneyType.sub) } },
        isError = error != null,
        keyboardOptions = KeyboardOptions(keyboardType = keyboard),
        singleLine = lines == 1,
        minLines = lines,
        shape = JourneyShape.input,
    )
}

/** 시트 안의 금액 입력 칸. [text]는 [MoneyPad]의 입력 형식이다. */
@Composable
internal fun MoneyField(label: String, text: String, currency: String, onText: (String) -> Unit, modifier: Modifier = Modifier, error: String? = null) {
    LedgerField(
        "$label ($currency)", text, { typed -> MoneyPad.typed(typed, currency)?.let(onText) }, modifier,
        error = error, keyboard = if (Money.exponent(currency) == 0) KeyboardType.Number else KeyboardType.Decimal,
    )
}

/** 달력에서 고르는 날짜 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun DateRow(label: String, date: LocalDate, onChange: (LocalDate) -> Unit, modifier: Modifier = Modifier) {
    var picking by rememberSaveable { mutableStateOf(false) }
    ListRow(label, modifier, subtitle = dateText(date), icon = JourneyIcons.Calendar, onClick = { picking = true })
    if (!picking) return
    val state = rememberDatePickerState(initialSelectedDateMillis = date.atStartOfDay(ZoneOffset.UTC).toInstant().toEpochMilli())
    DatePickerDialog(
        onDismissRequest = { picking = false },
        confirmButton = {
            JourneyButton(stringResource(Design.string.action_confirm), onClick = {
                state.selectedDateMillis?.let { onChange(Instant.ofEpochMilli(it).atZone(ZoneOffset.UTC).toLocalDate()) }
                picking = false
            })
        },
        dismissButton = { JourneyButton(stringResource(Design.string.action_cancel), { picking = false }, style = JourneyButtonStyle.Ghost) },
    ) { DatePicker(state) }
}

/** 시계에서 고르는 시각 */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun TimeRow(label: String, time: LocalTime, onChange: (LocalTime) -> Unit, modifier: Modifier = Modifier) {
    var picking by rememberSaveable { mutableStateOf(false) }
    ListRow(label, modifier, subtitle = time.format(DateTimeFormatter.ofPattern("HH:mm")), icon = JourneyIcons.Clock, onClick = { picking = true })
    if (!picking) return
    val state = rememberTimePickerState(time.hour, time.minute, is24Hour = true)
    AlertDialog(
        onDismissRequest = { picking = false },
        confirmButton = {
            JourneyButton(stringResource(Design.string.action_confirm), onClick = {
                onChange(LocalTime.of(state.hour, state.minute))
                picking = false
            })
        },
        dismissButton = { JourneyButton(stringResource(Design.string.action_cancel), { picking = false }, style = JourneyButtonStyle.Ghost) },
        // 시계판은 글자를 키우거나 화면이 낮으면 잘리므로 숫자를 넣는 칸을 쓴다.
        text = { TimeInput(state) },
    )
}

/** `12월 29일 화요일`, `12月29日(火)`. 올해가 아니면 연도를 붙인다. */
@Composable
internal fun dateText(date: LocalDate, today: LocalDate = LocalDate.now()): String {
    val pattern = stringResource(if (date.year == today.year) R.string.ledger_date_pattern else R.string.ledger_date_pattern_year)
    return date.format(DateTimeFormatter.ofPattern(pattern, LocalConfiguration.current.locales[0]))
}

@Composable
internal fun dateText(date: String): String = runCatching { LocalDate.parse(date) }.getOrNull()?.let { dateText(it) } ?: date

/** 서버의 값을 받은 시각 */
@Composable
internal fun AsOf(fetchedAt: Long?, modifier: Modifier = Modifier) {
    val text = if (fetchedAt == null) {
        stringResource(R.string.ledger_as_of_never)
    } else {
        val pattern = stringResource(R.string.ledger_time_pattern)
        val at = Instant.ofEpochMilli(fetchedAt).atZone(ZoneId.systemDefault())
        stringResource(R.string.ledger_as_of, at.format(DateTimeFormatter.ofPattern(pattern, LocalConfiguration.current.locales[0])))
    }
    Text(text, modifier, color = JourneyTheme.colors.textSub, style = JourneyType.sub)
}

/** 이름은 왼쪽, 값은 오른쪽 */
@Composable
internal fun Fact(label: String, modifier: Modifier = Modifier, value: @Composable () -> Unit) {
    val c = JourneyTheme.colors
    if (isLargeText()) {
        Column(modifier.fillMaxWidth().padding(vertical = 8.dp)) {
            Text(label, color = c.textSub, style = JourneyType.sub)
            value()
        }
    } else {
        Row(modifier.fillMaxWidth().heightIn(min = 40.dp), Arrangement.spacedBy(12.dp), Alignment.CenterVertically) {
            Text(label, Modifier.weight(1f), color = c.textSub, style = JourneyType.sub)
            value()
        }
    }
}

@Composable
internal fun FactText(text: String) = Text(text, color = JourneyTheme.colors.text, style = JourneyType.subStrong)

@Composable
internal fun FactAmount(minor: Long, currency: String = Money.JPY, approximate: Boolean = false, over: Boolean = false) = AmountText(
    Money(minor, currency), style = JourneyType.subStrong, approximate = approximate,
    color = if (over) JourneyTheme.colors.error else JourneyTheme.colors.text,
)

@Composable
internal fun SwitchRow(label: String, checked: Boolean, onChange: (Boolean) -> Unit, modifier: Modifier = Modifier, hint: String? = null, enabled: Boolean = true) {
    val c = JourneyTheme.colors
    Row(
        modifier.fillMaxWidth().toggleable(checked, enabled = enabled, role = Role.Switch, onValueChange = onChange).heightIn(min = JourneySpace.touch)
            .padding(vertical = 8.dp),
        Arrangement.spacedBy(12.dp), Alignment.CenterVertically,
    ) {
        Column(Modifier.weight(1f)) {
            Text(label, color = c.text, style = JourneyType.body)
            if (hint != null) Text(hint, color = c.textSub, style = JourneyType.sub)
        }
        Switch(checked, onCheckedChange = null, enabled = enabled)
    }
}

/** 고를 수 있는 값 하나 */
internal data class Choice(val id: String?, val label: String, val icon: Int? = null, val detail: String? = null)

/** 목록에서 하나를 고르는 시트 */
@Composable
internal fun ChoiceSheet(title: String, choices: List<Choice>, selected: String?, onChoose: (String?) -> Unit, onDismiss: () -> Unit) {
    JourneySheet(onDismiss, title = title) {
        LazyColumn(Modifier.testTag("choices")) {
            items(choices, key = { it.id.orEmpty() }) { choice ->
                ListRow(
                    choice.label, Modifier.testTag("choice-${choice.id.orEmpty()}"), subtitle = choice.detail, icon = choice.icon,
                    selected = choice.id == selected,
                    trailing = if (choice.id == selected) ({ JourneyIcon(JourneyIcons.Check, contentDescription = null, tint = JourneyTheme.colors.brandText) }) else null,
                    onClick = { onChoose(choice.id) },
                )
            }
        }
    }
}

@Composable
internal fun CategorySheet(book: LedgerBook, flows: Set<String>, selected: String?, onChoose: (String?) -> Unit, onDismiss: () -> Unit, none: String? = null) {
    val japanese = isJapanese()
    val choices = remember(book, flows, selected, japanese, none) {
        fun name(id: String?) = book.category(id)?.let { if (japanese) it.nameJa else it.nameKo }
        listOfNotNull(none?.let { Choice(null, it) }) +
            book.choices(flows, selected).map { Choice(it.id, name(it.id).orEmpty(), book.categoryIcon(it.id), name(it.parentId)) }
    }
    ChoiceSheet(stringResource(R.string.ledger_category), choices, selected, onChoose, onDismiss)
}

@Composable
internal fun TripSheet(book: LedgerBook, selected: String?, onChoose: (String?) -> Unit, onDismiss: () -> Unit, none: String) {
    val choices = listOf(Choice(null, none)) +
        book.trips.sortedByDescending { it.startDate }.map { Choice(it.id, it.title, JourneyIcons.Trips, "${it.startDate} – ${it.endDate}") }
    ChoiceSheet(stringResource(R.string.ledger_trip), choices, selected, onChoose, onDismiss)
}

@Composable
internal fun typeName(type: String): String = stringResource(
    when (type) {
        "income" -> R.string.ledger_type_income
        "transfer" -> R.string.ledger_type_transfer
        "refund" -> R.string.ledger_type_refund
        "adjustment" -> R.string.ledger_type_adjustment
        "opening" -> R.string.ledger_type_opening
        else -> R.string.ledger_type_expense
    },
)

/** 거래 한 줄. 가게와 설명은 왼쪽, 금액은 오른쪽이다. 화면 읽기는 한 문장으로 읽는다. */
@Composable
internal fun TransactionListRow(
    row: TransactionRow,
    book: LedgerBook,
    modifier: Modifier = Modifier,
    selected: Boolean = false,
    leading: (@Composable () -> Unit)? = null,
    showDate: Boolean = false,
    onClick: () -> Unit,
) {
    val japanese = isJapanese()
    val payload = remember(row.payload) { json(row.payload) }
    val merchant = (if (japanese) null else payload.string("merchant_name_ko")) ?: row.merchant?.takeIf { it.isNotBlank() }
    val categories = (payload["splits"] as? JsonArray)?.size ?: 0
    val category = when {
        row.categoryId == null -> null
        categories > 1 -> stringResource(R.string.ledger_category_more, book.categoryName(row.categoryId), categories - 1)
        else -> book.categoryName(row.categoryId)
    }
    val subtitle = listOfNotNull(
        dateText(row.bookedOn).takeIf { showDate },
        category.takeIf { merchant != null } ?: typeName(row.type).takeIf { merchant != null || category != null },
        book.trip(row.tripId)?.title,
        stringResource(R.string.ledger_private).takeIf { row.private },
        stringResource(R.string.ledger_needs_review).takeIf { row.reviewState == "needs_review" },
        stringResource(R.string.ledger_status_voided).takeIf { row.status == "voided" },
    ).joinToString(" · ")
    ListRow(
        merchant ?: category ?: typeName(row.type), modifier, subtitle = subtitle.ifEmpty { null }, subtitleLines = if (showDate) 2 else 1,
        icon = book.categoryIcon(row.categoryId), leading = leading, selected = selected, onClick = onClick,
        trailing = {
            Column(horizontalAlignment = Alignment.End) {
                AmountText(Money(row.totalMinor, row.currency), income = row.type == "income" || row.type == "refund")
                if (row.currency != Money.JPY) {
                    AmountText(Money(row.baseMinorJpy, Money.JPY), style = JourneyType.sub, color = JourneyTheme.colors.textSub, approximate = row.estimated)
                }
            }
        },
    )
}

/** 되돌리기 알림. 상세 화면에서 지운 거래도 목록에 이어서 띄운다. */
@Composable
internal fun RemovedEffect(removed: RemovedTransactions?, snackbar: SnackbarHostState, onUndo: (Long) -> Unit) {
    val message = removed?.let { it.title?.let { title -> stringResource(R.string.ledger_removed, title) } ?: stringResource(R.string.ledger_removed_count, it.count) }
    val action = stringResource(Design.string.action_undo)
    LaunchedEffect(removed?.key) {
        val current = removed ?: return@LaunchedEffect
        if (snackbar.showUndo(message.orEmpty(), action)) onUndo(current.key)
    }
}

/** 오류나 결과를 알리는 한 줄 */
@Composable
internal fun NoticeEffect(notice: Notice?, snackbar: SnackbarHostState, onShown: () -> Unit) {
    val message = notice?.let { stringResource(it.message) }
    LaunchedEffect(notice?.key) {
        if (message != null) {
            snackbar.showSnackbar(message)
            onShown()
        }
    }
}

/** 같은 알림을 다시 띄울 수 있도록 [key]를 매번 바꾼다. */
data class Notice(val message: Int, val key: Long = System.nanoTime())

/** 화면 맨 아래에 두는 저장 버튼 */
@Composable
internal fun SaveButton(onClick: () -> Unit, modifier: Modifier = Modifier, enabled: Boolean = true, text: String = stringResource(Design.string.action_save)) =
    JourneyButton(text, onClick, modifier.fillMaxWidth().testTag("save"), enabled = enabled)

/** 눌러서 값을 고르는 칩 묶음 */
@Composable
internal fun <T> Choices(options: List<Pair<T, String>>, selected: T, onSelect: (T) -> Unit, modifier: Modifier = Modifier, enabled: Boolean = true) {
    ChipRow(modifier) {
        options.forEach { (value, label) -> JourneyChip(label, value == selected, { onSelect(value) }, Modifier.testTag("option-$value"), enabled = enabled) }
    }
}

@Composable
internal fun Card(modifier: Modifier = Modifier, content: @Composable ColumnScope.() -> Unit) = JourneyCard(modifier.fillMaxWidth(), content = content)
