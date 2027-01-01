package com.seonology.journey.feature.ledger

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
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
import androidx.lifecycle.ViewModel
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.viewModelScope
import com.seonology.journey.api.model.LedgerEntry
import com.seonology.journey.api.model.LedgerScope
import com.seonology.journey.api.model.Transaction
import com.seonology.journey.core.database.ReceiptDao
import com.seonology.journey.core.database.ReceiptRow
import com.seonology.journey.core.database.TransactionDao
import com.seonology.journey.core.database.TransactionRow
import com.seonology.journey.core.designsystem.AmountText
import com.seonology.journey.core.designsystem.EmptyState
import com.seonology.journey.core.designsystem.JourneyCard
import com.seonology.journey.core.designsystem.JourneyIcon
import com.seonology.journey.core.designsystem.JourneyIconButton
import com.seonology.journey.core.designsystem.JourneyIcons
import com.seonology.journey.core.designsystem.JourneySpace
import com.seonology.journey.core.designsystem.JourneyTheme
import com.seonology.journey.core.designsystem.JourneyType
import com.seonology.journey.core.designsystem.ListRow
import com.seonology.journey.core.designsystem.LocalFloatingSpace
import com.seonology.journey.core.designsystem.SectionHeader
import com.seonology.journey.core.designsystem.StatusPill
import com.seonology.journey.core.designsystem.StatusTone
import com.seonology.journey.core.model.Money
import com.seonology.journey.core.model.TimeText
import com.seonology.journey.core.network.patchBody
import com.seonology.journey.core.sync.LedgerEdits
import dagger.assisted.Assisted
import dagger.assisted.AssistedFactory
import dagger.assisted.AssistedInject
import dagger.hilt.android.lifecycle.HiltViewModel
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.flow.stateIn
import kotlinx.coroutines.launch
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import java.math.MathContext
import kotlin.math.abs
import com.seonology.journey.core.designsystem.R as Design

data class TransactionDetailState(
    val book: LedgerBook = LedgerBook(),
    /** 지웠거나 상대가 나만 보기로 바꾼 거래이면 null이다. */
    val row: TransactionRow? = null,
    val transaction: Transaction? = null,
    val receipts: List<ReceiptRow> = emptyList(),
    val problems: List<LedgerProblem> = emptyList(),
    /** 삭제를 누른 뒤 되돌릴 수 있는 5초 동안 true이다. */
    val removing: Boolean = false,
) {
    /** 공개 범위는 거래를 만든 사람만 바꾼다. 아직 보내지 않은 거래의 만든 사람은 비어 있다. */
    val mine: Boolean get() = transaction?.createdBy.let { it != null && (it.isEmpty() || it == book.me) }
}

@HiltViewModel(assistedFactory = TransactionDetailViewModel.Factory::class)
class TransactionDetailViewModel @AssistedInject constructor(
    @Assisted private val id: String,
    private val data: LedgerData,
    transactions: TransactionDao,
    receipts: ReceiptDao,
    private val problems: LedgerProblems,
    val trash: LedgerTrash,
) : ViewModel() {
    @AssistedFactory
    interface Factory {
        fun create(id: String): TransactionDetailViewModel
    }

    val state: StateFlow<TransactionDetailState?> = combine(
        data.book, transactions.observeOne(id), receipts.observeTransaction(id), problems.all.map { all -> all.filter { it.id == id } },
        trash.hidden,
    ) { book, row, receipts, problems, hidden ->
        TransactionDetailState(book, row, row?.let { decode<Transaction>(it.payload) }, receipts, problems, removing = id in hidden)
    }.stateIn(viewModelScope, SharingStarted.WhileSubscribed(5_000), null)

    /** 고친 칸만 보낸다. 상대가 다른 칸을 고쳤으면 두 변경이 모두 남는다. */
    fun save(fields: JsonObject) = act { data.save(LedgerEdits.updateTransaction(id, fields)) }
    fun remove() = trash.remove(setOf(id), state.value?.row?.merchant)
    fun choose(problem: LedgerProblem, keepMine: Boolean) = act { problems.choose(problem, keepMine) }
    fun discard(problem: LedgerProblem) = act { problems.discard(problem) }
    fun resend(problem: LedgerProblem) = act { problems.resend(problem) }

    private fun act(block: suspend () -> Unit) {
        viewModelScope.launch { block() }
    }
}

/**
 * [onBack]이 null이면 목록 옆에 둔 상세이고, 지우면 바로 닫는다. 되돌리기는 목록이 보여 준다.
 * 따로 연 상세는 여행 지출처럼 되돌리기가 없는 화면에서도 열리므로, 되돌리기를 직접 보여 주고 삭제가 끝난 뒤에 닫는다.
 */
@Composable
internal fun TransactionDetailRoute(
    id: String,
    nav: LedgerNavigation,
    onBack: (() -> Unit)?,
    onRemoved: () -> Unit,
    viewModel: TransactionDetailViewModel =
        hiltViewModel<TransactionDetailViewModel, TransactionDetailViewModel.Factory>(key = "transaction-$id", creationCallback = { it.create(id) }),
) {
    val state by viewModel.state.collectAsStateWithLifecycle()
    val removed by viewModel.trash.current.collectAsStateWithLifecycle()
    var asked by rememberSaveable(id) { mutableStateOf(false) }
    val gone = state?.let { it.row == null } == true
    LaunchedEffect(asked, gone) { if (asked && gone && onBack != null) onRemoved() }
    TransactionDetailScreen(
        state ?: return, onBack = onBack, onSave = viewModel::save,
        onRemove = {
            viewModel.remove()
            asked = true
            if (onBack == null) onRemoved()
        },
        removed = removed.takeIf { onBack != null }, onUndo = viewModel.trash::undo,
        onOpenReceipt = { nav.navigate(ReceiptKey(it)) }, onOpenTrip = nav.openTrip,
        problemActions = LedgerProblemActions(viewModel::choose, viewModel::discard, viewModel::resend),
    )
}

/** 고치는 칸. 한 번에 한 칸만 고쳐 저장하므로 충돌도 칸 단위로 생긴다. */
internal enum class DetailEdit { AMOUNT, MERCHANT, CATEGORY, ACCOUNT, SHARE, TIME, TRIP, NOTE, VISIBILITY }

@Composable
internal fun TransactionDetailScreen(
    state: TransactionDetailState,
    modifier: Modifier = Modifier,
    onBack: (() -> Unit)? = {},
    onSave: (JsonObject) -> Unit = {},
    onRemove: () -> Unit = {},
    onOpenReceipt: (String) -> Unit = {},
    onOpenTrip: (String) -> Unit = {},
    problemActions: LedgerProblemActions = LedgerProblemActions(),
    removed: RemovedTransactions? = null,
    onUndo: (Long) -> Unit = {},
) {
    val transaction = state.transaction.takeIf { !state.removing }
    val snackbar = remember { SnackbarHostState() }
    RemovedEffect(removed, snackbar, onUndo)
    var editing by rememberSaveable { mutableStateOf<DetailEdit?>(null) }
    ScreenFrame(
        stringResource(R.string.ledger_detail_title), snackbar, modifier, onBack = onBack,
        actions = {
            if (transaction != null) JourneyIconButton(JourneyIcons.Trash, stringResource(Design.string.action_delete), onRemove, Modifier.testTag("delete"))
        },
    ) {
        if (transaction == null) {
            EmptyState(stringResource(if (state.removing) R.string.ledger_removing else R.string.ledger_missing), icon = JourneyIcons.Receipt)
            return@ScreenFrame
        }
        Column(
            Modifier.weight(1f).verticalScroll(rememberScrollState()).padding(horizontal = JourneySpace.page)
                .padding(bottom = JourneySpace.page + LocalFloatingSpace.current).testTag("transaction-detail"),
            Arrangement.spacedBy(JourneySpace.section),
        ) {
            state.problems.forEach { ProblemCard(it, state.book, problemActions, currency = transaction.total.currency, zone = transaction.occurredTz) }
            AmountHeader(state, transaction)
            Fields(state, transaction) { editing = it }
            if (transaction.splits.size > 1) SplitSection(state.book, transaction)
            EntrySection(state.book, transaction)
            if (transaction.shares.isNotEmpty()) ShareSection(state.book, transaction)
            LinkSection(state, transaction, onOpenReceipt, onOpenTrip)
        }
    }
    val edit = editing
    if (transaction != null && edit != null) {
        DetailEditor(edit, state.book, transaction, onDismiss = { editing = null }) { fields ->
            onSave(fields)
            editing = null
        }
    }
}

@Composable
private fun AmountHeader(state: TransactionDetailState, transaction: Transaction) {
    val c = JourneyTheme.colors
    val income = transaction.type.value == "income" || transaction.type.value == "refund"
    Column(Modifier.fillMaxWidth(), Arrangement.spacedBy(4.dp)) {
        Text(typeName(transaction.type.value), color = c.textSub, style = JourneyType.sub)
        AmountText(Money(transaction.total.minor, transaction.total.currency), Modifier.testTag("detail-amount"), style = JourneyType.display, income = income)
        if (transaction.total.currency != Money.JPY) {
            AmountText(
                Money(transaction.baseMinorJpy, Money.JPY), Modifier.testTag("detail-yen"), style = JourneyType.title, color = c.textSub,
                approximate = state.row?.estimated == true,
            )
        }
        ChipRow(Modifier.padding(top = 4.dp)) {
            if (transaction.reviewState.value == "needs_review") StatusPill(stringResource(R.string.ledger_needs_review), tone = StatusTone.Warning)
            when (transaction.status.value) {
                "pending" -> StatusPill(stringResource(R.string.ledger_status_pending))
                "voided" -> StatusPill(stringResource(R.string.ledger_status_voided), tone = StatusTone.Error)
            }
            if (state.row?.private == true) StatusPill(stringResource(R.string.ledger_private), icon = JourneyIcons.Lock)
            if (transaction.oneOff) StatusPill(stringResource(R.string.ledger_one_off))
        }
    }
}

/** 고칠 수 있는 칸. 여러 계정으로 나눠 낸 거래의 금액과 계정, 상대의 계정으로 낸 거래의 계정은 여기서 고치지 않는다. */
@Composable
private fun Fields(state: TransactionDetailState, transaction: Transaction, onEdit: (DetailEdit) -> Unit) {
    val book = state.book
    val editable = TransactionEdits.editable(transaction, book, state.mine)
    @Composable
    fun field(edit: DetailEdit, label: Int, value: String?, icon: Int) {
        val can = edit in editable
        ListRow(
            stringResource(label), Modifier.testTag("edit-${edit.name.lowercase()}"), subtitle = value ?: stringResource(R.string.ledger_unset), icon = icon,
            subtitleLines = if (edit == DetailEdit.NOTE) NOTE_LINES else 1,
            trailing = if (can) ({ JourneyIcon(JourneyIcons.Edit, contentDescription = null, tint = JourneyTheme.colors.iconSoft) }) else null,
            onClickLabel = if (can) stringResource(Design.string.action_edit) else null,
            onClick = if (can) ({ onEdit(edit) }) else null,
        )
    }
    JourneyCard(Modifier.fillMaxWidth(), padded = false) {
        val total = Money(transaction.total.minor, transaction.total.currency)
        field(DetailEdit.AMOUNT, R.string.ledger_amount, moneyText(total), JourneyIcons.Ledger)
        val korean = transaction.merchantNameKo?.takeIf { !isJapanese() && it != transaction.merchantName }
        field(DetailEdit.MERCHANT, R.string.ledger_merchant, listOfNotNull(korean, transaction.merchantName).joinToString(" · ").ifEmpty { null }, JourneyIcons.Receipt)
        if (transaction.type.value in PAID) {
            val first = transaction.splits.firstOrNull()?.categoryId
            val more = transaction.splits.size - 1
            val name = book.categoryName(first)
            val category = if (more > 0) stringResource(R.string.ledger_category_more, name, more) else name
            field(DetailEdit.CATEGORY, R.string.ledger_category, category, book.categoryIcon(first))
        }
        val accounts = transaction.propertyEntries.map { book.accountName(it.accountId) }.distinct().joinToString(" · ")
        field(DetailEdit.ACCOUNT, R.string.ledger_account, accounts.ifEmpty { null }, accountIcon(book.account(transaction.propertyEntries.firstOrNull()?.accountId)?.kind))
        if (transaction.type.value in PAID) {
            val share = when {
                transaction.scope == LedgerScope.SHARED -> stringResource(R.string.ledger_scope_ours)
                transaction.beneficiarySub == null -> stringResource(R.string.ledger_scope_me)
                else -> book.personName(transaction.beneficiarySub)
            }
            field(DetailEdit.SHARE, R.string.ledger_share, share, JourneyIcons.Users)
        }
        val time = TimeText.hourMinute(transaction.occurredAt, transaction.occurredTz).orEmpty()
        field(DetailEdit.TIME, R.string.ledger_occurred, "${dateText(transaction.bookedOn)} $time".trim(), JourneyIcons.Clock)
        field(DetailEdit.TRIP, R.string.ledger_trip, transaction.tripId?.let { book.trip(it)?.title } ?: stringResource(R.string.ledger_no_trip), JourneyIcons.Trips)
        field(DetailEdit.NOTE, R.string.ledger_note, transaction.note, JourneyIcons.Document)
        val visibility = stringResource(if (state.row?.private == true) R.string.ledger_private else R.string.ledger_visible_both)
        field(DetailEdit.VISIBILITY, R.string.ledger_visibility, visibility, JourneyIcons.Lock)
    }
}

@Composable
private fun SplitSection(book: LedgerBook, transaction: Transaction) {
    Column {
        SectionHeader(stringResource(R.string.ledger_splits))
        Card {
            transaction.splits.forEach { split ->
                Fact(listOfNotNull(book.categoryName(split.categoryId), split.memo).joinToString(" · "), Modifier.testTag("split")) {
                    FactAmount(abs(split.amountMinor), split.currency)
                }
            }
        }
    }
}

/** 계정에서 나간 금액. 다른 통화로 냈으면 현지 금액과 쓴 환율을 함께 보여 준다. */
@Composable
private fun EntrySection(book: LedgerBook, transaction: Transaction) {
    val c = JourneyTheme.colors
    Column {
        SectionHeader(stringResource(R.string.ledger_entries))
        Card {
            transaction.propertyEntries.forEach { entry ->
                val currency = book.account(entry.accountId)?.currency
                val estimated = entry.amountState == LedgerEntry.AmountState.ESTIMATED
                Fact(book.accountName(entry.accountId), Modifier.testTag("entry")) {
                    // 상대의 개인 계정은 통화를 모르므로 엔 금액만 보여 준다.
                    if (currency == null) FactAmount(abs(entry.baseMinorJpy), approximate = estimated) else FactAmount(abs(entry.amountMinor), currency, estimated)
                }
                entry.original?.let { original ->
                    Fact(stringResource(R.string.ledger_local_amount)) { FactAmount(abs(original.minor), original.currency) }
                }
                val rate = entry.fxRate
                if (rate != null) {
                    val foreign = entry.original?.currency ?: currency ?: transaction.total.currency
                    Text(
                        stringResource(R.string.ledger_rate, foreign, shortRate(rate), entry.fxDate?.let { dateText(it) }.orEmpty()), Modifier.testTag("rate"),
                        color = c.textSub, style = JourneyType.sub,
                    )
                }
            }
        }
    }
}

@Composable
private fun ShareSection(book: LedgerBook, transaction: Transaction) {
    Column {
        SectionHeader(stringResource(R.string.ledger_shares))
        Card {
            transaction.shares.forEach { share ->
                Fact("${book.personName(share.userSub)} · ${MoneyPad.percent(share.shareBps)}%", Modifier.testTag("share")) { FactAmount(abs(share.owedMinorJpy)) }
            }
        }
    }
}

@Composable
private fun LinkSection(state: TransactionDetailState, transaction: Transaction, onOpenReceipt: (String) -> Unit, onOpenTrip: (String) -> Unit) {
    val receipts = (transaction.receiptIds + state.receipts.map { it.id }).distinct()
    val trip = state.book.trip(transaction.tripId)
    if (receipts.isEmpty() && trip == null) return
    JourneyCard(Modifier.fillMaxWidth(), padded = false) {
        val open: @Composable () -> Unit = { JourneyIcon(JourneyIcons.ChevronRight, contentDescription = null, size = 20.dp, tint = JourneyTheme.colors.iconSoft) }
        receipts.forEachIndexed { index, id ->
            val name = if (receipts.size == 1) stringResource(R.string.ledger_open_receipt) else stringResource(R.string.ledger_receipt_no, index + 1)
            ListRow(name, Modifier.testTag("receipt-$id"), icon = JourneyIcons.Receipt, trailing = open, onClick = { onOpenReceipt(id) })
        }
        if (trip != null) {
            ListRow(
                stringResource(R.string.ledger_open_trip), Modifier.testTag("open-trip"), subtitle = trip.title, icon = JourneyIcons.Trips, trailing = open,
                onClick = { onOpenTrip(trip.id) },
            )
        }
    }
}

/** 환율의 유효 숫자 여섯 자리까지만 보여 준다. */
internal fun shortRate(rate: String): String = rate.toBigDecimalOrNull()?.round(MathContext(6))?.stripTrailingZeros()?.toPlainString() ?: rate

/** 한 계정에서 나가거나 들어온 거래의 종류 */
internal val PAID = setOf("expense", "income", "refund")
private const val NOTE_LINES = 4

/** 거래에서 고칠 수 있는 칸과 저장할 내용 */
internal object TransactionEdits {
    fun editable(transaction: Transaction, book: LedgerBook, mine: Boolean): Set<DetailEdit> = buildSet {
        addAll(listOf(DetailEdit.MERCHANT, DetailEdit.TIME, DetailEdit.TRIP, DetailEdit.NOTE))
        val transfer = transaction.type.value == "transfer" && transaction.propertyEntries.size == 2
        val single = transaction.type.value in PAID && transaction.propertyEntries.size == 1
        val known = transaction.propertyEntries.all { entry -> book.account(entry.accountId).let { it != null && (it.visibility == "shared" || it.ownerSub == book.me) } }
        if (transaction.type.value in PAID) add(DetailEdit.CATEGORY)
        if (transaction.type.value == "expense" && transaction.visibility != Transaction.Visibility.PRIVATE) add(DetailEdit.SHARE)
        // 나눈 분류의 금액은 분류에서 고친다. 합이 맞지 않는 저장을 막는다.
        if (known && single && transaction.splits.size <= 1) add(DetailEdit.AMOUNT)
        if (known && transfer && sameCurrency(transaction, book)) add(DetailEdit.AMOUNT)
        if (known && (single || transfer && sameCurrency(transaction, book))) add(DetailEdit.ACCOUNT)
        if (mine) add(DetailEdit.VISIBILITY)
    }

    private fun sameCurrency(transaction: Transaction, book: LedgerBook) =
        transaction.propertyEntries.map { book.account(it.accountId)?.currency }.distinct().size == 1

    /** 같은 통화의 이체. 보낸 계정은 음수, 받은 계정은 양수이다. */
    fun transfer(money: Money, from: String, to: String): JsonObject = JsonObject(
        mapOf(
            "total" to TransactionFields.total(money),
            "entries" to JsonArray(
                listOf(Pair(from, -money.minor), Pair(to, money.minor)).map { (account, minor) ->
                    JsonObject(mapOf("account_id" to JsonPrimitive(account), "amount_minor" to JsonPrimitive(minor)))
                },
            ),
        ),
    )

    fun merchant(name: String): JsonObject = patchBody("merchant_name" to text(name))
}
