package com.seonology.journey.feature.ledger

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
import com.seonology.journey.api.model.Settlement
import com.seonology.journey.api.model.SettlementCreateRequest
import com.seonology.journey.api.model.SettlementPreview
import com.seonology.journey.core.designsystem.AmountText
import com.seonology.journey.core.designsystem.EmptyState
import com.seonology.journey.core.designsystem.JourneyCard
import com.seonology.journey.core.designsystem.JourneyIcons
import com.seonology.journey.core.designsystem.JourneySpace
import com.seonology.journey.core.designsystem.JourneyTheme
import com.seonology.journey.core.designsystem.JourneyType
import com.seonology.journey.core.designsystem.ListRow
import com.seonology.journey.core.designsystem.LocalFloatingSpace
import com.seonology.journey.core.designsystem.OfflineBanner
import com.seonology.journey.core.designsystem.SectionHeader
import com.seonology.journey.core.model.Money
import com.seonology.journey.core.model.Uuid7
import com.seonology.journey.core.network.LedgerApi
import com.seonology.journey.core.network.pages
import dagger.hilt.android.lifecycle.HiltViewModel
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.collectLatest
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.stateIn
import kotlinx.coroutines.flow.toList
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import java.time.LocalDate
import javax.inject.Inject

/** 서버에서 읽는 화면의 내용. 다시 읽는 동안에는 앞의 내용을 그대로 보여 준다. */
sealed interface Loadable<out T> {
    data object Loading : Loadable<Nothing>
    data class Loaded<T>(val value: T) : Loadable<T>
    data object Failed : Loadable<Nothing>
}

data class SettlementState(
    val book: LedgerBook = LedgerBook(),
    val today: LocalDate = LocalDate.now(),
    val period: LedgerPeriod? = null,
    val preview: Loadable<SettlementPreview> = Loadable.Loading,
    val history: List<Settlement> = emptyList(),
    val online: Boolean = true,
    val busy: Boolean = false,
    val notice: Notice? = null,
) {
    val due: SettlementPreview? get() = (preview as? Loadable.Loaded)?.value?.takeIf { it.fromSub != null && it.toSub != null && it.amountMinorJpy > 0 }
}

object SettlementRange {
    /** 지난 정산의 다음 날부터 오늘까지. 오늘까지 정산했으면 그 기간, 정산한 적이 없으면 이번 달이다. */
    fun default(history: List<Settlement>, today: LocalDate, startDay: Int): LedgerPeriod {
        val last = history.maxByOrNull { it.to } ?: return LedgerPeriod(LedgerPeriods.of(LedgerView.MONTH, today, startDay).from, today)
        val to = LocalDate.parse(last.to)
        return if (to >= today) LedgerPeriod(LocalDate.parse(last.from), to) else LedgerPeriod(to.plusDays(1), today)
    }
}

/** 정산. 상대의 개인 계정에서 낸 공동 지출까지 더해야 하므로 서버가 계산하고, 인터넷이 있을 때만 쓴다. */
@HiltViewModel
class SettlementViewModel @Inject constructor(private val data: LedgerData, private val api: LedgerApi, connection: LedgerConnection) : ViewModel() {
    private val local = MutableStateFlow(SettlementState())
    private val attempts = MutableStateFlow(0)

    /** 응답을 받지 못해 다시 눌러도 정산이 두 번 만들어지지 않도록 같은 번호로 보낸다. */
    private var request: SettlementCreateRequest? = null
    private var key = Uuid7.next()

    val state: StateFlow<SettlementState?> = combine(local, data.book, connection.online) { state, book, online -> state.copy(book = book, online = online) }
        .stateIn(viewModelScope, SharingStarted.WhileSubscribed(5_000), null)

    init {
        viewModelScope.launch {
            combine(connection.online, attempts) { online, _ -> online }.collectLatest { online -> if (online) load() else failIfEmpty() }
        }
    }

    fun retry() {
        attempts.value++
    }

    fun choose(period: LedgerPeriod) {
        local.update { it.copy(period = period, preview = Loadable.Loading) }
        retry()
    }

    fun finish(fromAccountId: String?, toAccountId: String?) {
        val state = local.value
        val period = state.period ?: return
        if (state.busy || state.due == null) return
        val sent = request?.takeIf { it.from == "${period.from}" && it.to == "${period.to}" && it.fromAccountId == fromAccountId && it.toAccountId == toAccountId }
            ?: SettlementCreateRequest(Uuid7.next(), "${period.from}", "${period.to}", fromAccountId, toAccountId).also {
                request = it
                key = Uuid7.next()
            }
        local.update { it.copy(busy = true) }
        viewModelScope.launch {
            val done = attempt { api.createSettlement(sent, key) }.isSuccess
            if (done) {
                request = null
                data.requestSync()
            }
            local.update { it.copy(busy = false, notice = Notice(if (done) R.string.ledger_settlement_done else R.string.ledger_save_failed)) }
            if (done) retry()
        }
    }

    fun shown() = local.update { it.copy(notice = null) }

    private suspend fun load() {
        val loaded = attempt {
            val history = pages({ it.nextCursor }) { cursor -> api.listSettlements(cursor) }.toList().flatMap { it.items }.sortedByDescending { it.to }
            val period = local.value.period ?: SettlementRange.default(history, LocalDate.now(), data.book.first().startDay)
            Triple(history, period, api.previewSettlement("${period.from}", "${period.to}"))
        }.getOrNull() ?: return failIfEmpty()
        local.update { it.copy(today = LocalDate.now(), history = loaded.first, period = loaded.second, preview = Loadable.Loaded(loaded.third)) }
    }

    private fun failIfEmpty() = local.update { if (it.preview is Loadable.Loaded) it else it.copy(preview = Loadable.Failed) }
}

@Composable
internal fun SettlementRoute(onBack: () -> Unit, viewModel: SettlementViewModel = hiltViewModel()) {
    val state by viewModel.state.collectAsStateWithLifecycle()
    SettlementScreen(
        state ?: return, onBack = onBack, onPeriod = viewModel::choose, onRetry = viewModel::retry, onFinish = viewModel::finish, onNoticeShown = viewModel::shown,
    )
}

@Composable
internal fun SettlementScreen(
    state: SettlementState,
    modifier: Modifier = Modifier,
    onBack: () -> Unit = {},
    onPeriod: (LedgerPeriod) -> Unit = {},
    onRetry: () -> Unit = {},
    onFinish: (fromAccountId: String?, toAccountId: String?) -> Unit = { _, _ -> },
    onNoticeShown: () -> Unit = {},
) {
    val snackbar = remember { SnackbarHostState() }
    var finishing by rememberSaveable { mutableStateOf(false) }
    NoticeEffect(state.notice, snackbar, onNoticeShown)
    ScreenFrame(stringResource(R.string.ledger_settlement_title), snackbar, modifier, onBack = onBack) {
        val current: @Composable () -> Unit = {
            if (!state.online) OfflineBanner()
            when (val preview = state.preview) {
                Loadable.Loading -> EmptyState(stringResource(R.string.ledger_loading), icon = JourneyIcons.Clock)
                Loadable.Failed -> EmptyState(
                    stringResource(if (state.online) R.string.ledger_load_failed else R.string.ledger_online_only), icon = JourneyIcons.CloudOff,
                    actionLabel = if (state.online) stringResource(R.string.ledger_retry) else null, onAction = if (state.online) onRetry else null,
                )
                is Loadable.Loaded -> {
                    state.period?.let { PeriodRows(it, onPeriod) }
                    PreviewCard(state.book, preview.value)
                    SaveButton({ finishing = true }, enabled = state.online && !state.busy && state.due != null, text = stringResource(R.string.ledger_settlement_finish))
                }
            }
        }
        if (isWide()) {
            Row(Modifier.fillMaxSize().padding(horizontal = JourneySpace.page), Arrangement.spacedBy(JourneySpace.section)) {
                SettlementColumn(Modifier.weight(1f), current)
                SettlementColumn(Modifier.weight(1f)) { History(state) }
            }
        } else {
            SettlementColumn(Modifier.fillMaxSize().padding(horizontal = JourneySpace.page)) {
                current()
                History(state)
            }
        }
    }
    val due = state.due
    if (finishing && due != null) {
        FinishSheet(state.book, due, { finishing = false }) { from, to ->
            finishing = false
            onFinish(from, to)
        }
    }
}

@Composable
private fun SettlementColumn(modifier: Modifier, content: @Composable () -> Unit) = Column(
    modifier.verticalScroll(rememberScrollState()).padding(bottom = JourneySpace.page + LocalFloatingSpace.current), Arrangement.spacedBy(12.dp),
) { content() }

/** 끝나는 날이 시작하는 날보다 앞서면 두 날을 같게 맞춘다. 나란히 두면 연도가 붙은 날짜가 잘리므로 위아래로 놓는다. */
@Composable
private fun PeriodRows(period: LedgerPeriod, onPeriod: (LedgerPeriod) -> Unit) = Column {
    DateRow(stringResource(R.string.ledger_from), period.from, { onPeriod(LedgerPeriod(it, maxOf(it, period.to))) })
    DateRow(stringResource(R.string.ledger_to), period.to, { onPeriod(LedgerPeriod(minOf(it, period.from), it)) })
}

@Composable
private fun PreviewCard(book: LedgerBook, preview: SettlementPreview) {
    val c = JourneyTheme.colors
    Card(Modifier.testTag("settlement-preview")) {
        val due = preview.fromSub != null && preview.toSub != null && preview.amountMinorJpy > 0
        Text(
            when {
                due -> stringResource(R.string.ledger_settlement_sends, book.personName(preview.fromSub), book.personName(preview.toSub))
                else -> stringResource(R.string.ledger_settlement_even)
            },
            color = c.textSub, style = JourneyType.body,
        )
        AmountText(Money(preview.amountMinorJpy, Money.JPY), Modifier.testTag("settlement-amount"), style = JourneyType.titleLg, approximate = preview.estimatedCount > 0)
        if (preview.estimatedCount > 0) Text(stringResource(R.string.ledger_settlement_estimated, preview.estimatedCount), color = c.textSub, style = JourneyType.sub)
        preview.people.forEach { person ->
            Text(book.personName(person.userSub), Modifier.padding(top = 12.dp), color = c.text, style = JourneyType.bodyStrong)
            Fact(stringResource(R.string.ledger_settlement_paid)) { FactAmount(person.paidMinorJpy) }
            Fact(stringResource(R.string.ledger_settlement_owed)) { FactAmount(person.owedMinorJpy) }
            // 보낸 정산은 양수, 받은 정산은 음수이다.
            if (person.adjustedMinorJpy != 0L) {
                val sent = person.adjustedMinorJpy > 0
                Fact(stringResource(if (sent) R.string.ledger_settlement_sent else R.string.ledger_settlement_received)) {
                    FactAmount(if (sent) person.adjustedMinorJpy else -person.adjustedMinorJpy)
                }
            }
        }
    }
}

@Composable
private fun History(state: SettlementState) {
    Column {
        SectionHeader(stringResource(R.string.ledger_settlement_history))
        if (state.history.isEmpty()) {
            Text(stringResource(R.string.ledger_settlement_no_history), color = JourneyTheme.colors.textSub, style = JourneyType.sub)
            return@Column
        }
        JourneyCard(Modifier.fillMaxWidth(), padded = false) {
            state.history.forEach { row ->
                ListRow(
                    stringResource(R.string.ledger_settlement_sends, state.book.personName(row.fromSub), state.book.personName(row.toSub)),
                    Modifier.testTag("settlement-${row.id}"), subtitle = "${dateText(row.from)} – ${dateText(row.to)}", subtitleLines = 2,
                    icon = JourneyIcons.Users, trailing = { AmountText(Money(row.amountMinorJpy, Money.JPY)) },
                )
            }
        }
    }
}

/** 정산을 끝낸다. 두 계정을 모두 고르면 이체 거래도 함께 만든다. 이체에는 각자의 엔 계정만 쓸 수 있다. */
@Composable
private fun FinishSheet(book: LedgerBook, preview: SettlementPreview, onDismiss: () -> Unit, onFinish: (String?, String?) -> Unit) {
    var from by rememberSaveable { mutableStateOf<String?>(null) }
    var to by rememberSaveable { mutableStateOf<String?>(null) }
    var choosing by rememberSaveable { mutableStateOf<String?>(null) }
    fun usable(sub: String?) = book.accounts.filter { it.closedAt == null && it.currency == Money.JPY && it.ownerSub != null && it.ownerSub == sub }
    val half = (from == null) != (to == null)
    EditSheet(stringResource(R.string.ledger_settlement_finish), from != null || to != null, !half, onDismiss, { onFinish(from, to) }) {
        AmountText(Money(preview.amountMinorJpy, Money.JPY), style = JourneyType.titleLg)
        Text(stringResource(R.string.ledger_settlement_accounts_hint), color = JourneyTheme.colors.textSub, style = JourneyType.sub)
        val none = stringResource(R.string.ledger_settlement_no_record)
        ListRow(
            stringResource(R.string.ledger_settlement_from_account, book.personName(preview.fromSub)), Modifier.testTag("settlement-from"),
            subtitle = if (from == null) none else book.accountName(from), icon = JourneyIcons.Upload, onClick = { choosing = "from" },
        )
        ListRow(
            stringResource(R.string.ledger_settlement_to_account, book.personName(preview.toSub)), Modifier.testTag("settlement-to"),
            subtitle = if (to == null) none else book.accountName(to), icon = JourneyIcons.Download, onClick = { choosing = "to" },
        )
        if (half) Text(stringResource(R.string.ledger_settlement_both_accounts), color = JourneyTheme.colors.error, style = JourneyType.sub)
    }
    if (choosing != null) {
        val sending = choosing == "from"
        AccountSheet(
            usable(if (sending) preview.fromSub else preview.toSub), if (sending) from else to,
            { id ->
                if (sending) from = id else to = id
                choosing = null
            },
            { choosing = null }, none = stringResource(R.string.ledger_settlement_no_record),
        )
    }
}
