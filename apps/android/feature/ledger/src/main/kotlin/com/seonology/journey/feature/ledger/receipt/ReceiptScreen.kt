package com.seonology.journey.feature.ledger.receipt

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.Text
import androidx.compose.material3.adaptive.currentWindowAdaptiveInfoV2
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalResources
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import androidx.hilt.lifecycle.viewmodel.compose.hiltViewModel
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import com.seonology.journey.api.model.LedgerScope
import com.seonology.journey.api.model.MatchCandidate
import com.seonology.journey.api.model.Receipt
import com.seonology.journey.api.model.ReceiptCheck
import com.seonology.journey.api.model.ReceiptPayment
import com.seonology.journey.api.model.ReceiptReviewState
import com.seonology.journey.core.designsystem.AmountText
import com.seonology.journey.core.designsystem.ConfirmDialog
import com.seonology.journey.core.designsystem.EmptyState
import com.seonology.journey.core.designsystem.JourneyButton
import com.seonology.journey.core.designsystem.JourneyButtonStyle
import com.seonology.journey.core.designsystem.JourneyCard
import com.seonology.journey.core.designsystem.JourneyChip
import com.seonology.journey.core.designsystem.JourneyIcon
import com.seonology.journey.core.designsystem.JourneyIconButton
import com.seonology.journey.core.designsystem.JourneyIcons
import com.seonology.journey.core.designsystem.JourneyShape
import com.seonology.journey.core.designsystem.JourneySheet
import com.seonology.journey.core.designsystem.JourneySnackbarHost
import com.seonology.journey.core.designsystem.JourneySpace
import com.seonology.journey.core.designsystem.JourneyTheme
import com.seonology.journey.core.designsystem.JourneyType
import com.seonology.journey.core.designsystem.ListRow
import com.seonology.journey.core.designsystem.LocalFloatingSpace
import com.seonology.journey.core.designsystem.StatusPill
import com.seonology.journey.core.designsystem.StatusTone
import com.seonology.journey.core.designsystem.SyncBadge
import com.seonology.journey.core.designsystem.SyncBadgeState
import com.seonology.journey.core.model.Money
import com.seonology.journey.feature.ledger.R
import java.time.DateTimeException
import java.time.OffsetDateTime
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import kotlin.math.abs
import com.seonology.journey.core.designsystem.R as Design

/** 다른 화면으로 이동하는 동작. `:app`이 넘긴다. */
class ReceiptNavigation(
    val onBack: () -> Unit,
    /** 거래 상세 */
    val onTransaction: (id: String) -> Unit,
    /** 다른 영수증. 먼저 등록한 영수증과 한 묶음의 다른 영수증을 연다. */
    val onReceipt: (id: String) -> Unit,
    /** 다시 찍기 */
    val onCapture: () -> Unit,
    /** 직접 입력 */
    val onManual: () -> Unit,
)

internal class ReceiptActions(
    val onEdit: ((ReceiptEdit) -> ReceiptEdit) -> Unit = {},
    val onChoose: ((ConfirmChoice) -> ConfirmChoice) -> Unit = {},
    val onSave: (SaveMode) -> Unit = {},
    val onExclude: () -> Unit = {},
    val onReloadImages: () -> Unit = {},
    val onRetryScan: () -> Unit = {},
    val onResend: () -> Unit = {},
    val onDiscardScan: () -> Unit = {},
)

/**
 * 영수증 확인. [id]는 영수증이나 사진 묶음의 번호이다.
 * [mySub]를 주면 내가 올린 영수증의 공개 범위를 바꿀 수 있다. 상대의 영수증은 바꿀 수 없다.
 */
@Composable
fun ReceiptRoute(
    id: String,
    navigation: ReceiptNavigation,
    modifier: Modifier = Modifier,
    mySub: String? = null,
    viewModel: ReceiptViewModel = hiltViewModel<ReceiptViewModel, ReceiptViewModel.Factory>(key = "receipt-$id", creationCallback = { it.create(id) }),
) {
    val state by viewModel.state.collectAsStateWithLifecycle()
    val snackbar = remember { SnackbarHostState() }
    val resources = LocalResources.current
    LaunchedEffect(viewModel, resources) {
        viewModel.messages.collect { message ->
            snackbar.currentSnackbarData?.dismiss()
            snackbar.showSnackbar(
                resources.getString(
                    when (message) {
                        ReceiptMessage.SAVED -> R.string.receipt_saved
                        ReceiptMessage.SAVED_TOTAL -> R.string.receipt_saved_total
                        ReceiptMessage.DETACHED -> R.string.receipt_detached
                        ReceiptMessage.EXCLUDED -> R.string.receipt_excluded
                        ReceiptMessage.WAITING -> R.string.receipt_saved_waiting
                        ReceiptMessage.EDITS_WAITING -> R.string.receipt_edits_waiting
                        ReceiptMessage.CONFLICT -> R.string.receipt_conflict
                        ReceiptMessage.FAILED -> R.string.receipt_failed
                        ReceiptMessage.OFFLINE -> R.string.receipt_offline
                    },
                ),
            )
        }
    }
    val actions = remember(viewModel, navigation) {
        ReceiptActions(
            viewModel::edit, viewModel::choose, viewModel::save, viewModel::exclude, viewModel::reloadImages,
            viewModel::retryScan, viewModel::resend, onDiscardScan = { viewModel.discardScan(navigation.onBack) },
        )
    }
    ReceiptScreen(state, navigation, actions, modifier, mySub, snackbar)
}

@Composable
internal fun ReceiptScreen(
    state: ReceiptUiState,
    navigation: ReceiptNavigation,
    actions: ReceiptActions,
    modifier: Modifier = Modifier,
    mySub: String? = null,
    snackbar: SnackbarHostState = remember { SnackbarHostState() },
) {
    val c = JourneyTheme.colors
    Box(modifier.fillMaxSize().background(c.bg)) {
        when (val content = state.content) {
            is ReceiptContent.Loaded -> ReceiptBody(content.view, state.choices, state.busy, mySub, navigation, actions)
            else -> Column(Modifier.fillMaxSize()) {
                TopBar(navigation.onBack)
                when (content) {
                    ReceiptContent.Loading -> EmptyState(stringResource(R.string.receipt_loading), icon = JourneyIcons.Receipt)
                    ReceiptContent.Missing -> EmptyState(stringResource(R.string.receipt_missing), icon = JourneyIcons.Receipt)
                    is ReceiptContent.Scan -> ScanContent(content.scan, state.busy, navigation, actions)
                    is ReceiptContent.Loaded -> Unit
                }
            }
        }
        JourneySnackbarHost(snackbar, Modifier.align(Alignment.BottomCenter).padding(bottom = LocalFloatingSpace.current))
    }
}

@Composable
private fun TopBar(onBack: () -> Unit, status: @Composable () -> Unit = {}) = Row(
    Modifier.fillMaxWidth().heightIn(min = 64.dp).padding(start = 4.dp, end = JourneySpace.page),
    horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically,
) {
    JourneyIconButton(JourneyIcons.ArrowBack, stringResource(Design.string.action_back), onBack, tint = JourneyTheme.colors.text)
    Text(stringResource(R.string.receipt_title), Modifier.weight(1f).semantics { heading() }, color = JourneyTheme.colors.text, style = JourneyType.title)
    status()
}

@Composable
private fun ReceiptBody(view: ReceiptView, choices: ReceiptChoices, busy: Boolean, mySub: String?, navigation: ReceiptNavigation, actions: ReceiptActions) {
    val wide = currentWindowAdaptiveInfoV2().windowSizeClass.isWidthAtLeastBreakpoint(600)
    var focus by remember { mutableStateOf<LineFocus?>(null) }
    var token by remember { mutableIntStateOf(0) }
    var showOriginal by rememberSaveable { mutableStateOf(false) }
    val receipt = view.receipt
    val result = remember(receipt, view.form.edit) { ReceiptChecks.check(receipt, view.form.edit) }
    val share = view.form.choice.ourShareMinor ?: view.form.edit.totalMinor?.let { ReceiptConfirm.shareOf(it, view.form.edit.lines) }

    fun focusLine(line: Int) {
        focus = LineFocus(line, receipt.items.size, ++token)
    }

    Row(Modifier.fillMaxSize()) {
        // 넓은 화면은 왼쪽 420에 내용, 나머지에 원본을 둔다.
        Column(if (wide) Modifier.width(420.dp).fillMaxHeight() else Modifier.fillMaxSize()) {
            TopBar(navigation.onBack) { CheckPill(result) }
            Column(Modifier.weight(1f).imePadding().verticalScroll(rememberScrollState()).testTag("receipt-content")) {
                Header(view, onOriginal = { showOriginal = true }.takeIf { !wide }, navigation, actions)
                Duplicate(view, busy, navigation, actions)
                CheckNotice(result, view.form.edit)
                Basics(receipt, view.form.edit, actions)
                Items(receipt, view.form.edit, choices, result, wide, ::focusLine, actions)
                HorizontalDivider(color = JourneyTheme.colors.line)
                Sums(receipt, view.form.edit)
                HorizontalDivider(color = JourneyTheme.colors.line)
                Total(receipt, view.form.edit, result, actions)
                Matches(receipt, view.form.choice, actions)
                Options(receipt, view.form, share, choices, mySub, actions)
                OtherActions(receipt, view.form, share, busy, actions)
            }
            SaveBar(receipt, view.form, share, busy, actions)
        }
        if (wide) OriginalViewer(receipt.id, receipt.images, focus, actions.onReloadImages, Modifier.weight(1f))
    }
    if (showOriginal) {
        JourneySheet(onDismiss = { showOriginal = false }, title = stringResource(R.string.receipt_original)) {
            Box(Modifier.fillMaxWidth().height(560.dp)) { OriginalViewer(receipt.id, receipt.images, focus, actions.onReloadImages) }
        }
    }
}

/** 검산 결과. 아이콘과 글자를 함께 쓴다. */
@Composable
private fun CheckPill(result: CheckResult) = when (result.status) {
    CheckStatus.OK -> StatusPill(stringResource(R.string.receipt_check_ok), Modifier.testTag("check-pill"), StatusTone.Success, JourneyIcons.CheckCircle)
    CheckStatus.OFF -> StatusPill(stringResource(R.string.receipt_check_off), Modifier.testTag("check-pill"), StatusTone.Warning)
    CheckStatus.UNKNOWN -> StatusPill(stringResource(R.string.receipt_check_unknown), Modifier.testTag("check-pill"))
}

@Composable
private fun Header(view: ReceiptView, onOriginal: (() -> Unit)?, navigation: ReceiptNavigation, actions: ReceiptActions) {
    val c = JourneyTheme.colors
    val receipt = view.receipt
    Row(
        Modifier.fillMaxWidth().padding(horizontal = JourneySpace.page, vertical = 8.dp),
        horizontalArrangement = Arrangement.spacedBy(12.dp), verticalAlignment = Alignment.CenterVertically,
    ) {
        val page = receipt.images.firstOrNull()
        if (page != null && onOriginal != null) {
            val label = stringResource(R.string.receipt_show_original)
            OriginalCrop(
                receipt.id, page, 0, 1,
                Modifier.size(56.dp, 64.dp).testTag("receipt-thumbnail").clickable(onClickLabel = label, role = Role.Button, onClick = onOriginal),
                onFailed = actions.onReloadImages,
            )
        }
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
            Text(
                listOfNotNull(receipt.shownMerchant() ?: stringResource(R.string.receipt_no_merchant), receipt.branch).joinToString(" "),
                color = c.text, style = JourneyType.bodyStrong,
            )
            val visits = view.visits?.let { if (it == 1) stringResource(R.string.receipt_first_visit) else stringResource(R.string.receipt_visits, it) }
            Text(listOfNotNull(receipt.issuedText(), visits).joinToString(" · "), color = c.textSub, style = JourneyType.sub)
        }
    }
    Chips(Modifier.padding(horizontal = JourneySpace.page)) {
        receipt.reviewState.label()?.let { StatusPill(stringResource(it), Modifier.testTag("review-state")) }
        receipt.kind.label()?.let { StatusPill(stringResource(it)) }
        if (view.form.edit.private) StatusPill(stringResource(R.string.receipt_private), icon = JourneyIcons.Lock)
        if (view.waiting) SyncBadge(SyncBadgeState.Pending)
    }
    Column(Modifier.padding(horizontal = JourneySpace.page)) {
        if (receipt.cutOff) Text(stringResource(R.string.receipt_cut_off), color = c.text, style = JourneyType.sub)
        if (receipt.handwritten) Text(stringResource(R.string.receipt_handwritten), color = c.text, style = JourneyType.sub)
    }
    receipt.transactionId?.let { id ->
        ListRow(
            stringResource(R.string.receipt_open_transaction), Modifier.testTag("receipt-transaction"), icon = JourneyIcons.Ledger,
            trailing = { JourneyIcon(JourneyIcons.ChevronRight, null, size = 20.dp, tint = c.iconSoft) }, onClick = { navigation.onTransaction(id) },
        )
    }
}

/** 언어에 맞춘 가게 이름 */
@Composable
private fun Receipt.shownMerchant(): String? = merchantKo.takeUnless { isJapanese() || it.isNullOrBlank() } ?: merchantName

/** 산 날짜와 시각. 시각이 인쇄되지 않았으면 날짜만 쓴다. */
@Composable
private fun Receipt.issuedText(): String? {
    val date = issuedOn?.let { dateText(it) } ?: return null
    val time = remember(issuedAt, issuedTz) {
        try {
            if (timeKnown && issuedTz != null) issuedAt?.let { OffsetDateTime.parse(it).atZoneSameInstant(ZoneId.of(issuedTz)).format(CLOCK) } else null
        } catch (_: DateTimeException) {
            null
        }
    }
    return listOfNotNull(date, time).joinToString(" ")
}

private val CLOCK = DateTimeFormatter.ofPattern("HH:mm")

private fun ReceiptReviewState.label(): Int? = when (this) {
    ReceiptReviewState.NEEDS_REVIEW -> null
    ReceiptReviewState.AUTO_CONFIRMED -> R.string.receipt_state_auto
    ReceiptReviewState.TOTAL_ONLY -> R.string.receipt_state_total_only
    ReceiptReviewState.CONFIRMED -> R.string.receipt_state_confirmed
    ReceiptReviewState.DUPLICATE -> R.string.receipt_state_duplicate
    ReceiptReviewState.REJECTED -> R.string.receipt_state_rejected
}

private fun Receipt.Kind.label(): Int? = when (this) {
    Receipt.Kind.SALE -> null
    Receipt.Kind.REFUND -> R.string.receipt_kind_refund
    Receipt.Kind.VOID -> R.string.receipt_kind_void
    Receipt.Kind.DEPOSIT -> R.string.receipt_kind_deposit
}

/** 같은 영수증으로 보이는 두 장을 나란히 보여 준다. */
@Composable
private fun Duplicate(view: ReceiptView, busy: Boolean, navigation: ReceiptNavigation, actions: ReceiptActions) {
    val c = JourneyTheme.colors
    val other = view.receipt.duplicateOf ?: return
    JourneyCard(Modifier.fillMaxWidth().padding(JourneySpace.page).testTag("receipt-duplicate")) {
        SectionTitle(stringResource(R.string.receipt_duplicate_title))
        Text(stringResource(R.string.receipt_duplicate_detail), Modifier.padding(bottom = 12.dp), color = c.textSub, style = JourneyType.sub)
        Row(horizontalArrangement = Arrangement.spacedBy(12.dp)) {
            DuplicateSide(stringResource(R.string.receipt_duplicate_this), view.receipt, Modifier.weight(1f))
            view.duplicate?.let { DuplicateSide(stringResource(R.string.receipt_duplicate_old), it, Modifier.weight(1f)) }
        }
        Chips(Modifier.padding(top = 12.dp)) {
            if (view.receipt.reviewState != ReceiptReviewState.REJECTED) {
                JourneyButton(
                    stringResource(R.string.receipt_duplicate_same), actions.onExclude, Modifier.testTag("duplicate-same"),
                    JourneyButtonStyle.Secondary, enabled = !busy,
                )
            }
            JourneyButton(stringResource(R.string.receipt_duplicate_open), { navigation.onReceipt(other) }, style = JourneyButtonStyle.Ghost)
        }
    }
}

@Composable
private fun DuplicateSide(title: String, receipt: Receipt, modifier: Modifier) {
    val c = JourneyTheme.colors
    Column(modifier, verticalArrangement = Arrangement.spacedBy(4.dp)) {
        Text(title, color = c.textSub, style = JourneyType.sub)
        receipt.images.firstOrNull()?.let { OriginalCrop(receipt.id, it, 0, 1, Modifier.fillMaxWidth().height(120.dp)) }
        Text(receipt.shownMerchant() ?: stringResource(R.string.receipt_no_merchant), color = c.text, style = JourneyType.bodyStrong)
        receipt.issuedText()?.let { Text(it, color = c.textSub, style = JourneyType.sub) }
        receipt.totalMinor?.let { AmountText(Money(it, receipt.currency ?: Money.JPY)) }
    }
}

/** 맞지 않는 식과 차이 금액 */
@Composable
private fun CheckNotice(result: CheckResult, edit: ReceiptEdit) {
    if (result.status != CheckStatus.OFF || edit.totalMinor == null) return
    val c = JourneyTheme.colors
    Column(
        Modifier.fillMaxWidth().padding(JourneySpace.page).border(2.dp, c.warning, JourneyShape.button).padding(12.dp).testTag("check-notice"),
        verticalArrangement = Arrangement.spacedBy(4.dp),
    ) {
        val gap = result.gap ?: 0
        when {
            gap < 0 -> AmountRow(stringResource(R.string.receipt_gap_less), abs(gap), edit.currency, strong = true)
            gap > 0 -> AmountRow(stringResource(R.string.receipt_gap_more), gap, edit.currency, strong = true)
        }
        result.failed.mapNotNull { it.label() }.forEach { Text(stringResource(it), color = c.text, style = JourneyType.sub) }
    }
}

private fun ReceiptCheck.Code.label(): Int? = when (this) {
    ReceiptCheck.Code.ITEMS -> R.string.receipt_off_items
    ReceiptCheck.Code.SUBTOTAL -> R.string.receipt_off_subtotal
    ReceiptCheck.Code.INCLUDED, ReceiptCheck.Code.EXCLUDED -> null // 차이 금액으로 보여 준다
    ReceiptCheck.Code.RATES -> R.string.receipt_off_rates
    ReceiptCheck.Code.RATE_TOTAL -> R.string.receipt_off_rate_total
    ReceiptCheck.Code.PAYMENTS -> R.string.receipt_off_payments
    ReceiptCheck.Code.KOREA -> R.string.receipt_off_korea
}

@Composable
private fun Basics(receipt: Receipt, edit: ReceiptEdit, actions: ReceiptActions) {
    val unsure = remember(receipt.unsure) { UnsureFields.of(receipt.unsure) }
    Column(Modifier.padding(horizontal = JourneySpace.page, vertical = 8.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
        Suspect(unsure.merchant) {
            ReceiptField(
                stringResource(R.string.receipt_merchant), edit.merchantName, { text -> actions.onEdit { it.copy(merchantName = text) } },
                Modifier.testTag("receipt-merchant"),
            )
        }
        Suspect(unsure.date || edit.issuedOn == null) {
            ReceiptDateField(stringResource(R.string.receipt_date), edit.issuedOn, { date -> actions.onEdit { it.copy(issuedOn = date) } }, Modifier.testTag("receipt-date"))
        }
    }
}

@Composable
private fun Items(
    receipt: Receipt,
    edit: ReceiptEdit,
    choices: ReceiptChoices,
    result: CheckResult,
    wide: Boolean,
    onFocus: (line: Int) -> Unit,
    actions: ReceiptActions,
) {
    val unsure = remember(receipt.unsure) { UnsureFields.of(receipt.unsure) }
    var open by rememberSaveable { mutableStateOf<String?>(null) }
    val original = receipt.images.singleOrNull()?.let { ItemOriginal(receipt.id, it, receipt.items.size) }
    // 맞지 않는 품목을 알 수 없으면 품목 전체에 표시한다.
    val unknown = result.badLines.isEmpty() && (result.gap ?: 0) != 0L
    Suspect(unsure.items || unknown, Modifier.fillMaxWidth()) {
        Column {
            SectionTitle(stringResource(R.string.receipt_items, edit.lines.size), Modifier.padding(horizontal = JourneySpace.page, vertical = 8.dp))
            edit.lines.forEach { line ->
                key(line.key) {
                    ItemRow(
                        line = line,
                        item = receipt.items.find { it.id == line.id },
                        currency = edit.currency,
                        categories = choices.categories.filter { it.flow == "expense" },
                        original = original,
                        open = open == line.key,
                        suspect = line.key in result.badLines || line.amountMinor == null || line.id != null && line.line - 1 in unsure.lines,
                        showCrop = !wide,
                        actions = ItemActions(
                            onToggle = {
                                open = line.key.takeIf { it != open }
                                onFocus(line.line)
                            },
                            onChange = { change -> actions.onEdit { it.line(line.key, change) } },
                            onSplit = { actions.onEdit { it.split(line.key) } },
                            onRemove = { actions.onEdit { it.remove(line.key) } },
                        ),
                    )
                }
            }
            val name = stringResource(R.string.receipt_item_new)
            // 품목이 모자라면 빠진 금액을 미리 넣는다.
            val lacking = result.gap?.takeIf { it < 0 }?.let { -it }
            JourneyButton(
                stringResource(R.string.receipt_item_add), onClick = { actions.onEdit { it.add(name, lacking) } },
                Modifier.padding(JourneySpace.page).testTag("item-add"), JourneyButtonStyle.Secondary, JourneyIcons.Plus,
            )
        }
    }
}

/** 소계, 할인, 세금, 포인트, 결제 수단. 인쇄된 값이며 고치지 않는다. */
@Composable
private fun Sums(receipt: Receipt, edit: ReceiptEdit) {
    val currency = edit.currency
    Column(Modifier.padding(JourneySpace.page).testTag("receipt-sums"), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        AmountRow(stringResource(R.string.receipt_subtotal), receipt.subtotalMinor ?: edit.itemsNet, currency)
        receipt.discounts.forEach { AmountRow(it.name.ifBlank { stringResource(R.string.receipt_item_discount) }, -it.amountMinor, currency) }
        receipt.taxes.forEach { tax ->
            AmountRow(stringResource(if (tax.included == true) R.string.receipt_tax_included else R.string.receipt_tax, tax.rate), tax.taxMinor, currency)
        }
        if (receipt.taxes.isEmpty()) receipt.taxMinor?.let { AmountRow(stringResource(R.string.receipt_tax_total), it, currency) }
        receipt.pointsUsedMinor?.takeIf { it != 0L }?.let { AmountRow(stringResource(R.string.receipt_points), -it, currency) }
        receipt.payments.forEach { payment ->
            val last4 = payment.last4?.let { stringResource(R.string.receipt_last4, it) }
            AmountRow(listOfNotNull(stringResource(payment.method.label()), payment.brand, last4).joinToString(" "), payment.amountMinor, currency)
        }
    }
}

private fun ReceiptPayment.Method.label(): Int = when (this) {
    ReceiptPayment.Method.CASH -> R.string.receipt_method_cash
    ReceiptPayment.Method.CREDIT -> R.string.receipt_method_credit
    ReceiptPayment.Method.DEBIT -> R.string.receipt_method_debit
    ReceiptPayment.Method.E_MONEY -> R.string.receipt_method_e_money
    ReceiptPayment.Method.QR -> R.string.receipt_method_qr
    ReceiptPayment.Method.TRANSIT_IC -> R.string.receipt_method_transit
    ReceiptPayment.Method.GIFT -> R.string.receipt_method_gift
    ReceiptPayment.Method.POINTS -> R.string.receipt_points
    ReceiptPayment.Method.OTHER -> R.string.receipt_method_other
}

@Composable
private fun Total(receipt: Receipt, edit: ReceiptEdit, result: CheckResult, actions: ReceiptActions) {
    val unsure = remember(receipt.unsure) { UnsureFields.of(receipt.unsure) }
    val off = (result.gap ?: 0) != 0L || result.failed.any { it == ReceiptCheck.Code.RATE_TOTAL || it == ReceiptCheck.Code.PAYMENTS || it == ReceiptCheck.Code.KOREA }
    Suspect(unsure.total || edit.totalMinor == null || off, Modifier.padding(JourneySpace.page)) {
        Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
            MinorField(
                stringResource(R.string.receipt_total), edit.totalMinor, edit.currency, { minor -> actions.onEdit { it.copy(totalMinor = minor) } },
                Modifier.testTag("receipt-total"), required = true,
            )
            CurrencyChips(edit.currency, (CURRENCIES + edit.currency).distinct(), { to -> actions.onEdit { it.withCurrency(to) } })
        }
    }
}

private val CURRENCIES = listOf("JPY", "KRW", "USD")

/** 같은 결제로 보이는 거래. 고르면 새 거래를 만들지 않고 그 거래에 붙인다. */
@Composable
private fun Matches(receipt: Receipt, choice: ConfirmChoice, actions: ReceiptActions) {
    if (receipt.transactionId != null || receipt.suggested.matches.isEmpty()) return
    Column(Modifier.padding(horizontal = JourneySpace.page).testTag("receipt-matches"), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        SectionTitle(stringResource(R.string.receipt_match_title))
        receipt.suggested.matches.forEach { match ->
            MatchRow(match, choice.matchId == match.transactionId) { actions.onChoose { it.copy(matchId = match.transactionId) } }
        }
        MatchRow(null, choice.matchId == null) { actions.onChoose { it.copy(matchId = null) } }
    }
}

@Composable
private fun MatchRow(match: MatchCandidate?, selected: Boolean, onSelect: () -> Unit) {
    val c = JourneyTheme.colors
    Row(
        Modifier.fillMaxWidth().testTag(if (match == null) "match-new" else "match").heightIn(min = 48.dp)
            .background(if (selected) c.brandWeak else c.bg, JourneyShape.button).border(1.dp, if (selected) c.brandText else c.line, JourneyShape.button)
            .selectable(selected, role = Role.RadioButton, onClick = onSelect).padding(horizontal = 16.dp, vertical = 8.dp),
        horizontalArrangement = Arrangement.spacedBy(12.dp), verticalAlignment = Alignment.CenterVertically,
    ) {
        Column(Modifier.weight(1f)) {
            val title = if (match == null) stringResource(R.string.receipt_match_none) else match.merchantName ?: stringResource(R.string.receipt_no_merchant)
            Text(title, color = c.text, style = JourneyType.bodyStrong)
            if (match != null) Text(dateText(match.bookedOn), color = c.textSub, style = JourneyType.sub)
        }
        if (match != null) AmountText(Money(match.total.minor, match.total.currency))
        if (selected) JourneyIcon(JourneyIcons.Check, contentDescription = null, size = 20.dp, tint = c.brandText)
    }
}

/** 분류, 결제 계정, 여행, 분담, 우리 부담 */
@Composable
private fun Options(receipt: Receipt, form: ReceiptForm, share: Long?, choices: ReceiptChoices, mySub: String?, actions: ReceiptActions) {
    val c = JourneyTheme.colors
    val choice = form.choice
    val private = form.edit.private
    val attaching = receipt.transactionId != null || choice.matchId != null
    Column(Modifier.padding(vertical = 8.dp)) {
        PickerRow(
            stringResource(R.string.receipt_main_category), choice.categoryId, choices.categories.filter { it.flow == "expense" }.map { it.id to it.label() },
            onSelect = { id -> actions.onChoose { it.copy(categoryId = id) } },
            icon = JourneyIcons.Bookmark, empty = stringResource(R.string.receipt_no_category), modifier = Modifier.testTag("receipt-category"),
        )
        if (!attaching) {
            PickerRow(
                stringResource(R.string.receipt_account), choice.accountId, choices.accounts.map { it.id to it.name },
                onSelect = { id -> actions.onChoose { it.copy(accountId = id) } },
                icon = JourneyIcons.Ledger, empty = stringResource(R.string.receipt_pick_account), modifier = Modifier.testTag("receipt-account"),
            )
            PickerRow(
                stringResource(R.string.receipt_trip), choice.tripId, choices.trips.map { it.id to it.title },
                onSelect = { id -> actions.onChoose { it.copy(tripId = id) } },
                icon = JourneyIcons.Trips, empty = stringResource(R.string.receipt_no_trip), none = stringResource(R.string.receipt_no_trip),
            )
        }
        Column(Modifier.padding(horizontal = JourneySpace.page), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            if (!private) {
                Text(stringResource(R.string.receipt_scope), color = c.textSub, style = JourneyType.sub)
                Chips {
                    JourneyChip(
                        stringResource(R.string.receipt_scope_shared), choice.scope == LedgerScope.SHARED,
                        { actions.onChoose { it.copy(scope = LedgerScope.SHARED) } }, Modifier.testTag("scope-shared"), JourneyIcons.Users,
                    )
                    JourneyChip(
                        stringResource(R.string.receipt_scope_mine), choice.scope == LedgerScope.PERSONAL,
                        { actions.onChoose { it.copy(scope = LedgerScope.PERSONAL) } }, Modifier.testTag("scope-personal"), JourneyIcons.User,
                    )
                }
            }
            if (mySub != null && mySub == receipt.ownerSub) {
                Text(stringResource(R.string.receipt_visibility), color = c.textSub, style = JourneyType.sub)
                VisibilityChips(private) { next -> actions.onEdit { it.copy(private = next) } }
            }
            val total = form.edit.totalMinor
            if (!attaching && !private && total != null) {
                Suspect(share != null && share > total) {
                    MinorField(
                        stringResource(R.string.receipt_our_share), share ?: total, form.edit.currency,
                        { minor -> actions.onChoose { it.copy(ourShareMinor = minor) } }, Modifier.testTag("receipt-share"),
                    )
                }
                Text(stringResource(R.string.receipt_our_share_detail), color = c.textSub, style = JourneyType.sub)
            }
        }
    }
}

@Composable
internal fun VisibilityChips(private: Boolean, onChange: (Boolean) -> Unit) = Chips {
    JourneyChip(stringResource(R.string.receipt_visible_both), !private, { onChange(false) }, Modifier.testTag("visible-both"), JourneyIcons.Users)
    JourneyChip(stringResource(R.string.receipt_private), private, { onChange(true) }, Modifier.testTag("visible-mine"), JourneyIcons.Lock)
}

/** 저장할 수 없는 이유. 저장할 수 있으면 null이다. */
private fun blocker(receipt: Receipt, form: ReceiptForm, share: Long?): Int? {
    val total = form.edit.totalMinor
    return when {
        total == null -> R.string.receipt_need_total
        form.edit.issuedOn == null -> R.string.receipt_need_date
        receipt.transactionId == null && form.choice.matchId == null && form.choice.accountId == null -> R.string.receipt_need_account
        share != null && share > total -> R.string.receipt_share_too_big
        else -> null
    }
}

@Composable
private fun OtherActions(receipt: Receipt, form: ReceiptForm, share: Long?, busy: Boolean, actions: ReceiptActions) {
    var detaching by rememberSaveable { mutableStateOf(false) }
    val ready = !busy && blocker(receipt, form, share) == null
    Chips(Modifier.padding(JourneySpace.page)) {
        JourneyButton(
            stringResource(R.string.receipt_save_total), { actions.onSave(SaveMode.TOTAL_ONLY) }, Modifier.testTag("receipt-save-total"),
            JourneyButtonStyle.Secondary, enabled = ready,
        )
        if (receipt.transactionId != null) {
            JourneyButton(
                stringResource(R.string.receipt_detach), { detaching = true }, Modifier.testTag("receipt-detach"),
                JourneyButtonStyle.Secondary, enabled = ready && form.edit.linesReady,
            )
        }
        if (receipt.reviewState != ReceiptReviewState.REJECTED) {
            JourneyButton(stringResource(R.string.receipt_exclude), actions.onExclude, Modifier.testTag("receipt-exclude"), JourneyButtonStyle.Danger, enabled = !busy)
        }
    }
    if (detaching) {
        ConfirmDialog(
            title = stringResource(R.string.receipt_detach_title),
            confirmLabel = stringResource(R.string.receipt_detach),
            onConfirm = {
                detaching = false
                actions.onSave(SaveMode.DETACH)
            },
            onDismiss = { detaching = false },
            message = stringResource(R.string.receipt_detach_detail),
        )
    }
}

/** 화면 아래에 고정한 합계와 「저장하기」 */
@Composable
private fun SaveBar(receipt: Receipt, form: ReceiptForm, share: Long?, busy: Boolean, actions: ReceiptActions) {
    val c = JourneyTheme.colors
    val reason = blocker(receipt, form, share) ?: R.string.receipt_need_items.takeIf { !form.edit.linesReady }
    val button: @Composable (Modifier) -> Unit = {
        JourneyButton(stringResource(R.string.receipt_save), { actions.onSave(SaveMode.ITEMS) }, it.testTag("receipt-save"), enabled = !busy && reason == null)
    }
    val summary: @Composable () -> Unit = {
        form.edit.totalMinor?.let { AmountText(Money(it, form.edit.currency), Modifier.testTag("receipt-bar-total"), JourneyType.title) }
        Text(stringResource(reason ?: R.string.receipt_total_detail), color = c.textSub, style = JourneyType.sub)
    }
    HorizontalDivider(color = c.line)
    val bar = Modifier.fillMaxWidth().background(c.bg).padding(horizontal = JourneySpace.page, vertical = 12.dp).padding(bottom = LocalFloatingSpace.current)
    if (isLargeText()) {
        Column(bar, verticalArrangement = Arrangement.spacedBy(8.dp)) {
            summary()
            button(Modifier.fillMaxWidth())
        }
    } else {
        Row(bar, horizontalArrangement = Arrangement.spacedBy(12.dp), verticalAlignment = Alignment.CenterVertically) {
            Column(Modifier.weight(1f)) { summary() }
            button(Modifier.width(160.dp))
        }
    }
}
