package com.seonology.journey.feature.ledger

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.input.KeyboardType
import androidx.hilt.lifecycle.viewmodel.compose.hiltViewModel
import androidx.lifecycle.ViewModel
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.viewModelScope
import com.seonology.journey.api.model.BalanceRequest
import com.seonology.journey.core.database.AccountRow
import com.seonology.journey.core.designsystem.AmountText
import com.seonology.journey.core.designsystem.EmptyState
import com.seonology.journey.core.designsystem.JourneyButton
import com.seonology.journey.core.designsystem.JourneyButtonStyle
import com.seonology.journey.core.designsystem.JourneyCard
import com.seonology.journey.core.designsystem.JourneyIconButton
import com.seonology.journey.core.designsystem.JourneyIcons
import com.seonology.journey.core.designsystem.JourneySpace
import com.seonology.journey.core.designsystem.JourneyTheme
import com.seonology.journey.core.designsystem.JourneyType
import com.seonology.journey.core.designsystem.ListRow
import com.seonology.journey.core.designsystem.LocalFloatingSpace
import com.seonology.journey.core.designsystem.SectionHeader
import com.seonology.journey.core.model.Money
import com.seonology.journey.core.network.LedgerApi
import com.seonology.journey.core.sync.LedgerEdits
import dagger.hilt.android.lifecycle.HiltViewModel
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.stateIn
import kotlinx.coroutines.launch
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.contentOrNull
import java.text.Normalizer
import java.time.LocalDate
import javax.inject.Inject

data class AccountsState(val book: LedgerBook = LedgerBook(), val online: Boolean = true, val busy: Boolean = false, val notice: Notice? = null)

/** 계정의 추가와 수정은 인터넷이 없어도 된다. 잔액 맞추기는 서버의 잔액과 비교해야 하므로 온라인에서만 된다. */
@HiltViewModel
class AccountsViewModel @Inject constructor(private val data: LedgerData, private val api: LedgerApi, connection: LedgerConnection) : ViewModel() {
    private val busy = MutableStateFlow(false)
    private val notice = MutableStateFlow<Notice?>(null)

    val state: StateFlow<AccountsState?> = combine(data.book, connection.online, busy, notice, ::AccountsState)
        .stateIn(viewModelScope, SharingStarted.WhileSubscribed(5_000), null)

    fun save(form: AccountForm, account: AccountRow?) {
        val fields = form.changes(account) ?: return
        viewModelScope.launch { data.save(if (account == null) LedgerEdits.createAccount(fields) else LedgerEdits.updateAccount(account.id, fields)) }
    }

    fun adjust(account: AccountRow, minor: Long) {
        if (busy.value) return
        busy.value = true
        viewModelScope.launch {
            val done = attempt { api.adjustBalance(account.id, BalanceRequest("${LocalDate.now()}", minor)) }.isSuccess
            notice.value = Notice(if (done) R.string.ledger_account_balanced else R.string.ledger_save_failed)
            busy.value = false
            if (done) data.requestSync() // 새 잔액과 조정 거래는 변경 받기에서 들어온다
        }
    }

    fun shown() {
        notice.value = null
    }
}

/** 계정 입력값. 글자는 입력한 그대로 두고 저장할 때 확인한다. */
data class AccountForm(
    val name: String = "",
    val kind: String = "bank",
    val currency: String = Money.JPY,
    val ownerSub: String? = null,
    val visibility: String = "shared",
    val issuer: String = "",
    val mask: String = "",
    val closingDay: String = "",
    val paymentDay: String = "",
    val paymentMonthOffset: Int = 1,
    val settleAccountId: String? = null,
    val fee: String = "0",
    val pointRate: String = "1",
    val inNetWorth: Boolean = true,
    val closed: Boolean = false,
    /** 처음 잔액. 새로 만들 때만 쓴다. */
    val opening: String = "",
) {
    private val card: Boolean get() = kind == "credit_card"
    private val points: Boolean get() = kind == "points"
    val maskOk: Boolean get() = plain(mask).let { it.isEmpty() || Regex("[0-9]{2,4}").matches(it) }
    val feeBps: Int? get() = MoneyPad.bps(fee)
    val daysOk: Boolean get() = !card || dayOk(closingDay) && dayOk(paymentDay)
    val rateOk: Boolean get() = !points || Regex("""[0-9]{1,6}(\.[0-9]{1,6})?""").matches(plain(pointRate)) && plain(pointRate).any { it in '1'..'9' }
    val ready: Boolean get() = name.isNotBlank() && maskOk && feeBps != null && daysOk && rateOk

    /** 저장할 칸. 고칠 때는 [account]와 달라진 칸만 넣는다. 바뀐 것이 없거나 잘못된 값이 있으면 null이다. */
    fun changes(account: AccountRow?, today: LocalDate = LocalDate.now()): JsonObject? {
        if (!ready) return null
        val fields = buildMap<String, JsonElement> {
            put("name", JsonPrimitive(name.trim()))
            put("visibility", JsonPrimitive(visibility))
            put("in_net_worth", JsonPrimitive(inNetWorth))
            put("issuer", text(issuer))
            put("mask", text(plain(mask)))
            put("fx_fee_bps", JsonPrimitive(feeBps ?: 0))
            if (card) {
                put("closing_day", day(closingDay))
                put("payment_day", day(paymentDay))
                put("payment_month_offset", JsonPrimitive(paymentMonthOffset))
                put("settle_account_id", text(settleAccountId))
            }
            if (points) put("point_rate", JsonPrimitive(plain(pointRate)))
        }
        if (account == null) {
            val minor = MoneyPad.value(opening, currency)?.takeIf { it != 0L }
            val first = if (minor == null) emptyMap() else mapOf("opening_minor" to JsonPrimitive(minor), "opening_on" to JsonPrimitive("$today"))
            val fixed = mapOf("kind" to JsonPrimitive(kind), "currency" to JsonPrimitive(currency), "owner_sub" to text(ownerSub))
            return JsonObject(fields + fixed + first)
        }
        val before = json(account.payload)
        val changed = fields.filter { (key, value) -> value != (before[key] ?: JsonNull) }
        val end = if (closed == (account.closedAt != null)) emptyMap() else mapOf("closed_at" to if (closed) JsonPrimitive("$today") else JsonNull)
        return JsonObject(changed + end).takeIf { it.isNotEmpty() }
    }

    companion object {
        fun of(account: AccountRow): AccountForm {
            val payload = json(account.payload)
            fun number(key: String) = (payload[key] as? JsonPrimitive)?.contentOrNull
            return AccountForm(
                name = account.name, kind = account.kind, currency = account.currency, ownerSub = account.ownerSub, visibility = account.visibility,
                issuer = payload.string("issuer").orEmpty(), mask = payload.string("mask").orEmpty(), closingDay = number("closing_day").orEmpty(),
                paymentDay = number("payment_day").orEmpty(), paymentMonthOffset = number("payment_month_offset")?.toIntOrNull() ?: 1,
                settleAccountId = payload.string("settle_account_id"), fee = MoneyPad.percent(account.fxFeeBps),
                pointRate = payload.string("point_rate") ?: "1", inNetWorth = account.inNetWorth, closed = account.closedAt != null,
            )
        }

        private fun plain(text: String) = Normalizer.normalize(text, Normalizer.Form.NFKC).trim()
        private fun dayOk(text: String) = plain(text).let { it.isEmpty() || it.length <= 2 && it.toIntOrNull() in 1..31 }
        private fun day(text: String): JsonElement = plain(text).toIntOrNull()?.let { JsonPrimitive(it) } ?: JsonNull
    }
}

@Composable
internal fun AccountsRoute(onBack: () -> Unit, viewModel: AccountsViewModel = hiltViewModel()) {
    val state by viewModel.state.collectAsStateWithLifecycle()
    AccountsScreen(state ?: return, onBack = onBack, onSave = viewModel::save, onAdjust = viewModel::adjust, onNoticeShown = viewModel::shown)
}

@Composable
internal fun AccountsScreen(
    state: AccountsState,
    modifier: Modifier = Modifier,
    onBack: () -> Unit = {},
    onSave: (AccountForm, AccountRow?) -> Unit = { _, _ -> },
    onAdjust: (AccountRow, minor: Long) -> Unit = { _, _ -> },
    onNoticeShown: () -> Unit = {},
) {
    val book = state.book
    val snackbar = remember { SnackbarHostState() }
    var editingId by rememberSaveable { mutableStateOf<String?>(null) }
    var adding by rememberSaveable { mutableStateOf(false) }
    var adjustingId by rememberSaveable { mutableStateOf<String?>(null) }
    var showClosed by rememberSaveable { mutableStateOf(false) }
    NoticeEffect(state.notice, snackbar, onNoticeShown)
    ScreenFrame(
        stringResource(R.string.ledger_accounts), snackbar, modifier, onBack = onBack,
        actions = { JourneyIconButton(JourneyIcons.Plus, stringResource(R.string.ledger_account_add), { adding = true }, Modifier.testTag("account-add")) },
    ) {
        if (book.accounts.isEmpty()) {
            EmptyState(
                stringResource(R.string.ledger_account_empty), icon = JourneyIcons.Ledger, description = stringResource(R.string.ledger_account_empty_body),
                actionLabel = stringResource(R.string.ledger_account_add), onAction = { adding = true },
            )
        } else {
            val visible = book.accounts.filter { it.closedAt == null || showClosed }
            LazyColumn(
                Modifier.fillMaxSize(),
                contentPadding = PaddingValues(start = JourneySpace.page, end = JourneySpace.page, bottom = JourneySpace.page + LocalFloatingSpace.current),
                verticalArrangement = Arrangement.spacedBy(JourneySpace.section),
            ) {
                // 공동, 내 계정, 상대의 계정 순서
                visible.groupBy { it.ownerSub }.toList().sortedBy { (owner, _) -> if (owner == null) 0 else if (owner == book.me) 1 else 2 }.forEach { (owner, rows) ->
                    item("owner-$owner") {
                        SectionHeader(book.personName(owner))
                        JourneyCard(Modifier.fillMaxWidth(), padded = false) {
                            rows.forEach { row -> AccountItem(row, editable = owner == null || owner == book.me) { editingId = row.id } }
                        }
                    }
                }
                if (book.accounts.any { it.closedAt != null }) {
                    item("closed") { SwitchRow(stringResource(R.string.ledger_account_show_closed), showClosed, { showClosed = it }, Modifier.testTag("show-closed")) }
                }
            }
        }
    }
    val editing = book.account(editingId)
    if (editing != null || adding) {
        val close = {
            editingId = null
            adding = false
        }
        AccountEditSheet(
            book, editing, close,
            {
                onSave(it, editing)
                close()
            },
            onAdjust = {
                adjustingId = editing?.id
                close()
            },
        )
    }
    book.account(adjustingId)?.let { account ->
        BalanceSheet(account, state.online && !state.busy, { adjustingId = null }) { minor ->
            adjustingId = null
            onAdjust(account, minor)
        }
    }
}

@Composable
private fun AccountItem(row: AccountRow, editable: Boolean, onClick: () -> Unit) {
    val payload = remember(row.payload) { json(row.payload) }
    val subtitle = listOfNotNull(
        stringResource(accountKindName(row.kind)), payload.string("mask")?.let { "*$it" },
        stringResource(visibilityName(row.visibility)).takeIf { row.visibility != "shared" },
        stringResource(R.string.ledger_account_closed).takeIf { row.closedAt != null },
    ).joinToString(" · ")
    ListRow(
        row.name, Modifier.testTag("account-${row.id}"), subtitle = subtitle, icon = accountIcon(row.kind),
        trailing = {
            Column(horizontalAlignment = Alignment.End) {
                AmountText(Money(row.balanceMinor, row.currency))
                // 잔액은 서버가 계산하므로 인터넷이 없는 동안 쓴 돈은 아직 빠지지 않는다. 기준일을 함께 적는다.
                Text(dateText(row.balanceOn), color = JourneyTheme.colors.textSub, style = JourneyType.sub)
            }
        },
        onClick = if (editable) onClick else null,
    )
}

private fun visibilityName(visibility: String): Int = when (visibility) {
    "private" -> R.string.ledger_private
    "balance_only" -> R.string.ledger_account_balance_only
    else -> R.string.ledger_visible_both
}

private fun visibilityHint(visibility: String): Int = when (visibility) {
    "private" -> R.string.ledger_account_private_hint
    "balance_only" -> R.string.ledger_account_balance_only_hint
    else -> R.string.ledger_account_shared_hint
}

private val KINDS = listOf("bank", "credit_card", "debit_card", "cash", "transit_card", "e_money", "points", "investment", "loan", "receivable")

@Composable
private fun AccountEditSheet(book: LedgerBook, account: AccountRow?, onDismiss: () -> Unit, onSave: (AccountForm) -> Unit, onAdjust: () -> Unit) {
    val start = remember(account?.id) { account?.let { AccountForm.of(it) } ?: AccountForm(currency = book.household?.baseCurrency ?: Money.JPY) }
    var form by remember(account?.id) { mutableStateOf(start) }
    var choosing by rememberSaveable { mutableStateOf<String?>(null) }
    EditSheet(account?.name ?: stringResource(R.string.ledger_account_add), form != start, form.ready && form != start, onDismiss, { onSave(form) }) {
        LedgerField(stringResource(R.string.ledger_name), form.name, { form = form.copy(name = it) }, Modifier.testTag("account-name"))
        if (account == null) {
            ListRow(
                stringResource(R.string.ledger_account_kind), Modifier.testTag("account-kind"), subtitle = stringResource(accountKindName(form.kind)),
                icon = accountIcon(form.kind), onClick = { choosing = "kind" },
            )
            ListRow(
                stringResource(R.string.ledger_currency), Modifier.testTag("account-currency"), subtitle = form.currency, icon = JourneyIcons.Ledger,
                onClick = { choosing = "currency" },
            )
            MoneyField(stringResource(R.string.ledger_account_opening), form.opening, form.currency, { form = form.copy(opening = it) }, Modifier.testTag("account-opening"))
            // 공동 계정과 상대의 계정은 공개 범위를 좁힐 수 없다.
            Choices(
                listOf(null, book.me).distinct().map { it to book.personName(it) }, form.ownerSub,
                { form = form.copy(ownerSub = it, visibility = if (it == null) "shared" else form.visibility) },
            )
        }
        if (form.ownerSub != null && form.ownerSub == book.me) {
            Text(stringResource(R.string.ledger_visibility), color = JourneyTheme.colors.textSub, style = JourneyType.sub)
            Choices(
                listOf("shared", "balance_only", "private").map { it to stringResource(visibilityName(it)) }, form.visibility, { form = form.copy(visibility = it) },
            )
            Text(stringResource(visibilityHint(form.visibility)), color = JourneyTheme.colors.textSub, style = JourneyType.sub)
        }
        LedgerField(stringResource(R.string.ledger_account_issuer), form.issuer, { form = form.copy(issuer = it) })
        LedgerField(
            stringResource(R.string.ledger_account_mask), form.mask, { form = form.copy(mask = it) }, Modifier.testTag("account-mask"), keyboard = KeyboardType.Number,
            error = if (form.maskOk) null else stringResource(R.string.ledger_account_mask_invalid),
        )
        if (form.kind == "credit_card") CardFields(book, form, { form = it }) { choosing = "settle" }
        LedgerField(
            stringResource(R.string.ledger_account_fee), form.fee, { form = form.copy(fee = it) }, Modifier.testTag("account-fee"), keyboard = KeyboardType.Decimal,
            error = if (form.feeBps != null) null else stringResource(R.string.ledger_percent_invalid),
        )
        if (form.kind == "points") {
            LedgerField(
                stringResource(R.string.ledger_account_point_rate), form.pointRate, { form = form.copy(pointRate = it) }, keyboard = KeyboardType.Decimal,
                error = if (form.rateOk) null else stringResource(R.string.ledger_problem_amount),
            )
        }
        SwitchRow(stringResource(R.string.ledger_account_net_worth), form.inNetWorth, { form = form.copy(inNetWorth = it) })
        if (account != null) {
            SwitchRow(stringResource(R.string.ledger_account_closed), form.closed, { form = form.copy(closed = it) }, Modifier.testTag("account-closed"))
            JourneyButton(stringResource(R.string.ledger_account_adjust), onAdjust, Modifier.testTag("account-adjust"), JourneyButtonStyle.Secondary, enabled = form == start)
        }
    }
    val close = { choosing = null }
    when (choosing) {
        "kind" -> ChoiceSheet(
            stringResource(R.string.ledger_account_kind), KINDS.map { Choice(it, stringResource(accountKindName(it)), accountIcon(it)) }, form.kind,
            {
                form = form.copy(kind = it ?: form.kind)
                close()
            },
            close,
        )
        "currency" -> ChoiceSheet(
            stringResource(R.string.ledger_currency), Currencies.ALL.map { Choice(it, it) }, form.currency,
            { code ->
                val currency = code ?: form.currency
                form = form.copy(currency = currency, opening = MoneyPad.fit(form.opening, currency))
                close()
            },
            close,
        )
        "settle" -> AccountSheet(
            book.payable.filter { it.kind == "bank" && it.id != account?.id }, form.settleAccountId,
            {
                form = form.copy(settleAccountId = it)
                close()
            },
            close, none = stringResource(R.string.ledger_unset),
        )
    }
}

/** 신용카드의 마감일과 결제일 */
@Composable
private fun CardFields(book: LedgerBook, form: AccountForm, onChange: (AccountForm) -> Unit, onChooseAccount: () -> Unit) {
    val error = if (form.daysOk) null else stringResource(R.string.ledger_account_day_invalid)
    LedgerField(stringResource(R.string.ledger_account_closing_day), form.closingDay, { onChange(form.copy(closingDay = it)) }, keyboard = KeyboardType.Number, error = error)
    LedgerField(stringResource(R.string.ledger_account_payment_day), form.paymentDay, { onChange(form.copy(paymentDay = it)) }, keyboard = KeyboardType.Number, error = error)
    Text(stringResource(R.string.ledger_account_payment_month), color = JourneyTheme.colors.textSub, style = JourneyType.sub)
    Choices(
        listOf(
            0 to stringResource(R.string.ledger_month_this), 1 to stringResource(R.string.ledger_month_next), 2 to stringResource(R.string.ledger_month_after_next),
        ),
        form.paymentMonthOffset, { onChange(form.copy(paymentMonthOffset = it)) },
    )
    ListRow(
        stringResource(R.string.ledger_account_settle), subtitle = form.settleAccountId?.let { book.accountName(it) } ?: stringResource(R.string.ledger_unset),
        icon = JourneyIcons.Ledger, onClick = onChooseAccount,
    )
}

/** 실제 잔액을 넣으면 계산한 잔액과의 차이를 서버가 조정 거래로 저장한다. */
@Composable
private fun BalanceSheet(account: AccountRow, enabled: Boolean, onDismiss: () -> Unit, onSave: (Long) -> Unit) {
    val current = Money(account.balanceMinor, account.currency)
    // 대출처럼 잔액이 음수인 계정은 부호를 따로 고른다.
    var negative by rememberSaveable { mutableStateOf(current.minor < 0) }
    var text by rememberSaveable { mutableStateOf("") }
    val minor = MoneyPad.value(text, account.currency)?.let { if (negative) -it else it }
    EditSheet(stringResource(R.string.ledger_account_adjust), text.isNotEmpty(), enabled && minor != null, onDismiss, { minor?.let(onSave) }) {
        Fact(stringResource(R.string.ledger_account_current)) { FactAmount(current.minor, current.currency) }
        MoneyField(stringResource(R.string.ledger_account_actual), text, account.currency, { text = it }, Modifier.testTag("balance"))
        SwitchRow(stringResource(R.string.ledger_account_negative), negative, { negative = it })
        Text(stringResource(R.string.ledger_account_adjust_hint), color = JourneyTheme.colors.textSub, style = JourneyType.sub)
        if (!enabled) Text(stringResource(R.string.ledger_online_only), color = JourneyTheme.colors.text, style = JourneyType.sub)
    }
}
