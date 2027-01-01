package com.seonology.journey.feature.places.list

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material3.SnackbarHostState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.pluralStringResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import androidx.hilt.lifecycle.viewmodel.compose.hiltViewModel
import androidx.lifecycle.ViewModel
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.viewModelScope
import androidx.navigation3.runtime.EntryProviderScope
import androidx.navigation3.runtime.NavKey
import com.seonology.journey.core.database.PlaceSummary
import com.seonology.journey.core.designsystem.EmptyState
import com.seonology.journey.core.designsystem.JourneyChip
import com.seonology.journey.core.designsystem.JourneyIcon
import com.seonology.journey.core.designsystem.JourneyIconButton
import com.seonology.journey.core.designsystem.JourneyIcons
import com.seonology.journey.core.designsystem.JourneySpace
import com.seonology.journey.core.designsystem.JourneyTheme
import com.seonology.journey.core.designsystem.ListRow
import com.seonology.journey.core.designsystem.LocalFloatingSpace
import com.seonology.journey.core.model.PlaceCategory
import com.seonology.journey.feature.places.NearbyPlacesKey
import com.seonology.journey.feature.places.PlaceKey
import com.seonology.journey.feature.places.PlaceRecordKey
import com.seonology.journey.feature.places.PlacesKey
import com.seonology.journey.feature.places.PlacesMapContent
import com.seonology.journey.feature.places.PlacesMapState
import com.seonology.journey.feature.places.PlacesNavigation
import com.seonology.journey.feature.places.PlacesRepository
import com.seonology.journey.feature.places.R
import com.seonology.journey.feature.places.RevisitKey
import com.seonology.journey.feature.places.VisitedAreasKey
import com.seonology.journey.feature.places.WeekendKey
import dagger.hilt.android.lifecycle.HiltViewModel
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.flatMapLatest
import kotlinx.coroutines.flow.flowOf
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.flow.stateIn
import javax.inject.Inject

/** 장소의 첫 화면 */
fun EntryProviderScope<NavKey>.placeListEntries(nav: PlacesNavigation) {
    entry<PlacesKey> { PlacesRoute(nav) }
}

data class PlacesListState(
    val visited: List<PlaceSummary> = emptyList(),
    val wished: List<PlaceSummary> = emptyList(),
    /** 찾은 결과. 찾는 글이 비어 있으면 null이다. */
    val found: List<PlaceSummary>? = null,
)

/** 다녀온 곳과 찜한 곳. 모두 Room에서 읽으므로 인터넷이 없어도 찾을 수 있다. */
@OptIn(ExperimentalCoroutinesApi::class)
@HiltViewModel
class PlacesListViewModel @Inject constructor(repository: PlacesRepository) : ViewModel() {
    private val typed = MutableStateFlow("")

    /** 입력 칸의 글. 검색이 끝나기를 기다리지 않고 바로 바뀐다. */
    val query: StateFlow<String> = typed.asStateFlow()

    private val found = typed.map { it.trim() }.flatMapLatest { text -> if (text.isEmpty()) flowOf(null) else repository.search(text) }

    /**
     * 휴대폰에는 방문과 찜을 모두 지운 장소의 행도 남아 있다. 목록에는 방문이나 찜이 있는 장소만 둔다.
     */
    val state: StateFlow<PlacesListState?> = combine(repository.visited(), repository.wished(), found) { visited, wished, found ->
        PlacesListState(visited.filter { it.visitCount > 0 }, wished.filter { it.wishId != null }, found?.filter { it.visitCount > 0 || it.wishId != null })
    }.stateIn(viewModelScope, SharingStarted.WhileSubscribed(5_000), null)

    fun search(text: String) {
        typed.value = text
    }
}

@Composable
internal fun PlacesRoute(nav: PlacesNavigation, viewModel: PlacesListViewModel = hiltViewModel()) {
    val state by viewModel.state.collectAsStateWithLifecycle()
    val query by viewModel.query.collectAsStateWithLifecycle()
    PlacesScreen(state ?: return, query, nav.map, onSearch = viewModel::search, onNavigate = nav.navigate)
}

internal enum class PlacesTab { VISITED, WISHED }

@Composable
internal fun PlacesScreen(
    state: PlacesListState,
    query: String,
    map: PlacesMapContent,
    modifier: Modifier = Modifier,
    onSearch: (String) -> Unit = {},
    onNavigate: (NavKey) -> Unit = {},
) {
    var tab by rememberSaveable { mutableStateOf(PlacesTab.VISITED) }
    var onMap by rememberSaveable { mutableStateOf(false) }
    var selected by rememberSaveable { mutableStateOf<String?>(null) }
    val wide = isWide()
    val places = state.found ?: if (tab == PlacesTab.VISITED) state.visited else state.wished
    ScreenFrame(
        stringResource(R.string.places_title), remember { SnackbarHostState() }, modifier,
        actions = {
            if (!wide) {
                JourneyIconButton(
                    if (onMap) JourneyIcons.List else JourneyIcons.Map, stringResource(if (onMap) R.string.places_show_list else R.string.places_show_map),
                    { onMap = !onMap }, Modifier.testTag("places-view"),
                )
            }
            JourneyIconButton(JourneyIcons.Plus, stringResource(R.string.places_record), { onNavigate(PlaceRecordKey()) }, Modifier.testTag("places-record"))
        },
    ) {
        val list: @Composable (Modifier) -> Unit = { space ->
            PlaceList(places, state.found != null, tab, selected.takeIf { wide }, space, onNavigate)
        }
        val drawn: @Composable (Modifier) -> Unit = { space -> PlacesOnMap(places, map, selected, { selected = it }, space) }
        if (wide) {
            Row(Modifier.fillMaxSize()) {
                Column(Modifier.weight(1f).fillMaxHeight()) {
                    Finder(state, query, tab, onSearch, { tab = it }, onNavigate)
                    list(Modifier.weight(1f))
                }
                drawn(Modifier.weight(1f).fillMaxHeight())
            }
        } else {
            Finder(state, query, tab, onSearch, { tab = it }, onNavigate)
            if (onMap) {
                drawn(Modifier.weight(1f).fillMaxWidth())
                // 핀을 누르면 그 장소를 지도 아래에 보여 준다
                places.find { it.place.id == selected }?.let { PlaceRow(it, Modifier.padding(bottom = LocalFloatingSpace.current), onNavigate = onNavigate) }
            } else {
                list(Modifier.weight(1f))
            }
        }
    }
}

/** 검색 칸, 바로가기, 다녀온 곳과 찜한 곳의 전환 */
@Composable
private fun Finder(
    state: PlacesListState,
    query: String,
    tab: PlacesTab,
    onSearch: (String) -> Unit,
    onTab: (PlacesTab) -> Unit,
    onNavigate: (NavKey) -> Unit,
) {
    Column(Modifier.fillMaxWidth(), Arrangement.spacedBy(4.dp)) {
        PlaceField(
            stringResource(R.string.places_search), query, onSearch, Modifier.padding(horizontal = JourneySpace.page).testTag("places-search"),
            trailing = {
                if (query.isEmpty()) {
                    JourneyIcon(JourneyIcons.Search, contentDescription = null, tint = JourneyTheme.colors.iconSoft)
                } else {
                    JourneyIconButton(JourneyIcons.Close, stringResource(R.string.places_search_clear), { onSearch("") }, Modifier.testTag("places-search-clear"))
                }
            },
        )
        if (state.found == null) {
            ChipRow(Modifier.padding(horizontal = JourneySpace.page)) {
                Shortcut(R.string.places_nearby, JourneyIcons.Locate, NearbyPlacesKey, onNavigate)
                Shortcut(R.string.places_weekend, JourneyIcons.Calendar, WeekendKey, onNavigate)
                Shortcut(R.string.places_revisit, JourneyIcons.Refresh, RevisitKey, onNavigate)
                Shortcut(R.string.places_areas, JourneyIcons.Map, VisitedAreasKey, onNavigate)
            }
            ChipRow(Modifier.padding(horizontal = JourneySpace.page)) {
                JourneyChip(
                    stringResource(R.string.places_tab_visited, state.visited.size), tab == PlacesTab.VISITED, { onTab(PlacesTab.VISITED) }, Modifier.testTag("tab-visited"),
                )
                JourneyChip(
                    stringResource(R.string.places_tab_wished, state.wished.size), tab == PlacesTab.WISHED, { onTab(PlacesTab.WISHED) }, Modifier.testTag("tab-wished"),
                )
            }
        }
    }
}

@Composable
private fun Shortcut(label: Int, icon: Int, key: NavKey, onNavigate: (NavKey) -> Unit) =
    JourneyChip(stringResource(label), false, { onNavigate(key) }, icon = icon)

@Composable
private fun PlaceList(places: List<PlaceSummary>, searching: Boolean, tab: PlacesTab, selected: String?, modifier: Modifier, onNavigate: (NavKey) -> Unit) {
    if (places.isEmpty()) {
        when {
            searching -> EmptyState(stringResource(R.string.places_search_empty), modifier, stringResource(R.string.places_search_empty_hint), JourneyIcons.Search)
            tab == PlacesTab.WISHED -> EmptyState(
                stringResource(R.string.places_empty_wished), modifier, icon = JourneyIcons.Heart, actionLabel = stringResource(R.string.places_nearby),
                onAction = { onNavigate(NearbyPlacesKey) },
            )
            else -> EmptyState(
                stringResource(R.string.places_empty_visited), modifier, icon = JourneyIcons.Places, actionLabel = stringResource(R.string.places_record),
                onAction = { onNavigate(PlaceRecordKey()) },
            )
        }
        return
    }
    LazyColumn(modifier.fillMaxWidth().testTag("places-list"), contentPadding = PaddingValues(bottom = JourneySpace.page + LocalFloatingSpace.current)) {
        items(places, key = { it.place.id }) { PlaceRow(it, selected = it.place.id == selected, onNavigate = onNavigate) }
    }
}

/** 장소 한 줄. 별칭을 제목으로 쓰면 원래 이름을 아래에 적는다. */
@Composable
internal fun PlaceRow(summary: PlaceSummary, modifier: Modifier = Modifier, selected: Boolean = false, onNavigate: (NavKey) -> Unit) {
    val japanese = isJapanese()
    val category = PlaceCategory.of(summary.place.category)
    val wished = summary.wishId != null
    val wishedLabel = stringResource(R.string.places_wished)
    ListRow(
        summary.title(japanese), modifier.testTag("place-${summary.place.id}"), icon = categoryIcon(category), selected = selected, subtitleLines = 2,
        subtitle = listOfNotNull(
            summary.name(japanese).takeIf { it != summary.title(japanese) },
            stringResource(categoryLabel(category)),
            summary.lastVisitedOn?.let { dateText(it) },
            if (summary.visitCount > 0) pluralStringResource(R.plurals.places_visits, summary.visitCount, summary.visitCount) else null,
        ).joinToString(" · "),
        trailing = if (wished) ({ JourneyIcon(JourneyIcons.HeartFilled, wishedLabel, tint = JourneyTheme.colors.brandText) }) else null,
        onClick = { onNavigate(PlaceKey(summary.place.id)) },
    )
}

@Composable
private fun PlacesOnMap(places: List<PlaceSummary>, map: PlacesMapContent, selected: String?, onSelect: (String) -> Unit, modifier: Modifier) {
    val japanese = isJapanese()
    val pins = remember(places, japanese) { places.mapNotNull { it.pin(japanese) } }
    map.Content(PlacesMapState(pins = pins, selectedId = selected), onSelect, onLongPress = null, modifier = modifier)
}
