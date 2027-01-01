package com.seonology.journey.feature.places.visited

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.rememberScrollState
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
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.pluralStringResource
import androidx.compose.ui.res.stringArrayResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import androidx.hilt.lifecycle.viewmodel.compose.hiltViewModel
import androidx.lifecycle.ViewModel
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.viewModelScope
import androidx.navigation3.runtime.EntryProviderScope
import androidx.navigation3.runtime.NavKey
import com.seonology.journey.api.model.CountryCode
import com.seonology.journey.api.model.LocalizedName
import com.seonology.journey.api.model.VisitedAreas
import com.seonology.journey.core.database.AreaVisits
import com.seonology.journey.core.database.PlaceSummary
import com.seonology.journey.core.designsystem.AmountText
import com.seonology.journey.core.designsystem.EmptyState
import com.seonology.journey.core.designsystem.JourneyCard
import com.seonology.journey.core.designsystem.JourneyChip
import com.seonology.journey.core.designsystem.JourneyIcons
import com.seonology.journey.core.designsystem.JourneySheet
import com.seonology.journey.core.designsystem.JourneySpace
import com.seonology.journey.core.designsystem.JourneyTheme
import com.seonology.journey.core.designsystem.JourneyType
import com.seonology.journey.core.designsystem.ListRow
import com.seonology.journey.core.designsystem.LocalFloatingSpace
import com.seonology.journey.core.designsystem.OfflineBanner
import com.seonology.journey.core.designsystem.SectionHeader
import com.seonology.journey.core.model.Money
import com.seonology.journey.core.network.ApiFailure
import com.seonology.journey.core.sync.Snapshot
import com.seonology.journey.feature.places.PlacesNavigation
import com.seonology.journey.feature.places.PlacesRepository
import com.seonology.journey.feature.places.R
import com.seonology.journey.feature.places.VisitedAreasKey
import com.seonology.journey.feature.places.list.ChipRow
import com.seonology.journey.feature.places.list.Fact
import com.seonology.journey.feature.places.list.PlaceRow
import com.seonology.journey.feature.places.list.ScreenFrame
import com.seonology.journey.feature.places.list.asOfText
import com.seonology.journey.feature.places.list.dateText
import com.seonology.journey.feature.places.list.isJapanese
import com.seonology.journey.feature.places.list.isWide
import com.seonology.journey.feature.places.list.shown
import dagger.hilt.android.lifecycle.HiltViewModel
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.collectLatest
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.flatMapLatest
import kotlinx.coroutines.flow.stateIn
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import javax.inject.Inject

fun EntryProviderScope<NavKey>.visitedAreasEntries(nav: PlacesNavigation) {
    entry<VisitedAreasKey> { VisitedAreasRoute(nav) }
}

/** 다녀온 시·군·구 하나. 서버의 집계를 받기 전에는 이름과 쓴 돈을 모른다. */
data class AreaVisit(val code: String, val name: LocalizedName?, val visitCount: Int, val firstOn: String, val lastOn: String, val spentMinorJpy: Long?)

object AreaBook {
    fun countryOf(code: String): CountryCode = if (code.startsWith("KR-")) CountryCode.KR else CountryCode.JP

    /** 일본의 지역 번호는 앞 두 자리가 도도부현이다. 한국은 null이다. */
    fun prefectureOf(code: String): String? = if (countryOf(code) == CountryCode.JP) code.take(2) else null

    /**
     * 서버의 마지막 집계와 휴대폰의 방문을 합친다. 방문 수와 날짜는 휴대폰의 값이 더 새로우므로 우선한다.
     * 소속이 정해지지 않은 땅은 뺀다. 많이 다녀온 곳부터 나온다.
     */
    fun merge(country: CountryCode, server: VisitedAreas?, local: List<AreaVisits>): List<AreaVisit> {
        val counted = server?.areas.orEmpty().associate { it.code to AreaVisit(it.code, it.name, it.visitCount, it.firstOn, it.lastOn, it.spentMinorJpy) }
        val here = local.filter { countryOf(it.areaCode) == country }.associate { row ->
            val known = counted[row.areaCode]
            row.areaCode to AreaVisit(row.areaCode, known?.name, row.visitCount, row.firstOn, row.lastOn, known?.spentMinorJpy)
        }
        return (counted + here).values.filter { it.code !in AreaMap.UNASSIGNED }.sortedWith(compareByDescending<AreaVisit> { it.visitCount }.thenBy { it.code })
    }

    /** 처음 보여 줄 도도부현. 가장 많이 다녀온 곳이고, 다녀온 곳이 없으면 홋카이도이다. */
    fun mainPrefecture(areas: List<AreaVisit>): String =
        areas.groupBy { prefectureOf(it.code) }.filterKeys { it != null }.maxByOrNull { (_, rows) -> rows.sumOf { it.visitCount } }?.key ?: "01"
}

data class VisitedAreasState(
    val country: CountryCode = CountryCode.JP,
    /** 한국이면 null이다. */
    val prefecture: String? = "01",
    val areas: List<AreaVisit> = emptyList(),
    /** 그 나라의 시·군·구 수. 집계를 받기 전에는 null이다. */
    val total: Int? = null,
    val fetchedAt: Long? = null,
    val map: AreaMap? = null,
    val loadingMap: Boolean = false,
    val offline: Boolean = false,
    val visited: List<PlaceSummary> = emptyList(),
    val wished: List<PlaceSummary> = emptyList(),
) {
    /** 지금 지도에 있는 지역만 */
    val shown: List<AreaVisit> get() = areas.filter { AreaBook.prefectureOf(it.code) == prefecture }
}

/** 내 지도. 마지막 집계와 받아 둔 경계가 있으면 인터넷이 없어도 그린다. */
@OptIn(ExperimentalCoroutinesApi::class)
@HiltViewModel
class VisitedAreasViewModel @Inject constructor(private val repository: PlacesRepository, private val boundaries: AreaBoundaries) : ViewModel() {
    private data class View(val country: CountryCode = CountryCode.JP, val chosen: String? = null, val offline: Boolean = false)
    private data class Drawn(val name: String? = null, val map: AreaMap? = null, val loading: Boolean = true)

    private val view = MutableStateFlow(View())
    private val drawn = MutableStateFlow(Drawn())
    private val attempts = MutableStateFlow(0)
    private val saved = view.distinctUntilChanged { a, b -> a.country == b.country }.flatMapLatest { repository.savedAreas(it.country) }

    val state: StateFlow<VisitedAreasState?> = combine(
        view, drawn, saved, repository.areas(), combine(repository.visited(), repository.wished(), ::Pair),
    ) { view, drawn, saved, local, (visited, wished) ->
        // 나라를 바꾼 직후에는 앞 나라의 집계가 잠시 남아 있다
        val snapshot = saved?.takeIf { it.value.countryCode == view.country }
        val areas = AreaBook.merge(view.country, snapshot?.value, local)
        val prefecture = prefecture(view, areas)
        val current = drawn.takeIf { it.name == AreaBoundaries.fileName(prefecture) } ?: Drawn()
        VisitedAreasState(
            view.country, prefecture, areas, snapshot?.value?.total, snapshot?.fetchedAt, current.map, current.loading, view.offline, visited, wished,
        )
    }.stateIn(viewModelScope, SharingStarted.WhileSubscribed(5_000), null)

    init {
        refresh()
        viewModelScope.launch {
            combine(view, saved, repository.areas(), attempts) { view, saved, local, attempt ->
                val snapshot: Snapshot<VisitedAreas>? = saved?.takeIf { it.value.countryCode == view.country }
                val name = AreaBoundaries.fileName(prefecture(view, AreaBook.merge(view.country, snapshot?.value, local)))
                Triple(name, snapshot?.value?.boundariesUrl, attempt)
            }.distinctUntilChanged().collectLatest { (name, base, _) -> draw(name, base) }
        }
    }

    private fun prefecture(view: View, areas: List<AreaVisit>): String? = if (view.country == CountryCode.JP) view.chosen ?: AreaBook.mainPrefecture(areas) else null

    /** 받아 둔 경계를 먼저 그린다. 없거나 오래됐으면 이 도도부현의 파일만 받는다. */
    private suspend fun draw(name: String, base: String?) {
        if (drawn.value.name != name) drawn.value = Drawn(name)
        val saved = drawn.value.map ?: boundaries.saved(name)
        drawn.value = Drawn(name, saved, loading = saved == null)
        if (base != null && (saved == null || boundaries.stale(name))) {
            boundaries.fetch(base, name).onSuccess { drawn.value = Drawn(name, it, loading = false) }
        }
        drawn.update { it.copy(loading = false) }
    }

    fun refresh() {
        attempts.update { it + 1 }
        viewModelScope.launch {
            val country = view.value.country
            val failure = repository.refreshAreas(country).exceptionOrNull()?.let(ApiFailure::from)
            view.update { if (it.country == country) it.copy(offline = failure == ApiFailure.Offline) else it }
        }
    }

    fun choose(country: CountryCode) {
        if (view.value.country == country) return
        view.update { View(country, offline = it.offline) }
        refresh()
    }

    fun choosePrefecture(prefecture: String) = view.update { it.copy(chosen = prefecture) }
}

@Composable
internal fun VisitedAreasRoute(nav: PlacesNavigation, viewModel: VisitedAreasViewModel = hiltViewModel()) {
    val state by viewModel.state.collectAsStateWithLifecycle()
    VisitedAreasScreen(
        state ?: return, onBack = nav.back, onCountry = viewModel::choose, onPrefecture = viewModel::choosePrefecture, onRetry = viewModel::refresh, onNavigate = nav.navigate,
    )
}

@Composable
internal fun VisitedAreasScreen(
    state: VisitedAreasState,
    modifier: Modifier = Modifier,
    onBack: () -> Unit = {},
    onCountry: (CountryCode) -> Unit = {},
    onPrefecture: (String) -> Unit = {},
    onRetry: () -> Unit = {},
    onNavigate: (NavKey) -> Unit = {},
) {
    var selected by rememberSaveable(state.country, state.prefecture) { mutableStateOf<String?>(null) }
    var choosing by rememberSaveable { mutableStateOf(false) }
    ScreenFrame(stringResource(R.string.places_areas), remember { SnackbarHostState() }, modifier, onBack = onBack) {
        val map: @Composable (Modifier) -> Unit = { space -> MapArea(state, selected, { selected = it }, onRetry, space) }
        val list: @Composable (Modifier) -> Unit = { space -> AreaList(state, selected, { selected = it }, { choosing = true }, onCountry, onNavigate, space) }
        if (isWide()) {
            Row(Modifier.weight(1f).fillMaxWidth()) {
                list(Modifier.weight(1f).fillMaxHeight())
                map(Modifier.weight(1f).fillMaxHeight())
            }
        } else {
            map(Modifier.fillMaxWidth().height(MAP_HEIGHT))
            list(Modifier.weight(1f).fillMaxWidth())
        }
    }
    if (choosing) {
        PrefectureSheet(state, { choosing = false }) {
            onPrefecture(it)
            choosing = false
        }
    }
}

@Composable
private fun MapArea(state: VisitedAreasState, selected: String?, onSelect: (String) -> Unit, onRetry: () -> Unit, modifier: Modifier) {
    val map = state.map
    when {
        map != null -> AreaMapView(map, remember(state.areas) { state.areas.mapTo(mutableSetOf()) { it.code } }, selected, onSelect, modifier)
        state.loadingMap -> Box(modifier, contentAlignment = Alignment.Center) {
            Text(stringResource(R.string.places_areas_loading), color = JourneyTheme.colors.textSub, style = JourneyType.sub)
        }
        else -> Box(modifier.verticalScroll(rememberScrollState()), contentAlignment = Alignment.Center) {
            EmptyState(
                stringResource(if (state.offline) R.string.places_areas_offline else R.string.places_areas_failed), Modifier.testTag("area-map-missing"),
                icon = JourneyIcons.Map, actionLabel = stringResource(R.string.places_retry), onAction = onRetry,
            )
        }
    }
}

/** 나라와 도도부현의 전환, 고른 지역의 방문과 지출, 다녀온 지역의 목록 */
@Composable
private fun AreaList(
    state: VisitedAreasState,
    selected: String?,
    onSelect: (String) -> Unit,
    onChoosePrefecture: () -> Unit,
    onCountry: (CountryCode) -> Unit,
    onNavigate: (NavKey) -> Unit,
    modifier: Modifier,
) {
    val c = JourneyTheme.colors
    val page = Modifier.padding(horizontal = JourneySpace.page)
    LazyColumn(modifier.testTag("areas"), contentPadding = PaddingValues(bottom = JourneySpace.page + LocalFloatingSpace.current)) {
        item("head") {
            Column(page, Arrangement.spacedBy(4.dp)) {
                if (state.offline) OfflineBanner()
                ChipRow {
                    JourneyChip(stringResource(R.string.places_country_jp), state.country == CountryCode.JP, { onCountry(CountryCode.JP) }, Modifier.testTag("country-jp"))
                    JourneyChip(stringResource(R.string.places_country_kr), state.country == CountryCode.KR, { onCountry(CountryCode.KR) }, Modifier.testTag("country-kr"))
                    if (state.prefecture != null) {
                        JourneyChip(prefectureName(state.prefecture), false, onChoosePrefecture, Modifier.testTag("prefecture"), icon = JourneyIcons.ChevronDown)
                    }
                }
                val total = state.total
                Text(
                    if (total == null) {
                        pluralStringResource(R.plurals.places_areas_count, state.areas.size, state.areas.size)
                    } else {
                        stringResource(R.string.places_areas_total, state.areas.size, total)
                    },
                    Modifier.testTag("area-total"), color = c.text, style = JourneyType.bodyStrong,
                )
                state.fetchedAt?.let { Text(asOfText(it), color = c.textSub, style = JourneyType.sub) }
            }
        }
        if (selected != null) {
            item("selected") { SelectedArea(state, selected, page.padding(top = JourneySpace.card)) }
            val here = state.visited.filter { it.place.areaCode == selected && it.visitCount > 0 }
            val wished = state.wished.filter { it.place.areaCode == selected && it.visitCount == 0 }
            placeGroup("visited", R.string.places_areas_visited, here, onNavigate)
            placeGroup("wished", R.string.places_areas_wished, wished, onNavigate)
        }
        item("list-title") { SectionHeader(stringResource(R.string.places_areas_list), page.padding(top = JourneySpace.card)) }
        if (state.shown.isEmpty()) {
            item("list-empty") { Text(stringResource(R.string.places_areas_empty), page, color = c.textSub, style = JourneyType.body) }
        }
        items(state.shown, key = { "area-${it.code}" }) { area ->
            ListRow(
                areaName(area.code, state), Modifier.testTag("area-${area.code}"), subtitle = dateText(area.lastOn), icon = JourneyIcons.Places, selected = area.code == selected,
                trailing = {
                    Text(pluralStringResource(R.plurals.places_visits, area.visitCount, area.visitCount), color = c.textSub, style = JourneyType.sub)
                },
                onClick = { onSelect(area.code) },
            )
        }
    }
}

private fun LazyListScope.placeGroup(key: String, title: Int, places: List<PlaceSummary>, onNavigate: (NavKey) -> Unit) {
    if (places.isEmpty()) return
    item("$key-title") { SectionHeader(stringResource(title), Modifier.padding(horizontal = JourneySpace.page)) }
    items(places, key = { "$key-${it.place.id}" }) { PlaceRow(it, onNavigate = onNavigate) }
}

/** 고른 지역의 방문과 지출. 다녀오지 않은 지역도 이름을 보여 준다. */
@Composable
private fun SelectedArea(state: VisitedAreasState, code: String, modifier: Modifier) {
    val c = JourneyTheme.colors
    val area = state.areas.find { it.code == code }
    JourneyCard(modifier.fillMaxWidth().testTag("selected-area").semantics { liveRegion = LiveRegionMode.Polite }) {
        Text(areaName(code, state), color = c.text, style = JourneyType.title)
        state.map?.shapes?.find { it.code == code }?.let { shape -> Text(regionName(code, shape.prefecture), color = c.textSub, style = JourneyType.sub) }
        if (area == null) {
            Text(stringResource(R.string.places_areas_not_visited), color = c.textSub, style = JourneyType.body)
            return@JourneyCard
        }
        Fact(stringResource(R.string.places_stat_visits)) { Value(pluralStringResource(R.plurals.places_visits, area.visitCount, area.visitCount)) }
        Fact(stringResource(R.string.places_areas_first)) { Value(dateText(area.firstOn)) }
        Fact(stringResource(R.string.places_stat_last)) { Value(dateText(area.lastOn)) }
        area.spentMinorJpy?.let { spent ->
            Fact(stringResource(R.string.places_stat_spent), Modifier.testTag("area-spent")) { AmountText(Money(spent, Money.JPY), style = JourneyType.subStrong) }
        }
    }
}

@Composable
private fun Value(text: String) = Text(text, color = JourneyTheme.colors.text, style = JourneyType.subStrong)

/** 서버의 이름, 경계 파일의 이름 순서로 쓴다. 둘 다 없으면 번호를 그대로 적는다. */
@Composable
private fun areaName(code: String, state: VisitedAreasState): String {
    val japanese = isJapanese()
    val name = state.areas.find { it.code == code }?.name?.shown(japanese) ?: state.map?.shapes?.find { it.code == code }?.name
    return AreaNames.shown(name ?: code, japanese)
}

@Composable
private fun prefectureName(prefecture: String): String {
    val names = stringArrayResource(R.array.places_prefectures)
    return prefecture.toIntOrNull()?.let { names.getOrNull(it - 1) } ?: prefecture
}

/** 시·군·구의 위 행정구역. 한국은 이름이 같은 구가 여러 도시에 있어 함께 적어야 구분된다. */
@Composable
private fun regionName(code: String, original: String): String {
    val prefecture = AreaBook.prefectureOf(code)
    if (prefecture != null) return prefectureName(prefecture)
    return stringArrayResource(R.array.places_kr_regions).getOrNull(AreaNames.KR_REGIONS.indexOf(original)) ?: AreaNames.shown(original, isJapanese())
}

/** 도도부현 47곳. 다녀온 곳은 방문 횟수를 함께 적는다. */
@Composable
private fun PrefectureSheet(state: VisitedAreasState, onDismiss: () -> Unit, onChoose: (String) -> Unit) {
    val names = stringArrayResource(R.array.places_prefectures)
    val visits = remember(state.areas) { state.areas.groupBy { AreaBook.prefectureOf(it.code) }.mapValues { (_, rows) -> rows.sumOf { it.visitCount } } }
    JourneySheet(onDismiss, title = stringResource(R.string.places_prefecture)) {
        LazyColumn(Modifier.testTag("prefectures")) {
            itemsIndexed(names) { index, name ->
                val code = (index + 1).toString().padStart(2, '0')
                val count = visits[code]
                ListRow(
                    name, Modifier.testTag("prefecture-$code"), selected = code == state.prefecture, onClick = { onChoose(code) },
                    trailing = if (count != null) ({ Value(pluralStringResource(R.plurals.places_visits, count, count)) }) else null,
                )
            }
        }
    }
}

private val MAP_HEIGHT = 320.dp
