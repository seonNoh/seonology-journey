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
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import androidx.hilt.lifecycle.viewmodel.compose.hiltViewModel
import androidx.lifecycle.ViewModel
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.viewModelScope
import com.seonology.journey.api.model.Expense
import com.seonology.journey.api.model.ExpensePage
import com.seonology.journey.api.model.ExpenseTotals
import com.seonology.journey.api.model.Trip
import com.seonology.journey.core.database.TripDao
import com.seonology.journey.core.designsystem.AmountText
import com.seonology.journey.core.designsystem.EmptyState
import com.seonology.journey.core.designsystem.JourneyCard
import com.seonology.journey.core.designsystem.JourneyIcons
import com.seonology.journey.core.designsystem.JourneySpace
import com.seonology.journey.core.designsystem.JourneyTheme
import com.seonology.journey.core.designsystem.JourneyType
import com.seonology.journey.core.designsystem.ListRow
import com.seonology.journey.core.designsystem.LocalFloatingSpace
import com.seonology.journey.core.model.Money
import com.seonology.journey.core.model.TimeText
import com.seonology.journey.core.network.ApiFailure
import com.seonology.journey.core.network.JourneyApi
import com.seonology.journey.core.network.pages
import com.seonology.journey.core.sync.SyncEngine
import dagger.assisted.Assisted
import dagger.assisted.AssistedFactory
import dagger.assisted.AssistedInject
import dagger.hilt.android.lifecycle.HiltViewModel
import java.math.BigDecimal
import java.math.RoundingMode
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.collectLatest
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.filter
import kotlinx.coroutines.flow.flatMapLatest
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.flow.stateIn
import kotlinx.coroutines.launch

/** 여행 지출. 합계는 서버가 여행 전체를 더한 값이고, 건수는 받은 목록의 수이다. */
data class TripExpenses(val items: List<Expense>, val jpy: Money, val krw: Money)

object ExpenseLoader {
    /** 서버는 한 번에 100건까지만 주므로 `nextCursor`가 없어질 때까지 읽는다. 중간에 실패하면 일부만 보여 주지 않는다. */
    suspend fun load(page: suspend (cursor: String?) -> ExpensePage): TripExpenses {
        val items = mutableListOf<Expense>()
        var totals = ExpenseTotals(JPY = 0.0, KRW = 0.0)
        pages({ it.nextCursor }, page).collect {
            items += it.items
            totals = it.totals
        }
        return TripExpenses(items.distinctBy { it.id }, money(totals.JPY, "JPY"), money(totals.KRW, "KRW"))
    }

    fun money(amount: Double, currency: String): Money =
        Money(BigDecimal.valueOf(amount).movePointRight(Money.exponent(currency)).setScale(0, RoundingMode.HALF_UP).toLong(), currency)
}

sealed interface ExpensesContent {
    data object Loading : ExpensesContent
    data class Loaded(val expenses: TripExpenses) : ExpensesContent
    data class Failed(val offline: Boolean) : ExpensesContent

    /** 서버가 아직 모르는 여행 */
    data object Unsent : ExpensesContent
}

data class TripExpensesState(val tripTitle: String = "", val timezone: String = "Asia/Tokyo", val content: ExpensesContent = ExpensesContent.Loading)

/** 읽기 전용. 지출은 동기화 대상이 아니므로 화면을 열 때 서버에서 읽는다. */
@OptIn(ExperimentalCoroutinesApi::class)
@HiltViewModel(assistedFactory = TripExpensesViewModel.Factory::class)
class TripExpensesViewModel @AssistedInject constructor(
    @Assisted openedId: String,
    trips: TripDao,
    engine: SyncEngine,
    private val api: JourneyApi,
    private val connection: Connection,
) : ViewModel() {
    @AssistedFactory
    interface Factory {
        fun create(tripId: String): TripExpensesViewModel
    }

    private val trip = engine.current(openedId).flatMapLatest { trips.observe(it) }.map { row -> row?.let { decode<Trip>(it.payload) } }
    private val content = MutableStateFlow<ExpensesContent>(ExpensesContent.Loading)
    private val attempts = MutableStateFlow(0)

    val state: StateFlow<TripExpensesState?> = combine(trip, content) { trip, content ->
        TripExpensesState(trip?.title.orEmpty(), trip?.timezone ?: "Asia/Tokyo", content)
    }.stateIn(viewModelScope, SharingStarted.WhileSubscribed(5_000), null)

    init {
        viewModelScope.launch {
            combine(trip.map { it?.takeIf { it.onServer }?.id }.distinctUntilChanged(), attempts) { id, _ -> id }.collectLatest { id ->
                if (id == null) content.value = ExpensesContent.Unsent else load(id)
            }
        }
        // 연결이 돌아오면 실패한 조회를 다시 한다.
        viewModelScope.launch { connection.online.filter { it }.collect { if (content.value is ExpensesContent.Failed) reload() } }
    }

    fun reload() {
        attempts.value++
    }

    private suspend fun load(tripId: String) {
        content.value = ExpensesContent.Loading
        content.value = try {
            ExpensesContent.Loaded(ExpenseLoader.load { cursor -> api.listExpenses(tripId, cursor) })
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            ExpensesContent.Failed(ApiFailure.from(e) == ApiFailure.Offline)
        }
    }
}

@Composable
fun TripExpensesRoute(
    tripId: String,
    onBack: () -> Unit,
    onTab: (TripTab) -> Unit,
    viewModel: TripExpensesViewModel = hiltViewModel<TripExpensesViewModel, TripExpensesViewModel.Factory>(creationCallback = { it.create(tripId) }),
) {
    val state by viewModel.state.collectAsStateWithLifecycle()
    TripExpensesScreen(state ?: return, onBack = onBack, onTab = onTab, onRetry = viewModel::reload)
}

@Composable
fun TripExpensesScreen(
    state: TripExpensesState,
    modifier: Modifier = Modifier,
    onBack: () -> Unit = {},
    onTab: (TripTab) -> Unit = {},
    onRetry: () -> Unit = {},
) {
    ScreenFrame(state.tripTitle, remember { SnackbarHostState() }, modifier, onBack = onBack) {
        TripTabs(TripTab.EXPENSES, onTab)
        when (val content = state.content) {
            ExpensesContent.Loading -> EmptyState(stringResource(R.string.expenses_loading), icon = JourneyIcons.Receipt)
            ExpensesContent.Unsent -> EmptyState(stringResource(R.string.expenses_unsent), icon = JourneyIcons.CloudUpload)
            is ExpensesContent.Failed -> EmptyState(
                stringResource(if (content.offline) R.string.expenses_offline else R.string.expenses_failed),
                icon = if (content.offline) JourneyIcons.CloudOff else JourneyIcons.Warning,
                actionLabel = stringResource(R.string.expenses_retry),
                onAction = onRetry,
            )
            is ExpensesContent.Loaded -> if (isWide()) {
                Row(Modifier.fillMaxSize().padding(JourneySpace.page), horizontalArrangement = Arrangement.spacedBy(JourneySpace.section)) {
                    Column(Modifier.weight(0.45f)) { Totals(content.expenses) }
                    ExpenseList(content.expenses, state.timezone, Modifier.weight(0.55f))
                }
            } else {
                ExpenseList(content.expenses, state.timezone, Modifier.fillMaxSize(), PaddingValues(start = JourneySpace.page, top = JourneySpace.page, end = JourneySpace.page, bottom = JourneySpace.page + LocalFloatingSpace.current)) { Totals(content.expenses) }
            }
        }
    }
}

@Composable
private fun Totals(expenses: TripExpenses) {
    val c = JourneyTheme.colors
    JourneyCard(Modifier.fillMaxWidth()) {
        Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
            listOf(R.string.expenses_total_jpy to expenses.jpy, R.string.expenses_total_krw to expenses.krw).forEach { (label, money) ->
                Column {
                    Text(stringResource(label), color = c.textSub, style = JourneyType.sub)
                    AmountText(money, style = JourneyType.titleLg)
                }
            }
            Text(stringResource(R.string.expenses_count, expenses.items.size), color = c.textSub, style = JourneyType.sub)
        }
    }
}

@Composable
private fun ExpenseList(
    expenses: TripExpenses,
    zone: String,
    modifier: Modifier,
    padding: PaddingValues = PaddingValues(0.dp),
    top: (@Composable () -> Unit)? = null,
) {
    LazyColumn(modifier, contentPadding = padding) {
        if (top != null) item("totals") { top() }
        if (expenses.items.isEmpty()) item("empty") { EmptyState(stringResource(R.string.expenses_empty), icon = JourneyIcons.Receipt) }
        items(expenses.items, key = { it.id }) { expense -> ExpenseRow(expense, zone) }
    }
}

@Composable
private fun ExpenseRow(expense: Expense, zone: String) {
    val spent = CardForm.local(expense.spentAt, zone)
    ListRow(
        title = expense.merchantName,
        subtitle = listOfNotNull(
            spent?.let { (date, time) -> "${TimeText.monthDay(date)} $time" },
            expenseCategory(expense.category),
            paymentMethod(expense.paymentMethod),
        ).joinToString(" · "),
        icon = when (expense.category) {
            "meal" -> JourneyIcons.Food
            "transport" -> JourneyIcons.Train
            "lodging" -> JourneyIcons.Bed
            else -> JourneyIcons.Receipt
        },
        trailing = { AmountText(ExpenseLoader.money(expense.amount, expense.currency.value)) },
    )
}

/** 표에 없는 분류와 결제 수단은 입력한 글자를 그대로 쓴다. */
@Composable
private fun expenseCategory(code: String): String = when (code) {
    "meal" -> stringResource(R.string.expense_meal)
    "transport" -> stringResource(R.string.expense_transport)
    "lodging" -> stringResource(R.string.expense_lodging)
    "shopping" -> stringResource(R.string.expense_shopping)
    "etc" -> stringResource(R.string.expense_etc)
    else -> code
}

@Composable
private fun paymentMethod(code: String): String = when (code) {
    "card" -> stringResource(R.string.pay_card)
    "cash" -> stringResource(R.string.pay_cash)
    "ic" -> stringResource(R.string.pay_ic)
    else -> code
}
