package com.seonology.journey.feature.places.zones

import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalResources
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import androidx.hilt.lifecycle.viewmodel.compose.hiltViewModel
import androidx.lifecycle.ViewModel
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.viewModelScope
import androidx.navigation3.runtime.EntryProviderScope
import androidx.navigation3.runtime.NavKey
import com.seonology.journey.core.database.PrivateZoneRow
import com.seonology.journey.core.designsystem.ConfirmDialog
import com.seonology.journey.core.designsystem.JourneyButton
import com.seonology.journey.core.designsystem.JourneyChip
import com.seonology.journey.core.designsystem.JourneyIconButton
import com.seonology.journey.core.designsystem.JourneyIcons
import com.seonology.journey.core.designsystem.JourneySheet
import com.seonology.journey.core.designsystem.JourneySpace
import com.seonology.journey.core.designsystem.JourneyTheme
import com.seonology.journey.core.designsystem.JourneyType
import com.seonology.journey.core.designsystem.ListRow
import com.seonology.journey.core.designsystem.LocalFloatingSpace
import com.seonology.journey.core.sync.Entities
import com.seonology.journey.core.sync.PlaceEdits
import com.seonology.journey.feature.places.MapCircle
import com.seonology.journey.feature.places.PlacePin
import com.seonology.journey.feature.places.PlacesMapContent
import com.seonology.journey.feature.places.PlacesMapState
import com.seonology.journey.feature.places.PlacesNavigation
import com.seonology.journey.feature.places.PlacesRepository
import com.seonology.journey.feature.places.PrivateZonesKey
import com.seonology.journey.feature.places.R
import com.seonology.journey.feature.places.detail.PlaceProblem
import com.seonology.journey.feature.places.detail.PlaceProblemActions
import com.seonology.journey.feature.places.detail.PlaceProblemCard
import com.seonology.journey.feature.places.detail.PlaceProblems
import com.seonology.journey.feature.places.list.ChipRow
import com.seonology.journey.feature.places.list.PlaceField
import com.seonology.journey.feature.places.list.ScreenFrame
import com.seonology.journey.feature.places.list.isWide
import dagger.hilt.android.lifecycle.HiltViewModel
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.flow.stateIn
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import javax.inject.Inject
import com.seonology.journey.core.designsystem.R as Design

fun EntryProviderScope<NavKey>.privateZonesEntries(nav: PlacesNavigation) {
    entry<PrivateZonesKey> { PrivateZonesRoute(nav) }
}

/**
 * 만들거나 고치는 구역. 좌표는 집이나 직장의 위치이므로 화면에 숫자로 적지 않고 화면 복원용 자료에도 넣지 않는다.
 * [replaces]는 고치는 구역의 번호이다.
 */
class ZoneDraft(val lat: Double, val lng: Double, val label: String = "", val radiusM: Int = DEFAULT_RADIUS_M, val replaces: String? = null) {
    override fun toString() = "ZoneDraft"

    companion object {
        const val DEFAULT_RADIUS_M = 200
    }
}

class PrivateZonesState(
    val zones: List<PrivateZoneRow> = emptyList(),
    val draft: ZoneDraft? = null,
    val locating: Boolean = false,
    /** 현재 위치를 확인하지 못했다. */
    val locationFailed: Boolean = false,
    val problems: List<PlaceProblem> = emptyList(),
)

/** 집과 직장처럼 방문을 기록하지 않을 곳. 저장은 전송 대기열에 넣으므로 인터넷이 없어도 된다. */
@HiltViewModel
class PrivateZonesViewModel @Inject constructor(
    private val repository: PlacesRepository,
    private val location: CurrentLocation,
    private val problems: PlaceProblems,
) : ViewModel() {
    private class Editing(val draft: ZoneDraft? = null, val locating: Boolean = false, val failed: Boolean = false)

    private val editing = MutableStateFlow(Editing())

    val state: StateFlow<PrivateZonesState?> = combine(
        repository.zones(), editing, problems.all.map { all -> all.filter { it.entity == Entities.PRIVATE_ZONE } },
    ) { zones, editing, problems -> PrivateZonesState(zones, editing.draft, editing.locating, editing.failed, problems) }
        .stateIn(viewModelScope, SharingStarted.WhileSubscribed(5_000), null)

    fun pick(lat: Double, lng: Double) = editing.update { Editing(ZoneDraft(lat, lng)) }
    fun edit(zone: PrivateZoneRow) = editing.update { Editing(ZoneDraft(zone.lat, zone.lng, zone.label, zone.radiusM, zone.id)) }
    fun close() = editing.update { Editing() }

    fun allowed(): Boolean = location.allowed()

    /** 권한이 없거나 위치를 확인하지 못하면 지도에서 고르도록 알린다. */
    fun useCurrent() {
        if (editing.value.locating) return
        editing.value = Editing(locating = true)
        viewModelScope.launch {
            val here = location.read()
            editing.value = if (here == null) Editing(failed = true) else Editing(ZoneDraft(here.first, here.second))
        }
    }

    /** 고치는 주소가 없으므로 새로 만들고 지운다. 먼저 지우면 새 구역을 보낼 때까지 그곳의 방문이 기록될 수 있다. */
    fun save(label: String, radiusM: Int) {
        val draft = editing.value.draft ?: return
        close()
        viewModelScope.launch {
            val create = PlaceEdits.createZone(label.trim(), draft.lat, draft.lng, radiusM)
            if (draft.replaces == null) repository.save(create) else repository.save(create, PlaceEdits.deleteZone(draft.replaces))
        }
    }

    fun remove(id: String) {
        close()
        viewModelScope.launch { repository.save(PlaceEdits.deleteZone(id)) }
    }

    fun discard(problem: PlaceProblem) {
        viewModelScope.launch { problems.discard(problem) }
    }

    fun resend(problem: PlaceProblem) {
        viewModelScope.launch { problems.resend(problem) }
    }
}

internal class ZoneActions(
    val onPick: (lat: Double, lng: Double) -> Unit = { _, _ -> },
    val onCurrent: () -> Unit = {},
    val onEdit: (PrivateZoneRow) -> Unit = {},
    val onClose: () -> Unit = {},
    val onSave: (label: String, radiusM: Int) -> Unit = { _, _ -> },
    val onRemove: (id: String) -> Unit = {},
    val problems: PlaceProblemActions = PlaceProblemActions(),
)

@Composable
internal fun PrivateZonesRoute(nav: PlacesNavigation, viewModel: PrivateZonesViewModel = hiltViewModel()) {
    val state by viewModel.state.collectAsStateWithLifecycle()
    // 거절해도 부른다. 위치를 확인하지 못했다는 안내가 나온다
    val permission = rememberLauncherForActivityResult(ActivityResultContracts.RequestMultiplePermissions()) { viewModel.useCurrent() }
    PrivateZonesScreen(
        state ?: return, nav.map, onBack = nav.back,
        actions = ZoneActions(
            onPick = viewModel::pick, onCurrent = { if (viewModel.allowed()) viewModel.useCurrent() else permission.launch(CurrentLocation.PERMISSIONS) },
            onEdit = viewModel::edit, onClose = viewModel::close, onSave = viewModel::save, onRemove = viewModel::remove,
            problems = PlaceProblemActions(onDiscard = viewModel::discard, onResend = viewModel::resend),
        ),
    )
}

@Composable
internal fun PrivateZonesScreen(
    state: PrivateZonesState,
    map: PlacesMapContent,
    modifier: Modifier = Modifier,
    onBack: () -> Unit = {},
    actions: ZoneActions = ZoneActions(),
) {
    val snackbar = remember { SnackbarHostState() }
    val resources = LocalResources.current
    var removing by rememberSaveable { mutableStateOf<String?>(null) }
    LaunchedEffect(state.locationFailed) { if (state.locationFailed) snackbar.showSnackbar(resources.getString(R.string.places_zone_location_failed)) }
    ScreenFrame(stringResource(R.string.places_zones), snackbar, modifier, onBack = onBack) {
        val drawn: @Composable (Modifier) -> Unit = { space -> ZoneMap(state, map, actions, space) }
        val list: @Composable (Modifier) -> Unit = { space -> ZoneList(state, actions, { removing = it }, space) }
        if (isWide()) {
            Row(Modifier.weight(1f).fillMaxWidth()) {
                list(Modifier.weight(1f).fillMaxHeight())
                drawn(Modifier.weight(1f).fillMaxHeight())
            }
        } else {
            drawn(Modifier.fillMaxWidth().height(MAP_HEIGHT))
            list(Modifier.weight(1f).fillMaxWidth())
        }
    }
    state.draft?.let { ZoneSheet(it, actions) }
    state.zones.find { it.id == removing }?.let { zone ->
        ConfirmDialog(
            stringResource(R.string.places_zone_delete_ask, zone.label), stringResource(Design.string.action_delete),
            {
                actions.onRemove(zone.id)
                removing = null
            },
            { removing = null }, message = stringResource(R.string.places_zone_delete_body), destructive = true,
        )
    }
}

@Composable
private fun ZoneMap(state: PrivateZonesState, map: PlacesMapContent, actions: ZoneActions, modifier: Modifier) {
    val title = stringResource(R.string.places_zone_new)
    val draft = state.draft
    map.Content(
        PlacesMapState(
            pins = if (draft == null) emptyList() else listOf(PlacePin("draft", title, draft.lat, draft.lng, PlacePin.Kind.MARK)),
            circles = state.zones.map { MapCircle(it.id, it.lat, it.lng, it.radiusM) },
        ),
        onSelect = {}, onLongPress = actions.onPick, modifier = modifier,
    )
}

@Composable
private fun ZoneList(state: PrivateZonesState, actions: ZoneActions, onRemove: (String) -> Unit, modifier: Modifier) {
    val c = JourneyTheme.colors
    LazyColumn(modifier.testTag("zones"), contentPadding = PaddingValues(bottom = JourneySpace.page + LocalFloatingSpace.current)) {
        item("head") {
            Column(Modifier.padding(JourneySpace.page), Arrangement.spacedBy(JourneySpace.card)) {
                Text(stringResource(R.string.places_zones_hint), color = c.textSub, style = JourneyType.sub)
                state.problems.forEach { PlaceProblemCard(it, actions.problems) }
                JourneyButton(
                    stringResource(if (state.locating) R.string.places_zone_locating else R.string.places_zone_current), actions.onCurrent,
                    Modifier.fillMaxWidth().testTag("zone-current"), icon = JourneyIcons.Locate, enabled = !state.locating,
                )
                if (state.zones.isEmpty()) Text(stringResource(R.string.places_zones_empty), color = c.text, style = JourneyType.body)
            }
        }
        items(state.zones, key = { it.id }) { zone ->
            ListRow(
                zone.label, Modifier.testTag("zone-${zone.id}"), subtitle = stringResource(R.string.places_zone_radius_of, zone.radiusM), icon = JourneyIcons.EyeOff,
                trailing = {
                    JourneyIconButton(
                        JourneyIcons.Trash, stringResource(R.string.places_zone_delete, zone.label), { onRemove(zone.id) }, Modifier.testTag("zone-delete-${zone.id}"),
                    )
                },
                onClickLabel = stringResource(Design.string.action_edit), onClick = { actions.onEdit(zone) },
            )
        }
    }
}

@Composable
private fun ZoneSheet(draft: ZoneDraft, actions: ZoneActions) {
    var label by rememberSaveable { mutableStateOf(draft.label) }
    var radius by rememberSaveable { mutableIntStateOf(draft.radiusM) }
    val changed = label.trim() != draft.label || radius != draft.radiusM
    JourneySheet(
        actions.onClose, title = stringResource(if (draft.replaces == null) R.string.places_zone_new else R.string.places_zone_edit), dirty = changed,
    ) {
        Column(Modifier.verticalScroll(rememberScrollState()), Arrangement.spacedBy(JourneySpace.card)) {
            PlaceField(stringResource(R.string.places_zone_label), label, { label = it }, Modifier.testTag("zone-label"))
            Text(stringResource(R.string.places_zone_radius), color = JourneyTheme.colors.textSub, style = JourneyType.sub)
            ChipRow {
                // 목록에 없는 반경으로 만든 구역도 고를 수 있게 둔다
                (RADII + draft.radiusM).distinct().sorted().forEach { meters ->
                    JourneyChip(stringResource(R.string.places_zone_meters, meters), meters == radius, { radius = meters }, Modifier.testTag("zone-radius-$meters"))
                }
            }
            JourneyButton(
                stringResource(Design.string.action_save), { actions.onSave(label, radius) }, Modifier.fillMaxWidth().testTag("zone-save"),
                enabled = label.isNotBlank() && changed,
            )
        }
    }
}

private val RADII = listOf(100, 200, 300, 500, 1_000)
private val MAP_HEIGHT = 280.dp
