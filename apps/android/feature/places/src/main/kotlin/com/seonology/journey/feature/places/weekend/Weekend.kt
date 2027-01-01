package com.seonology.journey.feature.places.weekend

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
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
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import androidx.hilt.lifecycle.viewmodel.compose.hiltViewModel
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.navigation3.runtime.EntryProviderScope
import androidx.navigation3.runtime.NavKey
import com.seonology.journey.api.model.AreaRecommendation
import com.seonology.journey.api.model.ExcludedArea
import com.seonology.journey.api.model.SavedPlace
import com.seonology.journey.core.designsystem.AmountText
import com.seonology.journey.core.designsystem.EmptyState
import com.seonology.journey.core.designsystem.JourneyButton
import com.seonology.journey.core.designsystem.JourneyCard
import com.seonology.journey.core.designsystem.JourneyChip
import com.seonology.journey.core.designsystem.JourneyIcons
import com.seonology.journey.core.designsystem.JourneySpace
import com.seonology.journey.core.designsystem.JourneyTheme
import com.seonology.journey.core.designsystem.JourneyType
import com.seonology.journey.core.designsystem.ListRow
import com.seonology.journey.core.designsystem.LocalFloatingSpace
import com.seonology.journey.core.designsystem.OfflineBanner
import com.seonology.journey.core.designsystem.SectionHeader
import com.seonology.journey.core.designsystem.StatusPill
import com.seonology.journey.core.designsystem.StatusTone
import com.seonology.journey.core.model.Money
import com.seonology.journey.feature.places.PlaceKey
import com.seonology.journey.feature.places.PlacesMapContent
import com.seonology.journey.feature.places.PlacesMapState
import com.seonology.journey.feature.places.PlacesNavigation
import com.seonology.journey.feature.places.R
import com.seonology.journey.feature.places.WeekendKey
import com.seonology.journey.feature.places.nearby.AttributionLines
import com.seonology.journey.feature.places.nearby.ChipRow
import com.seonology.journey.feature.places.nearby.DiscoverFrame
import com.seonology.journey.feature.places.nearby.DismissButton
import com.seonology.journey.feature.places.nearby.DismissEffect
import com.seonology.journey.feature.places.nearby.ListWithMap
import com.seonology.journey.feature.places.nearby.Notice
import com.seonology.journey.feature.places.nearby.basisText
import com.seonology.journey.feature.places.nearby.dayText
import com.seonology.journey.feature.places.nearby.isJapanese
import com.seonology.journey.feature.places.nearby.label
import com.seonology.journey.feature.places.nearby.reasonText
import com.seonology.journey.feature.places.nearby.shown
import com.seonology.journey.feature.places.nearby.text
import com.seonology.journey.feature.places.nearby.weatherText

/** 이번 주말의 화면 묶음. `:app`이 `placesEntries`에 넘긴다. */
fun EntryProviderScope<NavKey>.weekendEntries(nav: PlacesNavigation) {
    entry<WeekendKey> { WeekendRoute(nav) }
}

@Composable
private fun WeekendRoute(nav: PlacesNavigation, viewModel: WeekendViewModel = hiltViewModel()) {
    val state by viewModel.state.collectAsStateWithLifecycle()
    val snackbar = remember { SnackbarHostState() }
    val japanese = isJapanese()
    DismissEffect(viewModel.dismissals, snackbar)
    WeekendScreen(
        state = state,
        map = nav.map,
        snackbar = snackbar,
        actions = WeekendActions(
            onBack = nav.back,
            onNights = viewModel::select,
            onRetry = viewModel::retry,
            onOpen = { place -> viewModel.open(place) { nav.navigate(PlaceKey(place.id)) } },
            onDismiss = viewModel::dismiss,
            onMakeTrip = { area, title -> viewModel.makeTrip(area, title, japanese, nav.openTrip) },
        ),
    )
}

class WeekendActions(
    val onBack: () -> Unit = {},
    val onNights: (Int) -> Unit = {},
    val onRetry: () -> Unit = {},
    val onOpen: (SavedPlace) -> Unit = {},
    val onDismiss: (placeId: String, name: String) -> Unit = { _, _ -> },
    /** 이미 만든 지역이면 그 여행을 연다. */
    val onMakeTrip: (area: AreaRecommendation, title: String) -> Unit = { _, _ -> },
)

/** 이번 주말에 갈 만한 지역 5곳과 눈 때문에 뺀 지역 */
@Composable
fun WeekendScreen(
    state: WeekendState,
    map: PlacesMapContent,
    modifier: Modifier = Modifier,
    snackbar: SnackbarHostState = remember { SnackbarHostState() },
    actions: WeekendActions = WeekendActions(),
) {
    val japanese = isJapanese()
    var selected by rememberSaveable { mutableStateOf<String?>(null) }
    DiscoverFrame(stringResource(R.string.discover_weekend_title), snackbar, actions.onBack, modifier) {
        ChipRow {
            JourneyChip(stringResource(R.string.discover_nights_0), state.nights == 0, { actions.onNights(0) }, Modifier.testTag("nights-0"))
            JourneyChip(stringResource(R.string.discover_nights_1), state.nights == 1, { actions.onNights(1) }, Modifier.testTag("nights-1"))
        }
        ListWithMap(
            list = { listModifier ->
                LazyColumn(
                    listModifier.testTag("weekend-list"),
                    contentPadding = PaddingValues(top = 8.dp, bottom = 16.dp + LocalFloatingSpace.current),
                    verticalArrangement = Arrangement.spacedBy(16.dp),
                ) {
                    item(key = "status") { Status(state, actions.onRetry) }
                    items(state.areas, key = { it.id }) { area ->
                        AreaCard(area, state, japanese, selected, actions, Modifier.padding(horizontal = JourneySpace.page))
                    }
                    if (state.excluded.isNotEmpty()) item(key = "excluded") { Excluded(state.excluded, japanese) }
                    item(key = "sources") {
                        AttributionLines(state.areas.flatMap(state::course).map { it.source.value }, weather = state.areas.any { it.weather.isNotEmpty() } || state.excluded.isNotEmpty())
                    }
                }
            },
            map = { map.Content(PlacesMapState(pins = WeekendRules.pins(state, japanese), selectedId = selected), { id -> selected = id }, null, it) },
        )
    }
}

@Composable
private fun Status(state: WeekendState, onRetry: () -> Unit) {
    Column(Modifier.fillMaxWidth(), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        if (!state.online) OfflineBanner(Modifier.padding(horizontal = JourneySpace.page))
        state.basis?.let { Notice(basisText(it), Modifier.testTag("basis")) }
        if (state.failed) Notice(stringResource(R.string.discover_failed), actionLabel = stringResource(R.string.discover_retry), onAction = onRetry)
        when {
            state.areas.isNotEmpty() -> Unit
            state.loading -> Notice(stringResource(R.string.discover_loading))
            state.snapshot == null -> if (!state.failed) EmptyState(stringResource(R.string.discover_not_fetched), icon = JourneyIcons.CloudOff)
            // 눈 때문에 모두 뺐으면 아래의 목록이 이유를 알려 준다.
            else -> EmptyState(
                stringResource(R.string.discover_weekend_empty),
                description = if (state.excluded.isEmpty()) stringResource(R.string.discover_weekend_empty_message) else null,
                icon = JourneyIcons.Places,
            )
        }
    }
}

@Composable
private fun AreaCard(area: AreaRecommendation, state: WeekendState, japanese: Boolean, selected: String?, actions: WeekendActions, modifier: Modifier) {
    val c = JourneyTheme.colors
    val name = area.areaName.shown(japanese)
    val title = stringResource(R.string.discover_trip_title, name)
    val reasons = area.reasons.mapNotNull { reasonText(it) }
    JourneyCard(modifier.fillMaxWidth().testTag("area-${area.areaCode}"), padded = false) {
        Column(Modifier.padding(JourneySpace.card), verticalArrangement = Arrangement.spacedBy(4.dp)) {
            Text(name, Modifier.semantics { heading() }, color = c.text, style = JourneyType.title)
            Text(driveText(area.minutes), color = c.textSub, style = JourneyType.sub)
            area.weather.forEach { day ->
                val weather = weatherText(day, snow = true)
                if (weather.isNotEmpty()) Text("${dayText(day.date)} · $weather", color = c.textSub, style = JourneyType.sub)
            }
            reasons.filter { !it.warning }.forEach { Text(it.text(), color = c.text, style = JourneyType.sub) }
            reasons.filter { it.warning }.forEach { StatusPill(it.text(), tone = StatusTone.Warning) }
        }
        val course = state.course(area)
        if (course.isNotEmpty()) {
            Text(
                stringResource(R.string.discover_course), Modifier.padding(horizontal = JourneySpace.card).semantics { heading() },
                color = c.text, style = JourneyType.subStrong,
            )
            course.forEachIndexed { index, place ->
                val placeName = place.shown(japanese)
                ListRow(
                    stringResource(R.string.discover_course_item, index + 1, placeName), Modifier.testTag("course-${place.id}"),
                    subtitle = stringResource(place.category.label()),
                    trailing = if (state.online) ({ DismissButton(placeName) { actions.onDismiss(place.id, placeName) } }) else null,
                    selected = place.id == selected,
                    onClickLabel = stringResource(R.string.discover_open_place),
                    onClick = { actions.onOpen(place) },
                )
            }
        }
        Column(Modifier.padding(JourneySpace.card), verticalArrangement = Arrangement.spacedBy(12.dp)) {
            area.estimatedMinorJpy?.takeIf { it > 0 }?.let { estimated ->
                Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(12.dp), verticalAlignment = Alignment.CenterVertically) {
                    Text(stringResource(R.string.discover_estimated), Modifier.weight(1f), color = c.textSub, style = JourneyType.sub)
                    AmountText(Money(estimated, Money.JPY), approximate = true)
                }
            }
            JourneyButton(
                stringResource(if (area.id in state.made) R.string.discover_open_trip else R.string.discover_make_trip),
                { actions.onMakeTrip(area, title) }, Modifier.fillMaxWidth().testTag("make-trip-${area.areaCode}"), icon = JourneyIcons.Calendar,
            )
        }
    }
}

/** 눈이 30cm 이상 와서 뺀 지역 */
@Composable
private fun Excluded(areas: List<ExcludedArea>, japanese: Boolean) {
    Column(Modifier.fillMaxWidth().testTag("excluded")) {
        SectionHeader(stringResource(R.string.discover_excluded), Modifier.padding(horizontal = JourneySpace.page))
        areas.forEach { area ->
            ListRow(
                area.nameKo?.takeIf { !japanese && it.isNotBlank() } ?: area.name,
                subtitle = reasonText(WeekendRules.reason(area))?.text(),
                icon = JourneyIcons.Warning,
                subtitleLines = Int.MAX_VALUE,
            )
        }
    }
}

@Composable
private fun driveText(minutes: Int): String = when {
    minutes < 60 -> stringResource(R.string.discover_drive_minutes, minutes)
    minutes % 60 == 0 -> stringResource(R.string.discover_drive_hours, minutes / 60)
    else -> stringResource(R.string.discover_drive_hours_minutes, minutes / 60, minutes % 60)
}
