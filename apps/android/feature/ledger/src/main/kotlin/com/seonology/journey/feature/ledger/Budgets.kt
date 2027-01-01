package com.seonology.journey.feature.ledger

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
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
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.unit.dp
import androidx.hilt.lifecycle.viewmodel.compose.hiltViewModel
import androidx.lifecycle.SavedStateHandle
import androidx.lifecycle.ViewModel
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.viewModelScope
import com.seonology.journey.api.model.BudgetInput
import com.seonology.journey.api.model.BudgetRollover
import com.seonology.journey.core.database.BudgetRow
import com.seonology.journey.core.designsystem.ConfirmDialog
import com.seonology.journey.core.designsystem.EmptyState
import com.seonology.journey.core.designsystem.JourneyButton
import com.seonology.journey.core.designsystem.JourneyButtonStyle
import com.seonology.journey.core.designsystem.JourneyIcons
import com.seonology.journey.core.designsystem.JourneySpace
import com.seonology.journey.core.designsystem.JourneyTheme
import com.seonology.journey.core.designsystem.JourneyType
import com.seonology.journey.core.designsystem.ListRow
import com.seonology.journey.core.designsystem.LocalFloatingSpace
import com.seonology.journey.core.designsystem.OfflineBanner
import com.seonology.journey.core.designsystem.ProgressBar
import com.seonology.journey.core.designsystem.ProgressTone
import com.seonology.journey.core.designsystem.SectionHeader
import com.seonology.journey.core.model.Money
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
import kotlinx.coroutines.launch
import java.time.LocalDate
import java.time.YearMonth
import javax.inject.Inject
import com.seonology.journey.api.model.Money as ApiMoney
import com.seonology.journey.core.designsystem.R as Design

data class BudgetsState(
    val book: LedgerBook = LedgerBook(),
    val today: LocalDate = LocalDate.now(),
    val month: YearMonth = YearMonth.from(today),
    val figures: MonthFigures = MonthFigures(),
    val online: Boolean = true,
    val busy: Boolean = false,
    val notice: Notice? = null,
) {
    val period: LedgerPeriod get() = LedgerPeriods.month(month, book.startDay)
    val status: BudgetStatus? get() = BudgetModel.status(figures.budgets, figures.spending, figures.snapshot?.summary, figures.pace, period, today)
    val lines: List<BudgetLine> get() = BudgetModel.lines(figures.budgets, figures.categories, book)

    /** 예산은 그달 전체를 바꾸는 요청이라 대기열에 넣지 않는다. 인터넷이 있을 때만 고친다. */
    val canEdit: Boolean get() = online && !busy
}

/** 예산을 한 번에 채우는 방법 */
enum class BudgetFill { COPY, MEDIAN }

@OptIn(ExperimentalCoroutinesApi::class)
@HiltViewModel
class BudgetsViewModel @Inject constructor(private val handle: SavedStateHandle, private val data: LedgerData, connection: LedgerConnection) : ViewModel() {
    private val busy = MutableStateFlow(false)
    private val notice = MutableStateFlow<Notice?>(null)

    private val month = combine(data.book, today(), handle.getStateFlow<String?>(MONTH, null)) { book, today, chosen ->
        Triple(book, today, chosen?.let(YearMonth::parse) ?: LedgerPeriods.monthOf(today, book.startDay))
    }.flatMapLatest { (book, today, month) ->
        combine(data.month(month, book, today), busy) { figures, busy -> BudgetsState(book, today, month, figures, busy = busy) }
    }

    val state: StateFlow<BudgetsState?> = combine(month, connection.online, notice) { state, online, notice -> state.copy(online = online, notice = notice) }
        .stateIn(viewModelScope, SharingStarted.WhileSubscribed(5_000), null)

    init {
        viewModelScope.launch {
            combine(data.book, today(), handle.getStateFlow<String?>(MONTH, null), connection.online) { book, today, chosen, online ->
                ((chosen?.let(YearMonth::parse) ?: LedgerPeriods.monthOf(today, book.startDay)) to book.startDay).takeIf { online }
            }.distinctUntilChanged().collectLatest { month -> if (month != null) data.refreshMonth(month.first, month.second) }
        }
    }

    fun show(month: YearMonth) {
        handle[MONTH] = "$month"
    }

    fun put(budget: BudgetInput, following: Boolean) = replace(R.string.ledger_budget_saved, following) { BudgetModel.put(it, budget) }
    fun remove(budget: BudgetInput) = replace(R.string.ledger_budget_deleted) { BudgetModel.remove(it, budget) }

    fun fill(kind: BudgetFill) {
        val state = state.value ?: return
        when (kind) {
            BudgetFill.COPY -> replace(R.string.ledger_budget_copied, nothing = R.string.ledger_budget_copy_nothing) {
                data.budgetRows(state.month.minusMonths(1)).map(BudgetModel::input)
            }
            BudgetFill.MEDIAN -> replace(R.string.ledger_budget_median_filled, nothing = R.string.ledger_budget_median_nothing) {
                BudgetModel.medians(it, data.pastCategories(state.month, state.book.startDay), state.book)
            }
        }
    }

    fun shown() {
        notice.value = null
    }

    /** [nothing]은 채울 값이 없을 때의 알림이다. 이때는 지금의 예산을 그대로 둔다. */
    private fun replace(done: Int, following: Boolean = false, nothing: Int? = null, next: suspend (List<BudgetInput>) -> List<BudgetInput>) {
        val state = state.value ?: return
        if (!state.canEdit) return
        busy.value = true
        viewModelScope.launch {
            val budgets = next(data.budgetRows(state.month).map(BudgetModel::input))
            notice.value = Notice(
                when {
                    nothing != null && budgets.isEmpty() -> nothing
                    data.replaceBudgets(state.month, budgets, following).isSuccess -> done
                    else -> R.string.ledger_save_failed
                },
            )
            busy.value = false
            data.refreshMonth(state.month, state.book.startDay)
        }
    }

    private companion object {
        const val MONTH = "month"
    }
}

internal class BudgetActions(
    val onMonth: (YearMonth) -> Unit = {},
    val onSave: (BudgetInput, following: Boolean) -> Unit = { _, _ -> },
    val onRemove: (BudgetInput) -> Unit = {},
    val onFill: (BudgetFill) -> Unit = {},
    val onNoticeShown: () -> Unit = {},
)

@Composable
internal fun BudgetsRoute(onBack: () -> Unit, viewModel: BudgetsViewModel = hiltViewModel()) {
    val state by viewModel.state.collectAsStateWithLifecycle()
    BudgetsScreen(
        state ?: return, onBack = onBack,
        actions = BudgetActions(viewModel::show, viewModel::put, viewModel::remove, viewModel::fill, viewModel::shown),
    )
}

@Composable
internal fun BudgetsScreen(state: BudgetsState, modifier: Modifier = Modifier, onBack: () -> Unit = {}, actions: BudgetActions = BudgetActions()) {
    val snackbar = remember { SnackbarHostState() }
    var editing by remember { mutableStateOf<BudgetRow?>(null) }
    var adding by rememberSaveable { mutableStateOf(false) }
    var asking by rememberSaveable { mutableStateOf<BudgetFill?>(null) }
    NoticeEffect(state.notice, snackbar, actions.onNoticeShown)
    fun fill(kind: BudgetFill) {
        if (state.figures.budgets.isEmpty()) actions.onFill(kind) else asking = kind
    }
    val whole = @Composable {
        if (!state.online) OfflineBanner()
        MonthSwitcher(state.month, actions.onMonth)
        WholeSection(state) { row -> if (row == null) adding = true else editing = row }
        FillButtons(state, ::fill)
        AsOf(state.figures.snapshot?.fetchedAt)
    }
    val lines = @Composable { LineSection(state, onAdd = { adding = true }, onEdit = { editing = it }) }
    ScreenFrame(stringResource(R.string.ledger_budget_title), snackbar, modifier, onBack = onBack) {
        if (isWide()) {
            Row(Modifier.fillMaxSize().padding(horizontal = JourneySpace.page), Arrangement.spacedBy(JourneySpace.section)) {
                BudgetColumn(Modifier.weight(1f), whole)
                BudgetColumn(Modifier.weight(1f), lines)
            }
        } else {
            BudgetColumn(Modifier.fillMaxSize().padding(horizontal = JourneySpace.page)) {
                whole()
                lines()
            }
        }
    }
    val row = editing
    if (row != null || adding) {
        val close = {
            editing = null
            adding = false
        }
        BudgetSheet(
            state, row, close,
            { budget, following ->
                actions.onSave(budget, following)
                close()
            },
            { budget ->
                actions.onRemove(budget)
                close()
            },
        )
    }
    asking?.let { kind ->
        ConfirmDialog(
            stringResource(if (kind == BudgetFill.COPY) R.string.ledger_budget_copy_ask else R.string.ledger_budget_median_ask),
            stringResource(R.string.ledger_budget_overwrite),
            {
                asking = null
                actions.onFill(kind)
            },
            { asking = null },
            message = stringResource(if (kind == BudgetFill.COPY) R.string.ledger_budget_copy_body else R.string.ledger_budget_median_body),
        )
    }
}

@Composable
private fun BudgetColumn(modifier: Modifier, content: @Composable () -> Unit) = Column(
    modifier.verticalScroll(rememberScrollState()).padding(bottom = JourneySpace.page + LocalFloatingSpace.current), Arrangement.spacedBy(12.dp),
) { content() }

/** 전체 예산. 쓴 돈은 휴대폰의 합계이고 월말 예상과 하루 권장액도 휴대폰에서 계산한다. */
@Composable
private fun WholeSection(state: BudgetsState, onEdit: (BudgetRow?) -> Unit) {
    val whole = BudgetModel.whole(state.figures.budgets)
    val status = remember(state) { state.status }
    val current = state.today in state.period
    Column {
        SectionHeader(
            stringResource(R.string.ledger_budget_whole), actionLabel = if (whole != null && state.canEdit) stringResource(Design.string.action_edit) else null,
            onAction = if (whole != null && state.canEdit) ({ onEdit(whole) }) else null,
        )
        Card {
            if (status == null) {
                EmptyState(
                    stringResource(R.string.ledger_budget_none), icon = JourneyIcons.Household,
                    actionLabel = if (state.canEdit) stringResource(R.string.ledger_budget_set) else null, onAction = if (state.canEdit) ({ onEdit(null) }) else null,
                )
                Fact(stringResource(R.string.ledger_spent)) { FactAmount(state.figures.spent) }
                return@Card
            }
            val left = status.result.remaining
            UsedBar(status.percent, stringResource(R.string.ledger_budget_of, yenText(status.limit), yenText(status.spent)), left, Modifier.testTag("budget-bar"))
            val fixedLeft = BudgetModel.fixedLeft(state.figures.snapshot?.summary)
            if (fixedLeft > 0) Fact(stringResource(R.string.ledger_budget_fixed_left)) { FactAmount(fixedLeft) }
            if (current) {
                Fact(stringResource(R.string.ledger_budget_forecast), Modifier.testTag("budget-forecast")) {
                    FactAmount(status.result.forecast, over = status.result.forecast > status.limit)
                }
                Fact(stringResource(R.string.ledger_budget_over_on), Modifier.testTag("budget-over-on")) {
                    val day = status.result.overDay
                    FactText(if (day == null) stringResource(R.string.ledger_budget_not_over) else dateText(state.period.from.plusDays(day - 1L), state.today))
                }
                BudgetModel.allowance(status, state.figures.spentToday, state.period, state.today)?.let { allowance ->
                    Fact(stringResource(R.string.ledger_budget_allowance), Modifier.testTag("budget-allowance")) { FactAmount(allowance) }
                }
                Fact(stringResource(R.string.ledger_budget_today)) { FactAmount(state.figures.spentToday) }
            }
            if (whole != null && whole.carriedMinor != 0L) Fact(stringResource(R.string.ledger_budget_carried)) { FactAmount(whole.carriedMinor, whole.currency) }
        }
    }
}

/** 정수 퍼센트로 그리는 막대. 넘친 금액은 글자로도 알린다. */
@Composable
private fun UsedBar(percent: Int, label: String, left: Long, modifier: Modifier = Modifier) {
    val text = if (left < 0) stringResource(R.string.ledger_budget_over, yenText(-left)) else stringResource(R.string.ledger_budget_left, yenText(left))
    ProgressBar(
        percent.coerceAtMost(100) / 100f, label, text, modifier.fillMaxWidth(),
        tone = if (left < 0) ProgressTone.Error else ProgressTone.Brand,
    )
}

@Composable
private fun FillButtons(state: BudgetsState, onFill: (BudgetFill) -> Unit) {
    SideBySide(
        {
            JourneyButton(
                stringResource(R.string.ledger_budget_copy), { onFill(BudgetFill.COPY) }, it.testTag("budget-copy"), JourneyButtonStyle.Secondary, JourneyIcons.Copy,
                enabled = state.canEdit,
            )
        },
        {
            JourneyButton(
                stringResource(R.string.ledger_budget_median), { onFill(BudgetFill.MEDIAN) }, it.testTag("budget-median"), JourneyButtonStyle.Secondary,
                enabled = state.canEdit,
            )
        },
    )
}

@Composable
private fun LineSection(state: BudgetsState, onAdd: () -> Unit, onEdit: (BudgetRow) -> Unit) {
    val c = JourneyTheme.colors
    val lines = remember(state) { state.lines }
    Column {
        SectionHeader(
            stringResource(R.string.ledger_budget_by_category), actionLabel = if (state.canEdit) stringResource(R.string.ledger_budget_add) else null,
            onAction = if (state.canEdit) onAdd else null,
        )
        if (lines.isEmpty()) {
            EmptyState(stringResource(R.string.ledger_budget_empty), icon = JourneyIcons.Household, description = stringResource(R.string.ledger_budget_empty_body))
            return@Column
        }
        Card {
            lines.forEach { line ->
                val row = line.budget
                val base = if (row.categoryId == null) stringResource(R.string.ledger_budget_whole) else state.book.categoryName(row.categoryId)
                val name = if (row.ownerSub == null) base else stringResource(R.string.ledger_budget_mine, base)
                Column(
                    Modifier.fillMaxWidth()
                        .clickable(state.canEdit, onClickLabel = stringResource(Design.string.action_edit), role = Role.Button) { onEdit(row) }
                        .padding(vertical = 8.dp).testTag("budget-line-${row.categoryId}"),
                    Arrangement.spacedBy(4.dp),
                ) {
                    val left = line.left
                    if (left == null) {
                        // 내 개인 예산은 공동 지출의 합계와 비교할 수 없으므로 정한 금액만 보여 준다.
                        Fact(name) { FactAmount(line.limit, row.currency) }
                    } else {
                        UsedBar(BudgetModel.percent(line.spent ?: 0, line.limit), name, left)
                        Text(
                            stringResource(R.string.ledger_budget_of, yenText(line.limit), yenText(line.spent ?: 0)), color = c.textSub, style = JourneyType.sub,
                        )
                    }
                    if (row.carriedMinor != 0L) {
                        Text(
                            stringResource(R.string.ledger_budget_carried_of, moneyText(Money(row.carriedMinor, row.currency))), color = c.textSub, style = JourneyType.sub,
                        )
                    }
                }
            }
        }
    }
}

/** 예산 한 줄. [row]가 null이면 새로 넣는다. 연 뒤에 인터넷이 끊기면 저장 버튼을 끄고 까닭을 알린다. */
@Composable
private fun BudgetSheet(
    state: BudgetsState,
    row: BudgetRow?,
    onDismiss: () -> Unit,
    onSave: (BudgetInput, following: Boolean) -> Unit,
    onRemove: (BudgetInput) -> Unit,
) {
    val book = state.book
    val hasWhole = BudgetModel.whole(state.figures.budgets) != null
    val start = row?.let { MoneyPad.of(Money(it.amountMinor, it.currency)) }.orEmpty()
    var text by rememberSaveable { mutableStateOf(start) }
    var categoryId by rememberSaveable { mutableStateOf(row?.categoryId) }
    var mine by rememberSaveable { mutableStateOf(row?.ownerSub != null) }
    var rollover by rememberSaveable { mutableStateOf(row?.rollover ?: "none") }
    var following by rememberSaveable { mutableStateOf(false) }
    var choosing by rememberSaveable { mutableStateOf(false) }
    // 월 예산은 엔으로만 저장할 수 있다.
    val minor = MoneyPad.value(text, Money.JPY)?.takeIf { it > 0 }
    val owner = if (row != null) row.ownerSub else book.me.takeIf { mine }
    val input = BudgetInput(ApiMoney(minor ?: 0, Money.JPY), categoryId, owner, BudgetRollover.entries.first { it.value == rollover })
    val duplicate = row == null && state.figures.budgets.any { it.categoryId == categoryId && it.ownerSub == owner }
    val dirty = text != start || rollover != (row?.rollover ?: "none") || row == null && (categoryId != null || mine)
    val title = when {
        row == null -> stringResource(R.string.ledger_budget_add)
        row.categoryId == null -> stringResource(R.string.ledger_budget_whole)
        else -> book.categoryName(row.categoryId)
    }
    // 처음 만드는 예산은 전체 예산일 때가 많으므로 분류를 미리 묻지 않는다.
    LaunchedEffect(Unit) { if (row == null && hasWhole) choosing = true }
    EditSheet(title, dirty, minor != null && !duplicate && state.canEdit && (dirty || following), onDismiss, { onSave(input, following) }) {
        if (!state.online) Text(stringResource(R.string.ledger_budget_online_only), color = JourneyTheme.colors.text, style = JourneyType.sub)
        MoneyField(stringResource(R.string.ledger_budget_amount), text, Money.JPY, { text = it }, Modifier.testTag("budget-amount"))
        if (row == null) {
            ListRow(
                stringResource(R.string.ledger_category), Modifier.testTag("budget-category"),
                subtitle = if (categoryId == null) stringResource(R.string.ledger_budget_whole) else book.categoryName(categoryId),
                icon = book.categoryIcon(categoryId), onClick = { choosing = true },
            )
            if (duplicate) Text(stringResource(R.string.ledger_budget_duplicate), color = JourneyTheme.colors.error, style = JourneyType.sub)
            if (book.me != null) {
                Choices(listOf(false to stringResource(R.string.ledger_scope_ours), true to stringResource(R.string.ledger_scope_me)), mine, { mine = it })
            }
        }
        Text(stringResource(R.string.ledger_budget_rollover), color = JourneyTheme.colors.textSub, style = JourneyType.sub)
        Choices(
            listOf(
                "none" to stringResource(R.string.ledger_rollover_none), "surplus" to stringResource(R.string.ledger_rollover_surplus),
                "both" to stringResource(R.string.ledger_rollover_both),
            ),
            rollover, { rollover = it },
        )
        SwitchRow(stringResource(R.string.ledger_budget_following), following, { following = it }, Modifier.testTag("budget-following"))
        if (row != null) {
            JourneyButton(
                stringResource(Design.string.action_delete), { onRemove(BudgetModel.input(row)) }, Modifier.testTag("budget-delete"), JourneyButtonStyle.Danger,
                enabled = state.canEdit,
            )
        }
    }
    if (choosing) {
        CategorySheet(
            book, SPENDING_FLOWS, categoryId,
            {
                categoryId = it
                choosing = false
            },
            { choosing = false }, none = stringResource(R.string.ledger_budget_whole),
        )
    }
}
