package com.seonology.journey.feature.ledger

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material3.Checkbox
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.Text
import androidx.compose.material3.VerticalDivider
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.hilt.lifecycle.viewmodel.compose.hiltViewModel
import androidx.lifecycle.SavedStateHandle
import androidx.lifecycle.ViewModel
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.viewModelScope
import com.seonology.journey.core.database.TransactionDao
import com.seonology.journey.core.database.TransactionRow
import com.seonology.journey.core.designsystem.AmountText
import com.seonology.journey.core.designsystem.EmptyState
import com.seonology.journey.core.designsystem.JourneyButton
import com.seonology.journey.core.designsystem.JourneyButtonStyle
import com.seonology.journey.core.designsystem.JourneyChip
import com.seonology.journey.core.designsystem.JourneyIconButton
import com.seonology.journey.core.designsystem.JourneyIcons
import com.seonology.journey.core.designsystem.JourneySpace
import com.seonology.journey.core.designsystem.JourneyTheme
import com.seonology.journey.core.designsystem.JourneyType
import com.seonology.journey.core.designsystem.LocalFloatingSpace
import com.seonology.journey.core.model.Money
import com.seonology.journey.core.sync.LedgerEdits
import dagger.hilt.android.lifecycle.HiltViewModel
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.flatMapLatest
import kotlinx.coroutines.flow.stateIn
import kotlinx.coroutines.launch
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonObject
import java.time.LocalDate
import java.time.YearMonth
import javax.inject.Inject
import com.seonology.journey.core.designsystem.R as Design

data class TransactionFilter(
    val view: LedgerView = LedgerView.MONTH,
    /** 고른 기간에 들어 있는 날짜. null이면 오늘이다. */
    val on: LocalDate? = null,
    val type: String? = null,
    val tripId: String? = null,
    val query: String = "",
)

data class TransactionDay(val date: String, val rows: List<TransactionRow>, val spent: Long)

data class TransactionsState(
    val book: LedgerBook = LedgerBook(),
    val filter: TransactionFilter = TransactionFilter(),
    val period: LedgerPeriod = LedgerPeriod(LocalDate.now(), LocalDate.now()),
    val days: List<TransactionDay> = emptyList(),
    val today: LocalDate = LocalDate.now(),
    /** 서버가 알려 준, 상대가 개인으로 둔 거래의 수. 월을 볼 때만 있다. */
    val hiddenCount: Int = 0,
) {
    val rows: List<TransactionRow> get() = days.flatMap { it.rows }
    val spent: Long get() = days.sumOf { it.spent }
}

object TransactionList {
    /** [rows]는 최근 날짜부터이다. 날짜의 합계에는 환불을 뺀 지출만 더한다. */
    fun days(rows: List<TransactionRow>, filter: TransactionFilter, hidden: Set<String> = emptySet()): List<TransactionDay> = rows
        .filter { it.id !in hidden && (filter.type == null || it.type == filter.type) && (filter.tripId == null || it.tripId == filter.tripId) }
        .groupBy { it.bookedOn }.map { (date, day) -> TransactionDay(date, day, day.sumOf(::signed)) }
}

@OptIn(ExperimentalCoroutinesApi::class)
@HiltViewModel
class TransactionsViewModel @Inject constructor(
    private val handle: SavedStateHandle,
    private val data: LedgerData,
    transactions: TransactionDao,
    val trash: LedgerTrash,
) : ViewModel() {
    private val filter = combine(
        handle.getStateFlow(VIEW, LedgerView.MONTH.name), handle.getStateFlow<String?>(ON, null), handle.getStateFlow<String?>(TYPE, null),
        handle.getStateFlow<String?>(TRIP, null), handle.getStateFlow(QUERY, ""),
    ) { view, on, type, trip, query -> TransactionFilter(LedgerView.valueOf(view), on?.let(LocalDate::parse), type, trip, query) }

    val state: StateFlow<TransactionsState?> = combine(data.book, filter, today()) { book, filter, today -> Triple(book, filter, today) }
        .flatMapLatest { (book, filter, today) ->
            val period = LedgerPeriods.of(filter.view, filter.on ?: today, book.startDay)
            val query = filter.query.trim()
            val rows = if (query.isEmpty()) transactions.observe("${period.from}", "${period.to}") else transactions.search(query, SEARCH_LIMIT)
            val month = LedgerPeriods.monthOf(period.from, book.startDay)
            combine(rows, trash.hidden, data.snapshot(month)) { found, hidden, snapshot ->
                val hiddenCount = if (filter.view == LedgerView.MONTH && query.isEmpty()) snapshot?.summary?.hiddenCount ?: 0 else 0
                TransactionsState(book, filter, period, TransactionList.days(found, filter, hidden), today, hiddenCount)
            }
        }.stateIn(viewModelScope, SharingStarted.WhileSubscribed(5_000), null)

    fun change(filter: TransactionFilter) {
        handle[VIEW] = filter.view.name
        handle[ON] = filter.on?.toString()
        handle[TYPE] = filter.type
        handle[TRIP] = filter.tripId
        handle[QUERY] = filter.query
    }

    fun setCategory(rows: List<TransactionRow>, categoryId: String) = edit(rows) { row ->
        val parts = (json(row.payload)["splits"] as? JsonArray)?.size ?: 0
        TransactionFields.category(row.type, Money(row.totalMinor, row.currency), categoryId, wasSplit = parts > 1)
    }

    fun setTrip(rows: List<TransactionRow>, tripId: String?) = edit(rows) { JsonObject(mapOf("trip_id" to text(tripId))) }

    fun remove(rows: List<TransactionRow>) = trash.remove(rows.map { it.id }.toSet(), rows.singleOrNull()?.merchant)

    private fun edit(rows: List<TransactionRow>, fields: (TransactionRow) -> JsonObject) {
        viewModelScope.launch { data.save(*rows.map { LedgerEdits.updateTransaction(it.id, fields(it)) }.toTypedArray()) }
    }

    private companion object {
        const val VIEW = "view"
        const val ON = "on"
        const val TYPE = "type"
        const val TRIP = "trip"
        const val QUERY = "query"
        const val SEARCH_LIMIT = 200
    }
}

/** 여러 건을 골라 한 번에 바꾸는 동작 */
internal class SelectionActions(
    val onCategory: (List<TransactionRow>, String) -> Unit = { _, _ -> },
    val onTrip: (List<TransactionRow>, String?) -> Unit = { _, _ -> },
    val onRemove: (List<TransactionRow>) -> Unit = {},
)

@Composable
internal fun TransactionsRoute(nav: LedgerNavigation, search: Boolean, onBack: () -> Unit, viewModel: TransactionsViewModel = hiltViewModel()) {
    val state by viewModel.state.collectAsStateWithLifecycle()
    val removed by viewModel.trash.current.collectAsStateWithLifecycle()
    TransactionsScreen(
        state ?: return, onBack = onBack, onFilter = viewModel::change, onOpen = { nav.navigate(TransactionKey(it)) }, startSearch = search,
        actions = SelectionActions(viewModel::setCategory, viewModel::setTrip, viewModel::remove),
        removed = removed, onUndo = viewModel.trash::undo,
        detail = { id, close -> TransactionDetailRoute(id, nav, onBack = null, onRemoved = close) },
    )
}

/** 접은 화면은 목록만, 펼친 화면은 목록 옆에 고른 거래의 상세([detail])를 둔다. */
@Composable
internal fun TransactionsScreen(
    state: TransactionsState,
    modifier: Modifier = Modifier,
    onBack: () -> Unit = {},
    onFilter: (TransactionFilter) -> Unit = {},
    onOpen: (String) -> Unit = {},
    startSearch: Boolean = false,
    actions: SelectionActions = SelectionActions(),
    removed: RemovedTransactions? = null,
    onUndo: (Long) -> Unit = {},
    detail: @Composable (id: String, onRemoved: () -> Unit) -> Unit = { _, _ -> },
) {
    val snackbar = remember { SnackbarHostState() }
    val wide = isWide()
    var searching by rememberSaveable { mutableStateOf(startSearch || state.filter.query.isNotEmpty()) }
    var opened by rememberSaveable { mutableStateOf<String?>(null) }
    var selected by rememberSaveable { mutableStateOf<List<String>?>(null) } // null이면 고르는 중이 아니다
    RemovedEffect(removed, snackbar, onUndo)
    BackHandler(selected != null) { selected = null }
    fun open(id: String) {
        val chosen = selected
        when {
            chosen != null -> selected = if (id in chosen) chosen - id else chosen + id
            wide -> opened = id
            else -> onOpen(id)
        }
    }
    ScreenFrame(
        stringResource(R.string.ledger_transactions), snackbar, modifier, onBack = onBack,
        actions = {
            JourneyIconButton(
                if (selected == null) JourneyIcons.Checklist else JourneyIcons.Close,
                stringResource(if (selected == null) R.string.ledger_select else R.string.ledger_select_end),
                { selected = if (selected == null) emptyList() else null }, Modifier.testTag("select"),
            )
            JourneyIconButton(
                JourneyIcons.Search, stringResource(R.string.ledger_search),
                {
                    if (searching) onFilter(state.filter.copy(query = ""))
                    searching = !searching
                },
                Modifier.testTag("search"),
            )
        },
    ) {
        Row(Modifier.weight(1f)) {
            val list: @Composable (Modifier) -> Unit = { TransactionColumn(state, onFilter, ::open, searching, selected, opened.takeIf { wide }, it) }
            if (wide) {
                list(Modifier.width(400.dp))
                VerticalDivider(color = JourneyTheme.colors.line)
                Box(Modifier.weight(1f)) {
                    val id = opened
                    if (id == null) EmptyState(stringResource(R.string.ledger_choose_transaction), icon = JourneyIcons.Receipt) else detail(id) { opened = null }
                }
            } else {
                list(Modifier.weight(1f))
            }
        }
        selected?.let { ids -> SelectionBar(state, state.rows.filter { it.id in ids }, actions) { selected = null } }
    }
}

@Composable
private fun TransactionColumn(
    state: TransactionsState,
    onFilter: (TransactionFilter) -> Unit,
    onOpen: (String) -> Unit,
    searching: Boolean,
    selected: List<String>?,
    opened: String?,
    modifier: Modifier,
) {
    val c = JourneyTheme.colors
    LazyColumn(modifier.testTag("transactions"), contentPadding = PaddingValues(bottom = JourneySpace.page + LocalFloatingSpace.current)) {
        item("filters") { Filters(state, onFilter, searching) }
        if (state.days.isEmpty()) {
            item("empty") { EmptyState(stringResource(R.string.ledger_empty), icon = JourneyIcons.Receipt, description = stringResource(R.string.ledger_empty_hint)) }
        }
        state.days.forEach { day ->
            item("day-${day.date}") {
                Row(
                    Modifier.fillMaxWidth().padding(start = JourneySpace.page, end = JourneySpace.page, top = 16.dp, bottom = 4.dp),
                    Arrangement.spacedBy(12.dp), Alignment.CenterVertically,
                ) {
                    Text(dayName(day.date, state.today), Modifier.weight(1f).semantics { heading() }, color = c.textSub, style = JourneyType.sub)
                    if (day.spent != 0L) AmountText(Money(day.spent, Money.JPY), Modifier.testTag("day-total-${day.date}"), style = JourneyType.sub, color = c.textSub)
                }
            }
            items(day.rows, key = { it.id }) { row ->
                TransactionListRow(
                    row, state.book, Modifier.testTag("transaction-${row.id}"), selected = row.id == opened || selected?.contains(row.id) == true,
                    leading = selected?.let { ids -> { Checkbox(row.id in ids, onCheckedChange = null) } },
                ) { onOpen(row.id) }
            }
        }
    }
}

@Composable
private fun dayName(date: String, today: LocalDate): String = when (date) {
    "$today" -> stringResource(R.string.ledger_today)
    "${today.minusDays(1)}" -> stringResource(R.string.ledger_yesterday)
    else -> dateText(date)
}

@Composable
private fun Filters(state: TransactionsState, onFilter: (TransactionFilter) -> Unit, searching: Boolean) {
    val filter = state.filter
    var choosingTrip by rememberSaveable { mutableStateOf(false) }
    Column(Modifier.padding(horizontal = JourneySpace.page), Arrangement.spacedBy(8.dp)) {
        if (searching) {
            val focus = remember { FocusRequester() }
            LaunchedEffect(Unit) { focus.requestFocus() }
            // 저장된 값이 돌아오기 전에 다음 글자를 눌러도 빠지지 않도록 입력 중인 글자를 따로 둔다.
            var typed by rememberSaveable { mutableStateOf(filter.query) }
            LedgerField(
                stringResource(R.string.ledger_search), typed,
                {
                    typed = it
                    onFilter(filter.copy(query = it))
                },
                Modifier.focusRequester(focus).testTag("query"),
            )
        }
        if (filter.query.isBlank()) {
            Choices(
                listOf(
                    LedgerView.DAY to stringResource(R.string.ledger_view_day), LedgerView.WEEK to stringResource(R.string.ledger_view_week),
                    LedgerView.MONTH to stringResource(R.string.ledger_view_month), LedgerView.YEAR to stringResource(R.string.ledger_view_year),
                ),
                filter.view, { onFilter(filter.copy(view = it)) },
            )
            PeriodSwitcher(periodName(state)) { count ->
                onFilter(filter.copy(on = LedgerPeriods.shift(filter.view, filter.on ?: state.today, state.book.startDay, count)))
            }
        }
        ChipRow {
            JourneyChip(
                state.book.trip(filter.tripId)?.title ?: stringResource(R.string.ledger_trip), filter.tripId != null, { choosingTrip = true },
                Modifier.testTag("filter-trip"), JourneyIcons.Trips,
            )
            listOf(null, "expense", "income", "transfer", "refund").forEach { type ->
                JourneyChip(
                    if (type == null) stringResource(R.string.ledger_all) else typeName(type), filter.type == type, { onFilter(filter.copy(type = type)) },
                    Modifier.testTag("filter-${type ?: "all"}"),
                )
            }
        }
        Fact(stringResource(R.string.ledger_spent)) { FactAmount(state.spent) }
        if (state.hiddenCount > 0) {
            Text(stringResource(R.string.ledger_hidden_count, state.hiddenCount), color = JourneyTheme.colors.textSub, style = JourneyType.sub)
        }
    }
    if (choosingTrip) {
        TripSheet(
            state.book, filter.tripId,
            {
                onFilter(filter.copy(tripId = it))
                choosingTrip = false
            },
            { choosingTrip = false }, none = stringResource(R.string.ledger_all_trips),
        )
    }
}

@Composable
private fun periodName(state: TransactionsState): String = when (state.filter.view) {
    LedgerView.DAY -> dateText(state.period.from, state.today)
    LedgerView.WEEK -> "${dateText(state.period.from, state.today)} – ${dateText(state.period.to, state.today)}"
    LedgerView.MONTH -> LedgerPeriods.monthOf(state.period.from, state.book.startDay).let { stringResource(R.string.ledger_year_month, it.year, it.monthValue) }
    LedgerView.YEAR -> stringResource(R.string.ledger_year, LedgerPeriods.monthOf(state.period.from, state.book.startDay).year)
}

@Composable
internal fun PeriodSwitcher(label: String, modifier: Modifier = Modifier, onShift: (Long) -> Unit) {
    val c = JourneyTheme.colors
    Row(modifier.fillMaxWidth().heightIn(min = JourneySpace.touch), verticalAlignment = Alignment.CenterVertically) {
        JourneyIconButton(JourneyIcons.ChevronLeft, stringResource(R.string.ledger_previous), { onShift(-1) }, Modifier.testTag("previous"))
        Text(label, Modifier.weight(1f), color = c.text, style = JourneyType.bodyStrong, textAlign = TextAlign.Center)
        JourneyIconButton(JourneyIcons.ChevronRight, stringResource(R.string.ledger_next), { onShift(1) }, Modifier.testTag("next"))
    }
}

@Composable
internal fun MonthSwitcher(month: YearMonth, onChange: (YearMonth) -> Unit, modifier: Modifier = Modifier) =
    PeriodSwitcher(stringResource(R.string.ledger_year_month, month.year, month.monthValue), modifier) { onChange(month.plusMonths(it)) }

/** 고른 거래에 한 번에 적용하는 동작. 지출과 수입을 섞어 고르면 분류를 바꿀 수 없다. */
@Composable
private fun SelectionBar(state: TransactionsState, rows: List<TransactionRow>, actions: SelectionActions, onDone: () -> Unit) {
    val c = JourneyTheme.colors
    var choosing by rememberSaveable { mutableStateOf<String?>(null) }
    val spending = rows.isNotEmpty() && rows.all { it.type == "expense" || it.type == "refund" }
    val income = rows.isNotEmpty() && rows.all { it.type == "income" }
    Column(
        Modifier.fillMaxWidth().background(c.bgWeak).padding(horizontal = JourneySpace.page, vertical = 8.dp).padding(bottom = LocalFloatingSpace.current)
            .testTag("selection"),
        Arrangement.spacedBy(8.dp),
    ) {
        Text(stringResource(R.string.ledger_selected, rows.size), color = c.text, style = JourneyType.subStrong)
        ChipRow {
            JourneyButton(
                stringResource(R.string.ledger_category), { choosing = CATEGORY }, Modifier.testTag("selection-category"), JourneyButtonStyle.Secondary,
                enabled = spending || income,
            )
            JourneyButton(
                stringResource(R.string.ledger_trip), { choosing = TRIP }, Modifier.testTag("selection-trip"), JourneyButtonStyle.Secondary,
                enabled = spending || income,
            )
            JourneyButton(
                stringResource(Design.string.action_delete),
                {
                    actions.onRemove(rows)
                    onDone()
                },
                Modifier.testTag("selection-delete"), JourneyButtonStyle.Danger, enabled = rows.isNotEmpty(),
            )
        }
    }
    when (choosing) {
        CATEGORY -> CategorySheet(
            state.book, if (income) setOf("income") else SPENDING_FLOWS, null,
            { id ->
                if (id != null) actions.onCategory(rows, id)
                choosing = null
                onDone()
            },
            { choosing = null },
        )
        TRIP -> TripSheet(
            state.book, null,
            { id ->
                actions.onTrip(rows, id)
                choosing = null
                onDone()
            },
            { choosing = null }, none = stringResource(R.string.ledger_no_trip),
        )
    }
}

private const val CATEGORY = "category"
private const val TRIP = "trip"
