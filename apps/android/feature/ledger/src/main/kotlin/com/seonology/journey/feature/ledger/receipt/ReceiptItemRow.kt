package com.seonology.journey.feature.ledger.receipt

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.selection.toggleable
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import com.seonology.journey.api.model.ReceiptItem
import com.seonology.journey.api.model.ReceiptPageImage
import com.seonology.journey.core.database.CategoryRow
import com.seonology.journey.core.designsystem.AmountText
import com.seonology.journey.core.designsystem.JourneyButton
import com.seonology.journey.core.designsystem.JourneyButtonStyle
import com.seonology.journey.core.designsystem.JourneyIcon
import com.seonology.journey.core.designsystem.JourneyIcons
import com.seonology.journey.core.designsystem.JourneySpace
import com.seonology.journey.core.designsystem.JourneyTheme
import com.seonology.journey.core.designsystem.JourneyType
import com.seonology.journey.core.designsystem.StatusPill
import com.seonology.journey.core.designsystem.StatusTone
import com.seonology.journey.core.model.Money
import com.seonology.journey.feature.ledger.R
import kotlin.math.abs

/** 품목에서 할 수 있는 동작 */
internal class ItemActions(
    /** 펼치고 원본의 해당 줄을 보여 준다. */
    val onToggle: () -> Unit,
    val onChange: ((EditLine) -> EditLine) -> Unit,
    val onSplit: () -> Unit,
    val onRemove: () -> Unit,
)

/** 원본의 줄 조각을 그릴 때 필요한 것. 사진이 한 장일 때만 줄의 위치를 어림할 수 있다. */
internal data class ItemOriginal(val receiptId: String, val page: ReceiptPageImage, val count: Int)

@Composable
internal fun ItemRow(
    line: EditLine,
    item: ReceiptItem?,
    currency: String,
    categories: List<CategoryRow>,
    original: ItemOriginal?,
    open: Boolean,
    suspect: Boolean,
    /** 넓은 화면은 옆의 원본을 움직이므로 조각을 크게 보여 주지 않는다. */
    showCrop: Boolean,
    actions: ItemActions,
    modifier: Modifier = Modifier,
) {
    val c = JourneyTheme.colors
    Suspect(suspect, modifier.fillMaxWidth()) {
        Column {
            Row(
                Modifier.fillMaxWidth().testTag("item-row").clickable(role = Role.Button, onClick = actions.onToggle)
                    .heightIn(min = 76.dp).padding(horizontal = JourneySpace.page, vertical = 12.dp),
                horizontalArrangement = Arrangement.spacedBy(12.dp), verticalAlignment = Alignment.CenterVertically,
            ) {
                if (original != null && !isLargeText()) {
                    OriginalCrop(original.receiptId, original.page, line.line, original.count, Modifier.size(72.dp, 56.dp))
                }
                Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                    ItemSummary(line, item, currency, categories)
                    if (isLargeText()) ItemAmount(line, currency)
                }
                if (!isLargeText()) ItemAmount(line, currency)
                JourneyIcon(if (open) JourneyIcons.ChevronUp else JourneyIcons.ChevronDown, contentDescription = null, size = 20.dp, tint = c.iconSoft)
            }
            if (open) ItemEditor(line, currency, categories, original.takeIf { showCrop }, actions)
        }
    }
}

@Composable
private fun ItemAmount(line: EditLine, currency: String) {
    if (line.amountMinor == null) Text("-", color = JourneyTheme.colors.textSub, style = JourneyType.bodyStrong) else AmountText(Money(line.net, currency))
}

@Composable
private fun ItemSummary(line: EditLine, item: ReceiptItem?, currency: String, categories: List<CategoryRow>) {
    val c = JourneyTheme.colors
    val korean = line.nameKo.takeUnless { isJapanese() }
    Text(
        (korean ?: line.nameRaw).ifBlank { stringResource(R.string.receipt_item_no_name) },
        color = c.text, style = JourneyType.bodyStrong,
    )
    if (korean != null) Text(line.nameRaw, color = c.textSub, style = JourneyType.sub)
    ReceiptChecks.priceChange(line, item, currency)?.let { change ->
        val label = when {
            change == 0L -> R.string.receipt_price_same
            change > 0 -> R.string.receipt_price_up
            else -> R.string.receipt_price_down
        }
        Row(horizontalArrangement = Arrangement.spacedBy(4.dp)) {
            Text(stringResource(label), color = c.textSub, style = JourneyType.sub)
            if (change != 0L) AmountText(Money(abs(change), currency), style = JourneyType.sub, color = c.textSub)
        }
    }
    Chips {
        val category = categories.find { it.id == line.categoryId }
        StatusPill(category?.label() ?: stringResource(R.string.receipt_no_category))
        if (!line.ours) StatusPill(stringResource(R.string.receipt_item_not_ours), tone = StatusTone.Brand)
    }
}

@Composable
private fun ItemEditor(line: EditLine, currency: String, categories: List<CategoryRow>, original: ItemOriginal?, actions: ItemActions) {
    val c = JourneyTheme.colors
    Column(Modifier.fillMaxWidth().padding(bottom = 16.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
        if (original != null) {
            OriginalCrop(
                original.receiptId, original.page, line.line, original.count,
                Modifier.fillMaxWidth().padding(horizontal = JourneySpace.page).height(CropHeight).testTag("item-crop"), percent = 120,
            )
        }
        PickerRow(
            stringResource(R.string.receipt_category), line.categoryId, categories.map { it.id to it.label() },
            onSelect = { id -> actions.onChange { it.copy(categoryId = id) } },
            icon = JourneyIcons.Bookmark, empty = stringResource(R.string.receipt_no_category), modifier = Modifier.testTag("item-category"),
        )
        Column(Modifier.padding(horizontal = JourneySpace.page), verticalArrangement = Arrangement.spacedBy(12.dp)) {
            ReceiptField(stringResource(R.string.receipt_item_name), line.nameRaw, { text -> actions.onChange { it.copy(nameRaw = text) } }, error = line.nameRaw.isBlank())
            MinorField(
                stringResource(R.string.receipt_item_amount), line.amountMinor, currency, { minor -> actions.onChange { it.copy(amountMinor = minor) } },
                Modifier.testTag("item-amount"), required = true,
            )
            MinorField(stringResource(R.string.receipt_item_discount), line.discountMinor, currency, { minor -> actions.onChange { it.copy(discountMinor = minor) } })
            ReceiptField(
                stringResource(R.string.receipt_item_quantity), line.quantity.orEmpty(),
                { text -> actions.onChange { it.copy(quantity = text.ifBlank { null }) } },
                error = line.quantity?.let { ReceiptChecks.quantity(it) == null } == true, keyboard = KeyboardType.Decimal,
            )
            MinorField(stringResource(R.string.receipt_item_price), line.unitPriceMinor, currency, { minor -> actions.onChange { it.copy(unitPriceMinor = minor) } })
            Row(
                Modifier.fillMaxWidth().testTag("item-ours").heightIn(min = JourneySpace.touch)
                    .toggleable(line.ours, role = Role.Switch) { ours -> actions.onChange { it.copy(ours = ours) } },
                horizontalArrangement = Arrangement.spacedBy(12.dp), verticalAlignment = Alignment.CenterVertically,
            ) {
                Text(stringResource(R.string.receipt_item_ours), Modifier.weight(1f), color = c.text, style = JourneyType.body)
                Switch(line.ours, onCheckedChange = null)
            }
            Chips {
                JourneyButton(
                    stringResource(R.string.receipt_item_split), actions.onSplit, Modifier.testTag("item-split"), JourneyButtonStyle.Secondary,
                    enabled = line.amountMinor?.let { abs(it) >= 2 } == true,
                )
                JourneyButton(stringResource(R.string.receipt_item_remove), actions.onRemove, Modifier.testTag("item-remove"), JourneyButtonStyle.Ghost, JourneyIcons.Trash)
            }
        }
    }
}
