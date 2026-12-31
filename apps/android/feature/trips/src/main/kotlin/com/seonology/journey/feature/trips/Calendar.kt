package com.seonology.journey.feature.trips

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.hilt.lifecycle.viewmodel.compose.hiltViewModel
import androidx.lifecycle.ViewModel
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.viewModelScope
import com.seonology.journey.core.database.TripDao
import com.seonology.journey.core.database.TripRow
import com.seonology.journey.core.designsystem.EmptyState
import com.seonology.journey.core.designsystem.JourneyCard
import com.seonology.journey.core.designsystem.JourneyIconButton
import com.seonology.journey.core.designsystem.JourneyIcons
import com.seonology.journey.core.designsystem.JourneyShape
import com.seonology.journey.core.designsystem.JourneySpace
import com.seonology.journey.core.designsystem.JourneyTheme
import com.seonology.journey.core.designsystem.JourneyType
import com.seonology.journey.core.designsystem.ListRow
import com.seonology.journey.core.designsystem.LocalFloatingSpace
import com.seonology.journey.core.designsystem.SectionHeader
import com.seonology.journey.core.model.TimeText
import dagger.hilt.android.lifecycle.HiltViewModel
import java.time.LocalDate
import java.time.YearMonth
import java.time.format.DateTimeFormatter
import java.time.format.TextStyle
import java.time.temporal.WeekFields
import javax.inject.Inject
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.stateIn

@HiltViewModel
class CalendarViewModel @Inject constructor(trips: TripDao, undo: UndoQueue, private val selection: TripSelection) : ViewModel() {
    val trips: StateFlow<List<TripRow>?> = combine(trips.observeAll(), undo.hidden) { rows, hidden -> rows.filter { it.id !in hidden } }
        .stateIn(viewModelScope, SharingStarted.WhileSubscribed(5_000), null)

    fun select(tripId: String) = selection.select(tripId)
}

@Composable
fun CalendarRoute(onBack: () -> Unit, onOpenTrip: (tripId: String) -> Unit, viewModel: CalendarViewModel = hiltViewModel()) {
    val trips by viewModel.trips.collectAsStateWithLifecycle()
    CalendarScreen(trips ?: return, onBack = onBack, onOpen = {
        viewModel.select(it)
        onOpenTrip(it)
    })
}

/** 월별 달력에 여행 기간을 막대로 그린다. 같은 여행을 아래 목록에서도 열 수 있다. */
@Composable
fun CalendarScreen(
    trips: List<TripRow>,
    modifier: Modifier = Modifier,
    today: LocalDate = LocalDate.now(),
    onBack: () -> Unit = {},
    onOpen: (tripId: String) -> Unit = {},
) {
    var shown by rememberSaveable { mutableStateOf(YearMonth.from(today).toString()) }
    val month = YearMonth.parse(shown)
    ScreenFrame(stringResource(R.string.calendar_title), remember { SnackbarHostState() }, modifier, onBack = onBack) {
        if (isWide()) {
            Row(Modifier.fillMaxSize().padding(JourneySpace.page), horizontalArrangement = Arrangement.spacedBy(JourneySpace.section)) {
                Column(Modifier.weight(0.6f).verticalScroll(rememberScrollState())) { MonthGrid(month, trips, today, { shown = it.toString() }, onOpen) }
                Column(Modifier.weight(0.4f).verticalScroll(rememberScrollState())) { MonthTrips(month, trips, onOpen) }
            }
        } else {
            Column(Modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(JourneySpace.page).padding(bottom = LocalFloatingSpace.current)) {
                MonthGrid(month, trips, today, { shown = it.toString() }, onOpen)
                MonthTrips(month, trips, onOpen)
            }
        }
    }
}

@Composable
private fun MonthGrid(month: YearMonth, trips: List<TripRow>, today: LocalDate, onMonth: (YearMonth) -> Unit, onOpen: (String) -> Unit) {
    val c = JourneyTheme.colors
    val locale = locale()
    Row(verticalAlignment = Alignment.CenterVertically) {
        JourneyIconButton(JourneyIcons.ChevronLeft, stringResource(R.string.calendar_previous), onClick = { onMonth(month.minusMonths(1)) })
        Text(
            month.format(DateTimeFormatter.ofPattern(stringResource(R.string.calendar_month_pattern), locale)),
            Modifier.weight(1f).semantics {
                heading()
                liveRegion = LiveRegionMode.Polite
            },
            color = c.text, style = JourneyType.title, textAlign = TextAlign.Center,
        )
        JourneyIconButton(JourneyIcons.ChevronRight, stringResource(R.string.calendar_next), onClick = { onMonth(month.plusMonths(1)) })
    }
    val firstDay = WeekFields.of(locale).firstDayOfWeek
    val weeks = CalendarMonth.weeks(month, trips, firstDay)
    val titles = trips.associate { it.id to it.title }
    Row(Modifier.fillMaxWidth().padding(vertical = 8.dp)) {
        repeat(7) { index ->
            Text(
                firstDay.plus(index.toLong()).getDisplayName(TextStyle.SHORT, locale),
                Modifier.weight(1f), color = c.textSub, style = JourneyType.caption, textAlign = TextAlign.Center,
            )
        }
    }
    weeks.forEach { week ->
        Column(Modifier.fillMaxWidth().heightIn(min = 56.dp).padding(bottom = 4.dp), verticalArrangement = Arrangement.spacedBy(2.dp)) {
            Row {
                week.days.forEach { day ->
                    val isToday = day == today
                    Box(Modifier.weight(1f), contentAlignment = Alignment.Center) {
                        Text(
                            "${day.dayOfMonth}",
                            Modifier.background(if (isToday) c.text else c.bg, JourneyShape.pill).padding(horizontal = 8.dp, vertical = 4.dp),
                            color = when {
                                isToday -> c.bg
                                YearMonth.from(day) == month -> c.text
                                else -> c.textSub
                            },
                            style = if (YearMonth.from(day) == month) JourneyType.subStrong else JourneyType.sub,
                        )
                    }
                }
            }
            repeat(week.lanes) { lane -> BarLane(week.bars.filter { it.lane == lane }, titles, onOpen) }
        }
    }
}

@Composable
private fun BarLane(bars: List<TripBar>, titles: Map<String, String>, onOpen: (String) -> Unit) {
    val c = JourneyTheme.colors
    val large = isLargeText()
    Row(Modifier.fillMaxWidth()) {
        var column = 0
        bars.sortedBy { it.first }.forEach { bar ->
            if (bar.first > column) Spacer(Modifier.weight((bar.first - column).toFloat()))
            val title = titles[bar.tripId].orEmpty()
            val start = if (bar.starts) 8.dp else 0.dp
            val end = if (bar.ends) 8.dp else 0.dp
            Box(
                Modifier.weight((bar.last - bar.first + 1).toFloat())
                    .padding(start = if (bar.starts) 2.dp else 0.dp, end = if (bar.ends) 2.dp else 0.dp)
                    .clip(RoundedCornerShape(topStart = start, bottomStart = start, topEnd = end, bottomEnd = end))
                    .background(c.brandWeak)
                    .clickable(role = Role.Button) { onOpen(bar.tripId) }
                    .semantics { contentDescription = title }
                    .testTag("bar-${bar.tripId}")
                    .heightIn(min = 24.dp)
                    .padding(horizontal = 6.dp, vertical = 4.dp),
            ) {
                // 하루짜리 막대와 큰 글자에서는 제목이 잘리므로 아래 목록에만 적는다.
                if (!large && bar.starts && bar.last - bar.first >= 2) {
                    Text(title, color = c.brandText, style = JourneyType.caption, maxLines = 1, overflow = TextOverflow.Ellipsis)
                }
            }
            column = bar.last + 1
        }
        if (column < 7) Spacer(Modifier.weight((7 - column).toFloat()))
    }
}

@Composable
private fun MonthTrips(month: YearMonth, trips: List<TripRow>, onOpen: (String) -> Unit) {
    val shown = CalendarMonth.inMonth(month, trips)
    if (shown.isEmpty()) {
        EmptyState(stringResource(R.string.calendar_empty), icon = JourneyIcons.Calendar)
        return
    }
    SectionHeader(stringResource(R.string.calendar_trips))
    JourneyCard(Modifier.fillMaxWidth(), padded = false) {
        shown.forEach { trip ->
            ListRow(trip.title, subtitle = TimeText.range(trip.startDate, trip.endDate), icon = JourneyIcons.Trips, onClick = { onOpen(trip.id) })
        }
    }
}
