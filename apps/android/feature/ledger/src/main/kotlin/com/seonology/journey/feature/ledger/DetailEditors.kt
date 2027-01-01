package com.seonology.journey.feature.ledger

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import com.seonology.journey.api.model.LedgerScope
import com.seonology.journey.api.model.Transaction
import com.seonology.journey.core.designsystem.JourneyButton
import com.seonology.journey.core.designsystem.JourneyButtonStyle
import com.seonology.journey.core.designsystem.JourneyIconButton
import com.seonology.journey.core.designsystem.JourneyIcons
import com.seonology.journey.core.designsystem.JourneySheet
import com.seonology.journey.core.designsystem.JourneyTheme
import com.seonology.journey.core.designsystem.JourneyType
import com.seonology.journey.core.designsystem.ListRow
import com.seonology.journey.core.designsystem.StatusPill
import com.seonology.journey.core.model.Money
import com.seonology.journey.core.network.patchBody
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import java.time.LocalDate
import java.time.LocalTime
import java.time.OffsetDateTime
import java.time.ZoneId
import kotlin.math.abs

/** 거래 상세에서 고른 한 칸의 편집 시트. [onSave]에는 바뀐 칸만 넘긴다. */
@Composable
internal fun DetailEditor(edit: DetailEdit, book: LedgerBook, transaction: Transaction, onDismiss: () -> Unit, onSave: (JsonObject) -> Unit) {
    when (edit) {
        DetailEdit.AMOUNT -> AmountEditor(book, transaction, onDismiss, onSave)
        DetailEdit.MERCHANT -> TextEditor(R.string.ledger_merchant, transaction.merchantName.orEmpty(), 1, onDismiss) { onSave(TransactionEdits.merchant(it)) }
        DetailEdit.CATEGORY -> CategoryEditor(book, transaction, onDismiss, onSave)
        DetailEdit.ACCOUNT -> AccountEditor(book, transaction, onDismiss, onSave)
        DetailEdit.SHARE -> ShareEditor(book, transaction, onDismiss, onSave)
        DetailEdit.TIME -> TimeEditor(transaction, onDismiss, onSave)
        DetailEdit.TRIP -> TripSheet(book, transaction.tripId, { onSave(patchBody("trip_id" to text(it))) }, onDismiss, none = stringResource(R.string.ledger_no_trip))
        DetailEdit.NOTE -> TextEditor(R.string.ledger_note, transaction.note.orEmpty(), 3, onDismiss) { onSave(patchBody("note" to text(it))) }
        DetailEdit.VISIBILITY -> ChoiceSheet(
            stringResource(R.string.ledger_visibility),
            listOf(
                Choice("shared", stringResource(R.string.ledger_visible_both), JourneyIcons.Users),
                Choice("private", stringResource(R.string.ledger_private), JourneyIcons.Lock, stringResource(R.string.ledger_private_hint)),
            ),
            transaction.visibility.value, { onSave(TransactionFields.visibility(it == "private")) }, onDismiss,
        )
    }
}

/** 저장 버튼이 맨 아래에 있는 편집 시트 */
@Composable
internal fun EditSheet(title: String, dirty: Boolean, ready: Boolean, onDismiss: () -> Unit, onSave: () -> Unit, content: @Composable () -> Unit) {
    JourneySheet(onDismiss, title = title, dirty = dirty) {
        Column(Modifier.weight(1f, fill = false).verticalScroll(rememberScrollState()), Arrangement.spacedBy(12.dp)) { content() }
        SaveButton(onSave, enabled = ready)
    }
}

@Composable
private fun TextEditor(label: Int, value: String, lines: Int, onDismiss: () -> Unit, onSave: (String) -> Unit) {
    var text by rememberSaveable { mutableStateOf(value) }
    EditSheet(stringResource(label), text != value, text != value, onDismiss, { onSave(text) }) {
        LedgerField(stringResource(label), text, { text = it }, Modifier.testTag("edit-text"), lines = lines)
    }
}

/** 금액과 통화. 환율이 없는 통화는 엔 금액을 함께 받고 엔 계정에만 저장한다. */
@Composable
private fun AmountEditor(book: LedgerBook, transaction: Transaction, onDismiss: () -> Unit, onSave: (JsonObject) -> Unit) {
    val before = Money(transaction.total.minor, transaction.total.currency)
    val start = MoneyPad.of(before)
    var text by rememberSaveable { mutableStateOf(start) }
    var currency by rememberSaveable { mutableStateOf(before.currency) }
    var yenText by rememberSaveable { mutableStateOf(if (Currencies.needsYen(before.currency)) MoneyPad.of(Money(transaction.baseMinorJpy, Money.JPY)) else "") }
    val transfer = transaction.type.value == "transfer"
    val account = transaction.propertyEntries.first()
    val manual = Currencies.needsYen(currency)
    val yen = if (manual) MoneyPad.value(yenText, Money.JPY)?.takeIf { it > 0 } else null
    val wrongAccount = manual && book.account(account.accountId)?.currency != Money.JPY
    val minor = MoneyPad.value(text, currency)?.takeIf { it > 0 }
    val changed = text != start || currency != before.currency || manual && yen != null && yen != transaction.baseMinorJpy
    EditSheet(
        stringResource(R.string.ledger_amount), changed, changed && minor != null && !wrongAccount && (!manual || yen != null), onDismiss,
        {
            val money = Money(minor!!, currency)
            onSave(
                if (transfer) {
                    val (from, to) = transaction.propertyEntries.sortedBy { it.amountMinor }.map { it.accountId }
                    TransactionEdits.transfer(money, from, to)
                } else {
                    // 계정이 그대로이므로 계정 칸은 보내지 않는다. 상대가 계정을 바꿨어도 두 변경이 함께 남는다.
                    val paid = if (manual) TransactionFields.paidFrom(transaction.type.value, money, account.accountId, yen) else emptyMap()
                    JsonObject(mapOf("total" to TransactionFields.total(money)) + paid)
                },
            )
        },
    ) {
        MoneyInput(
            text, currency, { text = it },
            {
                currency = it
                text = MoneyPad.fit(text, it)
            },
            currencies = if (transfer) listOf(before.currency) else Currencies.ALL,
        )
        if (manual) {
            Text(stringResource(R.string.ledger_yen_hint, currency), color = JourneyTheme.colors.textSub, style = JourneyType.sub)
            MoneyField(stringResource(R.string.ledger_yen), yenText, Money.JPY, { yenText = it }, Modifier.testTag("edit-yen"))
        }
    }
}

/** 나눈 분류 한 줄의 입력값 */
private data class PartInput(val categoryId: String?, val text: String, val receiptItemId: String? = null, val memo: String? = null)

/** 분류를 하나로 바꾸거나 여러 개로 나눈다. 나눈 금액의 합이 거래의 금액과 같아야 저장할 수 있다. */
@Composable
private fun CategoryEditor(book: LedgerBook, transaction: Transaction, onDismiss: () -> Unit, onSave: (JsonObject) -> Unit) {
    val total = Money(transaction.total.minor, transaction.total.currency)
    val start = remember {
        transaction.splits.map { PartInput(it.categoryId, MoneyPad.of(Money(abs(it.amountMinor), it.currency)), it.receiptItemId, it.memo) }
            .ifEmpty { listOf(PartInput(null, MoneyPad.of(total))) }
    }
    val parts = remember { mutableStateListOf<PartInput>().apply { addAll(start) } }
    var choosing by rememberSaveable { mutableStateOf<Int?>(null) }
    var learn by rememberSaveable { mutableStateOf(false) }
    val many = parts.size > 1
    val amounts = parts.map { MoneyPad.value(it.text, total.currency)?.takeIf { minor -> minor > 0 } }
    val rest = total.minor - amounts.sumOf { it ?: 0 }
    val canLearn = !many && transaction.visibility == Transaction.Visibility.SHARED && !transaction.merchantName.isNullOrBlank() && transaction.type.value != "income"
    val changed = parts.toList() != start || learn
    val ready = changed && parts.all { it.categoryId != null } && (!many || rest == 0L && amounts.all { it != null })
    EditSheet(
        stringResource(R.string.ledger_category), changed, ready, onDismiss,
        {
            val type = transaction.type.value
            onSave(
                if (many) {
                    TransactionFields.splits(type, parts.mapIndexed { i, part -> SplitPart(part.categoryId, amounts[i]!!, part.receiptItemId, part.memo) })
                } else {
                    val fields = TransactionFields.category(type, total, parts.single().categoryId!!, wasSplit = transaction.splits.size > 1)
                    if (learn && canLearn) JsonObject(fields + ("learn" to JsonPrimitive(true))) else fields
                },
            )
        },
    ) {
        parts.forEachIndexed { index, part ->
            Column(Modifier.testTag("part-$index")) {
                ListRow(
                    if (many) stringResource(R.string.ledger_part, index + 1) else stringResource(R.string.ledger_category), Modifier.testTag("part-category-$index"),
                    subtitle = part.categoryId?.let { book.categoryName(it) } ?: stringResource(R.string.ledger_choose), icon = book.categoryIcon(part.categoryId),
                    trailing = if (many) {
                        { JourneyIconButton(JourneyIcons.Trash, stringResource(R.string.ledger_part_remove, index + 1), { parts.removeAt(index) }) }
                    } else {
                        null
                    },
                    onClick = { choosing = index },
                )
                if (many) {
                    MoneyField(
                        stringResource(R.string.ledger_amount), part.text, total.currency, { parts[index] = part.copy(text = it) }, Modifier.testTag("part-amount-$index"),
                    )
                }
            }
        }
        JourneyButton(
            stringResource(R.string.ledger_part_add), { parts += PartInput(null, if (rest > 0) MoneyPad.of(Money(rest, total.currency)) else "") },
            Modifier.testTag("part-add"), JourneyButtonStyle.Secondary, JourneyIcons.Plus,
        )
        if (many) {
            Fact(stringResource(R.string.ledger_part_rest), Modifier.testTag("part-rest")) { FactAmount(rest, total.currency, over = rest != 0L) }
        }
        if (canLearn) SwitchRow(stringResource(R.string.ledger_learn), learn, { learn = it }, Modifier.testTag("learn"))
    }
    choosing?.let { index ->
        CategorySheet(
            book, if (transaction.type.value == "income") setOf("income") else SPENDING_FLOWS, parts.getOrNull(index)?.categoryId,
            { id ->
                if (index < parts.size) parts[index] = parts[index].copy(categoryId = id)
                choosing = null
            },
            { choosing = null },
        )
    }
}

@Composable
private fun AccountEditor(book: LedgerBook, transaction: Transaction, onDismiss: () -> Unit, onSave: (JsonObject) -> Unit) {
    if (transaction.type.value == "transfer") return TransferEditor(book, transaction, onDismiss, onSave)
    val current = transaction.propertyEntries.single().accountId
    val manual = Currencies.needsYen(transaction.total.currency)
    val money = Money(transaction.total.minor, transaction.total.currency)
    AccountSheet(
        EntryDefaults.accounts(money.currency, book), current,
        { id ->
            when (id) {
                null, current -> onDismiss()
                else -> onSave(JsonObject(TransactionFields.paidFrom(transaction.type.value, money, id, transaction.baseMinorJpy.takeIf { manual })))
            }
        },
        onDismiss,
    )
}

/** 보낸 계정과 받은 계정. 통화가 같은 계정끼리만 바꾼다. */
@Composable
private fun TransferEditor(book: LedgerBook, transaction: Transaction, onDismiss: () -> Unit, onSave: (JsonObject) -> Unit) {
    val (oldFrom, oldTo) = transaction.propertyEntries.sortedBy { it.amountMinor }.map { it.accountId }
    var from by rememberSaveable { mutableStateOf(oldFrom) }
    var to by rememberSaveable { mutableStateOf(oldTo) }
    var choosing by rememberSaveable { mutableStateOf<String?>(null) }
    val currency = book.account(oldFrom)?.currency
    val changed = from != oldFrom || to != oldTo
    EditSheet(
        stringResource(R.string.ledger_account), changed, changed && from != to, onDismiss,
        { onSave(TransactionEdits.transfer(Money(transaction.total.minor, transaction.total.currency), from, to)) },
    ) {
        ListRow(stringResource(R.string.ledger_from_account), subtitle = book.accountName(from), icon = JourneyIcons.Upload, onClick = { choosing = "from" })
        ListRow(stringResource(R.string.ledger_to_account), subtitle = book.accountName(to), icon = JourneyIcons.Download, onClick = { choosing = "to" })
    }
    if (choosing != null) {
        AccountSheet(
            book.payable.filter { it.currency == currency }, if (choosing == "from") from else to,
            { id ->
                if (id != null) if (choosing == "from") from = id else to = id
                choosing = null
            },
            { choosing = null },
        )
    }
}

/** 누가 쓴 지출인지와 부담 비율. 비율을 바꾸지 않으면 서버가 가구 설정의 비율을 쓴다. */
@Composable
private fun ShareEditor(book: LedgerBook, transaction: Transaction, onDismiss: () -> Unit, onSave: (JsonObject) -> Unit) {
    val me = book.me
    val partner = book.partner
    val saved = transaction.shares.associate { it.userSub to it.shareBps }
    val before = if (transaction.scope == LedgerScope.SHARED) OURS else (transaction.beneficiarySub ?: me).orEmpty()
    val startShare = MoneyPad.percent(saved[me] ?: book.shareBps[me] ?: HALF)
    var owner by rememberSaveable { mutableStateOf(before) }
    var percent by rememberSaveable { mutableStateOf(startShare) }
    val mine = MoneyPad.bps(percent)
    val changed = owner != before || owner == OURS && percent != startShare
    EditSheet(
        stringResource(R.string.ledger_share), changed, changed && (owner != OURS || mine != null), onDismiss,
        {
            val bps = if (percent != startShare && mine != null && me != null && partner != null) mapOf(me to mine, partner to WHOLE - mine) else emptyMap()
            onSave(if (owner == OURS) TransactionFields.ours(bps) else TransactionFields.personal(owner.ifEmpty { null }))
        },
    ) {
        Choices(
            listOfNotNull(
                OURS to stringResource(R.string.ledger_scope_ours), me.orEmpty() to stringResource(R.string.ledger_scope_me),
                partner?.let { it to stringResource(R.string.ledger_partner) },
            ),
            owner, { owner = it },
        )
        if (owner == OURS && me != null && partner != null) {
            LedgerField(
                stringResource(R.string.ledger_my_share), percent, { percent = it }, Modifier.testTag("my-share"), keyboard = KeyboardType.Decimal,
                error = if (mine == null) stringResource(R.string.ledger_percent_invalid) else null,
            )
            if (mine != null) StatusPill(stringResource(R.string.ledger_partner_share, MoneyPad.percent(WHOLE - mine)))
        }
    }
}

@Composable
private fun TimeEditor(transaction: Transaction, onDismiss: () -> Unit, onSave: (JsonObject) -> Unit) {
    val zone = transaction.occurredTz
    val start = remember(transaction.occurredAt) {
        runCatching { OffsetDateTime.parse(transaction.occurredAt).atZoneSameInstant(ZoneId.of(zone)).toLocalDateTime() }.getOrNull()
            ?: LocalDate.parse(transaction.bookedOn).atTime(LocalTime.NOON)
    }
    var at by remember { mutableStateOf(start) }
    EditSheet(
        stringResource(R.string.ledger_occurred), at != start, at != start, onDismiss,
        { onSave(TransactionFields.occurred(at.toLocalDate(), at.toLocalTime(), zone)) },
    ) {
        DateRow(stringResource(R.string.ledger_date), at.toLocalDate(), { at = it.atTime(at.toLocalTime()) })
        TimeRow(stringResource(R.string.ledger_time), at.toLocalTime(), { at = at.toLocalDate().atTime(it) })
    }
}

private const val OURS = "ours"
internal const val HALF = 5_000
internal const val WHOLE = 10_000
