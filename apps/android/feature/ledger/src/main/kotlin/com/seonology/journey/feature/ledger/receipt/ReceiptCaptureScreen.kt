package com.seonology.journey.feature.ledger.receipt

import android.app.Activity
import android.net.Uri
import androidx.activity.compose.BackHandler
import androidx.activity.compose.LocalActivity
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.IntentSenderRequest
import androidx.activity.result.PickVisualMediaRequest
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.background
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawingPadding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import androidx.core.net.toUri
import androidx.hilt.lifecycle.viewmodel.compose.hiltViewModel
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import coil3.compose.AsyncImage
import com.google.mlkit.vision.documentscanner.GmsDocumentScanningResult
import com.seonology.journey.api.model.ReceiptSource
import com.seonology.journey.core.designsystem.ConfirmDialog
import com.seonology.journey.core.designsystem.EmptyState
import com.seonology.journey.core.designsystem.JourneyButton
import com.seonology.journey.core.designsystem.JourneyButtonStyle
import com.seonology.journey.core.designsystem.JourneyCard
import com.seonology.journey.core.designsystem.JourneyIconButton
import com.seonology.journey.core.designsystem.JourneyIcons
import com.seonology.journey.core.designsystem.JourneyShape
import com.seonology.journey.core.designsystem.JourneySpace
import com.seonology.journey.core.designsystem.JourneyTheme
import com.seonology.journey.core.designsystem.JourneyType
import com.seonology.journey.feature.ledger.R
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.launch
import java.io.File
import com.seonology.journey.core.designsystem.R as Design

private enum class Stage { SCANNER, CAMERA, DRAFT }

/**
 * 영수증 촬영. 열면 문서 스캐너가 바로 뜨고, 스캐너를 쓸 수 없는 휴대폰에서는 앱 카메라를 연다.
 * [onClose]는 저장이 끝났거나 사용자가 닫을 때 부른다. 이때는 전송 예약까지 끝나 있어 앱을 꺼도 된다.
 */
@Composable
fun ReceiptCaptureRoute(
    tripId: String?,
    onClose: () -> Unit,
    modifier: Modifier = Modifier,
    viewModel: ReceiptCaptureViewModel = hiltViewModel<ReceiptCaptureViewModel, ReceiptCaptureViewModel.Factory>(creationCallback = { it.create(tripId) }),
) {
    val state by viewModel.state.collectAsStateWithLifecycle()
    val activity = LocalActivity.current
    val scope = rememberCoroutineScope()
    var stage by rememberSaveable { mutableStateOf(Stage.SCANNER) }
    /** 스캐너를 쓸 수 없는 휴대폰. 한 번 확인하면 다음부터 카메라를 바로 연다. */
    var noScanner by rememberSaveable { mutableStateOf(false) }
    var scanning by rememberSaveable { mutableStateOf(false) }
    var continued by rememberSaveable { mutableStateOf(false) }

    /** 찍지 않고 스캐너를 닫았을 때. 보여 줄 것이 없으면 화면도 닫는다. */
    fun cancelled() {
        if (state.receipts.isEmpty() && !state.importing && state.failed.isEmpty()) onClose() else stage = Stage.DRAFT
    }

    val scanner = rememberLauncherForActivityResult(ActivityResultContracts.StartIntentSenderForResult()) { result ->
        scanning = false
        val pages = result.data?.takeIf { result.resultCode == Activity.RESULT_OK }?.let { GmsDocumentScanningResult.fromActivityResultIntent(it) }?.pages.orEmpty()
        if (pages.isEmpty()) {
            cancelled()
        } else {
            stage = Stage.DRAFT
            viewModel.add(pages.map { it.imageUri }, ReceiptSource.CAMERA, continued)
        }
    }
    val gallery = rememberLauncherForActivityResult(ActivityResultContracts.PickMultipleVisualMedia(ReceiptScanner.PAGE_LIMIT)) { uris: List<Uri> ->
        if (uris.isNotEmpty()) {
            stage = Stage.DRAFT
            viewModel.add(uris, ReceiptSource.GALLERY, continued)
        }
    }

    fun shoot(more: Boolean) {
        continued = more
        if (noScanner || activity == null) {
            stage = Stage.CAMERA
            return
        }
        stage = Stage.SCANNER
        scanning = true
        scope.launch {
            try {
                scanner.launch(IntentSenderRequest.Builder(ReceiptScanner.client().getStartScanIntent(activity).await()).build())
            } catch (e: CancellationException) {
                throw e
            } catch (_: Exception) {
                // 메모리가 작거나 Play 서비스가 없는 휴대폰, 모듈을 아직 받지 못한 경우
                scanning = false
                noScanner = true
                stage = Stage.CAMERA
            }
        }
    }
    LaunchedEffect(Unit) { if (stage == Stage.SCANNER && !scanning) shoot(more = false) }

    when (stage) {
        // 스캐너가 뜨기 전과 뒤에 잠깐 보인다.
        Stage.SCANNER -> {
            BackHandler(onBack = ::cancelled)
            Box(modifier.fillMaxSize().background(JourneyTheme.colors.bg), contentAlignment = Alignment.Center) {
                EmptyState(stringResource(R.string.receipt_scanner_opening), icon = JourneyIcons.Camera)
            }
        }

        Stage.CAMERA -> {
            BackHandler(onBack = ::cancelled)
            ReceiptCamera(
                taken = state.receipts.sumOf { it.pages.size }, continued = continued, onContinued = { continued = it },
                onPhoto = { file: File -> viewModel.add(listOf(file.toUri()), ReceiptSource.CAMERA, continued) },
                onGallery = { gallery.launch(PickVisualMediaRequest(ActivityResultContracts.PickVisualMedia.ImageOnly)) },
                onDone = { stage = Stage.DRAFT }, onClose = ::cancelled, modifier = modifier,
            )
        }

        Stage.DRAFT -> ReceiptDraftScreen(
            state,
            CaptureActions(
                onShoot = ::shoot, onEdit = viewModel::editField, onJoin = viewModel::joinPrevious, onRemove = viewModel::remove, onPrivate = viewModel::setPrivate,
                onSave = { viewModel.save(onClose) }, onDiscard = { viewModel.discardAll(onClose) }, onResend = viewModel::resend, onDiscardFailed = viewModel::discardFailed,
            ),
            modifier,
        )
    }
}

internal class CaptureActions(
    /** true이면 「이어서 찍기」 */
    val onShoot: (continued: Boolean) -> Unit = {},
    val onEdit: (id: String, field: DraftField, change: DraftFields.() -> DraftFields) -> Unit = { _, _, _ -> },
    val onJoin: (id: String) -> Unit = {},
    val onRemove: (id: String) -> Unit = {},
    val onPrivate: (Boolean) -> Unit = {},
    val onSave: () -> Unit = {},
    val onDiscard: () -> Unit = {},
    val onResend: (id: String) -> Unit = {},
    val onDiscardFailed: (id: String) -> Unit = {},
)

/** 촬영 직후. 휴대폰이 읽은 값을 보여 주고, 기다리지 않고 저장하게 한다. */
@Composable
internal fun ReceiptDraftScreen(state: CaptureUiState, actions: CaptureActions, modifier: Modifier = Modifier) {
    val c = JourneyTheme.colors
    var asking by rememberSaveable { mutableStateOf(false) }
    fun close() {
        if (state.receipts.isEmpty()) actions.onDiscard() else asking = true
    }
    BackHandler(onBack = ::close)
    Column(modifier.fillMaxSize().background(c.bg).safeDrawingPadding(), horizontalAlignment = Alignment.CenterHorizontally) {
        Row(Modifier.fillMaxWidth().heightIn(min = 64.dp).padding(horizontal = 4.dp), verticalAlignment = Alignment.CenterVertically) {
            JourneyIconButton(JourneyIcons.Close, stringResource(Design.string.action_close), ::close, Modifier.testTag("draft-close"), tint = c.text)
            Text(
                stringResource(R.string.receipt_draft_title, state.receipts.size), Modifier.weight(1f).padding(horizontal = 8.dp).semantics { heading() },
                color = c.text, style = JourneyType.title,
            )
        }
        Column(
            Modifier.weight(1f).widthIn(max = 640.dp).imePadding().verticalScroll(rememberScrollState()).padding(JourneySpace.page),
            verticalArrangement = Arrangement.spacedBy(16.dp),
        ) {
            Column(Modifier.semantics { liveRegion = LiveRegionMode.Polite }) {
                if (state.importing) Text(stringResource(R.string.receipt_importing), color = c.textSub, style = JourneyType.sub)
                if (state.unreadable > 0) Text(stringResource(R.string.receipt_unreadable, state.unreadable), color = c.error, style = JourneyType.sub)
            }
            state.receipts.forEachIndexed { index, receipt ->
                key(receipt.id) { DraftCard(receipt, receipt.id in state.reading, first = index == 0, last = index == state.receipts.lastIndex, actions) }
            }
            if (state.receipts.isNotEmpty()) {
                Text(stringResource(R.string.receipt_visibility), color = c.textSub, style = JourneyType.sub)
                VisibilityChips(state.private, actions.onPrivate)
            }
            state.failed.forEach { FailedCard(it, actions) }
        }
        HorizontalDivider(color = c.line)
        val more: @Composable (Modifier) -> Unit = {
            JourneyButton(stringResource(R.string.receipt_shoot_more), { actions.onShoot(false) }, it.testTag("draft-more"), JourneyButtonStyle.Secondary, JourneyIcons.Camera)
        }
        val save: @Composable (Modifier) -> Unit = {
            JourneyButton(stringResource(Design.string.action_save), actions.onSave, it.testTag("draft-save"), enabled = state.canSave)
        }
        if (isLargeText()) {
            Column(Modifier.fillMaxWidth().padding(JourneySpace.page), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                more(Modifier.fillMaxWidth())
                save(Modifier.fillMaxWidth())
            }
        } else {
            Row(Modifier.widthIn(max = 640.dp).fillMaxWidth().padding(JourneySpace.page), horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                more(Modifier.weight(1f))
                save(Modifier.weight(1f))
            }
        }
    }
    if (asking) {
        ConfirmDialog(
            title = stringResource(Design.string.discard_title),
            confirmLabel = stringResource(Design.string.discard_confirm),
            onConfirm = {
                asking = false
                actions.onDiscard()
            },
            onDismiss = { asking = false },
            message = stringResource(R.string.receipt_discard_detail),
            dismissLabel = stringResource(Design.string.discard_cancel),
            destructive = true,
        )
    }
}

@Composable
private fun DraftCard(receipt: CapturedReceipt, reading: Boolean, first: Boolean, last: Boolean, actions: CaptureActions) {
    val c = JourneyTheme.colors
    val fields = receipt.fields
    fun edit(field: DraftField, change: DraftFields.() -> DraftFields) = actions.onEdit(receipt.id, field, change)
    JourneyCard(Modifier.fillMaxWidth().testTag("draft-card")) {
        Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
            Row(Modifier.horizontalScroll(rememberScrollState()), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                receipt.pages.forEach { page ->
                    AsyncImage(
                        File(page.path), stringResource(R.string.receipt_original_page, page.page), Modifier.size(72.dp, 96.dp).clip(JourneyShape.cell).background(c.bgSoft),
                        contentScale = ContentScale.Crop,
                    )
                }
            }
            Text(stringResource(if (reading) R.string.receipt_reading else R.string.receipt_provisional_detail), color = c.textSub, style = JourneyType.sub)
            MinorField(
                stringResource(R.string.receipt_total), fields.totalMinor, fields.currency, { minor -> edit(DraftField.TOTAL) { copy(totalMinor = minor) } },
                Modifier.testTag("draft-total"), provisional = fields.isProvisional(DraftField.TOTAL),
            )
            CurrencyChips(fields.currency, DRAFT_CURRENCIES, { to ->
                edit(DraftField.TOTAL) { copy(currency = to, totalMinor = totalMinor?.let { MinorText.move(it, currency, to) }) }
            })
            ReceiptDateField(
                stringResource(R.string.receipt_date), fields.issuedOn, { date -> edit(DraftField.DATE) { copy(issuedOn = date) } },
                Modifier.testTag("draft-date"), provisional = fields.isProvisional(DraftField.DATE), required = false,
            )
            ReceiptField(
                stringResource(R.string.receipt_merchant), fields.merchantName.orEmpty(), { text -> edit(DraftField.MERCHANT) { copy(merchantName = text) } },
                Modifier.testTag("draft-merchant"), provisional = fields.isProvisional(DraftField.MERCHANT),
            )
            ReceiptField(
                stringResource(R.string.receipt_phone), fields.phone.orEmpty(), { text -> edit(DraftField.PHONE) { copy(phone = text) } },
                Modifier.testTag("draft-phone"), provisional = fields.isProvisional(DraftField.PHONE), keyboard = KeyboardType.Phone,
            )
            fields.regNo?.let { Text(stringResource(R.string.receipt_reg_no, it), color = c.textSub, style = JourneyType.sub) }
            Chips {
                if (last) {
                    JourneyButton(stringResource(R.string.receipt_continue), { actions.onShoot(true) }, Modifier.testTag("draft-continue"), JourneyButtonStyle.Secondary)
                }
                if (!first) {
                    JourneyButton(stringResource(R.string.receipt_join), { actions.onJoin(receipt.id) }, Modifier.testTag("draft-join"), JourneyButtonStyle.Secondary)
                }
                JourneyButton(stringResource(R.string.receipt_discard), { actions.onRemove(receipt.id) }, Modifier.testTag("draft-remove"), JourneyButtonStyle.Ghost, JourneyIcons.Trash)
            }
        }
    }
}

private val DRAFT_CURRENCIES = listOf("JPY", "KRW", "USD")

/** 앞서 찍었지만 보내지 못한 영수증 */
@Composable
private fun FailedCard(receipt: FailedReceipt, actions: CaptureActions) {
    val c = JourneyTheme.colors
    JourneyCard(Modifier.fillMaxWidth().testTag("failed-card")) {
        Row(horizontalArrangement = Arrangement.spacedBy(12.dp)) {
            receipt.thumbnail?.let { AsyncImage(remember(it) { File(it) }, null, Modifier.size(48.dp, 64.dp).clip(JourneyShape.cell), contentScale = ContentScale.Crop) }
            Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                Text(stringResource(R.string.receipt_scan_send_failed), color = c.text, style = JourneyType.bodyStrong)
                if (receipt.duplicateOf != null) Text(stringResource(R.string.receipt_failure_duplicate), color = c.textSub, style = JourneyType.sub)
                Chips {
                    val label = if (receipt.duplicateOf == null) R.string.receipt_resend else R.string.receipt_send_anyway
                    JourneyButton(stringResource(label), { actions.onResend(receipt.id) }, Modifier.testTag("failed-resend"), JourneyButtonStyle.Secondary)
                    JourneyButton(stringResource(R.string.receipt_discard), { actions.onDiscardFailed(receipt.id) }, Modifier.testTag("failed-discard"), JourneyButtonStyle.Ghost)
                }
            }
        }
    }
}
