package com.seonology.journey.feature.places.detail

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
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
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalResources
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.hilt.lifecycle.viewmodel.compose.hiltViewModel
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.navigation3.runtime.EntryProviderScope
import androidx.navigation3.runtime.NavKey
import com.seonology.journey.api.model.SavedPlace
import com.seonology.journey.core.designsystem.EmptyState
import com.seonology.journey.core.designsystem.JourneyButton
import com.seonology.journey.core.designsystem.JourneyIconButton
import com.seonology.journey.core.designsystem.JourneyIcons
import com.seonology.journey.core.designsystem.JourneySheet
import com.seonology.journey.core.designsystem.JourneySpace
import com.seonology.journey.core.designsystem.JourneyTheme
import com.seonology.journey.core.designsystem.JourneyType
import com.seonology.journey.core.designsystem.LocalFloatingSpace
import com.seonology.journey.core.designsystem.showUndo
import com.seonology.journey.core.network.ApiFailure
import com.seonology.journey.feature.places.PlaceKey
import com.seonology.journey.feature.places.PlaceRecordKey
import com.seonology.journey.feature.places.PlacesNavigation
import com.seonology.journey.feature.places.R
import com.seonology.journey.feature.places.VisitRatingKey
import com.seonology.journey.feature.places.list.PlaceField
import com.seonology.journey.feature.places.list.ScreenFrame
import com.seonology.journey.feature.places.list.isJapanese
import com.seonology.journey.feature.places.list.isWide
import com.seonology.journey.feature.places.list.openLink
import com.seonology.journey.feature.places.list.shown
import com.seonology.journey.core.designsystem.R as Design

fun EntryProviderScope<NavKey>.placeDetailEntries(nav: PlacesNavigation) {
    entry<PlaceKey> { key -> PlaceDetailRoute(key.id, nav) }
}

/** 상세 화면에서 누를 수 있는 일 */
internal class PlaceActions(
    val onWish: () -> Unit = {},
    val onDismissPlace: () -> Unit = {},
    val onSaveProfile: (alias: String, memo: String) -> Unit = { _, _ -> },
    val onRecord: () -> Unit = {},
    val onRate: (visitId: String) -> Unit = {},
    val onTransaction: (id: String) -> Unit = {},
    val onRetry: () -> Unit = {},
    val onLink: (url: String) -> Unit = {},
    val problems: PlaceProblemActions = PlaceProblemActions(),
)

@Composable
internal fun PlaceDetailRoute(
    id: String,
    nav: PlacesNavigation,
    viewModel: PlaceDetailViewModel =
        hiltViewModel<PlaceDetailViewModel, PlaceDetailViewModel.Factory>(key = "place-$id", creationCallback = { it.create(id) }),
) {
    val state by viewModel.state.collectAsStateWithLifecycle()
    val snackbar = remember { SnackbarHostState() }
    val context = LocalContext.current
    val resources = LocalResources.current
    LaunchedEffect(viewModel) {
        viewModel.notices.collect { notice ->
            when (notice) {
                PlaceNotice.UNWISHED -> {
                    val undo = snackbar.showUndo(resources.getString(R.string.places_unwished), resources.getString(Design.string.action_undo))
                    if (undo) viewModel.restoreWish()
                }
                PlaceNotice.WISHED -> snackbar.showSnackbar(resources.getString(R.string.places_wished_done))
                PlaceNotice.DISMISSED -> snackbar.showSnackbar(resources.getString(R.string.places_dismissed))
                PlaceNotice.DISMISS_FAILED -> snackbar.showSnackbar(resources.getString(R.string.places_dismiss_failed))
            }
        }
    }
    PlaceDetailScreen(
        state ?: return, snackbar = snackbar, onBack = nav.back,
        actions = PlaceActions(
            onWish = viewModel::toggleWish, onDismissPlace = viewModel::dismiss, onSaveProfile = viewModel::saveProfile,
            onRecord = { nav.navigate(PlaceRecordKey(state?.place?.id ?: id)) }, onRate = { nav.navigate(VisitRatingKey(it)) }, onTransaction = nav.openTransaction,
            onRetry = { viewModel.refresh() }, onLink = { context.openLink(it) },
            problems = PlaceProblemActions(viewModel::choose, viewModel::discard, viewModel::resend),
        ),
    )
}

@Composable
internal fun PlaceDetailScreen(
    state: PlaceDetailState,
    modifier: Modifier = Modifier,
    snackbar: SnackbarHostState = remember { SnackbarHostState() },
    onBack: () -> Unit = {},
    actions: PlaceActions = PlaceActions(),
) {
    var editing by rememberSaveable { mutableStateOf(false) }
    val place = state.place
    val title = place?.let { state.alias?.ifBlank { null } ?: it.name.shown(isJapanese()) } ?: stringResource(R.string.places_detail_title)
    ScreenFrame(
        title, snackbar, modifier, onBack = onBack,
        actions = {
            if (place != null) {
                JourneyIconButton(
                    if (state.liked) JourneyIcons.HeartFilled else JourneyIcons.Heart,
                    stringResource(if (state.liked) R.string.places_wish_remove else R.string.places_wish_add),
                    actions.onWish, Modifier.testTag("wish"), tint = if (state.liked) JourneyTheme.colors.brandText else JourneyTheme.colors.textSub,
                )
            }
        },
    ) {
        if (place == null) {
            Missing(state, actions)
            return@ScreenFrame
        }
        val about: @Composable ColumnScope.() -> Unit = {
            state.problems.forEach { PlaceProblemCard(it, actions.problems) }
            PlaceHeader(state, place, actions)
            StatSection(state)
            DishSection(state.figures.dishes)
            MemoSection(state) { editing = true }
        }
        val history: @Composable ColumnScope.() -> Unit = {
            VisitSection(state, actions)
            TransactionSection(state, actions)
            ContactSection(place, actions)
            state.online?.outside?.hotpepper?.let { HotPepperSection(it, actions) }
            state.online?.outside?.google?.let { GoogleSection(it, actions) }
            SourceLine(place)
        }
        if (isWide()) {
            Row(Modifier.weight(1f).fillMaxWidth()) {
                Sections(Modifier.weight(1f), about)
                Sections(Modifier.weight(1f), history)
            }
        } else {
            Sections(Modifier.weight(1f).testTag("place-detail")) {
                about()
                history()
            }
        }
    }
    if (editing && place != null) {
        ProfileSheet(state, onDismiss = { editing = false }) { alias, memo ->
            actions.onSaveProfile(alias, memo)
            editing = false
        }
    }
}

@Composable
private fun Sections(modifier: Modifier, content: @Composable ColumnScope.() -> Unit) = Column(
    modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(horizontal = JourneySpace.page)
        .padding(bottom = JourneySpace.page + LocalFloatingSpace.current),
    Arrangement.spacedBy(JourneySpace.section), content = content,
)

/** 휴대폰에 없는 장소. 받는 중이거나 인터넷이 없거나 지워진 장소이다. */
@Composable
private fun Missing(state: PlaceDetailState, actions: PlaceActions) = when {
    state.loading -> EmptyState(stringResource(R.string.places_loading), icon = JourneyIcons.Places)
    state.failure == ApiFailure.Http(404) -> EmptyState(stringResource(R.string.places_missing), icon = JourneyIcons.Places)
    else -> EmptyState(
        stringResource(if (state.failure == ApiFailure.Offline) R.string.places_missing_offline else R.string.places_load_failed),
        icon = JourneyIcons.CloudOff, actionLabel = stringResource(R.string.places_retry), onAction = actions.onRetry,
    )
}

@Composable
private fun ProfileSheet(state: PlaceDetailState, onDismiss: () -> Unit, onSave: (String, String) -> Unit) {
    var alias by rememberSaveable { mutableStateOf(state.alias.orEmpty()) }
    var memo by rememberSaveable { mutableStateOf(state.memo.orEmpty()) }
    val changed = profileChanges(state.alias, state.memo, alias, memo) != null
    JourneySheet(onDismiss, title = stringResource(R.string.places_memo_edit), dirty = changed) {
        Column(Modifier.verticalScroll(rememberScrollState()), Arrangement.spacedBy(JourneySpace.card)) {
            PlaceField(stringResource(R.string.places_alias), alias, { alias = it }, Modifier.testTag("alias"))
            PlaceField(stringResource(R.string.places_memo), memo, { memo = it }, Modifier.testTag("memo"), lines = MEMO_LINES)
            Text(stringResource(R.string.places_memo_shared), color = JourneyTheme.colors.textSub, style = JourneyType.sub)
            JourneyButton(stringResource(Design.string.action_save), { onSave(alias, memo) }, Modifier.fillMaxWidth().testTag("memo-save"), enabled = changed)
        }
    }
}

/** 자료의 출처. 직접 등록한 장소에는 표시하지 않는다. */
@Composable
internal fun SourceLine(place: SavedPlace, modifier: Modifier = Modifier) {
    val source = sourceLabel(place.source) ?: return
    Text(stringResource(source), modifier.testTag("source"), color = JourneyTheme.colors.textSub, style = JourneyType.caption)
}

/** 서버의 문구는 언어를 구분하지 않으므로 출처마다 정한 문구를 쓴다. */
internal fun sourceLabel(source: SavedPlace.Source): Int? = when (source) {
    SavedPlace.Source.USER -> null
    SavedPlace.Source.OVERTURE -> R.string.places_source_overture
    SavedPlace.Source.OSM -> R.string.places_source_osm
    SavedPlace.Source.TOURAPI -> R.string.places_source_tourapi
    SavedPlace.Source.ROAD_STATION -> R.string.places_source_road_station
}

private const val MEMO_LINES = 4
