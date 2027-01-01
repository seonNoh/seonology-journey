package com.seonology.journey.feature.today.review

import android.content.Context
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.Text
import androidx.compose.material3.adaptive.currentWindowAdaptiveInfoV2
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import androidx.hilt.lifecycle.viewmodel.compose.hiltViewModel
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.navigation3.runtime.NavKey
import com.seonology.journey.core.designsystem.AmountText
import com.seonology.journey.core.designsystem.EmptyState
import com.seonology.journey.core.designsystem.JourneyButton
import com.seonology.journey.core.designsystem.JourneyButtonStyle
import com.seonology.journey.core.designsystem.JourneyCard
import com.seonology.journey.core.designsystem.JourneyIconButton
import com.seonology.journey.core.designsystem.JourneyIcons
import com.seonology.journey.core.designsystem.JourneySheet
import com.seonology.journey.core.designsystem.JourneySnackbarHost
import com.seonology.journey.core.designsystem.JourneySpace
import com.seonology.journey.core.designsystem.JourneyTheme
import com.seonology.journey.core.designsystem.JourneyType
import com.seonology.journey.core.designsystem.ListRow
import com.seonology.journey.core.designsystem.LocalFloatingSpace
import com.seonology.journey.core.designsystem.OfflineBanner
import com.seonology.journey.core.designsystem.SectionHeader
import com.seonology.journey.core.designsystem.showUndo
import com.seonology.journey.feature.today.R
import kotlinx.serialization.Serializable
import com.seonology.journey.core.designsystem.R as Design

/** 확인함 */
@Serializable
data object ReviewKey : NavKey

/**
 * 가계부의 화면은 다른 모듈에 있으므로 `:app`이 연결한다.
 *
 * @param onOpenReceipt 영수증 확인
 * @param onOpenTransaction 거래 상세
 * @param onRetake 읽지 못한 영수증을 다시 찍는다. 그 영수증의 여행을 넘긴다.
 * @param onEnterExpense 지출을 직접 입력한다.
 * @param onOpenCard 장소를 못 찾은 일정 카드를 연다.
 */
@Composable
fun ReviewRoute(
    onBack: () -> Unit,
    onOpenReceipt: (receiptId: String) -> Unit,
    onOpenTransaction: (transactionId: String) -> Unit,
    onRetake: (tripId: String?) -> Unit,
    onEnterExpense: (tripId: String?) -> Unit,
    onOpenCard: (tripId: String, cardId: String) -> Unit = { _, _ -> },
    viewModel: ReviewViewModel = hiltViewModel(),
) {
    val state by viewModel.state.collectAsStateWithLifecycle()
    val snackbar = remember { SnackbarHostState() }
    val context = LocalContext.current
    LaunchedEffect(viewModel, context) { viewModel.problems.collect { snackbar.showSnackbar(it.message(context)) } }
    val handlers = ReviewHandlers(
        confirm = { viewModel.confirm(it) },
        totalOnly = { viewModel.totalOnly(it) },
        edit = { entry ->
            when (entry.type) {
                ReviewType.TRANSACTION -> onOpenTransaction(entry.id)
                ReviewType.CARD_PLACE -> entry.tripId?.let { onOpenCard(it, entry.id) }
                else -> onOpenReceipt(entry.id)
            }
        },
        reject = { viewModel.reject(it) },
        later = { viewModel.later(it) },
        ask = { viewModel.ask(it) },
        retry = { viewModel.retry(it) },
        retake = { onRetake(it.tripId) },
        enter = { onEnterExpense(it.tripId) },
        choose = { entry, choice -> viewModel.choose(entry, choice) },
        select = { viewModel.select(it) },
        undo = { viewModel.undo(it) },
        showLater = { viewModel.showLater() },
        imageFailed = { viewModel.imageFailed(it) },
        searchPlace = { viewModel.openSearch(it) },
        typePlace = { viewModel.typeSearch(it) },
        findPlace = { viewModel.find() },
        pickPlace = { viewModel.pickPlace(it) },
        closeSearch = { viewModel.closeSearch() },
    )
    state?.let { ReviewScreen(it, onBack = onBack, snackbar = snackbar, handlers = handlers) }
}

private fun ReviewProblem.message(context: Context): String = context.getString(
    when (this) {
        ReviewProblem.OFFLINE -> R.string.review_problem_offline
        ReviewProblem.CHANGED -> R.string.review_problem_changed
        ReviewProblem.UNSENT -> R.string.review_problem_unsent
        ReviewProblem.FAILED -> R.string.review_problem_failed
    },
)

/** 접은 화면은 카드 한 장, 펼친 화면은 왼쪽에 카드와 대기 목록, 오른쪽에 영수증 원본을 둔다. */
@Composable
fun ReviewScreen(
    state: ReviewState,
    modifier: Modifier = Modifier,
    onBack: () -> Unit = {},
    snackbar: SnackbarHostState = remember { SnackbarHostState() },
    handlers: ReviewHandlers = remember { ReviewHandlers() },
) {
    val c = JourneyTheme.colors
    val wide = currentWindowAdaptiveInfoV2().windowSizeClass.isWidthAtLeastBreakpoint(600)
    UndoNotice(state.undo, snackbar, handlers.undo)
    Box(modifier.fillMaxSize().background(c.bg)) {
        Column(Modifier.fillMaxSize()) {
            Row(Modifier.fillMaxWidth().heightIn(min = 64.dp).padding(start = 4.dp, end = JourneySpace.page), verticalAlignment = Alignment.CenterVertically) {
                JourneyIconButton(JourneyIcons.ArrowBack, stringResource(Design.string.action_back), onBack, tint = c.text)
                Column(Modifier.weight(1f).padding(vertical = 8.dp)) {
                    Text(stringResource(R.string.review_title), Modifier.semantics { heading() }, color = c.text, style = JourneyType.title)
                    Text(leftText(state), Modifier.semantics { liveRegion = LiveRegionMode.Polite }, color = c.textSub, style = JourneyType.sub)
                }
            }
            if (!state.online) OfflineBanner(Modifier.padding(horizontal = JourneySpace.page), waiting = state.sending)
            val entry = state.current
            when {
                entry == null -> Finished(state, handlers)
                wide -> Row(Modifier.fillMaxSize().padding(horizontal = JourneySpace.page), horizontalArrangement = Arrangement.spacedBy(JourneySpace.section)) {
                    Entries(entry, state, handlers, showImage = false, Modifier.width(360.dp))
                    Original(entry, handlers, Modifier.weight(1f))
                }
                else -> Entries(entry, state, handlers, showImage = true, Modifier.fillMaxSize().padding(horizontal = JourneySpace.page))
            }
        }
        JourneySnackbarHost(snackbar, Modifier.align(Alignment.BottomCenter).padding(bottom = LocalFloatingSpace.current))
    }
    state.search?.let { search ->
        JourneySheet(handlers.closeSearch, title = stringResource(R.string.review_visit_other)) { PlaceSearchContent(search, state.online, handlers) }
    }
}

@Composable
private fun leftText(state: ReviewState): String = listOfNotNull(
    stringResource(R.string.review_left, state.waiting.size),
    if (state.later > 0) stringResource(R.string.review_left_later, state.later) else null,
).joinToString(" · ")

@Composable
private fun Entries(entry: ReviewEntry, state: ReviewState, handlers: ReviewHandlers, showImage: Boolean, modifier: Modifier = Modifier) {
    val scroll = rememberScrollState()
    LaunchedEffect(entry.key) { scroll.scrollTo(0) } // 다음 카드는 위에서부터 보여 준다
    val rest = state.waiting.filter { it.key != entry.key }
    Column(
        modifier.verticalScroll(scroll).padding(top = 8.dp, bottom = JourneySpace.page + LocalFloatingSpace.current),
        verticalArrangement = Arrangement.spacedBy(JourneySpace.section),
    ) {
        ReviewCard(entry, state, handlers, atEnd = { !scroll.canScrollForward }, showImage = showImage)
        if (!showImage && rest.isNotEmpty()) {
            Column {
                SectionHeader(stringResource(R.string.review_waiting))
                JourneyCard(Modifier.fillMaxWidth(), padded = false) { rest.forEach { WaitingRow(it, handlers.select) } }
            }
        }
    }
}

@Composable
private fun WaitingRow(entry: ReviewEntry, onSelect: (ReviewEntry) -> Unit) {
    val amount = entry.amount
    ListRow(
        title = entryTitle(entry),
        subtitle = entryDescription(entry),
        icon = when (entry.type) {
            ReviewType.RECEIPT -> JourneyIcons.Receipt
            ReviewType.TRANSACTION -> JourneyIcons.Ledger
            ReviewType.FAILED -> JourneyIcons.Warning
            ReviewType.VISIT -> JourneyIcons.Places
            ReviewType.CARD_PLACE -> JourneyIcons.Calendar
        },
        trailing = if (amount == null) null else ({ AmountText(amount, income = entry.income) }),
        onClick = { onSelect(entry) },
    )
}

@Composable
private fun Original(entry: ReviewEntry, handlers: ReviewHandlers, modifier: Modifier = Modifier) {
    Box(modifier.fillMaxHeight().padding(top = 8.dp, bottom = JourneySpace.page), contentAlignment = Alignment.Center) {
        when {
            entry.hasOriginal -> ReceiptImage(entry, handlers.imageFailed, Modifier.fillMaxSize())
            entry.type == ReviewType.TRANSACTION -> EmptyState(stringResource(R.string.review_no_receipt), icon = JourneyIcons.Receipt)
            else -> EmptyState(entryTitle(entry), description = entryDescription(entry), icon = JourneyIcons.Places)
        }
    }
}

/** 모두 처리한 화면. 마지막에 한 일을 되돌리거나 미룬 것을 다시 꺼낸다. */
@Composable
private fun Finished(state: ReviewState, handlers: ReviewHandlers) {
    Column(
        Modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(JourneySpace.page).padding(bottom = LocalFloatingSpace.current),
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        if (state.later > 0) {
            EmptyState(stringResource(R.string.review_only_later, state.later), icon = JourneyIcons.Clock)
            JourneyButton(stringResource(R.string.review_show_later), handlers.showLater)
        } else {
            EmptyState(stringResource(R.string.review_empty), icon = JourneyIcons.CheckCircle)
        }
        state.undo?.let { step ->
            JourneyButton(stringResource(Design.string.action_undo), { handlers.undo(step) }, style = JourneyButtonStyle.Secondary, icon = JourneyIcons.Undo)
        }
    }
}

@Composable
private fun UndoNotice(step: ReviewStep?, snackbar: SnackbarHostState, onUndo: (ReviewStep) -> Unit) {
    val message = step?.let {
        stringResource(
            when (it.action) {
                ReviewAction.CONFIRM -> R.string.review_did_confirm
                ReviewAction.TOTAL_ONLY -> R.string.review_did_total
                ReviewAction.REJECT -> R.string.review_did_reject
                ReviewAction.ASK -> R.string.review_did_ask
                ReviewAction.LATER -> R.string.review_did_later
            },
            entryTitle(it.entry),
        )
    }
    val action = stringResource(Design.string.action_undo)
    LaunchedEffect(step?.number) {
        if (step != null && snackbar.showUndo(message.orEmpty(), action)) onUndo(step)
    }
}
