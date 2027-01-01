package com.seonology.journey.feature.ledger

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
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
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import androidx.hilt.lifecycle.viewmodel.compose.hiltViewModel
import androidx.lifecycle.SavedStateHandle
import androidx.lifecycle.ViewModel
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.viewModelScope
import com.seonology.journey.core.designsystem.AmountText
import com.seonology.journey.core.designsystem.EmptyState
import com.seonology.journey.core.designsystem.HIDDEN_AMOUNT
import com.seonology.journey.core.designsystem.JourneyButton
import com.seonology.journey.core.designsystem.JourneyButtonStyle
import com.seonology.journey.core.designsystem.JourneyCard
import com.seonology.journey.core.designsystem.JourneyIcons
import com.seonology.journey.core.designsystem.JourneySpace
import com.seonology.journey.core.designsystem.JourneyTheme
import com.seonology.journey.core.designsystem.JourneyType
import com.seonology.journey.core.designsystem.ListRow
import com.seonology.journey.core.designsystem.LocalAmountsHidden
import com.seonology.journey.core.designsystem.LocalFloatingSpace
import com.seonology.journey.core.designsystem.OfflineBanner
import com.seonology.journey.core.model.Money
import com.seonology.journey.core.network.LedgerApi
import dagger.hilt.android.lifecycle.HiltViewModel
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.collectLatest
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.stateIn
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import javax.inject.Inject
import com.seonology.journey.api.model.PriceHistory as ItemPrices
import com.seonology.journey.core.designsystem.R as Design

data class PriceHistoryState(
    val query: String = "",
    /** null이면 아직 검색하지 않았다. */
    val result: Loadable<List<ItemPrices>>? = null,
    val nextCursor: String? = null,
    val loadingMore: Boolean = false,
    val online: Boolean = true,
)

/** 품목별 가격 이력. 두 사람의 공동 영수증 전체에서 찾으므로 서버에서 검색한다. */
@HiltViewModel
class PriceHistoryViewModel @Inject constructor(private val handle: SavedStateHandle, private val api: LedgerApi, connection: LedgerConnection) : ViewModel() {
    private val query = handle.getStateFlow(QUERY, "")
    private val local = MutableStateFlow(PriceHistoryState())
    private val attempts = MutableStateFlow(0)

    val state: StateFlow<PriceHistoryState?> = combine(local, query, connection.online) { state, query, online -> state.copy(query = query, online = online) }
        .stateIn(viewModelScope, SharingStarted.WhileSubscribed(5_000), null)

    init {
        viewModelScope.launch {
            combine(query, connection.online, attempts) { query, online, _ -> query.trim() to online }.collectLatest { (query, online) ->
                if (query.isEmpty()) {
                    local.value = PriceHistoryState()
                    return@collectLatest
                }
                delay(TYPING_MS) // 글자를 이어서 쓰는 동안에는 보내지 않는다
                local.update { it.copy(result = Loadable.Loading, nextCursor = null, loadingMore = false) }
                val page = if (online) attempt { api.searchReceiptItems(query) }.getOrNull() else null
                local.update { it.copy(result = if (page == null) Loadable.Failed else Loadable.Loaded(page.items), nextCursor = page?.nextCursor) }
            }
        }
    }

    fun search(text: String) {
        handle[QUERY] = text
    }

    fun retry() {
        attempts.value++
    }

    fun more() {
        val searched = query.value
        val cursor = local.value.nextCursor ?: return
        if (local.value.loadingMore) return
        local.update { it.copy(loadingMore = true) }
        viewModelScope.launch {
            val page = attempt { api.searchReceiptItems(searched.trim(), cursor) }.getOrNull()
            local.update { state ->
                val items = (state.result as? Loadable.Loaded)?.value
                // 그사이 검색어를 바꿨으면 버린다.
                if (query.value != searched || items == null || page == null) {
                    state.copy(loadingMore = false)
                } else {
                    state.copy(result = Loadable.Loaded(items + page.items), nextCursor = page.nextCursor, loadingMore = false)
                }
            }
        }
    }

    private companion object {
        const val QUERY = "query"
        const val TYPING_MS = 300L
    }
}

@Composable
internal fun PriceHistoryRoute(onBack: () -> Unit, onOpenReceipt: (String) -> Unit, viewModel: PriceHistoryViewModel = hiltViewModel()) {
    val state by viewModel.state.collectAsStateWithLifecycle()
    PriceHistoryScreen(
        state ?: return, onBack = onBack, onSearch = viewModel::search, onRetry = viewModel::retry, onMore = viewModel::more, onOpenReceipt = onOpenReceipt,
    )
}

@Composable
internal fun PriceHistoryScreen(
    state: PriceHistoryState,
    modifier: Modifier = Modifier,
    onBack: () -> Unit = {},
    onSearch: (String) -> Unit = {},
    onRetry: () -> Unit = {},
    onMore: () -> Unit = {},
    onOpenReceipt: (String) -> Unit = {},
) {
    ScreenFrame(stringResource(R.string.ledger_prices), remember { SnackbarHostState() }, modifier, onBack = onBack) {
        Column(Modifier.padding(horizontal = JourneySpace.page), Arrangement.spacedBy(12.dp)) {
            if (!state.online) OfflineBanner()
            var typed by rememberSaveable { mutableStateOf(state.query) }
            LedgerField(
                stringResource(R.string.ledger_prices_search), typed,
                {
                    typed = it
                    onSearch(it)
                },
                Modifier.testTag("price-query"),
            )
        }
        when (val result = state.result) {
            null -> EmptyState(
                stringResource(R.string.ledger_prices_prompt), icon = JourneyIcons.Search, description = stringResource(R.string.ledger_prices_prompt_body),
            )
            Loadable.Loading -> EmptyState(stringResource(R.string.ledger_loading), icon = JourneyIcons.Clock)
            Loadable.Failed -> EmptyState(
                stringResource(if (state.online) R.string.ledger_load_failed else R.string.ledger_online_only), icon = JourneyIcons.CloudOff,
                actionLabel = if (state.online) stringResource(R.string.ledger_retry) else null, onAction = if (state.online) onRetry else null,
            )
            is Loadable.Loaded -> if (result.value.isEmpty()) {
                EmptyState(stringResource(R.string.ledger_prices_empty), icon = JourneyIcons.Search)
            } else {
                LazyColumn(
                    Modifier.fillMaxSize(),
                    contentPadding = PaddingValues(
                        start = JourneySpace.page, top = 12.dp, end = JourneySpace.page, bottom = JourneySpace.page + LocalFloatingSpace.current,
                    ),
                    verticalArrangement = Arrangement.spacedBy(JourneySpace.section),
                ) {
                    items(result.value) { ItemCard(it, onOpenReceipt) }
                    if (state.nextCursor != null) {
                        item("more") {
                            JourneyButton(
                                stringResource(Design.string.action_more), onMore, Modifier.fillMaxWidth().testTag("price-more"), JourneyButtonStyle.Secondary,
                                enabled = state.online && !state.loadingMore,
                            )
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun ItemCard(item: ItemPrices, onOpenReceipt: (String) -> Unit) {
    val c = JourneyTheme.colors
    Column(Modifier.testTag("price-item"), Arrangement.spacedBy(8.dp)) {
        Text(item.name, Modifier.semantics { heading() }, color = c.text, style = JourneyType.title)
        item.lowest?.let { lowest ->
            Text(
                stringResource(R.string.ledger_prices_lowest_of, moneyText(Money(lowest.unitPrice.minor, lowest.unitPrice.currency)), dateText(lowest.boughtOn)),
                color = c.textSub, style = JourneyType.sub,
            )
        }
        JourneyCard(Modifier.fillMaxWidth(), padded = false) {
            item.points.forEach { point ->
                val lowest = item.points.size > 1 && point == item.lowest
                val notes = listOfNotNull(point.merchantName, stringResource(R.string.ledger_prices_lowest).takeIf { lowest })
                ListRow(
                    dateText(point.boughtOn), subtitle = notes.joinToString(" · ").ifEmpty { null },
                    trailing = {
                        Column(horizontalAlignment = Alignment.End) {
                            AmountText(Money(point.unitPrice.minor, point.unitPrice.currency))
                            point.perUnit?.let { Text(perUnitText(it), color = c.textSub, style = JourneyType.sub) }
                        }
                    },
                    onClickLabel = stringResource(R.string.ledger_open_receipt), onClick = { onOpenReceipt(point.receiptId) },
                )
            }
        }
    }
}

/** 단위 가격. 서버는 `24 JPY/100ml`로 준다. */
internal data class PerUnit(val price: Money, val unit: String) {
    companion object {
        private val FORMAT = Regex("""([0-9.,]+) ([A-Z]{3})/(\w+)""")

        /** 형식이 다르면 null이다. */
        fun parse(text: String): PerUnit? {
            val (number, currency, unit) = FORMAT.matchEntire(text)?.destructured ?: return null
            val minor = MoneyPad.typed(number, currency)?.let { MoneyPad.value(it, currency) } ?: return null
            return PerUnit(Money(minor, currency), unit)
        }
    }
}

@Composable
private fun perUnitText(raw: String): String {
    val price = PerUnit.parse(raw) ?: return if (LocalAmountsHidden.current) HIDDEN_AMOUNT else raw
    val amount = moneyText(price.price)
    return if (price.unit == "ea") stringResource(R.string.ledger_prices_each, amount) else stringResource(R.string.ledger_prices_per, price.unit, amount)
}
