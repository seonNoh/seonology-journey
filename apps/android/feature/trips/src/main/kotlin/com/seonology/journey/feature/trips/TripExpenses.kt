package com.seonology.journey.feature.trips

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import androidx.hilt.lifecycle.viewmodel.compose.hiltViewModel
import androidx.lifecycle.ViewModel
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.viewModelScope
import com.seonology.journey.api.model.Trip
import com.seonology.journey.api.model.TripLedgerSummary
import com.seonology.journey.core.database.BudgetDao
import com.seonology.journey.core.database.BudgetRow
import com.seonology.journey.core.database.CategoryDao
import com.seonology.journey.core.database.CategoryRow
import com.seonology.journey.core.database.CategoryTotal
import com.seonology.journey.core.database.CurrencyTotal
import com.seonology.journey.core.database.LedgerSnapshotDao
import com.seonology.journey.core.database.LedgerSnapshotRow
import com.seonology.journey.core.database.TransactionDao
import com.seonology.journey.core.database.TransactionRow
import com.seonology.journey.core.database.TripDao
import com.seonology.journey.core.designsystem.AmountText
import com.seonology.journey.core.designsystem.EmptyState
import com.seonology.journey.core.designsystem.HIDDEN_AMOUNT
import com.seonology.journey.core.designsystem.JourneyButton
import com.seonology.journey.core.designsystem.JourneyCard
import com.seonology.journey.core.designsystem.JourneyIcons
import com.seonology.journey.core.designsystem.JourneySpace
import com.seonology.journey.core.designsystem.JourneyTheme
import com.seonology.journey.core.designsystem.JourneyType
import com.seonology.journey.core.designsystem.ListRow
import com.seonology.journey.core.designsystem.LocalAmountsHidden
import com.seonology.journey.core.designsystem.LocalFloatingSpace
import com.seonology.journey.core.designsystem.ProgressBar
import com.seonology.journey.core.designsystem.ProgressTone
import com.seonology.journey.core.designsystem.format
import com.seonology.journey.core.model.Money
import com.seonology.journey.core.model.TimeText
import com.seonology.journey.core.network.ApiJson
import com.seonology.journey.core.network.LedgerApi
import com.seonology.journey.core.sync.SyncEngine
import dagger.assisted.Assisted
import dagger.assisted.AssistedFactory
import dagger.assisted.AssistedInject
import dagger.hilt.android.lifecycle.HiltViewModel
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.collectLatest
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.flatMapLatest
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.flow.stateIn
import kotlinx.coroutines.launch
import kotlinx.serialization.json.JsonArray
import java.math.BigInteger
import java.time.Instant
import java.time.ZoneId
import java.time.format.DateTimeFormatter

/** 여행 예산. [spent]는 휴대폰의 합계이고 [reserved]는 서버가 마지막으로 알려 준 결제 전 예약금이다. */
data class TripBudget(val limit: Long, val spent: Long, val reserved: Long) {
    val left: Long get() = Math.subtractExact(Math.subtractExact(limit, spent), reserved)

    /** 쓴 돈과 예약금의 비율. 소수점 아래는 버린다. */
    val percent: Int
        get() = if (limit <= 0) 0 else ((spent.toBigInteger() + reserved.toBigInteger()) * HUNDRED / limit.toBigInteger()).toInt().coerceIn(0, 100)

    companion object {
        private val HUNDRED = BigInteger.valueOf(100)

        /** 엔 예산은 휴대폰의 값을, 현지 통화가 섞인 예산은 서버가 환산한 값을 쓴다. 정한 예산이 없으면 null이다. */
        fun of(rows: List<BudgetRow>, spent: Long, summary: TripLedgerSummary?): TripBudget? {
            val whole = rows.filter { it.categoryId == null && it.ownerSub == null }
            val limit = if (whole.isNotEmpty() && whole.all { it.currency == Money.JPY }) whole.sumOf { it.amountMinor } else summary?.budgetMinorJpy
            return limit?.takeIf { it > 0 }?.let { TripBudget(it, spent, summary?.reservedMinorJpy ?: 0) }
        }
    }
}

data class TripExpensesState(
    val tripId: String = "",
    val tripTitle: String = "",
    val rows: List<TransactionRow> = emptyList(),
    val currencies: List<CurrencyTotal> = emptyList(),
    val categories: List<CategoryTotal> = emptyList(),
    val names: Map<String, CategoryRow> = emptyMap(),
    val budget: TripBudget? = null,
    /** 예산과 예약금을 서버에서 받은 시각 */
    val fetchedAt: Long? = null,
) {
    val spent: Long get() = currencies.sumOf { it.baseMinorJpy }
}

/** 여행 지출. Room의 거래에서 읽으므로 인터넷이 없어도 열리고, 방금 입력한 지출도 바로 합계에 들어간다. */
@OptIn(ExperimentalCoroutinesApi::class)
@HiltViewModel(assistedFactory = TripExpensesViewModel.Factory::class)
class TripExpensesViewModel @AssistedInject constructor(
    @Assisted openedId: String,
    trips: TripDao,
    private val transactions: TransactionDao,
    categories: CategoryDao,
    budgets: BudgetDao,
    private val snapshots: LedgerSnapshotDao,
    engine: SyncEngine,
    private val api: LedgerApi,
    connection: Connection,
) : ViewModel() {
    @AssistedFactory
    interface Factory {
        fun create(tripId: String): TripExpensesViewModel
    }

    private val tripId = engine.current(openedId)

    val state: StateFlow<TripExpensesState?> = tripId.flatMapLatest { id ->
        val sums = combine(
            transactions.observeTrip(id), transactions.observeTripTotals(id), transactions.observeTripCategoryTotals(id),
        ) { rows, currencies, totals -> TripExpensesState(id, rows = rows, currencies = currencies, categories = totals) }
        combine(sums, trips.observe(id), categories.observeAll(), budgets.observeTrip(id), snapshots.observe(LedgerSnapshotRow.TRIP, id)) { state, trip, names, plan, saved ->
            val summary = saved?.let { decode<TripLedgerSummary>(it.payload) }
            state.copy(
                tripTitle = trip?.title.orEmpty(), names = names.associateBy { it.id }, budget = TripBudget.of(plan, state.spent, summary),
                fetchedAt = saved?.fetchedAt.takeIf { summary != null },
            )
        }
    }.stateIn(viewModelScope, SharingStarted.WhileSubscribed(5_000), null)

    init {
        // 결제 전 예약금은 휴대폰에서 구할 수 없으므로 연결되어 있을 때 서버의 요약을 받아 둔다. 아직 보내지 않은 여행은 건너뛴다.
        viewModelScope.launch {
            val sent = tripId.flatMapLatest { trips.observe(it) }.map { row -> row?.let { decode<Trip>(it.payload) }?.takeIf { it.onServer }?.id }
            combine(sent, connection.online) { id, online -> id.takeIf { online } }.distinctUntilChanged().collectLatest { id -> if (id != null) refresh(id) }
        }
    }

    private suspend fun refresh(id: String) {
        try {
            val summary = api.tripLedger(id)
            val spent = transactions.observeTripTotals(id).first().sumOf { it.baseMinorJpy }
            snapshots.save(LedgerSnapshotRow(LedgerSnapshotRow.TRIP, id, ApiJson.encodeToString(summary), spent, System.currentTimeMillis()))
        } catch (e: CancellationException) {
            throw e
        } catch (_: Exception) {
            // 받아 둔 요약과 기준 시각을 그대로 보여 준다.
        }
    }
}

@Composable
fun TripExpensesRoute(
    tripId: String,
    onBack: () -> Unit,
    onTab: (TripTab) -> Unit,
    onOpenExpenseEntry: (tripId: String) -> Unit = {},
    onOpenTransaction: (id: String) -> Unit = {},
    viewModel: TripExpensesViewModel = hiltViewModel<TripExpensesViewModel, TripExpensesViewModel.Factory>(creationCallback = { it.create(tripId) }),
) {
    val state by viewModel.state.collectAsStateWithLifecycle()
    val shown = state ?: return
    TripExpensesScreen(shown, onBack = onBack, onTab = onTab, onAdd = { onOpenExpenseEntry(shown.tripId) }, onOpen = onOpenTransaction)
}

@Composable
fun TripExpensesScreen(
    state: TripExpensesState,
    modifier: Modifier = Modifier,
    onBack: () -> Unit = {},
    onTab: (TripTab) -> Unit = {},
    onAdd: () -> Unit = {},
    onOpen: (transactionId: String) -> Unit = {},
) {
    ScreenFrame(state.tripTitle, remember { SnackbarHostState() }, modifier, onBack = onBack) {
        TripTabs(TripTab.EXPENSES, onTab)
        val bottom = JourneySpace.page + LocalFloatingSpace.current
        if (isWide()) {
            Row(Modifier.fillMaxSize().padding(horizontal = JourneySpace.page), horizontalArrangement = Arrangement.spacedBy(JourneySpace.section)) {
                Column(Modifier.weight(0.45f).verticalScroll(rememberScrollState()).padding(top = JourneySpace.page, bottom = bottom)) { Totals(state, onAdd) }
                ExpenseList(state, Modifier.weight(0.55f), PaddingValues(top = JourneySpace.page, bottom = bottom), onOpen)
            }
        } else {
            val padding = PaddingValues(start = JourneySpace.page, top = JourneySpace.page, end = JourneySpace.page, bottom = bottom)
            ExpenseList(state, Modifier.fillMaxSize(), padding, onOpen) { Totals(state, onAdd) }
        }
    }
}

@Composable
private fun Totals(state: TripExpensesState, onAdd: () -> Unit) {
    val c = JourneyTheme.colors
    Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
        JourneyCard(Modifier.fillMaxWidth()) {
            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                Text(stringResource(R.string.expenses_spent), color = c.textSub, style = JourneyType.sub)
                AmountText(Money(state.spent, Money.JPY), Modifier.testTag("trip-spent"), style = JourneyType.titleLg)
                BudgetBar(state.budget)
                Text(asOf(state.fetchedAt), color = c.textSub, style = JourneyType.sub)
                Text(stringResource(R.string.expenses_count, state.rows.size), color = c.textSub, style = JourneyType.sub)
            }
        }
        JourneyButton(stringResource(R.string.expenses_add), onAdd, Modifier.fillMaxWidth().testTag("expense-add"), icon = JourneyIcons.Plus)
        // 엔으로만 썼으면 위의 합계와 같으므로 통화별로 나누지 않는다.
        if (state.currencies.any { it.currency != Money.JPY }) {
            AmountCard(R.string.expenses_by_currency, state.currencies.map { it.currency to Money(it.totalMinor, it.currency) })
        }
        if (state.categories.isNotEmpty()) {
            AmountCard(R.string.expenses_by_category, state.categories.map { categoryName(state.names[it.categoryId]) to Money(it.spentMinorJpy, Money.JPY) })
        }
    }
}

@Composable
private fun BudgetBar(budget: TripBudget?) {
    val c = JourneyTheme.colors
    if (budget == null) {
        Text(stringResource(R.string.expenses_no_budget), color = c.textSub, style = JourneyType.sub)
        return
    }
    val over = budget.left < 0
    ProgressBar(
        budget.percent / 100f, stringResource(R.string.expenses_budget_of, yen(budget.limit)),
        if (over) stringResource(R.string.expenses_over, yen(-budget.left)) else stringResource(R.string.expenses_left, yen(budget.left)),
        Modifier.fillMaxWidth().testTag("trip-budget"), tone = if (over) ProgressTone.Error else ProgressTone.Brand,
    )
    if (budget.reserved > 0) Text(stringResource(R.string.expenses_reserved, yen(budget.reserved)), color = c.textSub, style = JourneyType.sub)
}

@Composable
private fun AmountCard(title: Int, amounts: List<Pair<String, Money>>) {
    val c = JourneyTheme.colors
    JourneyCard(Modifier.fillMaxWidth()) {
        Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
            Text(stringResource(title), color = c.textSub, style = JourneyType.sub)
            amounts.forEach { (name, money) ->
                Row(Modifier.fillMaxWidth(), Arrangement.spacedBy(12.dp), Alignment.CenterVertically) {
                    Text(name, Modifier.weight(1f), color = c.text, style = JourneyType.body)
                    AmountText(money)
                }
            }
        }
    }
}

@Composable
private fun asOf(fetchedAt: Long?): String {
    if (fetchedAt == null) return stringResource(R.string.expenses_as_of_never)
    val pattern = DateTimeFormatter.ofPattern(stringResource(R.string.expenses_as_of_pattern), locale())
    return stringResource(R.string.expenses_as_of, Instant.ofEpochMilli(fetchedAt).atZone(ZoneId.systemDefault()).format(pattern))
}

/** 문장 안의 엔 금액. 금액 숨김이 똑같이 적용된다. */
@Composable
private fun yen(minor: Long): String = if (LocalAmountsHidden.current) HIDDEN_AMOUNT else Money(minor, Money.JPY).format(locale())

@Composable
private fun categoryName(row: CategoryRow?): String = when {
    row == null -> stringResource(R.string.expenses_no_category)
    locale().language == "ja" -> row.nameJa
    else -> row.nameKo
}

@Composable
private fun ExpenseList(
    state: TripExpensesState,
    modifier: Modifier,
    padding: PaddingValues,
    onOpen: (String) -> Unit,
    top: (@Composable () -> Unit)? = null,
) {
    LazyColumn(modifier.testTag("trip-expenses"), contentPadding = padding) {
        if (top != null) item("totals") { top() }
        if (state.rows.isEmpty()) item("empty") { EmptyState(stringResource(R.string.expenses_empty), icon = JourneyIcons.Receipt) }
        items(state.rows, key = { it.id }) { row -> ExpenseRow(row, state.names) { onOpen(row.id) } }
    }
}

@Composable
private fun ExpenseRow(row: TransactionRow, names: Map<String, CategoryRow>, onOpen: () -> Unit) {
    val category = row.categoryId?.let(names::get)
    val payload = remember(row.payload) { json(row.payload) }
    val more = ((payload["splits"] as? JsonArray)?.size ?: 0) - 1
    val name = if (more > 0) stringResource(R.string.expenses_category_more, categoryName(category), more) else categoryName(category)
    val merchant = row.merchant?.takeIf { it.isNotBlank() }
    ListRow(
        title = merchant ?: name,
        modifier = Modifier.testTag("expense-${row.id}"),
        subtitle = listOfNotNull(
            "${TimeText.monthDay(row.bookedOn)} ${TimeText.hourMinute(row.occurredAt, row.occurredTz).orEmpty()}".trim(),
            name.takeIf { merchant != null },
            stringResource(R.string.expenses_refund).takeIf { row.type == "refund" },
            stringResource(R.string.expenses_private).takeIf { row.private },
        ).joinToString(" · "),
        icon = when (category?.icon) {
            "utensils", "shopping-basket", "wine" -> JourneyIcons.Food
            "train-front" -> JourneyIcons.Train
            "car" -> JourneyIcons.Car
            "plane" -> JourneyIcons.Plane
            "bed-double" -> JourneyIcons.Bed
            "ticket", "clapperboard" -> JourneyIcons.Ticket
            else -> JourneyIcons.Receipt
        },
        trailing = {
            Column(horizontalAlignment = Alignment.End) {
                AmountText(Money(row.totalMinor, row.currency), income = row.type == "refund" || row.type == "income")
                if (row.currency != Money.JPY) {
                    AmountText(Money(row.baseMinorJpy, Money.JPY), style = JourneyType.sub, color = JourneyTheme.colors.textSub, approximate = row.estimated)
                }
            }
        },
        onClick = onOpen,
    )
}
