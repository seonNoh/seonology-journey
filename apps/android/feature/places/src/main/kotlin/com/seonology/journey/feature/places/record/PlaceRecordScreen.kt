package com.seonology.journey.feature.places.record

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawingPadding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.hilt.lifecycle.viewmodel.compose.hiltViewModel
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.navigation3.runtime.EntryProviderScope
import androidx.navigation3.runtime.NavKey
import com.seonology.journey.api.model.Coordinates
import com.seonology.journey.api.model.LocalizedName
import com.seonology.journey.api.model.PlaceCandidate
import com.seonology.journey.core.database.PlaceSummary
import com.seonology.journey.core.designsystem.EmptyState
import com.seonology.journey.core.designsystem.JourneyButton
import com.seonology.journey.core.designsystem.JourneyButtonStyle
import com.seonology.journey.core.designsystem.JourneyCard
import com.seonology.journey.core.designsystem.JourneyChip
import com.seonology.journey.core.designsystem.JourneyIconButton
import com.seonology.journey.core.designsystem.JourneyIcons
import com.seonology.journey.core.designsystem.JourneyShape
import com.seonology.journey.core.designsystem.JourneySpace
import com.seonology.journey.core.designsystem.JourneyTheme
import com.seonology.journey.core.designsystem.JourneyType
import com.seonology.journey.core.designsystem.ListRow
import com.seonology.journey.core.designsystem.LocalFloatingSpace
import com.seonology.journey.core.designsystem.SectionHeader
import com.seonology.journey.core.model.PlaceCategory
import com.seonology.journey.feature.places.PlacePin
import com.seonology.journey.feature.places.PlaceRecordKey
import com.seonology.journey.feature.places.PlacesMapContent
import com.seonology.journey.feature.places.PlacesMapState
import com.seonology.journey.feature.places.PlacesNavigation
import com.seonology.journey.feature.places.R
import com.seonology.journey.feature.places.VisitRatingKey
import com.seonology.journey.core.designsystem.R as Design

/** 장소 기록의 화면 묶음. `placesEntries`에 넘긴다. */
fun EntryProviderScope<NavKey>.recordEntries(nav: PlacesNavigation) {
    entry<PlaceRecordKey> { key -> PlaceRecordRoute(key.placeId, nav) }
}

/** 기록 버튼의 「장소 기록」. 지금 있는 곳을 찾아 다녀온 곳이나 찜한 곳으로 저장한다. */
@Composable
private fun PlaceRecordRoute(placeId: String?, nav: PlacesNavigation) {
    val viewModel = hiltViewModel<PlaceRecordViewModel>()
    val state by viewModel.state.collectAsStateWithLifecycle()
    val context = LocalContext.current
    val here by produceState<Coordinates?>(null, context) { value = context.here() }
    LaunchedEffect(viewModel) { viewModel.open(placeId) }
    PlaceRecordScreen(state, actions(viewModel, close = nav.back, rate = { nav.navigate(VisitRatingKey(it)) }, here = { here }), nav.map, here = here)
}

/**
 * 다른 앱에서 공유한 글과 지도 주소를 찜한 곳에 저장하는 화면. `:app`의 공유 받는 화면이 쓴다.
 * 한 곳으로 정해지면 누르지 않아도 저장되므로 「공유」와 「Journey」의 두 번으로 끝난다. [text]가 비어 있으면 검색부터 시작한다.
 */
@Composable
fun SharedPlaceRoute(text: String, map: PlacesMapContent, onClose: () -> Unit, modifier: Modifier = Modifier) {
    val viewModel = hiltViewModel<PlaceRecordViewModel>()
    val state by viewModel.state.collectAsStateWithLifecycle()
    LaunchedEffect(viewModel) { viewModel.openShared(text) }
    PlaceRecordScreen(state, actions(viewModel, close = onClose), map, modifier.safeDrawingPadding())
}

internal class RecordActions(
    val close: () -> Unit = {},
    val type: (String) -> Unit = {},
    val find: () -> Unit = {},
    val retry: () -> Unit = {},
    val pickSaved: (PlaceSummary) -> Unit = {},
    val pick: (PlaceCandidate) -> Unit = {},
    val draft: () -> Unit = {},
    val edit: (RecordTarget.Draft) -> Unit = {},
    val choose: (RecordAs) -> Unit = {},
    val unpick: () -> Unit = {},
    val save: () -> Unit = {},
    val undo: () -> Unit = {},
    /** 방금 기록한 방문을 평가한다. 공유받은 화면에는 없다. */
    val rate: ((visitId: String) -> Unit)? = null,
)

private fun actions(viewModel: PlaceRecordViewModel, close: () -> Unit, rate: ((String) -> Unit)? = null, here: () -> Coordinates? = { null }) = RecordActions(
    close, viewModel::type, { viewModel.find(here()) }, viewModel::retry, viewModel::pick, viewModel::pick, viewModel::draft, viewModel::edit, viewModel::choose, viewModel::unpick,
    viewModel::save, viewModel::undo, rate,
)

/** 검색, 고른 장소의 확인, 저장한 결과가 한 화면에서 바뀐다. */
@Composable
internal fun PlaceRecordScreen(state: RecordState, actions: RecordActions, map: PlacesMapContent, modifier: Modifier = Modifier, here: Coordinates? = null) {
    val c = JourneyTheme.colors
    val picked = state.target != null && state.done == null
    BackHandler(enabled = picked && !state.saving) { actions.unpick() }
    Column(modifier.fillMaxSize().background(c.bg).imePadding(), horizontalAlignment = Alignment.CenterHorizontally) {
        Row(Modifier.fillMaxWidth().heightIn(min = 64.dp).padding(start = 4.dp, end = JourneySpace.page), verticalAlignment = Alignment.CenterVertically) {
            if (picked) {
                JourneyIconButton(JourneyIcons.ArrowBack, stringResource(Design.string.action_back), actions.unpick, enabled = !state.saving, tint = c.text)
            } else {
                JourneyIconButton(JourneyIcons.Close, stringResource(Design.string.action_close), actions.close, Modifier.testTag("record-close"), tint = c.text)
            }
            Text(
                stringResource(if (state.shared == null) R.string.record_title else R.string.record_shared_title),
                Modifier.weight(1f).semantics { heading() }, color = c.text, style = JourneyType.title,
            )
        }
        val body = Modifier.weight(1f).widthIn(max = 720.dp).fillMaxWidth()
        val target = state.target
        when {
            state.done != null -> Done(state.done, actions, body)
            target is RecordTarget.Draft -> DraftForm(target, state, actions, map, here, body)
            target is RecordTarget.Known -> Chosen(target, state, actions, body)
            else -> Search(state, actions, focus = state.shared == null, body)
        }
    }
}

@Composable
private fun Search(state: RecordState, actions: RecordActions, focus: Boolean, modifier: Modifier) {
    val c = JourneyTheme.colors
    val requester = remember { FocusRequester() }
    val keyboard = LocalFocusManager.current
    if (focus) LaunchedEffect(Unit) { requester.requestFocus() }
    val savedIds = state.saved.map { it.place.id }.toSet()
    val found = state.found.orEmpty().filter { it.catalogId == null || it.catalogId !in savedIds }
    LazyColumn(modifier, contentPadding = PaddingValues(bottom = JourneySpace.page + LocalFloatingSpace.current)) {
        if (!state.shared.isNullOrBlank()) {
            item("shared") {
                JourneyCard(Modifier.fillMaxWidth().padding(horizontal = JourneySpace.page, vertical = 8.dp)) {
                    Text(stringResource(R.string.record_shared_text), color = c.textSub, style = JourneyType.sub)
                    Text(state.shared, Modifier.padding(top = 4.dp).testTag("record-shared"), color = c.text, style = JourneyType.body, maxLines = 6, overflow = TextOverflow.Ellipsis)
                }
            }
        }
        item("query") {
            Column(Modifier.padding(horizontal = JourneySpace.page, vertical = 8.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
                Field(
                    stringResource(R.string.record_query), state.query, actions.type, Modifier.focusRequester(requester).testTag("record-query"),
                    hint = stringResource(R.string.record_query_hint), ime = ImeAction.Search,
                    onIme = {
                        keyboard.clearFocus()
                        actions.find()
                    },
                )
                if (state.query.isNotBlank()) {
                    JourneyButton(
                        stringResource(R.string.record_find), {
                            keyboard.clearFocus()
                            actions.find()
                        },
                        Modifier.fillMaxWidth().testTag("record-find"), JourneyButtonStyle.Secondary, JourneyIcons.Search, enabled = !state.finding,
                    )
                }
            }
        }
        if (state.saved.isNotEmpty()) {
            item("saved-title") { SectionHeader(stringResource(R.string.record_saved_places), Modifier.padding(horizontal = JourneySpace.page)) }
            items(state.saved, key = { "saved-${it.place.id}" }) { row ->
                ListRow(
                    row.alias?.takeIf { it.isNotBlank() } ?: localized(row.place.name, row.place.nameKo, row.place.nameJa),
                    Modifier.testTag("record-saved-${row.place.id}"),
                    subtitle = savedText(row), icon = JourneyIcons.Places, onClick = { actions.pickSaved(row) },
                )
            }
        }
        item("status") { Status(state, found.isEmpty(), actions) }
        if (found.isNotEmpty()) {
            item("found-title") { SectionHeader(stringResource(R.string.record_candidates), Modifier.padding(horizontal = JourneySpace.page)) }
            items(found) { candidate ->
                ListRow(
                    localized(candidate.name), Modifier.testTag("record-candidate-${candidate.catalogId ?: candidate.googlePlaceId}"),
                    subtitle = candidateText(candidate), icon = JourneyIcons.Places, subtitleLines = 2, onClick = { actions.pick(candidate) },
                )
            }
        }
        if (state.query.isNotBlank() || state.shared != null && !state.finding) {
            item("draft") {
                JourneyButton(
                    stringResource(R.string.record_new), actions.draft,
                    Modifier.fillMaxWidth().padding(horizontal = JourneySpace.page, vertical = 12.dp).testTag("record-new"), JourneyButtonStyle.Ghost, JourneyIcons.Plus,
                )
            }
        }
    }
}

@Composable
private fun savedText(row: PlaceSummary): String {
    val last = row.lastVisitedOn
    return if (row.visitCount > 0 && last != null) stringResource(R.string.record_last_when, last.replace('-', '.'), row.visitCount) else stringResource(R.string.record_as_wish)
}

/** Google에서 받은 결과에는 출처를 적는다. */
private fun candidateText(candidate: PlaceCandidate): String? =
    listOfNotNull(candidate.address, GOOGLE_MAPS.takeIf { candidate.catalogId == null && candidate.googlePlaceId != null }).joinToString(" · ").ifEmpty { null }

/** 찾는 중, 찾지 못함, 오프라인. 공유받은 글은 위에 그대로 남는다. */
@Composable
private fun Status(state: RecordState, empty: Boolean, actions: RecordActions) {
    val text = when {
        state.finding -> R.string.record_finding
        state.problem == RecordProblem.OFFLINE -> R.string.record_offline
        state.problem == RecordProblem.UNSUPPORTED -> R.string.record_unsupported
        state.problem == RecordProblem.FAILED -> R.string.record_failed
        state.found != null && empty && state.saved.isEmpty() -> R.string.record_none
        else -> return
    }
    Column(
        Modifier.fillMaxWidth().padding(horizontal = JourneySpace.page, vertical = 12.dp).semantics { liveRegion = LiveRegionMode.Polite },
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        Text(stringResource(text), color = JourneyTheme.colors.textSub, style = JourneyType.body)
        if (state.problem == RecordProblem.OFFLINE || state.problem == RecordProblem.FAILED) {
            JourneyButton(stringResource(R.string.record_retry), actions.retry, Modifier.testTag("record-retry"), JourneyButtonStyle.Secondary, JourneyIcons.Refresh)
        }
    }
}

/** 장소 기록에서 고른 곳. 지난 방문을 보고 저장한다. 공유받은 장소는 고르자마자 저장하므로 잠깐만 보인다. */
@Composable
private fun Chosen(target: RecordTarget.Known, state: RecordState, actions: RecordActions, modifier: Modifier) {
    val c = JourneyTheme.colors
    Column(modifier) {
        Column(Modifier.weight(1f).verticalScroll(rememberScrollState()).padding(JourneySpace.page), verticalArrangement = Arrangement.spacedBy(JourneySpace.section)) {
            Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
                Text(localized(target.name), color = c.text, style = JourneyType.titleLg)
                target.address?.let { Text(it, color = c.textSub, style = JourneyType.sub) }
            }
            if (state.shared == null) KindChoice(state, actions)
            state.last?.let { LastVisitCard(it) }
        }
        SaveButton(state, actions)
    }
}

@Composable
private fun KindChoice(state: RecordState, actions: RecordActions) {
    FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        JourneyChip(stringResource(R.string.record_as_visit), state.kind == RecordAs.VISIT, { actions.choose(RecordAs.VISIT) }, Modifier.testTag("record-visit"), enabled = !state.saving)
        JourneyChip(stringResource(R.string.record_as_wish), state.kind == RecordAs.WISH, { actions.choose(RecordAs.WISH) }, Modifier.testTag("record-wish"), enabled = !state.saving)
    }
}

@Composable
private fun SaveButton(state: RecordState, actions: RecordActions) = JourneyButton(
    stringResource(Design.string.action_save), actions.save,
    Modifier.fillMaxWidth().padding(JourneySpace.page).padding(bottom = LocalFloatingSpace.current).testTag("record-save"), enabled = state.savable,
)

/** 이름을 적고 지도를 길게 눌러 핀을 놓는다. Google의 핀은 참고로만 보여 주고 저장하지 않는다. 지도의 밀기와 겹치지 않도록 지도는 스크롤 밖에 둔다. */
@Composable
private fun DraftForm(draft: RecordTarget.Draft, state: RecordState, actions: RecordActions, map: PlacesMapContent, here: Coordinates?, modifier: Modifier) {
    val c = JourneyTheme.colors
    val google = draft.google
    val googleName = google?.name?.let { localized(it) }
    Column(modifier) {
        val pins = listOfNotNull(
            google?.geom?.let { PlacePin(GOOGLE_PIN, googleName.orEmpty(), it.lat, it.lng, PlacePin.Kind.GOOGLE) },
            draft.pin?.let { PlacePin(MY_PIN, draft.name, it.lat, it.lng, PlacePin.Kind.MARK) },
        )
        map.Content(
            PlacesMapState(pins, selectedId = if (draft.pin != null) MY_PIN else null, me = here?.let { it.lat to it.lng }),
            onSelect = {},
            onLongPress = { lat, lng -> if (!state.saving) actions.edit(draft.copy(pin = Coordinates(lat, lng))) },
            modifier = Modifier.weight(1f).fillMaxWidth().padding(horizontal = JourneySpace.page).clip(JourneyShape.card).testTag("record-map"),
        )
        Column(Modifier.weight(1f).verticalScroll(rememberScrollState()).padding(JourneySpace.page), verticalArrangement = Arrangement.spacedBy(12.dp)) {
            Text(
                stringResource(if (draft.pin == null) R.string.record_pin_needed else R.string.record_pin_set),
                Modifier.semantics { liveRegion = LiveRegionMode.Polite }, color = c.textSub, style = JourneyType.sub,
            )
            if (here != null) {
                JourneyButton(stringResource(R.string.record_pin_here), { actions.edit(draft.copy(pin = here)) }, Modifier.testTag("record-here"), JourneyButtonStyle.Secondary, JourneyIcons.Locate, enabled = !state.saving)
            }
            if (google != null) {
                Text(listOfNotNull(googleName, candidateText(google)).joinToString("\n"), Modifier.testTag("record-google"), color = c.text, style = JourneyType.sub)
            }
            Field(stringResource(R.string.record_name), draft.name, { actions.edit(draft.copy(name = it.take(RecordModel.NAME_LIMIT))) }, Modifier.testTag("record-name"), enabled = !state.saving)
            Text(stringResource(R.string.record_category), color = c.textSub, style = JourneyType.sub)
            FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                CATEGORIES.forEach { (category, label) ->
                    JourneyChip(stringResource(label), draft.category == category, { actions.edit(draft.copy(category = category)) }, enabled = !state.saving)
                }
            }
            if (state.shared == null) KindChoice(state, actions)
        }
        SaveButton(state, actions)
    }
}

@Composable
private fun Done(done: RecordDone, actions: RecordActions, modifier: Modifier) {
    val text = when {
        done.undo == null -> R.string.record_done_already
        done.kind == RecordAs.VISIT -> R.string.record_done_visit
        else -> R.string.record_done_wish
    }
    Column(modifier.verticalScroll(rememberScrollState()).padding(JourneySpace.page), horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(8.dp)) {
        EmptyState(localized(done.name), Modifier.semantics { liveRegion = LiveRegionMode.Polite }, description = stringResource(text), icon = JourneyIcons.CheckCircle)
        val rate = actions.rate
        if (done.visitId != null && rate != null) JourneyButton(stringResource(R.string.record_rate), { rate(done.visitId) }, Modifier.fillMaxWidth().testTag("record-rate"), icon = JourneyIcons.Star)
        if (done.undo != null) {
            JourneyButton(stringResource(Design.string.action_undo), actions.undo, Modifier.fillMaxWidth().testTag("record-undo"), JourneyButtonStyle.Secondary, JourneyIcons.Undo)
        }
        JourneyButton(stringResource(Design.string.action_close), actions.close, Modifier.fillMaxWidth().testTag("record-done"), JourneyButtonStyle.Secondary)
    }
}

@Composable
private fun Field(
    label: String,
    value: String,
    onChange: (String) -> Unit,
    modifier: Modifier = Modifier,
    hint: String? = null,
    enabled: Boolean = true,
    ime: ImeAction = ImeAction.Done,
    onIme: (() -> Unit)? = null,
) = OutlinedTextField(
    value = value,
    onValueChange = onChange,
    modifier = modifier.fillMaxWidth(),
    enabled = enabled,
    textStyle = JourneyType.body,
    label = { Text(label, style = JourneyType.sub) },
    placeholder = hint?.let { { Text(it, color = JourneyTheme.colors.textSub, style = JourneyType.body) } },
    keyboardOptions = KeyboardOptions(imeAction = ime),
    keyboardActions = if (onIme == null) KeyboardActions.Default else KeyboardActions(onSearch = { onIme() }),
    singleLine = true,
    shape = JourneyShape.input,
)

/** 화면의 언어로 번역한 이름. 번역이 없으면 현지 이름이다. */
@Composable
internal fun localized(original: String, ko: String?, ja: String?): String {
    val translated = if (LocalConfiguration.current.locales[0].language == "ja") ja else ko
    return translated?.takeIf { it.isNotBlank() } ?: original
}

@Composable
internal fun localized(name: LocalizedName): String = localized(name.original, name.ko, name.ja)

/** Google에서 받은 결과의 출처. 번역하지 않는 상표이다. */
private const val GOOGLE_MAPS = "Google Maps"
private const val GOOGLE_PIN = "google"
private const val MY_PIN = "mine"

/** 직접 등록할 때 고르는 분류. 나머지는 「기타」로 저장한다. */
private val CATEGORIES: List<Pair<PlaceCategory, Int>> = listOf(
    PlaceCategory.RESTAURANT to R.string.record_category_restaurant,
    PlaceCategory.CAFE to R.string.record_category_cafe,
    PlaceCategory.SHOPPING to R.string.record_category_shopping,
    PlaceCategory.ATTRACTION to R.string.record_category_attraction,
    PlaceCategory.PARK to R.string.record_category_park,
    PlaceCategory.ONSEN to R.string.record_category_onsen,
    PlaceCategory.LODGING to R.string.record_category_lodging,
    PlaceCategory.OTHER to R.string.record_category_other,
)
