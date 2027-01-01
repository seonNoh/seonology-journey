package com.seonology.journey.feature.places.history

import android.content.Intent
import android.provider.Settings
import androidx.activity.compose.LocalActivity
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.items
import androidx.compose.material3.Checkbox
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.Text
import androidx.compose.material3.TriStateCheckbox
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.toggleableState
import androidx.compose.ui.state.ToggleableState
import androidx.compose.ui.unit.dp
import androidx.core.net.toUri
import androidx.hilt.lifecycle.viewmodel.compose.hiltViewModel
import androidx.lifecycle.compose.LifecycleResumeEffect
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.navigation3.runtime.EntryProviderScope
import androidx.navigation3.runtime.NavKey
import coil3.compose.AsyncImage
import com.seonology.journey.core.database.PlaceSummary
import com.seonology.journey.core.designsystem.EmptyState
import com.seonology.journey.core.designsystem.JourneyButton
import com.seonology.journey.core.designsystem.JourneyButtonStyle
import com.seonology.journey.core.designsystem.JourneyIcon
import com.seonology.journey.core.designsystem.JourneyIconButton
import com.seonology.journey.core.designsystem.JourneyIcons
import com.seonology.journey.core.designsystem.JourneyShape
import com.seonology.journey.core.designsystem.JourneySnackbarHost
import com.seonology.journey.core.designsystem.JourneySpace
import com.seonology.journey.core.designsystem.JourneyTheme
import com.seonology.journey.core.designsystem.JourneyType
import com.seonology.journey.core.designsystem.ListRow
import com.seonology.journey.core.designsystem.LocalFloatingSpace
import com.seonology.journey.core.designsystem.ProgressBar
import com.seonology.journey.core.media.history.PhotoAccess
import com.seonology.journey.core.model.TimeText
import com.seonology.journey.feature.places.PlaceHistoryKey
import com.seonology.journey.feature.places.PlacesNavigation
import com.seonology.journey.feature.places.R
import java.time.format.DateTimeFormatter
import java.util.Locale
import com.seonology.journey.core.designsystem.R as Design

/** 지난 기록 가져오기. `:app`이 `placesEntries`에 넘긴다. */
fun EntryProviderScope<NavKey>.historyEntries(nav: PlacesNavigation) {
    entry<PlaceHistoryKey> { HistoryRoute(nav.back) }
}

/** 화면의 동작 */
internal class HistoryActions(
    val onStart: () -> Unit = {},
    val onPhotos: () -> Unit = {},
    val onCancel: () -> Unit = {},
    val onToggle: (id: Int) -> Unit = {},
    val onToggleYear: (year: Int) -> Unit = {},
    val onConfirm: () -> Unit = {},
    val onDiscardFailed: () -> Unit = {},
)

@Composable
internal fun HistoryRoute(onBack: () -> Unit, viewModel: HistoryViewModel = hiltViewModel()) {
    val state by viewModel.state.collectAsStateWithLifecycle()
    val context = LocalContext.current
    val activity = LocalActivity.current
    val snackbar = remember { SnackbarHostState() }
    val readFailed = stringResource(R.string.history_read_failed)
    val notSynced = stringResource(R.string.history_not_synced)
    // 시스템이 더 묻지 않으면 요청해도 창이 뜨지 않으므로 앱의 설정 화면을 연다.
    var blocked by rememberSaveable { mutableStateOf(false) }
    val request = rememberLauncherForActivityResult(ActivityResultContracts.RequestMultiplePermissions()) {
        if (viewModel.refreshAccess().readable) {
            viewModel.read()
        } else {
            blocked = viewModel.permissions.none { activity?.shouldShowRequestPermissionRationale(it) == true }
        }
    }
    val ask = {
        if (blocked) {
            context.startActivity(Intent(Settings.ACTION_APPLICATION_DETAILS_SETTINGS, "package:${context.packageName}".toUri()))
        } else {
            request.launch(viewModel.permissions.toTypedArray())
        }
    }
    LifecycleResumeEffect(viewModel) {
        if (viewModel.refreshAccess().readable) blocked = false
        onPauseOrDispose { }
    }
    LaunchedEffect(viewModel) {
        viewModel.messages.collect {
            snackbar.showSnackbar(
                when (it) {
                    HistoryMessage.READ_FAILED -> readFailed
                    HistoryMessage.NOT_SYNCED -> notSynced
                },
            )
        }
    }
    HistoryScreen(
        state,
        HistoryActions(
            onStart = { if (viewModel.refreshAccess().readable) viewModel.read() else ask() }, onPhotos = ask, onCancel = viewModel::cancel,
            onToggle = viewModel::toggle, onToggleYear = viewModel::toggleYear, onConfirm = viewModel::confirm, onDiscardFailed = viewModel::discardFailed,
        ),
        onBack = onBack, snackbar = snackbar,
    )
}

@Composable
internal fun HistoryScreen(
    state: HistoryUiState,
    actions: HistoryActions,
    modifier: Modifier = Modifier,
    onBack: () -> Unit = {},
    snackbar: SnackbarHostState = remember { SnackbarHostState() },
) {
    val c = JourneyTheme.colors
    var opened by rememberSaveable { mutableStateOf(emptyList<Int>()) }
    val step = state.step
    Box(modifier.fillMaxSize().background(c.bg)) {
        Column(Modifier.fillMaxSize()) {
            Row(Modifier.fillMaxWidth().heightIn(min = 64.dp).padding(horizontal = 4.dp), verticalAlignment = Alignment.CenterVertically) {
                JourneyIconButton(JourneyIcons.ArrowBack, stringResource(Design.string.action_back), onBack, tint = c.text)
                Text(stringResource(R.string.history_title), Modifier.weight(1f).padding(vertical = 8.dp).semantics { heading() }, color = c.text, style = JourneyType.title)
            }
            val picking = step is HistoryStep.Preview && step.found.visits.isNotEmpty()
            val bottom = if (picking) JourneySpace.page else JourneySpace.page + LocalFloatingSpace.current
            LazyColumn(Modifier.weight(1f).testTag("history"), contentPadding = PaddingValues(bottom = bottom)) {
                sending(state, actions.onDiscardFailed)
                when (step) {
                    HistoryStep.Intro -> item("intro") { Intro(state.access, actions.onStart) }
                    is HistoryStep.Reading -> item("reading") { Reading(step, actions.onCancel) }
                    is HistoryStep.Preview -> {
                        if (state.access == PhotoAccess.SELECTED) item("selected") { SelectedOnly(actions.onPhotos) }
                        preview(step, opened, { year -> opened = if (year in opened) opened - year else opened + year }, actions)
                    }
                }
            }
            if (step is HistoryStep.Preview && picking) {
                JourneyButton(
                    if (step.selected.isEmpty()) stringResource(R.string.history_choose) else stringResource(R.string.history_confirm, step.selected.size),
                    actions.onConfirm,
                    Modifier.fillMaxWidth().padding(JourneySpace.page).padding(bottom = LocalFloatingSpace.current).testTag("history-confirm"),
                    enabled = step.selected.isNotEmpty(),
                )
            }
        }
        JourneySnackbarHost(snackbar, Modifier.align(Alignment.BottomCenter).padding(bottom = LocalFloatingSpace.current))
    }
}

/** 보내는 중인 방문, 거절된 방문, 이번에 보낸 결과 */
private fun LazyListScope.sending(state: HistoryUiState, onDiscard: () -> Unit) {
    if (state.waiting > 0) {
        item("waiting") {
            ListRow(
                stringResource(R.string.history_waiting, state.waiting), Modifier.testTag("history-waiting"), stringResource(R.string.history_waiting_hint),
                JourneyIcons.CloudUpload, subtitleLines = 2,
            )
        }
    }
    if (state.failed > 0) {
        item("failed") {
            ListRow(
                stringResource(R.string.history_failed, state.failed), Modifier.testTag("history-failed"), stringResource(R.string.history_failed_hint),
                JourneyIcons.Warning, subtitleLines = 3,
                trailing = { JourneyButton(stringResource(R.string.history_discard), onDiscard, Modifier.testTag("history-discard"), JourneyButtonStyle.Ghost) },
            )
        }
    }
    if (state.sent.total > 0) {
        item("sent") {
            val details = listOfNotNull(
                state.sent.duplicates.takeIf { it > 0 }?.let { stringResource(R.string.history_duplicates, it) },
                state.sent.skipped.takeIf { it > 0 }?.let { stringResource(R.string.history_skipped, it) },
            )
            ListRow(
                stringResource(R.string.history_sent, state.sent.created), Modifier.testTag("history-sent"),
                details.joinToString(" · ").ifEmpty { null }, JourneyIcons.CheckCircle, subtitleLines = 2,
            )
        }
    }
}

@Composable
private fun Intro(access: PhotoAccess, onStart: () -> Unit) {
    val text = when (access) {
        PhotoAccess.NO_LOCATION -> R.string.history_need_location
        PhotoAccess.SELECTED -> R.string.history_selected_intro
        PhotoAccess.ALL, PhotoAccess.DENIED -> R.string.history_intro
    }
    EmptyState(
        stringResource(R.string.history_intro_title), Modifier.testTag("history-intro"), stringResource(text), JourneyIcons.Photos,
        stringResource(if (access.readable) R.string.history_start else R.string.history_allow), onStart,
    )
}

@Composable
private fun Reading(step: HistoryStep.Reading, onCancel: () -> Unit) {
    Column(Modifier.fillMaxWidth().padding(horizontal = JourneySpace.page, vertical = JourneySpace.section), Arrangement.spacedBy(JourneySpace.section)) {
        ProgressBar(
            step.done / step.total.coerceAtLeast(1).toFloat(), stringResource(R.string.history_reading),
            stringResource(R.string.history_progress, step.done, step.total), Modifier.testTag("history-progress"),
        )
        JourneyButton(stringResource(Design.string.action_cancel), onCancel, Modifier.fillMaxWidth().testTag("history-cancel"), JourneyButtonStyle.Secondary)
    }
}

@Composable
private fun SelectedOnly(onPhotos: () -> Unit) {
    ListRow(
        stringResource(R.string.history_selected), Modifier.testTag("history-selected"), stringResource(R.string.history_selected_hint), JourneyIcons.Info,
        subtitleLines = 2, onClick = onPhotos,
    )
}

private fun LazyListScope.preview(step: HistoryStep.Preview, opened: List<Int>, onOpen: (Int) -> Unit, actions: HistoryActions) {
    item("summary") { Summary(step.found) }
    step.years.forEach { (year, visits) ->
        item("year-$year") { YearRow(year, visits, step.selected, year in opened, { actions.onToggleYear(year) }) { onOpen(year) } }
        if (year in opened) items(visits, key = { it.id }) { VisitRow(it, it.id in step.selected) { actions.onToggle(it.id) } }
    }
}

@Composable
private fun Summary(found: HistoryFound) {
    val photos = if (found.withoutLocation == 0) {
        stringResource(R.string.history_photos, found.photos)
    } else {
        stringResource(R.string.history_photos_without_location, found.photos, found.withoutLocation)
    }
    if (found.visits.isEmpty()) {
        EmptyState(stringResource(R.string.history_empty), Modifier.testTag("history-empty"), photos, JourneyIcons.Places)
        return
    }
    val c = JourneyTheme.colors
    Column(Modifier.padding(horizontal = JourneySpace.page, vertical = 8.dp), Arrangement.spacedBy(4.dp)) {
        Text(stringResource(R.string.history_found, found.visits.size), color = c.text, style = JourneyType.bodyStrong)
        Text(photos, color = c.textSub, style = JourneyType.sub)
        Text(stringResource(R.string.history_choose_hint), color = c.textSub, style = JourneyType.sub)
    }
}

@Composable
private fun YearRow(year: Int, visits: List<HistoryVisit>, selected: Set<Int>, opened: Boolean, onToggle: () -> Unit, onOpen: () -> Unit) {
    val chosen = visits.count { it.id in selected }
    val all = stringResource(R.string.history_year_all, year)
    ListRow(
        stringResource(R.string.history_year, year), Modifier.testTag("history-year-$year"),
        if (chosen == 0) stringResource(R.string.history_year_count, visits.size) else stringResource(R.string.history_year_chosen, visits.size, chosen),
        leading = {
            val checked = when (chosen) {
                0 -> ToggleableState.Off
                visits.size -> ToggleableState.On
                else -> ToggleableState.Indeterminate
            }
            TriStateCheckbox(checked, onToggle, Modifier.testTag("history-all-$year").semantics { contentDescription = all })
        },
        trailing = { JourneyIcon(if (opened) JourneyIcons.ChevronUp else JourneyIcons.ChevronDown, null, tint = JourneyTheme.colors.iconSoft) },
        onClickLabel = stringResource(if (opened) R.string.history_fold else R.string.history_unfold), onClick = onOpen,
    )
}

@Composable
private fun VisitRow(visit: HistoryVisit, selected: Boolean, onToggle: () -> Unit) {
    val locale = LocalConfiguration.current.locales[0]
    val date = visit.startsAt.toLocalDate()
    val details = listOfNotNull(
        visit.near?.let { stringResource(R.string.history_near, placeName(it, locale)) }, times(visit), stringResource(R.string.history_photo_count, visit.count),
    )
    ListRow(
        stringResource(R.string.history_date, date.monthValue, date.dayOfMonth, TimeText.weekday("$date", locale)),
        Modifier.testTag("history-visit-${visit.id}").semantics { toggleableState = ToggleableState(selected) },
        details.joinToString(" · "),
        leading = {
            Row(horizontalArrangement = Arrangement.spacedBy(12.dp), verticalAlignment = Alignment.CenterVertically) {
                Box(Modifier.size(JourneySpace.touch), Alignment.Center) { Checkbox(selected, onCheckedChange = null) }
                AsyncImage(visit.cover, null, Modifier.size(40.dp).clip(JourneyShape.input).background(JourneyTheme.colors.bgWeak), contentScale = ContentScale.Crop)
            }
        },
        subtitleLines = 2, onClick = onToggle,
    )
}

private val HourMinute = DateTimeFormatter.ofPattern("HH:mm")

private fun times(visit: HistoryVisit): String {
    val start = visit.startsAt.format(HourMinute)
    val end = visit.endsAt.format(HourMinute)
    return if (start == end) start else "$start–$end"
}

private fun placeName(summary: PlaceSummary, locale: Locale): String {
    val translated = if (locale.language == "ja") summary.place.nameJa else summary.place.nameKo
    return summary.alias ?: translated ?: summary.place.name
}
