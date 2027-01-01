package com.seonology.journey.feature.ledger.receipt

import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import coil3.compose.AsyncImage
import com.seonology.journey.core.designsystem.AmountText
import com.seonology.journey.core.designsystem.JourneyButton
import com.seonology.journey.core.designsystem.JourneyButtonStyle
import com.seonology.journey.core.designsystem.JourneyCard
import com.seonology.journey.core.designsystem.JourneyIcon
import com.seonology.journey.core.designsystem.JourneyIcons
import com.seonology.journey.core.designsystem.JourneyShape
import com.seonology.journey.core.designsystem.JourneySpace
import com.seonology.journey.core.designsystem.JourneyTheme
import com.seonology.journey.core.designsystem.JourneyType
import com.seonology.journey.core.designsystem.ListRow
import com.seonology.journey.core.designsystem.LocalFloatingSpace
import com.seonology.journey.core.designsystem.StatusPill
import com.seonology.journey.core.model.Money
import com.seonology.journey.feature.ledger.R
import java.io.File

/** 전송과 인식의 상태. 읽은 영수증은 눌러서 연다. */
@Composable
internal fun ScanContent(scan: ScanView, busy: Boolean, navigation: ReceiptNavigation, actions: ReceiptActions) {
    val c = JourneyTheme.colors
    Column(
        Modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(JourneySpace.page).padding(bottom = LocalFloatingSpace.current),
        verticalArrangement = Arrangement.spacedBy(16.dp),
    ) {
        Column(Modifier.testTag("scan-status").semantics(mergeDescendants = true) { liveRegion = LiveRegionMode.Polite }, verticalArrangement = Arrangement.spacedBy(4.dp)) {
            Text(stringResource(title(scan)), color = c.text, style = JourneyType.title)
            detail(scan)?.let { Text(stringResource(it), color = c.textSub, style = JourneyType.sub) }
        }
        if (scan.photos.isNotEmpty()) Photos(scan.photos)
        if (scan.status != ScanStatus.DONE) Draft(scan.draft)
        if (scan.status == ScanStatus.DONE) {
            scan.receiptIds.forEachIndexed { index, id ->
                ListRow(
                    stringResource(R.string.receipt_scan_open, index + 1), Modifier.testTag("scan-receipt"), icon = JourneyIcons.Receipt,
                    trailing = { JourneyIcon(JourneyIcons.ChevronRight, null, size = 20.dp, tint = c.iconSoft) }, onClick = { navigation.onReceipt(id) },
                )
            }
        }
        ScanActions(scan, busy, navigation, actions)
    }
}

private fun title(scan: ScanView): Int = when (scan.status) {
    ScanStatus.WAITING -> R.string.receipt_scan_waiting
    ScanStatus.READING -> R.string.receipt_scan_reading
    ScanStatus.DONE -> when {
        scan.receiptIds.isNotEmpty() -> R.string.receipt_scan_done
        scan.booking -> R.string.receipt_scan_booking
        else -> R.string.receipt_scan_nothing
    }

    ScanStatus.READ_FAILED -> R.string.receipt_scan_read_failed
    ScanStatus.SEND_FAILED -> R.string.receipt_scan_send_failed
}

private fun detail(scan: ScanView): Int? = when (scan.status) {
    ScanStatus.READ_FAILED -> when (scan.failureCode) {
        "MODEL_UNAVAILABLE" -> R.string.receipt_failure_model
        "IMAGE_UNREADABLE" -> R.string.receipt_failure_image
        else -> R.string.receipt_failure_other
    }

    ScanStatus.SEND_FAILED -> if (scan.duplicateOf != null) R.string.receipt_failure_duplicate else null
    else -> null
}

@Composable
private fun Photos(paths: List<String>) = Row(Modifier.horizontalScroll(rememberScrollState()), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
    paths.forEachIndexed { index, path ->
        AsyncImage(
            File(path), stringResource(R.string.receipt_original_page, index + 1), Modifier.size(120.dp, 160.dp).clip(JourneyShape.cell),
            contentScale = ContentScale.Crop,
        )
    }
}

/** 휴대폰이 읽은 값. 사용자가 고친 칸에는 「임시」를 붙이지 않는다. */
@Composable
private fun Draft(draft: DraftFields) {
    val rows = listOf(
        Triple(DraftField.TOTAL, R.string.receipt_total, null),
        Triple(DraftField.DATE, R.string.receipt_date, draft.issuedOn?.let { dateText(it) }),
        Triple(DraftField.MERCHANT, R.string.receipt_merchant, draft.merchantName),
        Triple(DraftField.PHONE, R.string.receipt_phone, draft.phone),
    ).filter { (field, _, text) -> if (field == DraftField.TOTAL) draft.totalMinor != null else !text.isNullOrBlank() }
    if (rows.isEmpty()) return
    val c = JourneyTheme.colors
    JourneyCard {
        Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
            rows.forEach { (field, label, text) ->
                Column(verticalArrangement = Arrangement.spacedBy(2.dp)) {
                    Chips {
                        Text(stringResource(label), color = c.textSub, style = JourneyType.sub)
                        if (draft.isProvisional(field)) StatusPill(stringResource(R.string.receipt_provisional), Modifier.testTag("provisional"))
                    }
                    if (text == null) AmountText(Money(draft.totalMinor ?: 0, draft.currency)) else Text(text, color = c.text, style = JourneyType.bodyStrong)
                }
            }
        }
    }
}

@Composable
private fun ScanActions(scan: ScanView, busy: Boolean, navigation: ReceiptNavigation, actions: ReceiptActions) = Chips {
    when (scan.status) {
        ScanStatus.READ_FAILED -> {
            JourneyButton(stringResource(R.string.receipt_retry), actions.onRetryScan, Modifier.testTag("scan-retry"), icon = JourneyIcons.Refresh, enabled = !busy)
            JourneyButton(stringResource(R.string.receipt_shoot_again), navigation.onCapture, style = JourneyButtonStyle.Secondary, icon = JourneyIcons.Camera)
            JourneyButton(stringResource(R.string.receipt_manual), navigation.onManual, Modifier.testTag("scan-manual"), JourneyButtonStyle.Secondary)
            Discard(busy, actions)
        }

        ScanStatus.SEND_FAILED -> {
            val label = if (scan.duplicateOf == null) R.string.receipt_resend else R.string.receipt_send_anyway
            JourneyButton(stringResource(label), actions.onResend, Modifier.testTag("scan-resend"), enabled = !busy)
            scan.duplicateOf?.let { id ->
                JourneyButton(stringResource(R.string.receipt_duplicate_open), { navigation.onReceipt(id) }, style = JourneyButtonStyle.Secondary)
            }
            Discard(busy, actions)
        }

        ScanStatus.DONE -> if (scan.receiptIds.isEmpty()) Discard(busy, actions) else Unit
        ScanStatus.WAITING, ScanStatus.READING -> Unit
    }
}

@Composable
private fun Discard(busy: Boolean, actions: ReceiptActions) =
    JourneyButton(stringResource(R.string.receipt_discard), actions.onDiscardScan, Modifier.testTag("scan-discard"), JourneyButtonStyle.Ghost, JourneyIcons.Trash, enabled = !busy)
