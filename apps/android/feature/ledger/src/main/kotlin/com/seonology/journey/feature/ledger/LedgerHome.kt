package com.seonology.journey.feature.ledger

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.hilt.lifecycle.viewmodel.compose.hiltViewModel
import androidx.lifecycle.ViewModel
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.viewModelScope
import androidx.navigation3.runtime.NavKey
import com.seonology.journey.core.database.FxRateDao
import com.seonology.journey.core.database.OutboxDao
import com.seonology.journey.core.database.ReceiptDao
import com.seonology.journey.core.database.TransactionDao
import com.seonology.journey.core.database.TransactionRow
import com.seonology.journey.core.designsystem.AmountText
import com.seonology.journey.core.designsystem.EmptyState
import com.seonology.journey.core.designsystem.JourneyCard
import com.seonology.journey.core.designsystem.JourneyIcon
import com.seonology.journey.core.designsystem.JourneyIconButton
import com.seonology.journey.core.designsystem.JourneyIcons
import com.seonology.journey.core.designsystem.JourneyShape
import com.seonology.journey.core.designsystem.JourneySnackbarHost
import com.seonology.journey.core.designsystem.JourneySpace
import com.seonology.journey.core.designsystem.JourneyTheme
import com.seonology.journey.core.designsystem.JourneyType
import com.seonology.journey.core.designsystem.ListRow
import com.seonology.journey.core.designsystem.LocalAmountsHidden
import com.seonology.journey.core.designsystem.LocalFloatingSpace
import com.seonology.journey.core.designsystem.OfflineBanner
import com.seonology.journey.core.designsystem.SectionHeader
import com.seonology.journey.core.model.Money
import com.seonology.journey.core.sync.Entities
import dagger.hilt.android.lifecycle.HiltViewModel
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
import java.time.LocalDate
import java.time.YearMonth
import javax.inject.Inject

data class LedgerHomeState(
    val book: LedgerBook = LedgerBook(),
    val today: LocalDate = LocalDate.now(),
    val month: YearMonth = YearMonth.from(today),
    val figures: MonthFigures = MonthFigures(),
    val recent: List<TransactionRow> = emptyList(),
    val reviews: Int = 0,
    val problems: List<LedgerProblem> = emptyList(),
    val online: Boolean = true,
    val waiting: Int = 0,
) {
    val period: LedgerPeriod get() = LedgerPeriods.month(month, book.startDay)
    val budget: BudgetStatus? get() = BudgetModel.status(figures.budgets, figures.spending, figures.snapshot?.summary, figures.pace, period, today)
}

/** 이번 달에 쓴 돈과 최근 거래. 모두 Room에서 읽으므로 인터넷이 없어도 같은 화면이 나온다. */
@OptIn(ExperimentalCoroutinesApi::class)
@HiltViewModel
class LedgerHomeViewModel @Inject constructor(
    private val data: LedgerData,
    transactions: TransactionDao,
    receipts: ReceiptDao,
    rates: FxRateDao,
    outbox: OutboxDao,
    private val problems: LedgerProblems,
    val trash: LedgerTrash,
    connection: LedgerConnection,
) : ViewModel() {
    private val days = combine(data.book, today()) { book, today -> book to today }

    private val month = days.flatMapLatest { (book, today) ->
        val month = LedgerPeriods.monthOf(today, book.startDay)
        combine(
            data.month(month, book, today),
            // 다음 주에 예약한 지출은 최근 거래에 넣지 않는다.
            transactions.observe("${today.minusMonths(RECENT_MONTHS)}", "$today"),
            trash.hidden,
        ) { figures, rows, hidden -> LedgerHomeState(book, today, month, figures, rows.filter { it.id !in hidden }.take(RECENT_COUNT)) }
    }

    private val reviews = combine(transactions.observeNeedsReview(), receipts.observeNeedsReview()) { rows, scans -> rows.size + scans.size }

    val state: StateFlow<LedgerHomeState?> = combine(month, reviews, problems.all, connection.online, outbox.observeWaiting()) { home, reviews, problems, online, waiting ->
        home.copy(reviews = reviews, problems = problems, online = online, waiting = waiting)
    }.stateIn(viewModelScope, SharingStarted.WhileSubscribed(5_000), null)

    init {
        // 연결되어 있으면 화면을 열 때와 전송이 끝날 때마다 서버의 요약을 새로 받는다.
        viewModelScope.launch {
            combine(
                days.map { (book, today) -> LedgerPeriods.monthOf(today, book.startDay) to book.startDay }.distinctUntilChanged(),
                connection.online, outbox.observeWaiting().map { it == 0 }.distinctUntilChanged(),
            ) { month, online, sent -> month.takeIf { online && sent } }.distinctUntilChanged().collectLatest { month ->
                if (month != null) data.refreshMonth(month.first, month.second)
            }
        }
        viewModelScope.launch {
            combine(today(), connection.online) { today, online -> today.takeIf { online } }.distinctUntilChanged().collectLatest { today ->
                if (today != null && rates.observeLatestDate().first() != "$today") data.refreshRates(today)
            }
        }
    }

    fun choose(problem: LedgerProblem, keepMine: Boolean) = act { problems.choose(problem, keepMine) }
    fun discard(problem: LedgerProblem) = act { problems.discard(problem) }
    fun resend(problem: LedgerProblem) = act { problems.resend(problem) }

    private fun act(block: suspend () -> Unit) {
        viewModelScope.launch { block() }
    }

    private companion object {
        const val RECENT_MONTHS = 2L
        const val RECENT_COUNT = 6
    }
}

/** 첫 화면과 거래 목록. 두 화면은 같은 주소([LedgerKey])를 써서 가계부 잠금이 함께 적용된다. */
@Composable
internal fun LedgerHomeRoute(
    nav: LedgerNavigation,
    onOpenList: (search: Boolean) -> Unit,
    viewModel: LedgerHomeViewModel = hiltViewModel(),
) {
    val state by viewModel.state.collectAsStateWithLifecycle()
    val removed by viewModel.trash.current.collectAsStateWithLifecycle()
    LedgerHomeScreen(
        state ?: return, onNavigate = nav.navigate, onOpenList = onOpenList, onReview = nav.openReview, onHideAmounts = nav.onHideAmountsChange,
        problemActions = LedgerProblemActions(viewModel::choose, viewModel::discard, viewModel::resend),
        removed = removed, onUndo = viewModel.trash::undo,
    )
}

@Composable
internal fun LedgerHomeScreen(
    state: LedgerHomeState,
    modifier: Modifier = Modifier,
    onNavigate: (NavKey) -> Unit = {},
    onOpenList: (search: Boolean) -> Unit = {},
    onReview: () -> Unit = {},
    onHideAmounts: (Boolean) -> Unit = {},
    problemActions: LedgerProblemActions = LedgerProblemActions(),
    removed: RemovedTransactions? = null,
    onUndo: (Long) -> Unit = {},
) {
    val c = JourneyTheme.colors
    val snackbar = remember { SnackbarHostState() }
    RemovedEffect(removed, snackbar, onUndo)
    Box(modifier.fillMaxSize().background(c.bg)) {
        if (isWide()) {
            Row(Modifier.fillMaxSize().padding(JourneySpace.page), Arrangement.spacedBy(JourneySpace.section)) {
                Column(
                    Modifier.weight(1f).verticalScroll(rememberScrollState()).padding(bottom = LocalFloatingSpace.current),
                    Arrangement.spacedBy(JourneySpace.section),
                ) {
                    Hero(state, onNavigate, onOpenList, onHideAmounts, Modifier.clip(JourneyShape.card))
                    MoreSection(onNavigate)
                }
                Column(
                    Modifier.weight(1f).verticalScroll(rememberScrollState()).padding(bottom = LocalFloatingSpace.current),
                    Arrangement.spacedBy(JourneySpace.section),
                ) {
                    Alerts(state, onNavigate, onReview, problemActions)
                    RecentSection(state, onNavigate, onOpenList)
                }
            }
        } else {
            Column(Modifier.fillMaxSize().verticalScroll(rememberScrollState()).background(c.brand)) {
                Hero(state, onNavigate, onOpenList, onHideAmounts)
                Column(
                    Modifier.fillMaxWidth().background(c.bg, JourneyShape.sheet).padding(JourneySpace.page).padding(bottom = LocalFloatingSpace.current),
                    Arrangement.spacedBy(JourneySpace.section),
                ) {
                    Alerts(state, onNavigate, onReview, problemActions)
                    RecentSection(state, onNavigate, onOpenList)
                    MoreSection(onNavigate)
                }
            }
        }
        JourneySnackbarHost(snackbar, Modifier.align(Alignment.BottomCenter).padding(bottom = LocalFloatingSpace.current))
    }
}

/** 파란 머리 영역. 글자와 아이콘은 모두 [com.seonology.journey.core.designsystem.JourneyColors.brandOn]이다. */
@Composable
private fun Hero(state: LedgerHomeState, onNavigate: (NavKey) -> Unit, onOpenList: (Boolean) -> Unit, onHideAmounts: (Boolean) -> Unit, modifier: Modifier = Modifier) {
    val c = JourneyTheme.colors
    val hidden = LocalAmountsHidden.current
    Column(
        modifier.fillMaxWidth().background(c.brand).padding(JourneySpace.page).padding(bottom = 8.dp).testTag("ledger-hero"),
        Arrangement.spacedBy(16.dp), Alignment.CenterHorizontally,
    ) {
        Row(Modifier.fillMaxWidth(), Arrangement.spacedBy(8.dp), Alignment.CenterVertically) {
            Row(
                Modifier.weight(1f).clip(JourneyShape.pill).background(c.brandOn).clickable(role = Role.Button) { onOpenList(true) }
                    .heightIn(min = JourneySpace.touch).padding(horizontal = 16.dp, vertical = 8.dp).testTag("ledger-search"),
                Arrangement.spacedBy(8.dp), Alignment.CenterVertically,
            ) {
                JourneyIcon(JourneyIcons.Search, contentDescription = null, size = 20.dp, tint = c.brandText)
                Text(stringResource(R.string.ledger_search), color = c.brandText, style = JourneyType.sub)
            }
            JourneyIconButton(JourneyIcons.Ledger, stringResource(R.string.ledger_accounts), { onNavigate(AccountsKey) }, tint = c.brandOn)
        }
        Column(
            Modifier.clip(JourneyShape.button).clickable(
                onClickLabel = stringResource(if (hidden) R.string.ledger_show_amounts else R.string.ledger_hide_amounts), role = Role.Button,
            ) { onHideAmounts(!hidden) }.padding(horizontal = 16.dp, vertical = 8.dp).testTag("ledger-spent"),
            horizontalAlignment = Alignment.CenterHorizontally,
        ) {
            Text(stringResource(R.string.ledger_spent_in, state.month.monthValue), Modifier.semantics { heading() }, color = c.brandOn, style = JourneyType.body)
            AmountText(Money(state.figures.spent, Money.JPY), style = JourneyType.display, color = c.brandOn)
        }
        BudgetPill(state, onNavigate)
        val shortcuts = listOf(
            Triple(R.string.ledger_receipt, JourneyIcons.Camera, ReceiptCaptureKey()),
            Triple(R.string.ledger_entry_title, JourneyIcons.Edit, ExpenseEntryKey()),
            Triple(R.string.ledger_budget_title, JourneyIcons.Household, BudgetsKey),
            Triple(R.string.ledger_settlement_title, JourneyIcons.Users, SettlementKey),
        )
        if (isLargeText()) {
            Column(Modifier.fillMaxWidth(), Arrangement.spacedBy(8.dp)) {
                shortcuts.chunked(2).forEach { pair ->
                    Row { pair.forEach { (label, icon, key) -> Shortcut(label, icon, Modifier.weight(1f)) { onNavigate(key) } } }
                }
            }
        } else {
            Row(Modifier.fillMaxWidth()) { shortcuts.forEach { (label, icon, key) -> Shortcut(label, icon, Modifier.weight(1f)) { onNavigate(key) } } }
        }
    }
}

@Composable
private fun BudgetPill(state: LedgerHomeState, onNavigate: (NavKey) -> Unit) {
    val c = JourneyTheme.colors
    val budget = remember(state) { state.budget }
    val text = when {
        budget == null -> stringResource(R.string.ledger_budget_none)
        budget.result.remaining < 0 -> stringResource(R.string.ledger_budget_used_over, budget.percent, yenText(-budget.result.remaining))
        else -> stringResource(R.string.ledger_budget_used_left, budget.percent, yenText(budget.result.remaining))
    }
    Box(
        Modifier.clip(JourneyShape.button).clickable(role = Role.Button) { onNavigate(BudgetsKey) }.heightIn(min = JourneySpace.touch).testTag("ledger-budget"),
        contentAlignment = Alignment.Center,
    ) {
        Text(
            text, Modifier.background(c.brandOn, JourneyShape.button).padding(horizontal = 16.dp, vertical = 6.dp),
            color = c.brandText, style = JourneyType.sub, textAlign = TextAlign.Center,
        )
    }
}

@Composable
private fun Shortcut(label: Int, icon: Int, modifier: Modifier, onClick: () -> Unit) {
    val c = JourneyTheme.colors
    Column(
        modifier.clip(JourneyShape.button).clickable(role = Role.Button, onClick = onClick).padding(vertical = 8.dp, horizontal = 4.dp),
        Arrangement.spacedBy(8.dp), Alignment.CenterHorizontally,
    ) {
        Box(Modifier.size(56.dp).background(c.brandOn, JourneyShape.pill), contentAlignment = Alignment.Center) {
            JourneyIcon(icon, contentDescription = null, tint = c.brandText)
        }
        Text(stringResource(label), color = c.brandOn, style = JourneyType.sub, textAlign = TextAlign.Center)
    }
}

@Composable
private fun Alerts(state: LedgerHomeState, onNavigate: (NavKey) -> Unit, onReview: () -> Unit, actions: LedgerProblemActions) {
    if (!state.online) OfflineBanner(waiting = state.waiting)
    val (transactions, settings) = state.problems.partition { it.entity == Entities.TRANSACTION }
    if (state.reviews > 0 || transactions.isNotEmpty()) {
        JourneyCard(Modifier.fillMaxWidth(), padded = false) {
            transactions.distinctBy { it.id }.forEach { problem ->
                ListRow(
                    stringResource(if (problem.conflict) R.string.ledger_problem_conflict else R.string.ledger_problem_rejected),
                    Modifier.testTag("problem-${problem.id}"), icon = JourneyIcons.Warning, onClick = { onNavigate(TransactionKey(problem.id)) },
                )
            }
            if (state.reviews > 0) {
                ListRow(
                    stringResource(R.string.ledger_review), Modifier.testTag("ledger-review"), icon = JourneyIcons.Checklist,
                    trailing = { FactText(stringResource(R.string.ledger_count, state.reviews)) }, onClick = onReview,
                )
            }
        }
    }
    settings.forEach { ProblemCard(it, state.book, actions) }
}

@Composable
private fun RecentSection(state: LedgerHomeState, onNavigate: (NavKey) -> Unit, onOpenList: (Boolean) -> Unit) {
    Column {
        SectionHeader(stringResource(R.string.ledger_recent), actionLabel = stringResource(R.string.ledger_see_all), onAction = { onOpenList(false) })
        if (state.recent.isEmpty()) {
            EmptyState(
                stringResource(R.string.ledger_empty_first), icon = JourneyIcons.Receipt,
                actionLabel = stringResource(R.string.ledger_empty_first_action), onAction = { onNavigate(ReceiptCaptureKey()) },
            )
        } else {
            JourneyCard(Modifier.fillMaxWidth(), padded = false) {
                state.recent.forEach { row ->
                    TransactionListRow(row, state.book, Modifier.testTag("transaction-${row.id}"), showDate = true) { onNavigate(TransactionKey(row.id)) }
                }
            }
        }
        Column(Modifier.padding(top = 12.dp)) {
            val hidden = state.figures.snapshot?.summary?.hiddenCount ?: 0
            if (hidden > 0) {
                Text(
                    stringResource(R.string.ledger_hidden_count, hidden), Modifier.testTag("hidden-count"),
                    color = JourneyTheme.colors.textSub, style = JourneyType.sub,
                )
            }
            AsOf(state.figures.snapshot?.fetchedAt)
        }
    }
}

/** 가계부의 나머지 화면 */
@Composable
private fun MoreSection(onNavigate: (NavKey) -> Unit) {
    Column {
        SectionHeader(stringResource(R.string.ledger_manage))
        JourneyCard(Modifier.fillMaxWidth(), padded = false) {
            listOf(
                Triple(R.string.ledger_accounts, JourneyIcons.Ledger, AccountsKey),
                Triple(R.string.ledger_rules, JourneyIcons.Filter, RulesKey),
                Triple(R.string.ledger_prices, JourneyIcons.Receipt, PriceHistoryKey),
                Triple(R.string.ledger_household, JourneyIcons.Users, HouseholdSettingsKey),
            ).forEach { (label, icon, key) ->
                ListRow(
                    stringResource(label), icon = icon, onClick = { onNavigate(key) },
                    trailing = { JourneyIcon(JourneyIcons.ChevronRight, contentDescription = null, size = 20.dp, tint = JourneyTheme.colors.iconSoft) },
                )
            }
        }
    }
}
