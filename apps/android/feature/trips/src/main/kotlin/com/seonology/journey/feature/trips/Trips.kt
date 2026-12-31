package com.seonology.journey.feature.trips

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.grid.GridCells
import androidx.compose.foundation.lazy.grid.GridItemSpan
import androidx.compose.foundation.lazy.grid.LazyGridItemSpanScope
import androidx.compose.foundation.lazy.grid.LazyVerticalGrid
import androidx.compose.foundation.lazy.grid.items
import androidx.compose.foundation.rememberScrollState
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
import androidx.compose.runtime.saveable.Saver
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import androidx.hilt.lifecycle.viewmodel.compose.hiltViewModel
import androidx.lifecycle.ViewModel
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.viewModelScope
import coil3.compose.AsyncImage
import coil3.request.ImageRequest
import com.seonology.journey.api.model.CountryCode
import com.seonology.journey.api.model.MediaItem
import com.seonology.journey.api.model.Trip
import com.seonology.journey.core.database.MediaDao
import com.seonology.journey.core.database.OutboxDao
import com.seonology.journey.core.database.TripDao
import com.seonology.journey.core.designsystem.ConfirmDialog
import com.seonology.journey.core.designsystem.EmptyState
import com.seonology.journey.core.designsystem.JourneyButton
import com.seonology.journey.core.designsystem.JourneyButtonStyle
import com.seonology.journey.core.designsystem.JourneyCard
import com.seonology.journey.core.designsystem.JourneyChip
import com.seonology.journey.core.designsystem.JourneyIcon
import com.seonology.journey.core.designsystem.JourneyIconButton
import com.seonology.journey.core.designsystem.JourneyIcons
import com.seonology.journey.core.designsystem.JourneySheet
import com.seonology.journey.core.designsystem.JourneySpace
import com.seonology.journey.core.designsystem.JourneyTheme
import com.seonology.journey.core.designsystem.JourneyType
import com.seonology.journey.core.designsystem.ListRow
import com.seonology.journey.core.designsystem.LocalFloatingSpace
import com.seonology.journey.core.designsystem.OfflineBanner
import com.seonology.journey.core.designsystem.SectionHeader
import com.seonology.journey.core.designsystem.StatusPill
import com.seonology.journey.core.designsystem.StatusTone
import com.seonology.journey.core.model.TimeText
import com.seonology.journey.core.model.TripStatus
import com.seonology.journey.core.model.Uuid7
import com.seonology.journey.core.network.ApiJson
import com.seonology.journey.core.network.JourneyApi
import com.seonology.journey.core.network.pages
import com.seonology.journey.core.sync.Edits
import com.seonology.journey.core.sync.Entities
import com.seonology.journey.core.sync.SyncEngine
import com.seonology.journey.core.sync.SyncTrigger
import dagger.hilt.android.lifecycle.HiltViewModel
import java.time.LocalDate
import java.time.temporal.ChronoUnit
import javax.inject.Inject
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.firstOrNull
import kotlinx.coroutines.flow.flatMapLatest
import kotlinx.coroutines.flow.flowOf
import kotlinx.coroutines.flow.flowOn
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.flow.mapNotNull
import kotlinx.coroutines.flow.stateIn
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import kotlinx.serialization.json.jsonObject
import com.seonology.journey.core.designsystem.R as Design

/** 대표 사진. 서명 주소는 15분마다 바뀌므로 캐시는 사진 번호로 찾는다. */
data class Cover(val url: String, val cacheKey: String)

data class TripsState(
    val trips: List<Trip> = emptyList(),
    val selectedId: String? = null,
    val covers: Map<String, Cover> = emptyMap(),
    val deleted: List<DeletedTrip> = emptyList(),
    val restoring: Set<String> = emptySet(),
    val problems: List<Problem> = emptyList(),
    val online: Boolean = true,
    val waiting: Int = 0,
)

@OptIn(ExperimentalCoroutinesApi::class)
@HiltViewModel
class TripsViewModel @Inject constructor(
    trips: TripDao,
    private val media: MediaDao,
    outbox: OutboxDao,
    private val selection: TripSelection,
    private val trash: TripTrash,
    val undo: UndoQueue,
    private val problems: Problems,
    private val engine: SyncEngine,
    private val api: JourneyApi,
    private val trigger: SyncTrigger,
    connection: Connection,
) : ViewModel() {
    private val restoring = MutableStateFlow<Set<String>>(emptySet())
    private val refreshed = mutableSetOf<String>()

    private val shown = combine(trips.observeAll(), undo.hidden) { rows, hidden -> rows.filter { it.id !in hidden }.mapNotNull { decode<Trip>(it.payload) } }
        .flowOn(Dispatchers.Default)

    private val covers = shown.map { list -> list.mapNotNull { trip -> trip.coverMediaId?.let { trip.id to it } } }
        .distinctUntilChanged()
        .flatMapLatest { ids ->
            if (ids.isEmpty()) {
                flowOf(emptyMap())
            } else {
                combine(ids.map { (tripId, mediaId) -> media.observeOne(mediaId).map { row -> tripId to row?.let { cover(decode(it.payload)) } } }) { all ->
                    all.mapNotNull { (tripId, cover) -> cover?.let { tripId to it } }.toMap()
                }
            }
        }

    private val sync = combine(connection.online, outbox.observeWaiting(), problems.all) { online, waiting, all -> Triple(online, waiting, all) }

    val state: StateFlow<TripsState?> = combine(
        shown,
        combine(covers, selection.active) { covers, active -> covers to active?.id },
        combine(trash.deleted, restoring) { deleted, restoring -> deleted to restoring },
        sync,
    ) { list, (covers, selected), (deleted, restoring), (online, waiting, all) ->
        TripsState(list, selected, covers, deleted.filter { gone -> list.none { it.id == gone.id } }, restoring, all, online, waiting)
    }.stateIn(viewModelScope, SharingStarted.WhileSubscribed(5_000), null)

    private fun cover(item: MediaItem?): Cover? {
        if (item == null) return null
        val large = item.thumbLgUrl
        val url = large ?: item.thumbSmUrl ?: return null
        return Cover(url, "${item.id}:${if (large != null) "lg" else "sm"}")
    }

    fun select(tripId: String) = selection.select(tripId)

    /** 저장했으면 여행의 ID를 돌려준다. 인터넷이 없어도 만들어진다. */
    fun save(before: Trip?, form: TripForm, onSaved: (String) -> Unit = {}) = viewModelScope.launch {
        val id = before?.id ?: Uuid7.next()
        if (before == null) {
            engine.save(Edits.createTrip(form.fields(), id))
            selection.select(id)
        } else {
            val changes = form.changes(TripForm.of(before))
            if (changes.isNotEmpty()) engine.save(Edits.updateTrip(id, changes))
        }
        trigger.request()
        onSaved(id)
    }

    fun delete(trip: Trip) = viewModelScope.launch { trash.delete(trip) }

    fun restore(tripId: String, onResult: (Boolean) -> Unit) = viewModelScope.launch {
        restoring.update { it + tripId }
        val done = trash.restore(tripId)
        restoring.update { it - tripId }
        onResult(done)
    }

    /** 대표 사진의 서명 주소가 만료됐다. 화면을 여는 동안 여행마다 한 번만 새 주소를 받는다. */
    fun refreshCover(trip: Trip) {
        val mediaId = trip.coverMediaId ?: return
        if (!refreshed.add(trip.id)) return
        viewModelScope.launch {
            val _ = runCatching {
                pages({ it.nextCursor }) { cursor -> api.listMedia(tripId = trip.id, cursor = cursor) }
                    .mapNotNull { page -> page.items.find { it.id == mediaId } }
                    .firstOrNull()
                    ?.let { engine.refresh(Entities.MEDIA, listOf(ApiJson.encodeToJsonElement(MediaItem.serializer(), it).jsonObject)) }
            }
        }
    }

    fun choose(problem: Problem, keepMine: Boolean) = viewModelScope.launch { problems.choose(problem, keepMine) }
    fun discard(problem: Problem) = viewModelScope.launch { problems.discard(problem) }
    fun resend(problem: Problem) = viewModelScope.launch { problems.resend(problem) }
}

@Composable
fun TripsRoute(onOpenTrip: (tripId: String) -> Unit, onOpenCalendar: () -> Unit, viewModel: TripsViewModel = hiltViewModel()) {
    val state by viewModel.state.collectAsStateWithLifecycle()
    val snackbar = remember { SnackbarHostState() }
    UndoEffect(viewModel.undo, snackbar)
    // 복원 결과는 한 번만 알린다.
    var restored by remember { mutableStateOf<Pair<Int, Boolean>?>(null) }
    val success = stringResource(R.string.trips_restored)
    val failure = stringResource(R.string.undo_failed)
    LaunchedEffect(restored) { restored?.let { snackbar.showSnackbar(if (it.second) success else failure) } }
    TripsScreen(
        state = state ?: return,
        snackbar = snackbar,
        onOpen = {
            viewModel.select(it.id)
            onOpenTrip(it.id)
        },
        onCalendar = onOpenCalendar,
        onSave = { before, form -> viewModel.save(before, form) { id -> if (before == null) onOpenTrip(id) } },
        onDelete = { viewModel.delete(it) },
        onRestore = { id -> viewModel.restore(id) { done -> restored = ((restored?.first ?: 0) + 1) to done } },
        onCoverError = { viewModel.refreshCover(it) },
        problemActions = ProblemActions({ p, mine -> viewModel.choose(p, mine) }, { viewModel.discard(it) }, { viewModel.resend(it) }),
    )
}

/** 다가오는 여행은 큰 사진 카드, 지난 여행은 연도별 행. 넓은 화면에서는 카드를 여러 열로 놓는다. */
@Composable
fun TripsScreen(
    state: TripsState,
    modifier: Modifier = Modifier,
    snackbar: SnackbarHostState = remember { SnackbarHostState() },
    onOpen: (Trip) -> Unit = {},
    onCalendar: () -> Unit = {},
    onSave: (before: Trip?, form: TripForm) -> Unit = { _, _ -> },
    onDelete: (Trip) -> Unit = {},
    onRestore: (tripId: String) -> Unit = {},
    onCoverError: (Trip) -> Unit = {},
    problemActions: ProblemActions = ProblemActions(),
    today: LocalDate = LocalDate.now(),
) {
    var archive by rememberSaveable { mutableStateOf(false) }
    var creating by rememberSaveable { mutableStateOf(false) }
    var editing by rememberSaveable { mutableStateOf<String?>(null) }
    var deleting by rememberSaveable { mutableStateOf<String?>(null) }
    var resolving by rememberSaveable { mutableStateOf(false) }

    ScreenFrame(
        title = stringResource(Design.string.nav_trips),
        snackbar = snackbar,
        modifier = modifier,
        actions = {
            JourneyIconButton(JourneyIcons.Calendar, stringResource(R.string.trips_calendar), onCalendar)
            JourneyIconButton(JourneyIcons.Plus, stringResource(R.string.trips_new), onClick = { creating = true })
        },
    ) {
        ChipRow {
            JourneyChip(stringResource(R.string.trips_current), !archive, onClick = { archive = false })
            JourneyChip(stringResource(R.string.trips_archive), archive, onClick = { archive = true })
        }
        LazyVerticalGrid(
            GridCells.Adaptive(300.dp),
            Modifier.fillMaxSize(),
            contentPadding = PaddingValues(start = JourneySpace.page, top = JourneySpace.page, end = JourneySpace.page, bottom = JourneySpace.page + LocalFloatingSpace.current),
            horizontalArrangement = Arrangement.spacedBy(16.dp),
            verticalArrangement = Arrangement.spacedBy(16.dp),
        ) {
            val wholeRow: LazyGridItemSpanScope.() -> GridItemSpan = { GridItemSpan(maxLineSpan) }
            if (!state.online) item("offline", wholeRow) { OfflineBanner(waiting = state.waiting) }
            if (state.problems.isNotEmpty()) item("problems", wholeRow) { ProblemsRow(state.problems.size) { resolving = true } }
            if (archive) {
                val years = TripList.archive(state.trips)
                if (years.isEmpty()) item("empty", wholeRow) { EmptyState(stringResource(R.string.trips_empty_archive), icon = JourneyIcons.Trips) }
                years.forEach { (year, trips) ->
                    item("year-$year", wholeRow) {
                        Column {
                            SectionHeader(stringResource(R.string.trips_year, year))
                            JourneyCard(Modifier.fillMaxWidth(), padded = false) {
                                trips.forEach { trip ->
                                    ListRow(
                                        title = trip.title,
                                        subtitle = tripSummary(trip),
                                        icon = JourneyIcons.Trips,
                                        trailing = {
                                            Row(verticalAlignment = Alignment.CenterVertically) {
                                                if (trip.id == state.selectedId) StatusPill(stringResource(R.string.trips_viewing), tone = StatusTone.Brand)
                                                TripMenu(onEdit = { editing = trip.id }, onDelete = { deleting = trip.id })
                                            }
                                        },
                                        onClick = { onOpen(trip) },
                                    )
                                }
                            }
                        }
                    }
                }
                if (state.deleted.isNotEmpty()) item("trash", wholeRow) { TrashSection(state, onRestore) }
            } else {
                val trips = TripList.current(state.trips)
                if (trips.isEmpty()) {
                    item("empty", wholeRow) {
                        EmptyState(
                            stringResource(R.string.trips_empty_current),
                            description = stringResource(R.string.trips_empty_current_message),
                            icon = JourneyIcons.Trips,
                            actionLabel = stringResource(R.string.trips_new),
                            onAction = { creating = true },
                        )
                    }
                }
                items(trips, key = { it.id }) { trip ->
                    TripCard(
                        trip, state.covers[trip.id], trip.id == state.selectedId, today,
                        onOpen = { onOpen(trip) },
                        onEdit = { editing = trip.id },
                        onDelete = { deleting = trip.id },
                        onCoverError = { onCoverError(trip) },
                    )
                }
            }
        }
    }

    if (creating) {
        TripFormSheet(TripForm.new(), editing = false, onDismiss = { creating = false }) {
            creating = false
            archive = false
            onSave(null, it)
        }
    }
    state.trips.find { it.id == editing }?.let { trip ->
        TripFormSheet(TripForm.of(trip), editing = true, onDismiss = { editing = null }) {
            editing = null
            onSave(trip, it)
        }
    }
    state.trips.find { it.id == deleting }?.let { trip ->
        DeleteTripDialog(onDismiss = { deleting = null }) {
            deleting = null
            onDelete(trip)
        }
    }
    if (resolving && state.problems.isNotEmpty()) ProblemsSheet(state.problems, emptyList(), "UTC", problemActions) { resolving = false }
}

@Composable
private fun TripCard(
    trip: Trip, cover: Cover?, selected: Boolean, today: LocalDate,
    onOpen: () -> Unit, onEdit: () -> Unit, onDelete: () -> Unit, onCoverError: () -> Unit,
) {
    val c = JourneyTheme.colors
    JourneyCard(Modifier.fillMaxWidth().testTag("trip-card"), onClick = onOpen, padded = false) {
        Box(Modifier.fillMaxWidth().height(184.dp).background(c.bgSoft), contentAlignment = Alignment.Center) {
            JourneyIcon(JourneyIcons.Trips, contentDescription = null, tint = c.iconSoft)
            if (cover != null) {
                AsyncImage(
                    model = ImageRequest.Builder(LocalContext.current).data(cover.url).memoryCacheKey(cover.cacheKey).diskCacheKey(cover.cacheKey).build(),
                    contentDescription = stringResource(R.string.trips_cover, trip.title),
                    modifier = Modifier.fillMaxSize(),
                    contentScale = ContentScale.Crop,
                    onError = { onCoverError() },
                )
            }
        }
        Row(Modifier.padding(start = JourneySpace.card, top = 12.dp, bottom = JourneySpace.card), verticalAlignment = Alignment.Top) {
            Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                Text(trip.title, color = c.text, style = JourneyType.title)
                Text(tripSummary(trip), color = c.textSub, style = JourneyType.sub)
                FlowRow(
                    Modifier.padding(top = 4.dp),
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                    verticalArrangement = Arrangement.spacedBy(4.dp),
                ) {
                    val until = TripForm.date(trip.startDate)?.let { ChronoUnit.DAYS.between(today, it) } ?: 0
                    StatusPill(stringResource(trip.status.label()), tone = if (trip.status == TripStatus.ONGOING) StatusTone.Success else StatusTone.Neutral)
                    if (trip.status == TripStatus.PLANNING && until > 0) StatusPill("D-$until")
                    if (selected) StatusPill(stringResource(R.string.trips_viewing), tone = StatusTone.Brand)
                }
            }
            TripMenu(onEdit, onDelete)
        }
    }
}

@Composable
internal fun TripMenu(onEdit: () -> Unit, onDelete: () -> Unit) {
    var open by remember { mutableStateOf(false) }
    val c = JourneyTheme.colors
    Box {
        JourneyIconButton(JourneyIcons.More, stringResource(Design.string.action_more), onClick = { open = true })
        DropdownMenu(open, onDismissRequest = { open = false }, containerColor = c.bgRaised) {
            DropdownMenuItem(
                text = { Text(stringResource(Design.string.action_edit), style = JourneyType.body) },
                onClick = {
                    open = false
                    onEdit()
                },
                leadingIcon = { JourneyIcon(JourneyIcons.Edit, contentDescription = null, size = 20.dp) },
            )
            DropdownMenuItem(
                text = { Text(stringResource(Design.string.action_delete), color = c.error, style = JourneyType.body) },
                onClick = {
                    open = false
                    onDelete()
                },
                leadingIcon = { JourneyIcon(JourneyIcons.Trash, contentDescription = null, size = 20.dp, tint = c.error) },
            )
        }
    }
}

@Composable
internal fun DeleteTripDialog(onDismiss: () -> Unit, onConfirm: () -> Unit) = ConfirmDialog(
    title = stringResource(R.string.trip_delete_title),
    confirmLabel = stringResource(Design.string.action_delete),
    onConfirm = onConfirm,
    onDismiss = onDismiss,
    message = stringResource(R.string.trip_delete_message),
    destructive = true,
)

@Composable
private fun TrashSection(state: TripsState, onRestore: (String) -> Unit) {
    Column {
        SectionHeader(stringResource(R.string.trips_trash))
        Text(stringResource(R.string.trips_trash_message), Modifier.padding(bottom = 8.dp), color = JourneyTheme.colors.textSub, style = JourneyType.sub)
        JourneyCard(Modifier.fillMaxWidth(), padded = false) {
            state.deleted.forEach { trip ->
                val busy = trip.id in state.restoring
                ListRow(
                    title = trip.title,
                    subtitle = TimeText.range(trip.startDate, trip.endDate),
                    icon = JourneyIcons.Trash,
                    trailing = {
                        JourneyButton(
                            stringResource(if (busy) R.string.trips_restoring else R.string.trips_restore),
                            onClick = { onRestore(trip.id) },
                            style = JourneyButtonStyle.Secondary,
                            enabled = state.online && !busy,
                        )
                    },
                )
            }
        }
    }
}

/** 화면을 돌리거나 접어도 입력이 남도록 JSON으로 보관한다. */
private val TripFormSaver = Saver<TripForm, String>(save = { ApiJson.encodeToString(it) }, restore = { decode<TripForm>(it) })

@Composable
internal fun TripFormSheet(initial: TripForm, editing: Boolean, onDismiss: () -> Unit, onSave: (TripForm) -> Unit) {
    val before by rememberSaveable(stateSaver = TripFormSaver) { mutableStateOf(initial) }
    var form by rememberSaveable(stateSaver = TripFormSaver) { mutableStateOf(initial) }
    var error by rememberSaveable { mutableStateOf<TripFormError?>(null) }
    JourneySheet(onDismiss, title = stringResource(if (editing) R.string.trip_edit_title else R.string.trips_new), dirty = form != before) {
        Column(Modifier.weight(1f, fill = false).verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(12.dp)) {
            error?.let {
                ErrorText(
                    stringResource(
                        when (it) {
                            TripFormError.TITLE -> R.string.trip_error_title
                            TripFormError.DATE -> R.string.trip_error_date
                            TripFormError.RANGE -> R.string.trip_error_range
                            TripFormError.COUNTRY -> R.string.trip_error_country
                            TripFormError.ZONE -> R.string.trip_error_zone
                        },
                    ),
                )
            }
            JourneyField(
                stringResource(R.string.trip_field_title), form.title, { form = form.copy(title = it) },
                hint = stringResource(R.string.trip_field_title_hint), error = error == TripFormError.TITLE,
            )
            val wrongDate = error == TripFormError.DATE || error == TripFormError.RANGE
            DateField(stringResource(R.string.trip_field_start), form.start, { form = form.copy(start = it) }, error = wrongDate)
            DateField(stringResource(R.string.trip_field_end), form.end, { form = form.copy(end = it) }, error = wrongDate)
            Text(stringResource(R.string.trip_field_countries), style = JourneyType.subStrong)
            FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                CountryCode.entries.forEach { code ->
                    val on = code.value in form.countries
                    JourneyChip(countryName(code.value), on, onClick = {
                        form = form.copy(countries = if (on) form.countries - code.value else form.countries + code.value)
                    })
                }
            }
            if (form.needsZone) {
                JourneyField(
                    stringResource(R.string.trip_field_timezone), form.timezone, { form = form.copy(timezone = it) },
                    hint = stringResource(R.string.trip_field_timezone_hint), error = error == TripFormError.ZONE,
                )
            }
            if (editing) {
                Text(stringResource(R.string.trip_field_status), style = JourneyType.subStrong)
                FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    TripStatus.entries.forEach { status ->
                        JourneyChip(stringResource(status.label()), form.status == status.value, onClick = { form = form.copy(status = status.value) })
                    }
                }
            }
        }
        JourneyButton(
            stringResource(if (editing) Design.string.action_save else R.string.trip_create),
            onClick = {
                error = form.error()
                if (error == null) onSave(form)
            },
            modifier = Modifier.fillMaxWidth().padding(top = 12.dp).testTag("trip-save"),
        )
    }
}
