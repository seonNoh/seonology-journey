package com.seonology.journey.feature.media.album

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.grid.GridCells
import androidx.compose.foundation.lazy.grid.LazyVerticalGrid
import androidx.compose.foundation.lazy.grid.itemsIndexed
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.platform.LocalResources
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import androidx.hilt.lifecycle.viewmodel.compose.hiltViewModel
import androidx.lifecycle.compose.LifecycleResumeEffect
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import com.seonology.journey.api.model.MediaItem
import com.seonology.journey.core.designsystem.BookPanes
import com.seonology.journey.core.designsystem.ConfirmDialog
import com.seonology.journey.core.designsystem.EmptyState
import com.seonology.journey.core.designsystem.FoldPosture
import com.seonology.journey.core.designsystem.JourneyButton
import com.seonology.journey.core.designsystem.JourneyButtonStyle
import com.seonology.journey.core.designsystem.JourneyCard
import com.seonology.journey.core.designsystem.JourneyFold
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
import com.seonology.journey.core.designsystem.rememberFold
import com.seonology.journey.core.designsystem.showUndo
import com.seonology.journey.feature.media.MediaImage
import com.seonology.journey.feature.media.R
import com.seonology.journey.feature.media.description
import com.seonology.journey.feature.media.download.DownloadSheet
import com.seonology.journey.feature.media.download.DownloadTarget
import com.seonology.journey.feature.media.isVideo
import com.seonology.journey.feature.media.share.ShareSheet
import com.seonology.journey.feature.media.share.ShareTarget
import com.seonology.journey.core.designsystem.R as Design

internal enum class AlbumPanel { MENU, ADD, RENAME, DELETE, SHARE, DOWNLOAD }

internal class AlbumActions(
    val onBack: () -> Unit = {},
    /** 크게 보기를 연다. */
    val onOpen: (String) -> Unit = {},
    val onPanel: (AlbumPanel) -> Unit = {},
    val onEdit: (String?) -> Unit = {},
    val onToggle: (String) -> Unit = {},
    val onMove: (AlbumMove) -> Unit = {},
    val onCancel: () -> Unit = {},
    val onFinish: () -> Unit = {},
    val onRemove: () -> Unit = {},
    val onCover: () -> Unit = {},
    val onDismiss: (AlbumProblem) -> Unit = {},
    val onChooseTitle: (AlbumProblem, Boolean) -> Unit = { _, _ -> },
    val onImageFailed: () -> Unit = {},
)

@Composable
internal fun AlbumRoute(
    id: String,
    onOpen: (String) -> Unit,
    onBack: () -> Unit,
    viewModel: AlbumViewModel = hiltViewModel<AlbumViewModel, AlbumViewModel.Factory>(creationCallback = { it.create(id) }),
) {
    val state by viewModel.state.collectAsStateWithLifecycle()
    val resources = LocalResources.current
    val snackbar = remember { SnackbarHostState() }
    var panel by rememberSaveable { mutableStateOf<AlbumPanel?>(null) }
    val undo = stringResource(Design.string.action_undo)
    LifecycleResumeEffect(viewModel) {
        viewModel.refresh()
        onPauseOrDispose { }
    }
    LaunchedEffect(viewModel, resources) {
        viewModel.events.collect { event ->
            when (event) {
                is AlbumEvent.Added -> snackbar.showSnackbar(event.result.message(resources))
                is AlbumEvent.Removed -> if (snackbar.showUndo(resources.getString(R.string.album_removed, event.ids.size), undo)) viewModel.restore(event)
                AlbumEvent.CoverSaved -> snackbar.showSnackbar(resources.getString(R.string.album_cover_saved))
                AlbumEvent.Changed -> snackbar.showSnackbar(resources.getString(R.string.album_changed))
            }
        }
    }
    val actions = AlbumActions(
        onBack = onBack, onOpen = onOpen, onPanel = { panel = it }, onEdit = viewModel::edit, onToggle = viewModel::toggle, onMove = viewModel::move,
        onCancel = viewModel::cancelEdit, onFinish = viewModel::finishEdit, onRemove = viewModel::removeSelected, onCover = viewModel::coverSelected,
        onDismiss = viewModel::dismiss, onChooseTitle = viewModel::chooseTitle, onImageFailed = { viewModel.refresh(failed = true) },
    )
    Box(Modifier.fillMaxSize()) {
        AlbumScreen(state, actions, rememberFold())
        JourneySnackbarHost(snackbar, Modifier.align(Alignment.BottomCenter).padding(bottom = LocalFloatingSpace.current))
    }
    val close = { panel = null }
    if (state.loading || state.gone) return
    when (panel) {
        AlbumPanel.MENU -> JourneySheet(close, title = state.title) {
            AlbumMenu(hasItems = state.items.isNotEmpty()) { chosen ->
                panel = chosen
                if (chosen == null) viewModel.edit()
            }
        }

        AlbumPanel.ADD -> AddPhotosSheet(viewModel, state, close)
        AlbumPanel.RENAME -> JourneySheet(close, title = stringResource(R.string.album_rename)) {
            AlbumForm(emptyList(), state.title) { title, _ ->
                close()
                viewModel.rename(title)
            }
        }

        AlbumPanel.DELETE -> ConfirmDialog(
            title = stringResource(R.string.album_delete_title, state.title), confirmLabel = stringResource(Design.string.action_delete),
            onConfirm = {
                close()
                viewModel.delete()
                onBack()
            },
            onDismiss = close, message = stringResource(R.string.album_delete_detail), destructive = true,
        )

        AlbumPanel.SHARE -> ShareSheet(ShareTarget.Album(state.id, state.title), close)
        AlbumPanel.DOWNLOAD -> DownloadSheet(DownloadTarget.Album(state.id), close)
        null -> Unit
    }
}

/** 메뉴. 편집을 고르면 [onChoose]에 null을 넘긴다. */
@Composable
internal fun AlbumMenu(hasItems: Boolean, onChoose: (AlbumPanel?) -> Unit) {
    ListRow(stringResource(R.string.album_add_photos), Modifier.testTag("menu-add"), icon = JourneyIcons.Plus, onClick = { onChoose(AlbumPanel.ADD) })
    if (hasItems) ListRow(stringResource(R.string.album_edit), Modifier.testTag("menu-edit"), icon = JourneyIcons.DragHandle, onClick = { onChoose(null) })
    ListRow(stringResource(R.string.album_rename), Modifier.testTag("menu-rename"), icon = JourneyIcons.Edit, onClick = { onChoose(AlbumPanel.RENAME) })
    ListRow(stringResource(R.string.album_delete), Modifier.testTag("menu-delete"), icon = JourneyIcons.Trash, onClick = { onChoose(AlbumPanel.DELETE) })
}

/** 책처럼 접으면 왼쪽에 표지와 목록, 오른쪽에 고른 사진을 놓는다. 접거나 펼쳐도 고른 사진은 그대로이다. */
@Composable
internal fun AlbumScreen(state: AlbumState, actions: AlbumActions, fold: JourneyFold, modifier: Modifier = Modifier) {
    var shownId by rememberSaveable { mutableStateOf<String?>(null) }
    var asking by rememberSaveable { mutableStateOf(false) }
    val leave = { if (state.draft?.reordered == true) asking = true else actions.onCancel() }
    BackHandler(enabled = state.draft != null) { leave() }

    Box(modifier.fillMaxSize().background(JourneyTheme.colors.bg)) {
        when {
            state.loading -> Text(stringResource(R.string.album_loading), Modifier.padding(JourneySpace.page), color = JourneyTheme.colors.textSub, style = JourneyType.sub)
            state.gone -> Column {
                JourneyIconButton(JourneyIcons.ArrowBack, stringResource(Design.string.action_back), actions.onBack, Modifier.padding(start = 4.dp, top = 8.dp))
                EmptyState(stringResource(R.string.album_gone), icon = JourneyIcons.Photos)
            }

            fold.posture == FoldPosture.BOOK -> {
                val shown = state.items.indexOfFirst { it.id == shownId }.coerceAtLeast(0)
                BookPanes(
                    fold,
                    start = { AlbumPage(state, actions, leave, state.items.getOrNull(shown)?.id) { shownId = it } },
                    end = { PhotoPage(state.items, shown, actions) { shownId = it } },
                    modifier = Modifier.fillMaxSize(),
                )
            }

            else -> AlbumPage(state, actions, leave, shownId = null) {
                shownId = it
                actions.onOpen(it)
            }
        }
    }
    if (asking) {
        ConfirmDialog(
            title = stringResource(R.string.album_discard_title), confirmLabel = stringResource(R.string.album_discard_confirm),
            onConfirm = {
                asking = false
                actions.onCancel()
            },
            onDismiss = { asking = false }, dismissLabel = stringResource(R.string.album_discard_cancel), destructive = true,
        )
    }
}

private val WIDE = 600.dp
private val GAP = 2.dp

/** 표지와 사진 목록. [shownId]는 오른쪽에 크게 보이는 사진이다. */
@Composable
private fun AlbumPage(state: AlbumState, actions: AlbumActions, onLeaveEdit: () -> Unit, shownId: String?, onPick: (String) -> Unit) {
    Column(Modifier.fillMaxSize().testTag("album")) {
        state.draft?.let { EditHeader(it, onLeaveEdit, actions.onFinish) }
        BoxWithConstraints(Modifier.weight(1f)) {
            LazyVerticalGrid(
                columns = if (maxWidth < WIDE) GridCells.Fixed(3) else GridCells.Adaptive(160.dp), modifier = Modifier.fillMaxSize().testTag("album-grid"),
                horizontalArrangement = Arrangement.spacedBy(GAP), verticalArrangement = Arrangement.spacedBy(GAP),
                contentPadding = PaddingValues(bottom = if (state.draft == null) LocalFloatingSpace.current else 0.dp), // 편집 중에는 [EditBar]가 비운다
            ) {
                if (state.draft == null) full("header") { Header(state, actions) }
                state.problem?.let { full("problem") { ProblemCard(it, actions.onDismiss, actions.onChooseTitle, Modifier.padding(JourneySpace.page)) } }
                if (state.items.isEmpty()) {
                    full("empty") {
                        EmptyState(
                            stringResource(R.string.album_no_photos), icon = JourneyIcons.Photos,
                            actionLabel = stringResource(R.string.album_add_photos), onAction = { actions.onPanel(AlbumPanel.ADD) },
                        )
                    }
                }
                itemsIndexed(state.items, key = { _, item -> item.id }, contentType = { _, _ -> "photo" }) { index, item ->
                    val draft = state.draft
                    Photo(
                        item, index, picked = if (draft == null) null else item.id in draft.selected, shown = item.id == shownId, actions.onImageFailed,
                        onClick = { if (draft == null) onPick(item.id) else actions.onToggle(item.id) },
                        onLongClick = { if (draft == null) actions.onEdit(item.id) else actions.onToggle(item.id) },
                    )
                }
            }
        }
        state.draft?.let { EditBar(it, actions) }
    }
}

@Composable
private fun Header(state: AlbumState, actions: AlbumActions) {
    val c = JourneyTheme.colors
    Column(Modifier.fillMaxWidth().padding(bottom = 12.dp)) {
        Row(Modifier.fillMaxWidth().padding(horizontal = 4.dp, vertical = 8.dp), verticalAlignment = Alignment.CenterVertically) {
            JourneyIconButton(JourneyIcons.ArrowBack, stringResource(Design.string.action_back), actions.onBack)
            Box(Modifier.weight(1f))
            if (state.items.isNotEmpty()) {
                JourneyIconButton(JourneyIcons.Share, stringResource(R.string.share_title), { actions.onPanel(AlbumPanel.SHARE) }, Modifier.testTag("album-share"))
                JourneyIconButton(JourneyIcons.Download, stringResource(R.string.download_title), { actions.onPanel(AlbumPanel.DOWNLOAD) }, Modifier.testTag("album-download"))
            }
            JourneyIconButton(JourneyIcons.More, stringResource(Design.string.action_more), { actions.onPanel(AlbumPanel.MENU) }, Modifier.testTag("album-more"))
        }
        Column(Modifier.padding(horizontal = JourneySpace.page), verticalArrangement = Arrangement.spacedBy(4.dp)) {
            Cover(state.cover, large = false, actions.onImageFailed, Modifier.size(80.dp).clip(JourneyShape.card).testTag("album-cover"))
            Text(state.title, Modifier.semantics { heading() }, color = c.text, style = JourneyType.titleLg)
            state.tripTitle?.let { Text(it, color = c.textSub, style = JourneyType.sub) }
            FlowRow(horizontalArrangement = Arrangement.spacedBy(16.dp)) {
                Text(stringResource(R.string.album_photos, state.photos), color = c.text, style = JourneyType.subStrong)
                if (state.videos > 0) Text(stringResource(R.string.album_videos, state.videos), color = c.text, style = JourneyType.subStrong)
            }
        }
    }
}

@Composable
private fun EditHeader(draft: AlbumDraft, onCancel: () -> Unit, onFinish: () -> Unit) {
    Column(Modifier.fillMaxWidth().padding(horizontal = JourneySpace.page, vertical = 8.dp)) {
        FlowRow(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween, itemVerticalAlignment = Alignment.CenterVertically) {
            Text(
                stringResource(R.string.album_selected, draft.selected.size), Modifier.semantics { liveRegion = LiveRegionMode.Polite },
                color = JourneyTheme.colors.text, style = JourneyType.title,
            )
            Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                JourneyButton(stringResource(Design.string.action_cancel), onCancel, Modifier.testTag("edit-cancel"), JourneyButtonStyle.Ghost)
                JourneyButton(stringResource(R.string.album_edit_done), onFinish, Modifier.testTag("edit-done"))
            }
        }
        Text(stringResource(R.string.album_edit_hint), color = JourneyTheme.colors.textSub, style = JourneyType.sub)
    }
}

/** 고른 사진을 옮기거나 빼는 버튼. 순서는 「완료」를 누를 때 한 번에 저장한다. */
@Composable
private fun EditBar(draft: AlbumDraft, actions: AlbumActions) {
    val any = draft.selected.isNotEmpty()
    FlowRow(
        Modifier.fillMaxWidth().background(JourneyTheme.colors.bgRaised).padding(horizontal = JourneySpace.page, vertical = 8.dp)
            .padding(bottom = LocalFloatingSpace.current).testTag("edit-bar"),
        horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        @Composable
        fun action(text: Int, tag: String, enabled: Boolean, style: JourneyButtonStyle = JourneyButtonStyle.Secondary, onClick: () -> Unit) =
            JourneyButton(stringResource(text), onClick, Modifier.testTag(tag), style, enabled = enabled)
        action(R.string.album_move_first, "move-first", any) { actions.onMove(AlbumMove.FIRST) }
        action(R.string.album_move_forward, "move-forward", any) { actions.onMove(AlbumMove.FORWARD) }
        action(R.string.album_move_backward, "move-backward", any) { actions.onMove(AlbumMove.BACKWARD) }
        action(R.string.album_move_last, "move-last", any) { actions.onMove(AlbumMove.LAST) }
        action(R.string.album_set_cover, "set-cover", draft.selected.size == 1) { actions.onCover() }
        action(R.string.album_remove, "remove", any, JourneyButtonStyle.Danger) { actions.onRemove() }
    }
}

/** [picked]가 null이면 편집 중이 아니다. */
@Composable
private fun Photo(item: MediaItem, index: Int, picked: Boolean?, shown: Boolean, onImageFailed: () -> Unit, onClick: () -> Unit, onLongClick: () -> Unit) {
    val description = stringResource(R.string.album_position, index + 1, item.description())
    Box(
        Modifier.aspectRatio(1f).testTag("photo-${item.id}")
            .combinedClickable(
                role = if (picked == null) Role.Button else Role.Checkbox, onLongClickLabel = stringResource(R.string.album_edit),
                onLongClick = onLongClick, onClick = onClick,
            )
            .semantics {
                contentDescription = description
                if (picked != null || shown) selected = picked ?: true
            },
    ) {
        MediaImage(item, large = false, onImageFailed, Modifier.fillMaxSize())
        if (item.isVideo) Badge(JourneyIcons.PlayFilled, Modifier.align(Alignment.BottomStart))
        if (picked == true) Badge(JourneyIcons.Check, Modifier.align(Alignment.TopEnd), strong = true)
        if (picked == null && shown) Badge(JourneyIcons.Eye, Modifier.align(Alignment.TopEnd))
    }
}

/** 어떤 사진 위에서도 보이도록 바탕을 깐 아이콘. [strong]이면 주요 색을 쓴다. */
@Composable
internal fun Badge(icon: Int, modifier: Modifier, strong: Boolean = false) {
    val c = JourneyTheme.colors
    Box(modifier.padding(4.dp).size(24.dp).background(if (strong) c.brand else c.bg, JourneyShape.pill), contentAlignment = Alignment.Center) {
        JourneyIcon(icon, contentDescription = null, size = 16.dp, tint = if (strong) c.brandOn else c.text)
    }
}

/** 책처럼 접었을 때의 오른쪽. 사진을 누르면 크게 보기를 연다. */
@Composable
private fun PhotoPage(items: List<MediaItem>, index: Int, actions: AlbumActions, onShow: (String) -> Unit) {
    val item = items.getOrNull(index)
    if (item == null) {
        Box(Modifier.fillMaxSize().background(JourneyTheme.colors.bgWeak).testTag("album-photo"))
        return
    }
    Column(Modifier.fillMaxSize().testTag("album-photo")) {
        val description = item.description()
        Box(
            Modifier.weight(1f).fillMaxWidth().clickable(role = Role.Button) { actions.onOpen(item.id) }
                .semantics { contentDescription = description }.testTag("album-photo-open"),
        ) {
            MediaImage(item, large = true, actions.onImageFailed, Modifier.fillMaxSize())
            if (item.isVideo) Badge(JourneyIcons.PlayFilled, Modifier.align(Alignment.Center))
        }
        Row(Modifier.fillMaxWidth().padding(horizontal = 4.dp, vertical = 8.dp), verticalAlignment = Alignment.CenterVertically) {
            JourneyIconButton(
                JourneyIcons.ChevronLeft, stringResource(R.string.album_previous), { onShow(items[index - 1].id) }, Modifier.testTag("photo-previous"), enabled = index > 0,
            )
            Column(Modifier.weight(1f), horizontalAlignment = Alignment.CenterHorizontally) {
                Text("${index + 1} / ${items.size}", color = JourneyTheme.colors.textSub, style = JourneyType.sub)
                item.aiCaption?.let { Text(it, color = JourneyTheme.colors.text, style = JourneyType.sub) }
            }
            JourneyIconButton(
                JourneyIcons.ChevronRight, stringResource(R.string.album_next), { onShow(items[index + 1].id) }, Modifier.testTag("photo-next"),
                enabled = index < items.lastIndex,
            )
        }
    }
}

/** 상대가 먼저 고쳤거나 서버가 받지 않은 변경 */
@Composable
internal fun ProblemCard(problem: AlbumProblem, onDismiss: (AlbumProblem) -> Unit, onChooseTitle: (AlbumProblem, Boolean) -> Unit, modifier: Modifier = Modifier) {
    JourneyCard(modifier.fillMaxWidth().testTag("problem")) {
        val text = when (problem.kind) {
            AlbumProblem.Kind.CHANGED -> R.string.album_problem_changed
            AlbumProblem.Kind.TITLE -> R.string.album_problem_title
            AlbumProblem.Kind.REJECTED -> R.string.album_problem_rejected
        }
        Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
            Text(stringResource(text), Modifier.semantics { liveRegion = LiveRegionMode.Polite }, color = JourneyTheme.colors.text, style = JourneyType.body)
            FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                when (problem.kind) {
                    AlbumProblem.Kind.CHANGED -> JourneyButton(stringResource(Design.string.action_confirm), { onDismiss(problem) }, Modifier.testTag("problem-ok"))
                    AlbumProblem.Kind.TITLE -> {
                        JourneyButton(stringResource(R.string.album_keep_mine, problem.mine.orEmpty()), { onChooseTitle(problem, true) }, Modifier.testTag("keep-mine"))
                        JourneyButton(
                            stringResource(R.string.album_use_theirs, problem.theirs.orEmpty()), { onChooseTitle(problem, false) }, Modifier.testTag("use-theirs"),
                            JourneyButtonStyle.Secondary,
                        )
                    }

                    AlbumProblem.Kind.REJECTED ->
                        JourneyButton(stringResource(R.string.album_discard_change), { onDismiss(problem) }, Modifier.testTag("problem-discard"), JourneyButtonStyle.Danger)
                }
            }
        }
    }
}
