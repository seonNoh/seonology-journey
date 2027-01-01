package com.seonology.journey.feature.ledger

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.widthIn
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
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import androidx.hilt.lifecycle.viewmodel.compose.hiltViewModel
import androidx.lifecycle.ViewModel
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.viewModelScope
import com.seonology.journey.core.database.HouseholdSettingsRow
import com.seonology.journey.core.designsystem.EmptyState
import com.seonology.journey.core.designsystem.JourneyIcons
import com.seonology.journey.core.designsystem.JourneySpace
import com.seonology.journey.core.designsystem.JourneyTheme
import com.seonology.journey.core.designsystem.JourneyType
import com.seonology.journey.core.designsystem.ListRow
import com.seonology.journey.core.designsystem.LocalFloatingSpace
import com.seonology.journey.core.model.Money
import com.seonology.journey.core.sync.LedgerEdits
import dagger.hilt.android.lifecycle.HiltViewModel
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.stateIn
import kotlinx.coroutines.launch
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import javax.inject.Inject

data class HouseholdState(val book: LedgerBook = LedgerBook(), val notice: Notice? = null)

/** 두 사람이 함께 쓰는 설정. 집 위치는 좌표이므로 이 화면에 두지 않는다. */
@HiltViewModel
class HouseholdSettingsViewModel @Inject constructor(private val data: LedgerData) : ViewModel() {
    private val notice = MutableStateFlow<Notice?>(null)
    val state: StateFlow<HouseholdState?> = combine(data.book, notice, ::HouseholdState).stateIn(viewModelScope, SharingStarted.WhileSubscribed(5_000), null)

    fun save(fields: JsonObject) {
        val row = state.value?.book?.household ?: return
        viewModelScope.launch {
            data.save(LedgerEdits.updateHousehold(row.id, fields))
            notice.value = Notice(R.string.ledger_saved)
        }
    }

    fun shown() {
        notice.value = null
    }
}

data class HouseholdForm(
    val currency: String = Money.JPY,
    val startDay: Int = 1,
    val mode: String = "equal",
    /** 직접 지정할 때의 내 부담(%) */
    val myShare: String = "50",
    val gross: Boolean = false,
) {
    val myBps: Int? get() = MoneyPad.bps(myShare)
    val ready: Boolean get() = mode != "custom" || myBps != null

    /** 저장할 칸. 달라진 칸만 넣는다. 소득 비례의 비율은 서버가 최근 3개월의 수입으로 정하므로 보내지 않는다. */
    fun changes(row: HouseholdSettingsRow, me: String?, partner: String?): JsonObject? {
        val before = of(row, me)
        val fields = buildMap<String, JsonElement> {
            if (currency != before.currency) put("base_currency", JsonPrimitive(currency))
            if (startDay != before.startDay) put("month_start_day", JsonPrimitive(startDay))
            if (gross != before.gross) put("income_gross", JsonPrimitive(gross))
            if (mode != before.mode) put("share_mode", JsonPrimitive(mode))
            val mine = when {
                mode == "equal" && before.mode != "equal" -> HALF
                mode == "custom" && (before.mode != "custom" || myShare != before.myShare) -> myBps ?: return null
                else -> null
            }
            if (mine != null) {
                if (me == null || partner == null) return null
                put("share_bps", JsonObject(mapOf(me to JsonPrimitive(mine), partner to JsonPrimitive(WHOLE - mine))))
            }
        }
        return JsonObject(fields).takeIf { it.isNotEmpty() }
    }

    companion object {
        fun of(row: HouseholdSettingsRow, me: String?): HouseholdForm {
            val mine = LedgerBook(me = me, household = row).shareBps[me] ?: HALF
            return HouseholdForm(row.baseCurrency, row.monthStartDay, row.shareMode, MoneyPad.percent(mine), json(row.payload).string("income_gross") == "true")
        }
    }
}

@Composable
internal fun HouseholdSettingsRoute(onBack: () -> Unit, viewModel: HouseholdSettingsViewModel = hiltViewModel()) {
    val state by viewModel.state.collectAsStateWithLifecycle()
    HouseholdSettingsScreen(state ?: return, onBack = onBack, onSave = viewModel::save, onNoticeShown = viewModel::shown)
}

@Composable
internal fun HouseholdSettingsScreen(
    state: HouseholdState,
    modifier: Modifier = Modifier,
    onBack: () -> Unit = {},
    onSave: (JsonObject) -> Unit = {},
    onNoticeShown: () -> Unit = {},
) {
    val snackbar = remember { SnackbarHostState() }
    NoticeEffect(state.notice, snackbar, onNoticeShown)
    ScreenFrame(stringResource(R.string.ledger_household), snackbar, modifier, onBack = onBack) {
        val row = state.book.household
        if (row == null) EmptyState(stringResource(R.string.ledger_household_unsynced), icon = JourneyIcons.CloudOff) else Form(state.book, row, onSave)
    }
}

@Composable
private fun Form(book: LedgerBook, row: HouseholdSettingsRow, onSave: (JsonObject) -> Unit) {
    val c = JourneyTheme.colors
    // 저장하거나 상대가 바꾼 값을 받으면 그 값으로 다시 채운다.
    var form by remember(row) { mutableStateOf(HouseholdForm.of(row, book.me)) }
    var choosing by rememberSaveable { mutableStateOf<String?>(null) }
    val changes = form.takeIf { it.ready }?.changes(row, book.me, book.partner)
    val sub: @Composable (Int) -> Unit = { Text(stringResource(it), color = c.textSub, style = JourneyType.sub) }
    Column(
        Modifier.widthIn(max = 600.dp).verticalScroll(rememberScrollState()).padding(horizontal = JourneySpace.page)
            .padding(bottom = JourneySpace.page + LocalFloatingSpace.current),
        Arrangement.spacedBy(12.dp),
    ) {
        ListRow(
            stringResource(R.string.ledger_household_start_day), Modifier.testTag("start-day"), subtitle = stringResource(R.string.ledger_household_day, form.startDay),
            icon = JourneyIcons.Calendar, onClick = { choosing = "day" },
        )
        sub(R.string.ledger_household_start_day_hint)
        ListRow(
            stringResource(R.string.ledger_household_currency), Modifier.testTag("base-currency"), subtitle = form.currency, icon = JourneyIcons.Ledger,
            onClick = { choosing = "currency" },
        )
        sub(R.string.ledger_household_mode)
        Choices(
            listOf(
                "equal" to stringResource(R.string.ledger_mode_equal), "income" to stringResource(R.string.ledger_mode_income),
                "custom" to stringResource(R.string.ledger_mode_custom),
            ),
            form.mode, { form = form.copy(mode = it) },
        )
        sub(
            when (form.mode) {
                "income" -> R.string.ledger_mode_income_hint
                "custom" -> R.string.ledger_mode_custom_hint
                else -> R.string.ledger_mode_equal_hint
            },
        )
        val mine = form.myBps
        if (form.mode == "custom") {
            LedgerField(
                stringResource(R.string.ledger_my_share), form.myShare, { form = form.copy(myShare = it) }, Modifier.testTag("my-share"), keyboard = KeyboardType.Decimal,
                error = if (mine == null) stringResource(R.string.ledger_percent_invalid) else null,
            )
            if (mine != null) Text(stringResource(R.string.ledger_partner_share, MoneyPad.percent(WHOLE - mine)), color = c.text, style = JourneyType.body)
        }
        if (form.mode == "income") {
            sub(R.string.ledger_household_income)
            Choices(listOf(false to stringResource(R.string.ledger_income_net), true to stringResource(R.string.ledger_income_gross)), form.gross, { form = form.copy(gross = it) })
        }
        Card {
            sub(R.string.ledger_household_ratio)
            book.shareBps.toList().sortedBy { (person, _) -> person != book.me }.forEach { (person, bps) ->
                Fact(book.personName(person), Modifier.fillMaxWidth()) { FactText("${MoneyPad.percent(bps)}%") }
            }
        }
        sub(R.string.ledger_household_past_hint)
        SaveButton({ changes?.let(onSave) }, enabled = changes != null)
    }
    val close = { choosing = null }
    when (choosing) {
        "day" -> ChoiceSheet(
            stringResource(R.string.ledger_household_start_day), (1..28).map { Choice("$it", stringResource(R.string.ledger_household_day, it)) }, "${form.startDay}",
            {
                form = form.copy(startDay = it?.toIntOrNull() ?: form.startDay)
                close()
            },
            close,
        )
        "currency" -> ChoiceSheet(
            stringResource(R.string.ledger_household_currency), Currencies.ALL.map { Choice(it, it) }, form.currency,
            {
                form = form.copy(currency = it ?: form.currency)
                close()
            },
            close,
        )
    }
}
