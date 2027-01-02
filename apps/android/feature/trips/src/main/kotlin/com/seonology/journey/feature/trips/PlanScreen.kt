package com.seonology.journey.feature.trips

import android.content.Intent
import android.graphics.Bitmap
import android.net.Uri
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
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
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import androidx.core.content.FileProvider
import androidx.hilt.lifecycle.viewmodel.compose.hiltViewModel
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import com.seonology.journey.api.model.PlanCard
import com.seonology.journey.api.model.Trip
import com.seonology.journey.api.model.TripDay
import com.seonology.journey.api.poly.CardDetails
import com.seonology.journey.core.designsystem.EmptyState
import com.seonology.journey.core.designsystem.FoldPosture
import com.seonology.journey.core.designsystem.IconTile
import com.seonology.journey.core.designsystem.JourneyCard
import com.seonology.journey.core.designsystem.JourneyChip
import com.seonology.journey.core.designsystem.JourneyFold
import com.seonology.journey.core.designsystem.JourneyIcon
import com.seonology.journey.core.designsystem.JourneyIconButton
import com.seonology.journey.core.designsystem.JourneyIcons
import com.seonology.journey.core.designsystem.JourneySheet
import com.seonology.journey.core.designsystem.JourneySpace
import com.seonology.journey.core.designsystem.JourneyTheme
import com.seonology.journey.core.designsystem.JourneyType
import com.seonology.journey.core.designsystem.LocalFloatingSpace
import com.seonology.journey.core.designsystem.OfflineBanner
import com.seonology.journey.core.designsystem.SectionHeader
import com.seonology.journey.core.designsystem.StatusPill
import com.seonology.journey.core.designsystem.StatusTone
import com.seonology.journey.core.designsystem.TabletopPanes
import com.seonology.journey.core.designsystem.rememberFold
import com.seonology.journey.core.model.CardCategory
import com.seonology.journey.core.model.TimeText
import java.io.File
import com.seonology.journey.core.designsystem.R as Design

/** 화면이 부르는 동작. 화면 시험에서는 기본값을 쓴다. */
class PlanActions(
    val onSave: (cardId: String?, before: CardForm, form: CardForm, zone: String, mediaId: String?) -> String = { id, _, _, _, _ -> id.orEmpty() },
    val onDelete: (PlanCard) -> Unit = {},
    val search: suspend (SearchKind, String) -> SearchResult = { _, _ -> SearchResult.Offline },
    val readVoucher: suspend (Uri) -> VoucherRead = { VoucherRead.Offline },
    /** 열었으면 null, 못 열었으면 화면에 쓸 문구의 번호 */
    val openVoucher: suspend (Voucher) -> Int? = { null },
    val problems: ProblemActions = ProblemActions(),
)

@Composable
fun TripPlanRoute(
    tripId: String,
    cardId: String?,
    mapsEnabled: Boolean,
    onBack: () -> Unit,
    onTab: (tripId: String, tab: TripTab) -> Unit,
    onTripSelected: (tripId: String) -> Unit,
    media: TripMedia? = null,
    viewModel: PlanViewModel = hiltViewModel<PlanViewModel, PlanViewModel.Factory>(creationCallback = { it.create(tripId) }),
) {
    val loaded by viewModel.state.collectAsStateWithLifecycle()
    val location by viewModel.location.collectAsStateWithLifecycle()
    val snackbar = remember { SnackbarHostState() }
    val context = LocalContext.current
    val language = locale().language
    UndoEffect(viewModel.undo, snackbar)
    val state = loaded ?: return
    val openedId = state.trip?.id
    LaunchedEffect(openedId) { openedId?.let(onTripSelected) }
    val noPins = state.items.none { it.card.geom != null }
    LaunchedEffect(noPins, mapsEnabled) { if (noPins && mapsEnabled) viewModel.locate() }
    TripPlanScreen(
        state = state,
        snackbar = snackbar,
        initialCard = cardId,
        mapsEnabled = mapsEnabled,
        snapshot = remember(openedId, state.online) { viewModel.snapshot() },
        me = location,
        fold = rememberFold(),
        onBack = onBack,
        onTab = { onTab(openedId ?: tripId, it) },
        onSnapshot = viewModel::saveSnapshot,
        media = media,
        actions = remember(viewModel, context, language) {
            PlanActions(
                onSave = viewModel::save,
                onDelete = viewModel::delete,
                search = { kind, query -> viewModel.search(kind, query, language) },
                readVoucher = viewModel::readVoucher,
                openVoucher = { voucher ->
                    val file = viewModel.voucherFile(voucher)
                    when {
                        file == null -> R.string.card_voucher_failed
                        context.start(voucherIntent(FileProvider.getUriForFile(context, "${context.packageName}.files", file), voucher.item.mimeType)) -> null
                        else -> R.string.card_no_app
                    }
                },
                problems = ProblemActions({ p, mine -> viewModel.choose(p, mine) }, { viewModel.discard(it) }, { viewModel.resend(it) }),
            )
        },
    )
}

private fun voucherIntent(uri: Uri, mime: String): Intent =
    Intent(Intent.ACTION_VIEW).setDataAndType(uri, mime).addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)

/**
 * 여행의 일정. 펼친 화면은 왼쪽에 일정, 오른쪽에 지도와 고른 카드를 두고, 접은 화면은 카드를 시트로 연다.
 * 반쯤 접어 세우면 위에는 지도를, 아래에는 날짜와 일정을 둔다. 고른 카드, 필터, 입력 중인 내용은 접거나 펼쳐도 남는다.
 */
@Composable
fun TripPlanScreen(
    state: PlanState,
    modifier: Modifier = Modifier,
    snackbar: SnackbarHostState = remember { SnackbarHostState() },
    initialCard: String? = null,
    mapsEnabled: Boolean = false,
    snapshot: File? = null,
    me: Pair<Double, Double>? = null,
    fold: JourneyFold = JourneyFold(),
    onBack: () -> Unit = {},
    onTab: (TripTab) -> Unit = {},
    onSnapshot: (Bitmap) -> Unit = {},
    actions: PlanActions = remember { PlanActions() },
    media: TripMedia? = null,
) {
    var day by rememberSaveable { mutableStateOf(PlanList.ALL) }
    var category by rememberSaveable { mutableStateOf<CardCategory?>(null) }
    var board by rememberSaveable { mutableStateOf(false) }
    var selected by rememberSaveable { mutableStateOf(initialCard) }
    var showMap by rememberSaveable { mutableStateOf(false) }
    var creating by rememberSaveable { mutableStateOf(false) }
    var editing by rememberSaveable { mutableStateOf<String?>(null) }
    var resolving by rememberSaveable { mutableStateOf(false) }
    val scroll = rememberLazyListState()

    val trip = state.trip
    if (trip == null) {
        ScreenFrame("", snackbar, modifier, onBack = onBack) {
            EmptyState(stringResource(R.string.trip_missing), description = stringResource(R.string.trip_missing_message), icon = JourneyIcons.Trips)
        }
        return
    }
    val visible = PlanList.visible(state.items, state.days, day, category)
    val current = state.find(selected)
    val wide = isWide()
    val tabletop = fold.posture == FoldPosture.TABLETOP
    val pins = pins(visible)
    val lines = remember(state.lines, day) { TripTracks.visible(state.lines, day) }
    val map: @Composable (Modifier) -> Unit = { mapModifier ->
        TripMap(
            pins, mapsEnabled, state.online, snapshot, mapModifier.testTag("trip-map"), current?.card?.id, me, lines = lines,
            onSelect = { selected = it }, onSnapshot = onSnapshot,
        )
    }

    ScreenFrame(
        trip.title, snackbar, modifier, subtitle = tripSummary(trip), onBack = onBack,
        actions = {
            if (!wide && !tabletop) {
                JourneyIconButton(
                    JourneyIcons.Map, stringResource(if (showMap) R.string.plan_map_hide else R.string.plan_map_show),
                    onClick = { showMap = !showMap },
                )
            }
            JourneyIconButton(JourneyIcons.Plus, stringResource(R.string.plan_add), onClick = { creating = true })
            if (media != null) TripMediaMenu(trip, media)
        },
    ) {
        val list: LazyListScope.() -> Unit = {
            if (!state.online) item("offline") { OfflineBanner(waiting = state.waiting) }
            if (state.problems.isNotEmpty()) item("problems") { ProblemsRow(state.problems.size) { resolving = true } }
            item("filters") { Filters(state.items, state.days, day, category, board, { category = it }, { board = it }) }
            planList(state, visible, day, category, board, current?.card?.id, onAdd = { creating = true }) { selected = it }
        }
        if (tabletop) {
            TabletopPanes(
                fold,
                top = { map(Modifier.fillMaxSize()) },
                bottom = {
                    Column(Modifier.fillMaxSize()) {
                        TripTabs(TripTab.PLAN, onTab)
                        DayStrip(state.days, day) { day = it }
                        Row(Modifier.fillMaxSize()) {
                            PlanColumn(Modifier.weight(1f).fillMaxHeight(), scroll, list)
                            if (wide && current != null) {
                                CardPane(
                                    state, current, Modifier.weight(1f).fillMaxHeight(), actions,
                                    onEdit = { editing = it }, onDelete = { selected = null; actions.onDelete(it) },
                                )
                            }
                        }
                    }
                },
                modifier = Modifier.fillMaxSize(),
            )
            return@ScreenFrame
        }
        TripTabs(TripTab.PLAN, onTab)
        DayStrip(state.days, day) { day = it }
        if (wide) {
            BoxWithConstraints(Modifier.fillMaxSize()) {
                // 왼쪽은 360~420, 좁게 펼친 화면은 절반씩
                val left = if (maxWidth >= 720.dp) (maxWidth * 0.45f).coerceIn(360.dp, 420.dp) else maxWidth / 2
                Row(Modifier.fillMaxSize()) {
                    PlanColumn(Modifier.width(left).fillMaxHeight(), scroll, list)
                    DetailPane(
                        state, current, Modifier.weight(1f).fillMaxHeight(), actions,
                        onEdit = { editing = it }, onDelete = { selected = null; actions.onDelete(it) },
                        map = map,
                        mapShown = mapsEnabled && (state.online || snapshot != null),
                    )
                }
            }
        } else {
            if (showMap) map(Modifier.fillMaxWidth().height(240.dp))
            PlanColumn(Modifier.fillMaxSize(), scroll, list)
        }
    }

    if (!wide && current != null && editing == null) {
        JourneySheet(onDismiss = { selected = null }, title = current.card.title) {
            Column(Modifier.weight(1f, fill = false).verticalScroll(rememberScrollState())) {
                CardView(
                    current, state, actions.openVoucher, showTitle = false,
                    onEdit = { editing = current.card.id },
                    onDelete = {
                        selected = null
                        actions.onDelete(current.card)
                    },
                )
            }
        }
    }
    if (creating) {
        val first = remember { CardForm.new(category ?: CardCategory.SCHEDULE, state.days.find { it.id == day }) }
        CardEditSheet(first, null, trip, state.days, state.online, actions, onDismiss = { creating = false }) { before, form, mediaId ->
            creating = false
            selected = actions.onSave(null, before, form, trip.timezone, mediaId)
        }
    }
    state.find(editing)?.let { item ->
        CardEditSheet(CardForm.of(item), item.card, trip, state.days, state.online, actions, onDismiss = { editing = null }) { before, form, mediaId ->
            editing = null
            val _ = actions.onSave(item.card.id, before, form, item.card.timezone, mediaId)
        }
    }
    if (resolving && state.problems.isNotEmpty()) {
        ProblemsSheet(state.problems, state.days, trip.timezone, actions.problems) { resolving = false }
    }
}

/** 여행의 앨범, 공유 링크, 원본 내려받기 */
@Composable
private fun TripMediaMenu(trip: Trip, media: TripMedia) {
    var open by remember { mutableStateOf(false) }
    Box {
        JourneyIconButton(JourneyIcons.More, stringResource(Design.string.action_more), onClick = { open = true }, Modifier.testTag("plan-more"))
        DropdownMenu(open, onDismissRequest = { open = false }, containerColor = JourneyTheme.colors.bgRaised) {
            @Composable
            fun item(label: Int, icon: Int, tag: String, onClick: () -> Unit) = DropdownMenuItem(
                text = { Text(stringResource(label), style = JourneyType.body) },
                onClick = {
                    open = false
                    onClick()
                },
                modifier = Modifier.testTag(tag),
                leadingIcon = { JourneyIcon(icon, contentDescription = null, size = 20.dp) },
            )
            item(R.string.plan_albums, JourneyIcons.Folder, "plan-albums") { media.openAlbums(trip.id) }
            item(R.string.plan_share, JourneyIcons.Share, "plan-share") { media.share(trip.id, trip.title) }
            item(R.string.plan_download, JourneyIcons.Download, "plan-download") { media.download(trip.id) }
        }
    }
}

@Composable
private fun PlanColumn(modifier: Modifier, scroll: LazyListState, content: LazyListScope.() -> Unit) = LazyColumn(
    modifier.testTag("plan-list"),
    state = scroll,
    contentPadding = PaddingValues(start = JourneySpace.page, top = JourneySpace.page, end = JourneySpace.page, bottom = JourneySpace.page + LocalFloatingSpace.current),
    verticalArrangement = Arrangement.spacedBy(12.dp),
    content = content,
)

/** 펼친 화면의 오른쪽. 지도를 쓸 수 없으면 안내를 짧게 두고 카드에 자리를 넘긴다. */
@Composable
private fun DetailPane(
    state: PlanState, item: PlanItem?, modifier: Modifier, actions: PlanActions,
    onEdit: (cardId: String) -> Unit, onDelete: (PlanCard) -> Unit, map: @Composable (Modifier) -> Unit, mapShown: Boolean,
) {
    Column(modifier) {
        map(if (mapShown) Modifier.fillMaxWidth().weight(1f) else Modifier.fillMaxWidth().heightIn(min = 96.dp))
        when {
            item != null -> CardPane(state, item, Modifier.fillMaxWidth().weight(1f), actions, onEdit, onDelete)
            !mapShown -> EmptyState(stringResource(R.string.plan_pick_card), icon = JourneyIcons.Calendar)
        }
    }
}

/** 고른 카드의 내용 */
@Composable
private fun CardPane(
    state: PlanState, item: PlanItem, modifier: Modifier, actions: PlanActions, onEdit: (cardId: String) -> Unit, onDelete: (PlanCard) -> Unit,
) {
    Column(modifier.verticalScroll(rememberScrollState()).padding(JourneySpace.page)) {
        CardView(item, state, actions.openVoucher, showTitle = true, onEdit = { onEdit(item.card.id) }, onDelete = { onDelete(item.card) })
    }
}

@Composable
private fun DayStrip(days: List<TripDay>, selected: String, onSelect: (String) -> Unit) {
    ChipRow(Modifier.padding(top = 4.dp).testTag("day-strip")) {
        JourneyChip(stringResource(R.string.plan_all), selected == PlanList.ALL, onClick = { onSelect(PlanList.ALL) })
        days.sortedBy { it.dayNumber }.forEach { day ->
            JourneyChip(
                "${stringResource(R.string.plan_day, day.dayNumber)} ${TimeText.monthDay(day.travelDate)}",
                selected == day.id, onClick = { onSelect(day.id) },
            )
        }
        JourneyChip(stringResource(R.string.plan_unassigned_title), selected == PlanList.UNASSIGNED, onClick = { onSelect(PlanList.UNASSIGNED) })
    }
}

/** 분류와 보기. 분류 옆의 숫자는 고른 날짜의 건수이다. */
@Composable
private fun Filters(
    items: List<PlanItem>, days: List<TripDay>, day: String, category: CardCategory?, board: Boolean,
    onCategory: (CardCategory?) -> Unit, onBoard: (Boolean) -> Unit,
) {
    val counts = PlanList.visible(items, days, day, null).groupingBy { it.card.category }.eachCount()
    Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
        FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            JourneyChip(stringResource(R.string.plan_all), category == null, onClick = { onCategory(null) })
            CardCategory.entries.forEach {
                val name = stringResource(it.label())
                val count = counts[it] ?: 0
                JourneyChip(
                    if (count == 0) name else stringResource(R.string.plan_count, name, count),
                    category == it, onClick = { onCategory(if (category == it) null else it) }, icon = it.icon(),
                )
            }
        }
        FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            JourneyChip(stringResource(R.string.plan_timeline), !board, onClick = { onBoard(false) }, icon = JourneyIcons.Clock)
            JourneyChip(stringResource(R.string.plan_board), board, onClick = { onBoard(true) }, icon = JourneyIcons.List)
        }
    }
}

private fun LazyListScope.planList(
    state: PlanState, visible: List<PlanItem>, day: String, category: CardCategory?, board: Boolean, selected: String?,
    onAdd: () -> Unit, onSelect: (String) -> Unit,
) {
    if (state.days.isEmpty() && state.trip?.onServer == false) {
        item("pending") { Text(stringResource(R.string.plan_days_pending), color = JourneyTheme.colors.textSub, style = JourneyType.sub) }
    }
    if (visible.isEmpty()) {
        item("empty") {
            if (state.items.isEmpty()) {
                EmptyState(
                    stringResource(R.string.plan_empty_trip), description = stringResource(R.string.plan_empty_trip_message), icon = JourneyIcons.Calendar,
                    actionLabel = stringResource(R.string.plan_add), onAction = onAdd,
                )
            } else {
                EmptyState(stringResource(R.string.plan_empty), icon = JourneyIcons.Calendar)
            }
        }
        return
    }
    if (board) {
        PlanList.board(visible).forEach { (group, items) ->
            item("board-${group.value}") {
                Column {
                    SectionHeader(stringResource(R.string.plan_count, stringResource(group.label()), items.size))
                    CardGroup(items, selected, showDate = day == PlanList.ALL, state.days, onSelect)
                }
            }
        }
        return
    }
    val shownDays = state.days.filter { day == PlanList.ALL || it.id == day }
    items(PlanList.byDay(visible, shownDays, emptyDays = category == null && day == PlanList.ALL), key = { it.day?.id ?: PlanList.UNASSIGNED }) { group ->
        Column {
            SectionHeader(dayTitle(group.day))
            group.day?.dailyNote?.takeIf { it.isNotBlank() }?.let {
                Text(it, Modifier.padding(bottom = 8.dp), color = JourneyTheme.colors.textSub, style = JourneyType.sub)
            }
            if (group.items.isNotEmpty()) CardGroup(group.items, selected, showDate = false, state.days, onSelect)
        }
    }
}

@Composable
private fun CardGroup(items: List<PlanItem>, selected: String?, showDate: Boolean, days: List<TripDay>, onSelect: (String) -> Unit) {
    JourneyCard(Modifier.fillMaxWidth(), padded = false) {
        items.forEach { item ->
            CardRow(item.card, item.card.id == selected, if (showDate) days.find { it.id == item.card.dayId }?.travelDate else null) { onSelect(item.card.id) }
        }
    }
}

/** 시각, 제목, 현장에서 필요한 한 줄, 예약 번호, 상태. 글자가 커져도 잘리지 않게 상태를 아래에 둔다. */
@Composable
private fun CardRow(card: PlanCard, selected: Boolean, date: String?, onClick: () -> Unit) {
    val c = JourneyTheme.colors
    Row(
        Modifier.fillMaxWidth().then(if (selected) Modifier.background(c.brandWeak) else Modifier).selectable(selected, onClick = onClick)
            .testTag("card-${card.id}").padding(horizontal = JourneySpace.card, vertical = 12.dp),
        horizontalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        IconTile(card.icon())
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
            Text(listOfNotNull(date?.let { dateLabel(it) }, cardTime(card)).joinToString(" · "), color = c.textSub, style = JourneyType.subStrong)
            Text(card.title, color = c.text, style = JourneyType.bodyStrong)
            cardLine(card)?.let { Text(it, color = c.textSub, style = JourneyType.sub) }
            card.bookingRef?.takeIf { it.isNotBlank() }?.let {
                Text(stringResource(R.string.card_booking, it), color = c.textSub, style = JourneyType.sub)
            }
            CardPills(card, Modifier.padding(top = 4.dp))
        }
    }
}

/** `09:05 – 10:10`, 종일, 시각 미정 */
@Composable
internal fun cardTime(card: PlanCard): String {
    val start = TimeText.hourMinute(card.startAt, card.timezone)
    val end = TimeText.hourMinute(card.endAt, card.timezone)
    return when {
        card.allDay -> stringResource(R.string.plan_all_day)
        start != null && end != null && start != end -> "$start – $end"
        start != null || end != null -> start ?: end!!
        else -> stringResource(R.string.card_time_unset)
    }
}

@Composable
internal fun CardPills(card: PlanCard, modifier: Modifier = Modifier) {
    FlowRow(modifier, horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
        StatusPill(stringResource(card.status.label()), tone = card.status.tone())
        (card.details as? CardDetails.Transit)?.value?.delayStatus?.takeIf { it.isNotBlank() }?.let {
            StatusPill(it, tone = StatusTone.Warning, icon = JourneyIcons.Warning)
        }
    }
}
