package com.seonology.journey.feature.trips

import android.content.ActivityNotFoundException
import android.content.Context
import android.content.Intent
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
import androidx.compose.foundation.relocation.BringIntoViewRequester
import androidx.compose.foundation.relocation.bringIntoViewRequester
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.DatePicker
import androidx.compose.material3.DatePickerDialog
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.Text
import androidx.compose.material3.TimePicker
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
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import androidx.core.net.toUri
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import com.seonology.journey.core.designsystem.JourneyButton
import com.seonology.journey.core.designsystem.JourneyButtonStyle
import com.seonology.journey.core.designsystem.JourneyChip
import com.seonology.journey.core.designsystem.JourneyIconButton
import com.seonology.journey.core.designsystem.JourneyIcons
import com.seonology.journey.core.designsystem.JourneyShape
import com.seonology.journey.core.designsystem.JourneySnackbarHost
import com.seonology.journey.core.designsystem.JourneySpace
import com.seonology.journey.core.designsystem.JourneyTheme
import com.seonology.journey.core.designsystem.JourneyType
import com.seonology.journey.core.designsystem.LocalFloatingSpace
import com.seonology.journey.core.designsystem.showUndo
import java.time.Instant
import java.time.LocalTime
import java.time.ZoneOffset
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
    subtitle: String? = null,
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
                Column(Modifier.weight(1f).padding(vertical = 8.dp)) {
                    Text(title, Modifier.semantics { heading() }, color = c.text, style = if (onBack == null) JourneyType.titleLg else JourneyType.title)
                    if (subtitle != null) Text(subtitle, color = c.textSub, style = JourneyType.sub)
                }
                actions()
            }
            content()
        }
        JourneySnackbarHost(snackbar, Modifier.align(Alignment.BottomCenter).padding(bottom = LocalFloatingSpace.current))
    }
}

enum class TripTab { PLAN, EXPENSES, CHECKLIST, PHOTOS, NEARBY }

/** 여행 안의 화면 전환 */
@Composable
internal fun TripTabs(selected: TripTab, onSelect: (TripTab) -> Unit, modifier: Modifier = Modifier) {
    // 글자가 크면 뒤쪽 탭이 화면 밖에 있으므로 고른 탭까지 넘긴다.
    val visible = remember { BringIntoViewRequester() }
    LaunchedEffect(selected) { visible.bringIntoView() }
    ChipRow(modifier) {
        val tabs = listOf(
            Triple(TripTab.PLAN, R.string.tab_plan, JourneyIcons.List),
            Triple(TripTab.EXPENSES, R.string.tab_expenses, JourneyIcons.Receipt),
            Triple(TripTab.CHECKLIST, R.string.tab_checklist, JourneyIcons.Checklist),
            Triple(TripTab.PHOTOS, R.string.tab_photos, JourneyIcons.Photos),
            Triple(TripTab.NEARBY, R.string.tab_nearby, JourneyIcons.Locate),
        )
        tabs.forEach { (tab, label, icon) ->
            JourneyChip(
                stringResource(label), tab == selected, onClick = { if (tab != selected) onSelect(tab) },
                if (tab == selected) Modifier.bringIntoViewRequester(visible) else Modifier, icon,
            )
        }
    }
}

/** 옆으로 넘기는 칩 한 줄 */
@Composable
internal fun ChipRow(modifier: Modifier = Modifier, content: @Composable RowScope.() -> Unit) {
    Row(
        modifier.fillMaxWidth().horizontalScroll(rememberScrollState()).padding(horizontal = JourneySpace.page),
        horizontalArrangement = Arrangement.spacedBy(8.dp),
        verticalAlignment = Alignment.CenterVertically,
        content = content,
    )
}

/** 되돌리기 알림. 다른 화면에서 지운 것도 지금 화면에 이어서 띄운다. */
@Composable
internal fun UndoEffect(queue: UndoQueue, snackbar: SnackbarHostState) {
    val item by queue.current.collectAsStateWithLifecycle()
    val message = item?.let {
        stringResource(
            when (it.kind) {
                RemovedKind.TRIP -> R.string.removed_trip
                RemovedKind.CARD -> R.string.removed_card
                RemovedKind.CHECKLIST -> R.string.removed_checklist
            },
            it.title,
        )
    }
    val action = stringResource(Design.string.action_undo)
    val failed = stringResource(R.string.undo_failed)
    LaunchedEffect(item?.key) {
        val current = item ?: return@LaunchedEffect
        if (snackbar.showUndo(message.orEmpty(), action)) queue.undo(current.key)
    }
    LaunchedEffect(queue, failed) { queue.failures.collect { snackbar.showSnackbar(failed) } }
}

/** 한 줄 또는 여러 줄 입력 칸. 둥글기 12 */
@Composable
internal fun JourneyField(
    label: String,
    value: String,
    onChange: (String) -> Unit,
    modifier: Modifier = Modifier,
    hint: String? = null,
    error: Boolean = false,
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
        isError = error,
        keyboardOptions = KeyboardOptions(keyboardType = keyboard),
        singleLine = lines == 1,
        minLines = lines,
        shape = JourneyShape.input,
    )
}

/** `2026-12-01` 형식으로 쓰거나 달력에서 고른다. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun DateField(label: String, value: String, onChange: (String) -> Unit, modifier: Modifier = Modifier, error: Boolean = false) {
    var picking by rememberSaveable { mutableStateOf(false) }
    JourneyField(
        label, value, onChange, modifier,
        hint = "2026-12-01",
        error = error,
        keyboard = KeyboardType.Number,
        trailing = { JourneyIconButton(JourneyIcons.Calendar, stringResource(R.string.pick_date), onClick = { picking = true }) },
    )
    if (!picking) return
    val state = rememberDatePickerState(initialSelectedDateMillis = TripForm.date(value)?.atStartOfDay(ZoneOffset.UTC)?.toInstant()?.toEpochMilli())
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

/** `09:30` 형식으로 쓰거나 시계에서 고른다. 비우면 시각을 정하지 않은 것이다. */
@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun TimeField(label: String, value: String, onChange: (String) -> Unit, modifier: Modifier = Modifier, error: Boolean = false) {
    var picking by rememberSaveable { mutableStateOf(false) }
    JourneyField(
        label, value, onChange, modifier,
        hint = "09:30",
        error = error,
        trailing = {
            if (value.isEmpty()) {
                JourneyIconButton(JourneyIcons.Clock, stringResource(R.string.pick_time), onClick = { picking = true })
            } else {
                JourneyIconButton(JourneyIcons.Close, stringResource(R.string.clear_time), onClick = { onChange("") })
            }
        },
    )
    if (!picking) return
    val state = rememberTimePickerState(initialHour = 9, initialMinute = 0, is24Hour = true)
    AlertDialog(
        onDismissRequest = { picking = false },
        confirmButton = {
            JourneyButton(stringResource(Design.string.action_confirm), onClick = {
                onChange(LocalTime.of(state.hour, state.minute).toString())
                picking = false
            })
        },
        dismissButton = { JourneyButton(stringResource(Design.string.action_cancel), { picking = false }, style = JourneyButtonStyle.Ghost) },
        text = { TimePicker(state) },
        shape = JourneyShape.card,
        containerColor = JourneyTheme.colors.bgRaised,
    )
}

/** 입력 오류. 입력 칸 위에 한 줄로 쓴다. */
@Composable
internal fun ErrorText(text: String, modifier: Modifier = Modifier) = Text(text, modifier, color = JourneyTheme.colors.error, style = JourneyType.sub)

/** 외부 앱으로 연다. 열 앱이 없으면 false */
internal fun Context.open(url: String, action: String = Intent.ACTION_VIEW): Boolean = start(Intent(action, url.toUri()))

internal fun Context.start(intent: Intent): Boolean = try {
    startActivity(intent)
    true
} catch (_: ActivityNotFoundException) {
    false
} catch (_: SecurityException) {
    false
}
