package com.seonology.journey.feature.media.cleanup

import android.app.Activity
import android.content.res.Resources
import android.text.format.Formatter
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.IntentSenderRequest
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.grid.GridCells
import androidx.compose.foundation.lazy.grid.GridItemSpan
import androidx.compose.foundation.lazy.grid.LazyGridScope
import androidx.compose.foundation.lazy.grid.LazyVerticalGrid
import androidx.compose.foundation.lazy.grid.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.toggleable
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalResources
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import androidx.hilt.lifecycle.viewmodel.compose.hiltViewModel
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.navigation3.runtime.EntryProviderScope
import androidx.navigation3.runtime.NavKey
import com.seonology.journey.api.model.CleanupGroup
import com.seonology.journey.api.model.MediaItem
import com.seonology.journey.core.designsystem.EmptyState
import com.seonology.journey.core.designsystem.JourneyButton
import com.seonology.journey.core.designsystem.JourneyButtonStyle
import com.seonology.journey.core.designsystem.JourneyChip
import com.seonology.journey.core.designsystem.JourneyIcons
import com.seonology.journey.core.designsystem.JourneySheet
import com.seonology.journey.core.designsystem.JourneySnackbarHost
import com.seonology.journey.core.designsystem.JourneySpace
import com.seonology.journey.core.designsystem.JourneyTheme
import com.seonology.journey.core.designsystem.JourneyType
import com.seonology.journey.core.designsystem.ListRow
import com.seonology.journey.core.designsystem.LocalFloatingSpace
import com.seonology.journey.core.designsystem.StatusPill
import com.seonology.journey.core.model.TimeText
import com.seonology.journey.feature.media.CleanupKey
import com.seonology.journey.feature.media.MediaImage
import com.seonology.journey.feature.media.MediaNavigation
import com.seonology.journey.feature.media.MediaViewerKey
import com.seonology.journey.feature.media.PendingPhotosKey
import com.seonology.journey.feature.media.R
import com.seonology.journey.feature.media.UploadsKey
import com.seonology.journey.feature.media.description
import com.seonology.journey.feature.media.takenTime
import kotlinx.coroutines.launch

/** 정리할 사진과 확인할 사진 */
fun EntryProviderScope<NavKey>.cleanupEntries(nav: MediaNavigation) {
    entry<CleanupKey> { key -> CleanupRoute(key.tripId, nav) }
    entry<PendingPhotosKey> { PendingRoute(nav.back) }
}

@Composable
private fun CleanupRoute(
    tripId: String?,
    nav: MediaNavigation,
    viewModel: CleanupViewModel = hiltViewModel<CleanupViewModel, CleanupViewModel.Factory>(creationCallback = { it.create(tripId) }),
) {
    val context = LocalContext.current
    val resources = LocalResources.current
    val state by viewModel.state.collectAsStateWithLifecycle()
    val snackbar = remember { SnackbarHostState() }
    val confirm = rememberLauncherForActivityResult(ActivityResultContracts.StartIntentSenderForResult()) {
        viewModel.answered(it.resultCode == Activity.RESULT_OK)
    }
    LaunchedEffect(viewModel) {
        viewModel.events.collect { event ->
            when (event) {
                // 알림이 떠 있는 동안에도 다음 창을 띄운다.
                is CleanupEvent.Trashed -> launch { snackbar.showSnackbar(event.outcome.message(resources)) }
                is CleanupEvent.OriginalsDeleted ->
                    launch { snackbar.showSnackbar(resources.getString(R.string.organize_phone_deleted, event.count)) }
                is CleanupEvent.ConfirmOriginals -> try {
                    confirm.launch(IntentSenderRequest.Builder(PhoneOriginals.confirm(context, event.uris)).build())
                } catch (_: Exception) { // 시스템이 확인 창을 만들지 못했다
                    viewModel.answered(false)
                    launch { snackbar.showSnackbar(resources.getString(R.string.organize_phone_failed)) }
                }
            }
        }
    }
    Box(Modifier.fillMaxSize()) {
        CleanupScreen(
            state = state,
            onBack = nav.back,
            onTab = viewModel::open,
            onReload = viewModel::load,
            onToggle = viewModel::toggle,
            onAsk = viewModel::ask,
            onOpen = { nav.navigate(MediaViewerKey(it.id, tripId)) },
            onPending = { nav.navigate(PendingPhotosKey) },
            onUploads = { nav.navigate(UploadsKey) },
        )
        JourneySnackbarHost(snackbar, Modifier.align(Alignment.BottomCenter).padding(bottom = LocalFloatingSpace.current))
    }
    state.request?.let { request ->
        JourneySheet(viewModel::dismiss, title = stringResource(request.kind.actionLabel())) {
            CleanupConfirm(request, viewModel::includePhone, viewModel::trash, viewModel::deletePhoneOnly)
        }
    }
}

private fun BatchOutcome.message(resources: Resources): String = listOfNotNull(
    if (done.isNotEmpty()) resources.getString(R.string.organize_trashed, done.size) else null,
    if (kept > 0) resources.getString(R.string.organize_trash_kept, kept) else null,
    if (changed > 0) resources.getString(R.string.organize_trash_changed, changed) else null,
    if (unsent > 0) resources.getString(R.string.organize_trash_unsent, unsent) else null,
).joinToString("\n")

private fun CleanupGroup.Kind.label() = when (this) {
    CleanupGroup.Kind.BURST -> R.string.organize_kind_burst
    CleanupGroup.Kind.DUPLICATE -> R.string.organize_kind_duplicate
    CleanupGroup.Kind.BLURRY -> R.string.organize_kind_blurry
    CleanupGroup.Kind.LARGE_VIDEO -> R.string.organize_kind_large
}

private fun CleanupGroup.Kind.actionLabel() = if (hasCover) R.string.organize_keep_cover else R.string.organize_to_trash

@Composable
internal fun CleanupScreen(
    state: CleanupState,
    onBack: () -> Unit,
    onTab: (CleanupGroup.Kind) -> Unit,
    onReload: () -> Unit,
    onToggle: (CleanupGroup, String) -> Unit,
    onAsk: (List<CleanupGroup>) -> Unit,
    onOpen: (MediaItem) -> Unit,
    onPending: () -> Unit,
    onUploads: () -> Unit,
) {
    val context = LocalContext.current
    val picked = state.shown.flatMap(state::picked)
    Column(Modifier.fillMaxSize().background(JourneyTheme.colors.bg)) {
        OrganizeBar(stringResource(R.string.organize_cleanup_title), onBack)
        LazyVerticalGrid(
            GridCells.Adaptive(112.dp), Modifier.weight(1f).fillMaxWidth().testTag("cleanup"),
            horizontalArrangement = Arrangement.spacedBy(GAP), verticalArrangement = Arrangement.spacedBy(GAP), contentPadding = aboveMenu(bar = picked.isNotEmpty()),
        ) {
            full("pending") {
                ListRow(
                    stringResource(R.string.organize_pending_title), subtitle = stringResource(R.string.organize_count, state.asking),
                    icon = JourneyIcons.Photos, onClick = onPending, modifier = Modifier.testTag("open-pending"),
                )
            }
            full("uploads") {
                ListRow(
                    stringResource(R.string.organize_uploads_title),
                    subtitle = stringResource(R.string.organize_uploads_count, state.uploads.waiting, state.uploads.failed),
                    icon = JourneyIcons.CloudUpload, onClick = onUploads, modifier = Modifier.testTag("open-uploads"),
                )
            }
            full("tabs") {
                Row(
                    Modifier.fillMaxWidth().horizontalScroll(rememberScrollState()).padding(horizontal = JourneySpace.page),
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    CleanupGroup.Kind.entries.forEach { kind ->
                        JourneyChip(stringResource(R.string.organize_tab, stringResource(kind.label()), state.groups.filter { it.kind == kind }.size(kind)), kind == state.tab, { onTab(kind) })
                    }
                }
            }
            when {
                state.loading && state.groups.isEmpty() -> full("loading") {
                    val label = stringResource(R.string.organize_loading)
                    Box(Modifier.fillMaxWidth().heightIn(min = 160.dp), contentAlignment = Alignment.Center) {
                        CircularProgressIndicator(Modifier.semantics { contentDescription = label })
                    }
                }
                state.failed -> full("failed") {
                    EmptyState(
                        stringResource(R.string.organize_cleanup_failed), icon = JourneyIcons.CloudOff,
                        actionLabel = stringResource(R.string.organize_retry), onAction = onReload,
                    )
                }
                state.shown.isEmpty() -> full("empty") { EmptyState(stringResource(R.string.organize_cleanup_empty), icon = JourneyIcons.CheckCircle) }
                else -> state.shown.forEach { group -> group(state, group, onToggle, onAsk, onOpen) }
            }
        }
        if (picked.isNotEmpty()) {
            PickedBar(stringResource(R.string.organize_picked, picked.size, Formatter.formatShortFileSize(context, picked.sumOf { it.freedBytes }))) {
                JourneyButton(
                    stringResource(if (state.tab.hasCover) R.string.organize_keep_cover_all else R.string.organize_to_trash), { onAsk(state.shown) },
                    Modifier.testTag("cleanup-all"),
                )
            }
        }
    }
}

private val GAP = 2.dp

/** 대표가 있는 종류는 묶음의 수, 나머지는 사진의 수 */
private fun List<CleanupGroup>.size(kind: CleanupGroup.Kind) = if (kind.hasCover) size else sumOf { it.items.size }

private fun LazyGridScope.full(key: String, content: @Composable () -> Unit) = item(key = key, span = { GridItemSpan(maxLineSpan) }) { content() }

private fun LazyGridScope.group(
    state: CleanupState,
    group: CleanupGroup,
    onToggle: (CleanupGroup, String) -> Unit,
    onAsk: (List<CleanupGroup>) -> Unit,
    onOpen: (MediaItem) -> Unit,
) {
    val picks = state.picksOf(group)
    full("title-${group.key}") {
        val context = LocalContext.current
        val first = group.items.first()
        val picked = state.picked(group)
        val date = listOfNotNull(first.takenOn?.let(TimeText::monthDay), first.takenTime().takeIf { group.kind.hasCover }).joinToString(" ")
        ListRow(
            title = date.ifEmpty { stringResource(R.string.organize_no_date) },
            subtitle = stringResource(R.string.organize_group, group.items.size, Formatter.formatShortFileSize(context, picked.sumOf { it.freedBytes })),
            trailing = if (group.kind.hasCover && picked.isNotEmpty()) {
                {
                    JourneyButton(
                        stringResource(R.string.organize_keep_cover), { onAsk(listOf(group)) }, Modifier.testTag("keep-${group.key}"), JourneyButtonStyle.Secondary,
                    )
                }
            } else {
                null
            },
        )
    }
    val removable = group.removable().mapTo(HashSet()) { it.id }
    items(group.items, key = { "${group.key}:${it.id}" }, contentType = { "photo" }) { item ->
        val description = item.description()
        Box(Modifier.aspectRatio(1f)) {
            MediaImage(
                item, large = false, onFailed = {},
                Modifier.fillMaxSize().clickable(role = Role.Button) { onOpen(item) }.semantics { contentDescription = description },
            )
            if (item.id in removable) {
                PickMark(
                    item.id in picks, stringResource(R.string.organize_pick_delete, description), { onToggle(group, item.id) }, Modifier.testTag("pick-${item.id}"),
                )
            } else {
                StatusPill(
                    stringResource(R.string.organize_kept), Modifier.align(Alignment.BottomStart).padding(4.dp),
                    icon = if (item.isFavorite) JourneyIcons.HeartFilled else JourneyIcons.Check,
                )
            }
            if (group.kind == CleanupGroup.Kind.LARGE_VIDEO) {
                StatusPill(Formatter.formatShortFileSize(LocalContext.current, item.byteSize), Modifier.align(Alignment.BottomEnd).padding(4.dp))
            }
        }
    }
}

/** 지울 장수와 용량, 휴대폰의 원본을 함께 지울지 묻는다. */
@Composable
internal fun CleanupConfirm(request: CleanupRequest, onPhone: (Boolean) -> Unit, onTrash: () -> Unit, onPhoneOnly: () -> Unit) {
    val c = JourneyTheme.colors
    val context = LocalContext.current
    Column(Modifier.fillMaxWidth().verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(12.dp)) {
        Text(
            stringResource(R.string.organize_trash_message, request.items.size, Formatter.formatShortFileSize(context, request.bytes)),
            Modifier.testTag("trash-message"), color = c.text, style = JourneyType.body,
        )
        val available = (request.phone ?: 0) > 0 && !request.sending
        Row(
            Modifier.fillMaxWidth().heightIn(min = JourneySpace.touch).testTag("phone-originals")
                .toggleable(request.withPhone, enabled = available, role = Role.Switch, onValueChange = onPhone).padding(vertical = 8.dp),
            horizontalArrangement = Arrangement.spacedBy(12.dp), verticalAlignment = Alignment.CenterVertically,
        ) {
            Column(Modifier.weight(1f)) {
                Text(stringResource(R.string.organize_phone_title), color = c.text, style = JourneyType.bodyStrong)
                Text(request.phoneText(), color = c.textSub, style = JourneyType.sub)
            }
            Switch(request.withPhone, onCheckedChange = null, enabled = available)
        }
        JourneyButton(
            stringResource(R.string.organize_to_trash), onTrash, Modifier.fillMaxWidth().testTag("trash"), JourneyButtonStyle.Danger,
            enabled = !request.sending && !request.checking,
        )
        if (request.originals.isNotEmpty()) {
            JourneyButton(
                stringResource(R.string.organize_phone_only), onPhoneOnly, Modifier.fillMaxWidth().testTag("phone-only"), JourneyButtonStyle.Secondary,
                enabled = !request.sending,
            )
        }
    }
}

@Composable
private fun CleanupRequest.phoneText(): String {
    val context = LocalContext.current
    val check = check
    return when {
        phone == null -> stringResource(R.string.organize_phone_counting)
        phone == 0 -> stringResource(R.string.organize_phone_none)
        !withPhone -> stringResource(R.string.organize_phone_rule)
        check == null -> stringResource(R.string.organize_phone_checking)
        else -> listOfNotNull(
            stringResource(R.string.organize_phone_ready, check.ready.size, Formatter.formatShortFileSize(context, check.ready.sumOf { it.byteSize })),
            if (check.blocked > 0) stringResource(R.string.organize_phone_blocked, check.blocked) else null,
        ).joinToString("\n")
    }
}
