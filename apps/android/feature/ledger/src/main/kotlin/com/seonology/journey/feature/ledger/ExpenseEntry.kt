package com.seonology.journey.feature.ledger

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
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
import androidx.compose.ui.unit.dp
import androidx.hilt.lifecycle.viewmodel.compose.hiltViewModel
import androidx.lifecycle.SavedStateHandle
import androidx.lifecycle.ViewModel
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.viewModelScope
import com.seonology.journey.core.database.AccountRow
import com.seonology.journey.core.database.CategoryRuleDao
import com.seonology.journey.core.database.CategoryRuleRow
import com.seonology.journey.core.database.MerchantDao
import com.seonology.journey.core.database.MerchantRow
import com.seonology.journey.core.database.TransactionDao
import com.seonology.journey.core.database.TripRow
import com.seonology.journey.core.designsystem.AmountText
import com.seonology.journey.core.designsystem.JourneyChip
import com.seonology.journey.core.designsystem.JourneyIcons
import com.seonology.journey.core.designsystem.JourneySpace
import com.seonology.journey.core.designsystem.JourneyTheme
import com.seonology.journey.core.designsystem.JourneyType
import com.seonology.journey.core.designsystem.ListRow
import com.seonology.journey.core.designsystem.LocalFloatingSpace
import com.seonology.journey.core.model.LedgerCalc
import com.seonology.journey.core.model.Money
import com.seonology.journey.core.network.ApiJson
import com.seonology.journey.core.sync.JpyConverter
import dagger.assisted.Assisted
import dagger.assisted.AssistedFactory
import dagger.assisted.AssistedInject
import dagger.hilt.android.lifecycle.HiltViewModel
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.flow.mapLatest
import kotlinx.coroutines.flow.stateIn
import kotlinx.coroutines.launch
import kotlinx.serialization.Serializable
import java.time.Instant
import java.time.LocalDate
import java.time.LocalTime
import java.time.ZoneId

/** 사용자가 직접 고른 값. null이면 기본값을 쓴다. */
@Serializable
data class EntryForm(
    val amount: String = "",
    val currency: String? = null,
    /** 환율이 없는 통화의 엔 금액 */
    val yen: String = "",
    val merchant: String = "",
    val merchantId: String? = null,
    val categoryId: String? = null,
    val accountId: String? = null,
    val tripChosen: Boolean = false,
    val tripId: String? = null,
    val shared: Boolean = true,
    val private: Boolean? = null,
    val date: String? = null,
    val time: String? = null,
    val note: String = "",
)

data class ExpenseEntryState(
    val book: LedgerBook = LedgerBook(),
    val form: EntryForm = EntryForm(),
    /** 여행에서 열었으면 그 여행 */
    val openedTripId: String? = null,
    val openedAt: Instant = Instant.now(),
    val deviceZone: String = ZoneId.systemDefault().id,
    val past: List<PastSpending> = emptyList(),
    val rules: List<CategoryRuleRow> = emptyList(),
    /** 입력한 이름이 들어 있는 가게 */
    val found: List<MerchantRow> = emptyList(),
    /** 받아 둔 환율로 구한 엔 금액. 환율이 없으면 null이다. */
    val estimate: Long? = null,
) {
    private val current: TripRow? get() = EntryDefaults.tripAt(openedAt, book.trips)
    private val suggestedTrip: TripRow? get() = book.trip(openedTripId) ?: current
    private val chosenTrip: TripRow? get() = if (form.tripChosen) book.trip(form.tripId) else suggestedTrip

    /** 여행 중이면 여행지, 아니면 휴대폰의 시간대. 출발 전에 낸 숙소비는 휴대폰의 시간대로 적는다. */
    val zone: String get() = chosenTrip?.takeIf { EntryDefaults.tripAt(openedAt, listOf(it)) != null }?.timezone ?: deviceZone
    val date: LocalDate get() = form.date?.let(LocalDate::parse) ?: openedAt.atZone(ZoneId.of(zone)).toLocalDate()
    val time: LocalTime get() = form.time?.let(LocalTime::parse) ?: openedAt.atZone(ZoneId.of(zone)).toLocalTime().withSecond(0).withNano(0)
    val currency: String get() = form.currency ?: EntryDefaults.currency(chosenTrip, past, deviceZone, book.household?.baseCurrency)

    val merchants: List<Pair<String?, String>>
        get() = if (form.merchant.isBlank()) EntryDefaults.merchants(past) else found.filter { it.name != form.merchant }.map { it.id to it.name }
    private val merchant: MerchantRow? get() = found.find { it.id == form.merchantId || it.name == form.merchant.trim() }
    val categoryId: String? get() = form.categoryId ?: EntryDefaults.category(form.merchant, merchant, rules, past, book)

    val accounts: List<AccountRow> get() = EntryDefaults.accounts(currency, book)
    val accountId: String?
        get() = accounts.find { it.id == form.accountId }?.id ?: EntryDefaults.account(form.merchant, currency, past, accounts)

    /** 여행 중에 낸 월세와 통신비는 여행에 넣지 않는다. */
    val trip: TripRow? get() = chosenTrip?.takeIf { form.tripChosen || openedTripId != null || book.category(categoryId)?.costType != "fixed" }

    /** 상대에게 거래를 보여 주지 않는 계정(나만 보기, 잔액만 공개)으로 내면 거래도 나만 본다. 서버의 기본값과 같다. */
    val private: Boolean get() = form.private ?: (book.account(accountId)?.let { it.visibility != "shared" } == true)
    val money: Money? get() = MoneyPad.value(form.amount, currency)?.takeIf { it > 0 }?.let { Money(it, currency) }
    val needsYen: Boolean get() = Currencies.needsYen(currency)
    private val yen: Long? get() = if (needsYen) MoneyPad.value(form.yen, Money.JPY)?.takeIf { it > 0 } else null

    /** 저장할 수 없는 까닭. 먼저 고쳐야 하는 것 하나만 알린다. */
    val problem: Int?
        get() = when {
            money == null -> R.string.ledger_problem_amount
            needsYen && accounts.isEmpty() -> R.string.ledger_problem_yen_account
            accountId == null -> R.string.ledger_problem_account
            needsYen && yen == null -> R.string.ledger_problem_yen
            categoryId == null -> R.string.ledger_problem_category
            else -> null
        }

    fun expense(): NewExpense? {
        if (problem != null) return null
        return NewExpense(
            money = money ?: return null, accountId = accountId ?: return null, categoryId = categoryId ?: return null,
            date = date, time = time, zone = zone, merchantId = form.merchantId, merchant = form.merchant, tripId = trip?.id,
            shared = form.shared, private = private, note = form.note, yen = yen,
        )
    }
}

/** 지출 입력. 기본값과 환산액을 모두 휴대폰에서 구하고 저장도 휴대폰에 먼저 하므로 인터넷이 없어도 끝까지 된다. */
@OptIn(ExperimentalCoroutinesApi::class)
@HiltViewModel(assistedFactory = ExpenseEntryViewModel.Factory::class)
class ExpenseEntryViewModel @AssistedInject constructor(
    @Assisted private val tripId: String?,
    private val handle: SavedStateHandle,
    private val data: LedgerData,
    transactions: TransactionDao,
    rules: CategoryRuleDao,
    private val merchants: MerchantDao,
    private val converter: JpyConverter,
) : ViewModel() {
    @AssistedFactory
    interface Factory {
        fun create(tripId: String?): ExpenseEntryViewModel
    }

    private val openedAt = Instant.now()
    private val stored = handle.getStateFlow<String?>(FORM, null)
    private val _saved = MutableStateFlow(false)
    val saved: StateFlow<Boolean> = _saved.asStateFlow()
    private var saving = false

    private val past = LocalDate.now().let { transactions.observe("${it.minusMonths(PAST_MONTHS)}", "$it") }.map { PastSpending.of(it) }
    private val form = stored.map { form(it) }
    private val found = form.map { it.merchant }.distinctUntilChanged().mapLatest { name ->
        val wanted = LedgerCalc.normalizeMerchant(name)
        if (wanted.isEmpty()) emptyList() else merchants.search(wanted, FOUND_LIMIT)
    }

    val state: StateFlow<ExpenseEntryState?> = combine(data.book, form, past, rules.observeAll(), found) { book, form, past, rules, found ->
        ExpenseEntryState(book, form, tripId, openedAt, past = past, rules = rules, found = found)
    }.mapLatest { state -> state.copy(estimate = estimate(state)) }.stateIn(viewModelScope, SharingStarted.WhileSubscribed(5_000), null)

    /** 계정과 통화가 같으면 카드의 해외 수수료가 붙지 않는다. */
    private suspend fun estimate(state: ExpenseEntryState): Long? {
        val money = state.money?.takeIf { it.currency != Money.JPY && !state.needsYen } ?: return null
        val account = state.book.account(state.accountId)
        return converter.toJpy(money, "${state.date}", if (account != null && account.currency != money.currency) account.fxFeeBps else 0)
    }

    /** 화면이 다시 그려지기 전에 연달아 눌러도 마지막 값에 이어서 바꾼다. */
    fun change(edit: (EntryForm) -> EntryForm) {
        handle[FORM] = ApiJson.encodeToString(edit(form(stored.value)))
    }

    fun save() {
        val state = state.value ?: return
        val expense = state.expense() ?: return
        if (saving) return
        saving = true
        viewModelScope.launch {
            data.save(expense.change(state.book.shareBps))
            _saved.value = true
        }
    }

    private fun form(stored: String?): EntryForm = stored?.let { decode<EntryForm>(it) } ?: EntryForm()

    private companion object {
        const val FORM = "form"
        const val PAST_MONTHS = 6L
        const val FOUND_LIMIT = 5
    }
}

@Composable
internal fun ExpenseEntryRoute(
    tripId: String?,
    onBack: () -> Unit,
    viewModel: ExpenseEntryViewModel = hiltViewModel<ExpenseEntryViewModel, ExpenseEntryViewModel.Factory>(creationCallback = { it.create(tripId) }),
) {
    val state by viewModel.state.collectAsStateWithLifecycle()
    val saved by viewModel.saved.collectAsStateWithLifecycle()
    LaunchedEffect(saved) { if (saved) onBack() }
    ExpenseEntryScreen(state ?: return, onBack = onBack, onChange = viewModel::change, onSave = viewModel::save, enabled = !saved)
}

@Composable
internal fun ExpenseEntryScreen(
    state: ExpenseEntryState,
    modifier: Modifier = Modifier,
    onBack: () -> Unit = {},
    onChange: ((EntryForm) -> EntryForm) -> Unit = {},
    onSave: () -> Unit = {},
    enabled: Boolean = true,
) {
    ScreenFrame(stringResource(R.string.ledger_entry_title), remember { SnackbarHostState() }, modifier, onBack = onBack) {
        if (isWide()) {
            Row(Modifier.weight(1f).padding(horizontal = JourneySpace.page), Arrangement.spacedBy(JourneySpace.section)) {
                Column(Modifier.weight(1f).verticalScroll(rememberScrollState())) { AmountPart(state, onChange) }
                Column(Modifier.weight(1f).verticalScroll(rememberScrollState())) { DetailPart(state, onChange) }
            }
        } else {
            Column(
                Modifier.weight(1f).verticalScroll(rememberScrollState()).padding(horizontal = JourneySpace.page),
                Arrangement.spacedBy(JourneySpace.section),
            ) {
                AmountPart(state, onChange)
                DetailPart(state, onChange)
            }
        }
        Column(
            Modifier.fillMaxWidth().padding(horizontal = JourneySpace.page, vertical = 8.dp).padding(bottom = LocalFloatingSpace.current),
            Arrangement.spacedBy(4.dp),
        ) {
            val problem = state.problem.takeIf { state.form.amount.isNotEmpty() }
            if (problem != null) Text(stringResource(problem), Modifier.testTag("entry-problem"), color = JourneyTheme.colors.textSub, style = JourneyType.sub)
            SaveButton(onSave, enabled = enabled && state.problem == null)
        }
    }
}

@Composable
private fun AmountPart(state: ExpenseEntryState, onChange: ((EntryForm) -> EntryForm) -> Unit) {
    val c = JourneyTheme.colors
    MoneyInput(
        state.form.amount, state.currency, { typed -> onChange { it.copy(amount = typed) } },
        { code -> onChange { it.copy(currency = code, amount = MoneyPad.fit(it.amount, code)) } },
    ) {
        when {
            state.currency == Money.JPY || state.money == null || state.needsYen -> Unit
            state.estimate != null ->
                AmountText(Money(state.estimate, Money.JPY), Modifier.testTag("estimate"), style = JourneyType.body, color = c.textSub, approximate = true, hidden = false)
            else -> Text(stringResource(R.string.ledger_no_rate), Modifier.testTag("no-rate"), color = c.textSub, style = JourneyType.sub)
        }
    }
    if (state.needsYen) {
        Text(stringResource(R.string.ledger_yen_hint, state.currency), Modifier.padding(top = 12.dp), color = c.textSub, style = JourneyType.sub)
        MoneyField(stringResource(R.string.ledger_yen), state.form.yen, Money.JPY, { typed -> onChange { it.copy(yen = typed) } }, Modifier.testTag("yen"))
    }
}

private enum class EntrySheet { CATEGORY, ACCOUNT, TRIP }

@Composable
private fun DetailPart(state: ExpenseEntryState, onChange: ((EntryForm) -> EntryForm) -> Unit) {
    val form = state.form
    val book = state.book
    var sheet by rememberSaveable { mutableStateOf<EntrySheet?>(null) }
    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
        var merchant by rememberSaveable { mutableStateOf(form.merchant) }
        LedgerField(
            stringResource(R.string.ledger_merchant), merchant,
            {
                merchant = it
                onChange { old -> old.copy(merchant = it, merchantId = null) }
            },
            Modifier.testTag("merchant"),
        )
        if (state.merchants.isNotEmpty()) {
            ChipRow {
                state.merchants.forEach { (id, name) ->
                    JourneyChip(
                        name, id != null && id == form.merchantId,
                        {
                            merchant = name
                            onChange { it.copy(merchant = name, merchantId = id) }
                        },
                        Modifier.testTag("merchant-$name"),
                    )
                }
            }
        }
        ListRow(
            stringResource(R.string.ledger_category), Modifier.testTag("entry-category"), subtitle = book.categoryName(state.categoryId),
            icon = book.categoryIcon(state.categoryId), onClick = { sheet = EntrySheet.CATEGORY },
        )
        ListRow(
            stringResource(R.string.ledger_account), Modifier.testTag("entry-account"),
            subtitle = if (state.accountId == null) stringResource(R.string.ledger_choose) else book.accountName(state.accountId),
            icon = accountIcon(book.account(state.accountId)?.kind), onClick = { sheet = EntrySheet.ACCOUNT },
        )
        ListRow(
            stringResource(R.string.ledger_trip), Modifier.testTag("entry-trip"), subtitle = state.trip?.title ?: stringResource(R.string.ledger_no_trip),
            icon = JourneyIcons.Trips, onClick = { sheet = EntrySheet.TRIP },
        )
        Text(stringResource(R.string.ledger_share), color = JourneyTheme.colors.textSub, style = JourneyType.sub)
        Choices(
            listOf(true to stringResource(R.string.ledger_scope_ours), false to stringResource(R.string.ledger_scope_me)),
            form.shared && !state.private, { shared -> onChange { it.copy(shared = shared) } }, enabled = !state.private,
        )
        SwitchRow(
            stringResource(R.string.ledger_private), state.private, { on -> onChange { it.copy(private = on) } }, Modifier.testTag("private"),
            hint = stringResource(R.string.ledger_private_hint),
        )
        DateRow(stringResource(R.string.ledger_date), state.date, { date -> onChange { it.copy(date = "$date") } }, Modifier.testTag("entry-date"))
        TimeRow(stringResource(R.string.ledger_time), state.time, { time -> onChange { it.copy(time = "$time") } }, Modifier.testTag("entry-time"))
        var note by rememberSaveable { mutableStateOf(form.note) }
        LedgerField(
            stringResource(R.string.ledger_note), note,
            {
                note = it
                onChange { old -> old.copy(note = it) }
            },
            Modifier.testTag("note"), lines = 2,
        )
    }
    val close = { sheet = null }
    when (sheet) {
        EntrySheet.CATEGORY -> CategorySheet(
            book, SPENDING_FLOWS, state.categoryId,
            { id ->
                onChange { it.copy(categoryId = id) }
                close()
            },
            close,
        )
        EntrySheet.ACCOUNT -> AccountSheet(
            state.accounts, state.accountId,
            { id ->
                onChange { it.copy(accountId = id) }
                close()
            },
            close,
        )
        EntrySheet.TRIP -> TripSheet(
            book, state.trip?.id,
            { id ->
                onChange { it.copy(tripChosen = true, tripId = id) }
                close()
            },
            close, none = stringResource(R.string.ledger_no_trip),
        )
        null -> Unit
    }
}

@Composable
internal fun AccountSheet(accounts: List<AccountRow>, selected: String?, onChoose: (String?) -> Unit, onDismiss: () -> Unit, none: String? = null) {
    val choices = listOfNotNull(none?.let { Choice(null, it) }) +
        accounts.map { Choice(it.id, it.name, accountIcon(it.kind), "${stringResource(accountKindName(it.kind))} · ${it.currency}") }
    ChoiceSheet(stringResource(R.string.ledger_account), choices, selected, onChoose, onDismiss)
}

internal fun accountKindName(kind: String): Int = when (kind) {
    "cash" -> R.string.ledger_kind_cash
    "credit_card" -> R.string.ledger_kind_credit_card
    "debit_card" -> R.string.ledger_kind_debit_card
    "transit_card" -> R.string.ledger_kind_transit_card
    "e_money" -> R.string.ledger_kind_e_money
    "points" -> R.string.ledger_kind_points
    "investment" -> R.string.ledger_kind_investment
    "loan" -> R.string.ledger_kind_loan
    "receivable" -> R.string.ledger_kind_receivable
    else -> R.string.ledger_kind_bank
}
