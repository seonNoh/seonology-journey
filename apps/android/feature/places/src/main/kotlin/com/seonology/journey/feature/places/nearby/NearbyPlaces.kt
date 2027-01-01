package com.seonology.journey.feature.places.nearby

import android.Manifest
import android.content.Intent
import android.provider.Settings
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.min
import androidx.core.net.toUri
import androidx.hilt.lifecycle.viewmodel.compose.hiltViewModel
import androidx.lifecycle.compose.LifecycleResumeEffect
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.navigation3.runtime.EntryProviderScope
import androidx.navigation3.runtime.NavKey
import com.seonology.journey.api.model.GooglePlace
import com.seonology.journey.api.model.NearbyRequest
import com.seonology.journey.api.model.PlaceRecommendation
import com.seonology.journey.api.model.SavedPlace
import com.seonology.journey.core.designsystem.JourneyChip
import com.seonology.journey.core.designsystem.JourneyIconButton
import com.seonology.journey.core.designsystem.JourneyIcons
import com.seonology.journey.core.designsystem.JourneyShape
import com.seonology.journey.core.designsystem.JourneySpace
import com.seonology.journey.core.designsystem.JourneyTheme
import com.seonology.journey.core.designsystem.JourneyType
import com.seonology.journey.core.designsystem.ListRow
import com.seonology.journey.core.designsystem.LocalFloatingSpace
import com.seonology.journey.core.designsystem.OfflineBanner
import com.seonology.journey.core.designsystem.SectionHeader
import com.seonology.journey.core.model.PlaceCategory
import com.seonology.journey.feature.places.NearbyPlacesKey
import com.seonology.journey.feature.places.PlaceAt
import com.seonology.journey.feature.places.PlaceKey
import com.seonology.journey.feature.places.PlacesMapContent
import com.seonology.journey.feature.places.PlacesMapState
import com.seonology.journey.feature.places.PlacesNavigation
import com.seonology.journey.feature.places.R

/** 지금 주변의 화면 묶음. `:app`이 `placesEntries`에 넘긴다. */
fun EntryProviderScope<NavKey>.nearbyEntries(nav: PlacesNavigation) {
    entry<NearbyPlacesKey> { NearbyPlacesRoute(nav) }
}

@Composable
private fun NearbyPlacesRoute(nav: PlacesNavigation, viewModel: NearbyPlacesViewModel = hiltViewModel()) {
    val state by viewModel.state.collectAsStateWithLifecycle()
    val context = LocalContext.current
    val snackbar = remember { SnackbarHostState() }
    var denied by rememberSaveable { mutableStateOf(false) }
    val permission = rememberLauncherForActivityResult(ActivityResultContracts.RequestMultiplePermissions()) { result ->
        denied = result.values.none { it }
        viewModel.locate()
    }
    LifecycleResumeEffect(viewModel) {
        viewModel.locate()
        onPauseOrDispose {}
    }
    DismissEffect(viewModel.dismissals, snackbar)
    NearbyPlacesScreen(
        state = state,
        map = nav.map,
        snackbar = snackbar,
        permissionDenied = denied,
        actions = NearbyActions(
            onBack = nav.back,
            onLocate = { viewModel.locate() },
            onAllow = {
                if (denied) {
                    // 두 번 거부하면 시스템이 더 묻지 않으므로 설정 화면을 연다.
                    context.start(Intent(Settings.ACTION_APPLICATION_DETAILS_SETTINGS, "package:${context.packageName}".toUri()))
                } else {
                    permission.launch(arrayOf(Manifest.permission.ACCESS_FINE_LOCATION, Manifest.permission.ACCESS_COARSE_LOCATION))
                }
            },
            onFilter = viewModel::change,
            onRetry = viewModel::retry,
            onOpen = { place -> viewModel.open(place) { nav.navigate(PlaceKey(place.id)) } },
            onOpenSaved = { nav.navigate(PlaceKey(it)) },
            onOpenGoogle = { context.start(Intent(Intent.ACTION_VIEW, it.mapsUrl.toUri())) },
            onDismiss = viewModel::dismiss,
        ),
    )
}

/** 화면의 조작. [onDismiss]에는 장소의 번호와 이름을 넘긴다. */
class NearbyActions(
    val onBack: () -> Unit = {},
    val onLocate: () -> Unit = {},
    val onAllow: () -> Unit = {},
    val onFilter: (NearbyFilter) -> Unit = {},
    val onRetry: () -> Unit = {},
    val onOpen: (SavedPlace) -> Unit = {},
    val onOpenSaved: (placeId: String) -> Unit = {},
    val onOpenGoogle: (GooglePlace) -> Unit = {},
    val onDismiss: (placeId: String, name: String) -> Unit = { _, _ -> },
)

/** 지금 갈 만한 곳. 접은 화면은 지도 아래에 목록을, 펼친 화면은 목록 오른쪽에 지도를 둔다. */
@Composable
fun NearbyPlacesScreen(
    state: NearbyPlacesState,
    map: PlacesMapContent,
    modifier: Modifier = Modifier,
    snackbar: SnackbarHostState = remember { SnackbarHostState() },
    permissionDenied: Boolean = false,
    actions: NearbyActions = NearbyActions(),
) {
    val c = JourneyTheme.colors
    val japanese = isJapanese()
    val entries = remember(state.result, state.saved, state.hidden) { state.entries() }
    var selected by rememberSaveable { mutableStateOf<String?>(null) }
    val scroll = rememberLazyListState()
    LaunchedEffect(selected) {
        // 첫 칸은 조건과 안내이다.
        val index = entries.indexOfFirst { it.key == selected }
        if (index >= 0) scroll.animateScrollToItem(index + 1)
    }
    val drawMap: @Composable (Modifier) -> Unit = { mapModifier ->
        map.Content(PlacesMapState(pins = entries.pins(japanese), selectedId = selected, me = state.me), { selected = it }, null, mapModifier)
    }
    val list: @Composable (Modifier) -> Unit = { listModifier ->
        LazyColumn(listModifier.testTag("nearby-list"), scroll, contentPadding = PaddingValues(top = 8.dp, bottom = 16.dp + LocalFloatingSpace.current)) {
            item(key = "controls") { Controls(state, entries.isEmpty(), permissionDenied, actions) }
            items(entries, key = { it.key }) { Entry(it, it.key == selected, state, japanese, actions) }
        }
    }
    DiscoverFrame(
        stringResource(R.string.discover_nearby_title), snackbar, actions.onBack, modifier,
        actions = { JourneyIconButton(JourneyIcons.Locate, stringResource(R.string.discover_locate), actions.onLocate, enabled = state.allowed) },
    ) {
        if (isWide()) {
            ListWithMap(list, drawMap)
        } else {
            BoxWithConstraints(Modifier.fillMaxWidth().weight(1f)) {
                val mapHeight = min(240.dp, maxHeight * 0.4f) // 낮은 화면에서도 목록이 더 넓다
                Column(Modifier.fillMaxSize()) {
                    drawMap(Modifier.fillMaxWidth().heightIn(max = mapHeight))
                    list(Modifier.fillMaxWidth().weight(1f).clip(JourneyShape.sheet).background(c.bgRaised))
                }
            }
        }
    }
}

@Composable
private fun Controls(state: NearbyPlacesState, empty: Boolean, permissionDenied: Boolean, actions: NearbyActions) {
    val filter = state.filter
    Column(Modifier.fillMaxWidth(), verticalArrangement = Arrangement.spacedBy(4.dp)) {
        ChipRow {
            Travel.entries.forEach { travel ->
                val walk = travel.mode == NearbyRequest.Mode.WALK
                JourneyChip(
                    stringResource(if (walk) R.string.discover_travel_walk else R.string.discover_travel_car, travel.minutes),
                    travel == filter.travel, { actions.onFilter(filter.copy(travel = travel)) }, Modifier.testTag("travel-$travel"),
                    if (walk) JourneyIcons.Walk else JourneyIcons.Car,
                )
            }
        }
        ChipRow {
            NearbyRequest.Mood.entries.forEach { mood ->
                JourneyChip(stringResource(mood.label()), mood == filter.mood, { actions.onFilter(filter.withMood(mood)) }, Modifier.testTag("mood-${mood.value}"))
            }
        }
        ChipRow {
            filter.choices.forEach { category ->
                JourneyChip(
                    stringResource(category.label()), category == filter.category, { actions.onFilter(filter.withCategory(category)) },
                    Modifier.testTag("category-${category.value}"),
                )
            }
        }
        if (!state.online) OfflineBanner(Modifier.padding(horizontal = JourneySpace.page))
        when {
            !state.allowed -> Notice(
                stringResource(R.string.discover_permission),
                actionLabel = stringResource(if (permissionDenied) R.string.discover_permission_settings else R.string.discover_permission_allow),
                onAction = actions.onAllow,
            )
            state.me == null -> Notice(stringResource(if (state.locating) R.string.discover_locating else R.string.discover_no_location))
            state.loading -> Notice(stringResource(R.string.discover_loading))
            state.failed -> Notice(stringResource(R.string.discover_failed_saved), actionLabel = stringResource(R.string.discover_retry), onAction = actions.onRetry)
        }
        if (empty && state.me != null && (state.result != null || state.saved != null)) {
            Notice(stringResource(if (state.result != null) R.string.discover_nearby_empty else R.string.discover_saved_empty), Modifier.padding(top = 8.dp))
        }
        state.result?.weather?.let { weather ->
            // 눈은 지금 쌓인 양이라 예상 강설과 섞이지 않게 쓰지 않는다.
            val text = weatherText(weather, snow = false)
            if (text.isNotEmpty()) Notice(stringResource(R.string.discover_weather_today, text), Modifier.padding(top = 8.dp))
        }
    }
}

private fun NearbyRequest.Mood.label(): Int = when (this) {
    NearbyRequest.Mood.MEAL -> R.string.discover_mood_meal
    NearbyRequest.Mood.REST -> R.string.discover_mood_rest
    NearbyRequest.Mood.PLAY -> R.string.discover_mood_play
    NearbyRequest.Mood.RAIN -> R.string.discover_mood_rain
}

@Composable
private fun Entry(entry: NearbyEntry, selected: Boolean, state: NearbyPlacesState, japanese: Boolean, actions: NearbyActions) {
    when (entry) {
        is NearbyEntry.Header -> SectionHeader(
            stringResource(
                when (entry.group) {
                    NearbyEntry.Group.REVISIT -> R.string.discover_group_revisit
                    NearbyEntry.Group.WISHED -> R.string.discover_group_wished
                    NearbyEntry.Group.NEW -> R.string.discover_group_new
                    NearbyEntry.Group.SAVED -> R.string.discover_group_saved
                },
            ),
            Modifier.padding(start = JourneySpace.page, end = JourneySpace.page, top = 8.dp),
        )
        is NearbyEntry.Recommended -> RecommendationRow(entry.item, selected, japanese, { actions.onOpen(entry.item.place) }) { name ->
            actions.onDismiss(entry.item.place.id, name)
        }
        is NearbyEntry.Stored -> StoredRow(entry.item, selected, japanese) { actions.onOpenSaved(entry.item.place.place.id) }
        is NearbyEntry.Sources -> AttributionLines(remember(state.result, state.saved, state.hidden) { state.entries().sources() }, state.result?.weather != null)
        is NearbyEntry.GoogleHeader -> Text(
            GOOGLE_MAPS, Modifier.padding(horizontal = JourneySpace.page, vertical = 12.dp).testTag("google-maps"),
            color = JourneyTheme.colors.textSub, style = JourneyType.sub,
        )
        is NearbyEntry.Google -> GoogleRow(entry.place, selected) { actions.onOpenGoogle(entry.place) }
    }
}

/** 추천 한 곳. 분류와 거리, 별점 아래에 이유를 한 줄씩 쓴다. */
@Composable
private fun RecommendationRow(item: PlaceRecommendation, selected: Boolean, japanese: Boolean, onOpen: () -> Unit, onDismiss: (name: String) -> Unit) {
    val place = item.place
    val name = place.shown(japanese)
    val facts = listOfNotNull(
        stringResource(place.category.label()),
        place.distanceM?.let { distanceText(it.toDouble()) },
        place.averageStars?.let { stringResource(R.string.discover_stars, starsText(it)) },
    ).joinToString(" · ")
    val reasons = item.reasons.mapNotNull { reasonText(it) }.map { it.text() }
    ListRow(
        name, Modifier.testTag("place-${place.id}"),
        subtitle = (listOf(facts) + reasons).joinToString("\n"),
        icon = place.category.icon(),
        trailing = { DismissButton(name) { onDismiss(name) } },
        selected = selected,
        subtitleLines = Int.MAX_VALUE,
        onClickLabel = stringResource(R.string.discover_open_place),
        onClick = onOpen,
    )
}

/** 휴대폰에 저장된 곳. 추천이 아니므로 이유와 빼기 버튼이 없다. */
@Composable
private fun StoredRow(item: PlaceAt, selected: Boolean, japanese: Boolean, onOpen: () -> Unit) {
    val category = PlaceCategory.of(item.place.place.category) ?: PlaceCategory.OTHER
    ListRow(
        item.place.shown(japanese), Modifier.testTag("place-${item.place.place.id}"),
        subtitle = listOf(
            stringResource(category.label()), distanceText(item.distanceM),
            if (item.place.visitCount > 0) stringResource(R.string.discover_visits, item.place.visitCount) else stringResource(R.string.discover_wished),
        ).joinToString(" · "),
        icon = category.icon(),
        selected = selected,
        subtitleLines = Int.MAX_VALUE,
        onClickLabel = stringResource(R.string.discover_open_place),
        onClick = onOpen,
    )
}

/** Google의 결과. Journey의 점수, 이유, 빼기 버튼을 붙이지 않고 Google 지도에서 연다. */
@Composable
private fun GoogleRow(place: GooglePlace, selected: Boolean, onOpen: () -> Unit) {
    val rating = place.rating?.let { rating ->
        place.userRatings?.let { stringResource(R.string.discover_google_rating_count, starsText(rating), it) } ?: stringResource(R.string.discover_google_rating, starsText(rating))
    }
    ListRow(
        place.name, Modifier.testTag("google-${place.placeId}"),
        subtitle = listOfNotNull(
            rating, place.openNow?.let { stringResource(if (it) R.string.discover_google_open else R.string.discover_google_closed) }, place.address,
        ).joinToString(" · ").ifEmpty { null },
        icon = JourneyIcons.ExternalLink,
        selected = selected,
        subtitleLines = Int.MAX_VALUE,
        onClickLabel = stringResource(R.string.discover_open_google),
        onClick = onOpen,
    )
}
