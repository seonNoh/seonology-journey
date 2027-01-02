package com.seonology.journey.feature.media

import android.content.Context
import android.net.Uri
import androidx.activity.compose.BackHandler
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.PickVisualMediaRequest
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.background
import androidx.compose.foundation.horizontalScroll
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
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.grid.GridCells
import androidx.compose.foundation.lazy.grid.GridItemSpan
import androidx.compose.foundation.lazy.grid.LazyGridScope
import androidx.compose.foundation.lazy.grid.LazyVerticalGrid
import androidx.compose.foundation.lazy.grid.rememberLazyGridState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalSoftwareKeyboardController
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.CustomAccessibilityAction
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.customActions
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.unit.dp
import androidx.hilt.lifecycle.viewmodel.compose.hiltViewModel
import androidx.lifecycle.compose.LifecycleResumeEffect
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.navigation3.runtime.NavKey
import androidx.paging.LoadState
import androidx.paging.compose.LazyPagingItems
import androidx.paging.compose.collectAsLazyPagingItems
import androidx.paging.compose.itemKey
import com.seonology.journey.api.model.MediaItem
import com.seonology.journey.core.designsystem.EmptyState
import com.seonology.journey.core.designsystem.JourneyButton
import com.seonology.journey.core.designsystem.JourneyButtonStyle
import com.seonology.journey.core.designsystem.JourneyChip
import com.seonology.journey.core.designsystem.JourneyIcon
import com.seonology.journey.core.designsystem.JourneyIconButton
import com.seonology.journey.core.designsystem.JourneyIcons
import com.seonology.journey.core.designsystem.JourneyShape
import com.seonology.journey.core.designsystem.JourneySnackbarHost
import com.seonology.journey.core.designsystem.JourneySpace
import com.seonology.journey.core.designsystem.JourneyTheme
import com.seonology.journey.core.designsystem.JourneyType
import com.seonology.journey.core.designsystem.SectionHeader
import com.seonology.journey.core.designsystem.StatusPill
import com.seonology.journey.core.designsystem.StatusTone
import com.seonology.journey.core.designsystem.showUndo
import com.seonology.journey.core.media.UploadSummary
import com.seonology.journey.feature.media.player.GridPreviewFrame
import com.seonology.journey.feature.media.player.PlaybackCache
import com.seonology.journey.feature.media.player.VisibleTile
import com.seonology.journey.feature.media.player.rememberGridPreview
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.collectLatest
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.filterNotNull
import com.seonology.journey.core.designsystem.R as Design

/**
 * 고른 사진에 할 수 있는 동작. 화면은 `album/`, `share/`, `download/`가 만들고 `:app`이 연결한다. null이면 버튼이 나오지 않는다.
 * 넘기는 값은 사진의 번호이며, 사진 한 장이나 여러 장이다.
 */
class MediaActions(
    val addToAlbum: ((List<String>) -> Unit)? = null,
    val share: ((List<String>) -> Unit)? = null,
    val download: ((List<String>) -> Unit)? = null,
)

/**
 * [bottomPadding]은 화면 아래에 떠 있는 메뉴의 높이만큼 준다.
 * [onNavigate]에는 크게 보기([MediaViewerKey])와 [links]의 주소가 온다. [links]는 격자 위에 두는 바로가기이며, `:app`이 연결한 화면만 넣는다.
 */
@Composable
fun GalleryRoute(
    tripId: String?,
    onNavigate: (NavKey) -> Unit,
    modifier: Modifier = Modifier,
    bottomPadding: PaddingValues = PaddingValues(),
    onBack: (() -> Unit)? = null,
    links: List<NavKey> = emptyList(),
    actions: MediaActions = MediaActions(),
    viewModel: GalleryViewModel = hiltViewModel<GalleryViewModel, GalleryViewModel.Factory>(creationCallback = { it.create(tripId) }),
) {
    val context = LocalContext.current
    val state by viewModel.state.collectAsStateWithLifecycle()
    val undoable by viewModel.undoable.collectAsStateWithLifecycle()
    val photos = viewModel.photos.collectAsLazyPagingItems()
    val snackbar = remember { SnackbarHostState() }
    val pick = rememberMediaPicker(viewModel::add)

    LaunchedEffect(viewModel) { viewModel.added.collect { snackbar.showSnackbar(it.message(context)) } }
    val undo = stringResource(Design.string.action_undo)
    val photoDeleted = stringResource(R.string.media_deleted)
    val videoDeleted = stringResource(R.string.media_video_deleted)
    LaunchedEffect(undoable) {
        undoable?.let { if (snackbar.showUndo(if (it.isVideo) videoDeleted else photoDeleted, undo)) viewModel.undo(it.id) }
    }
    LaunchedEffect(viewModel, context) {
        viewModel.events.collectLatest { event ->
            val message = event.message(context)
            if (event is GalleryEvent.Trashed && event.done.isNotEmpty()) {
                if (snackbar.showUndo(message, undo)) viewModel.restore(event.done)
            } else {
                snackbar.showSnackbar(message)
            }
        }
    }

    Box(modifier.fillMaxSize()) {
        GalleryScreen(
            state = state,
            photos = photos,
            onFilter = viewModel::change,
            // 좌우로 넘길 때 격자에서 이웃한 사진이 나오도록 그 사진의 여행을 함께 넘긴다.
            onOpen = { onNavigate(MediaViewerKey(it.item.id, tripId ?: it.item.tripId, startMs = it.matchMs)) },
            onAdd = pick,
            onRetryUploads = viewModel::retryUploads,
            onReload = viewModel::reload,
            onSelect = { viewModel.select(it.item) },
            onClearSelection = viewModel::clearSelection,
            onTrash = viewModel::trashSelected,
            onVisible = viewModel::onVisible,
            onImageFailed = viewModel::onImageFailed,
            bottomPadding = bottomPadding,
            onBack = onBack,
            links = links,
            onLink = onNavigate,
            actions = actions,
            preview = viewModel.playback,
        )
        JourneySnackbarHost(snackbar, Modifier.align(Alignment.BottomCenter).padding(bottomPadding))
    }
}

private fun GalleryEvent.message(context: Context): String = when (this) {
    is GalleryEvent.Trashed -> listOfNotNull(
        context.getString(R.string.gallery_trashed, done.size).takeIf { done.isNotEmpty() },
        context.getString(R.string.gallery_trash_kept, kept).takeIf { kept > 0 },
    ).joinToString("\n")

    GalleryEvent.TrashFailed -> context.getString(R.string.gallery_trash_failed)
    GalleryEvent.RestoreFailed -> context.getString(R.string.gallery_restore_failed)
}

/** 기기의 사진 선택기를 연다. 권한이 필요 없다. */
@Composable
fun rememberMediaPicker(onPicked: (List<Uri>) -> Unit): () -> Unit {
    val launcher = rememberLauncherForActivityResult(ActivityResultContracts.PickMultipleVisualMedia(), onPicked)
    return { launcher.launch(PickVisualMediaRequest(ActivityResultContracts.PickVisualMedia.ImageAndVideo)) }
}

@Composable
internal fun GalleryScreen(
    state: GalleryState,
    photos: LazyPagingItems<GalleryEntry>,
    onFilter: ((GalleryFilter) -> GalleryFilter) -> Unit,
    onOpen: (GalleryEntry.Photo) -> Unit,
    onAdd: () -> Unit,
    onRetryUploads: () -> Unit,
    onReload: () -> Unit,
    modifier: Modifier = Modifier,
    onSelect: (GalleryEntry.Photo) -> Unit = {},
    onClearSelection: () -> Unit = {},
    onTrash: () -> Unit = {},
    onVisible: (List<MediaItem>) -> Unit = {},
    onImageFailed: (MediaItem) -> Unit = {},
    bottomPadding: PaddingValues = PaddingValues(),
    onBack: (() -> Unit)? = null,
    links: List<NavKey> = emptyList(),
    onLink: (NavKey) -> Unit = {},
    actions: MediaActions = MediaActions(),
    preview: PlaybackCache? = null,
) {
    val grid = rememberLazyGridState()
    val selecting = state.selected.isNotEmpty()
    BackHandler(selecting, onClearSelection)

    /** 사진보다 앞에 있는 줄 */
    val head = listOfNotNull(
        "title", "links".takeIf { links.isNotEmpty() }, "uploads".takeIf { state.uploads != UploadSummary() }, "filter", "notice".takeIf { state.notice != null },
    )

    /** 지금 보이는 사진과 격자 안의 위치 */
    fun tiles(): List<VisibleTile> = grid.layoutInfo.visibleItemsInfo.mapNotNull { info ->
        val index = info.index - head.size
        val photo = if (index in 0 until photos.itemCount) photos.peek(index) as? GalleryEntry.Photo else null
        photo?.let { VisibleTile(it.item, info.offset.y, info.offset.y + info.size.height) }
    }

    val report by rememberUpdatedState(onVisible)
    var resumed by remember { mutableStateOf(false) }
    LifecycleResumeEffect(Unit) {
        resumed = true
        onPauseOrDispose { resumed = false }
    }
    LaunchedEffect(photos, head.size, resumed) {
        if (!resumed) return@LaunchedEffect
        snapshotFlow { if (grid.isScrollInProgress) null else tiles().map { it.item } }.filterNotNull().distinctUntilChanged().collectLatest {
            delay(SETTLE_MS)
            // 화면을 켜 둔 채 주소가 만료될 수 있으므로 멈춰 있어도 1분마다 다시 확인한다.
            while (true) {
                report(it)
                delay(RECHECK_MS)
            }
        }
    }
    // 보기를 바꾸면 처음부터 보여 준다.
    var shown by rememberSaveable { mutableStateOf<String?>(null) }
    LaunchedEffect(state.filter) {
        val now = state.filter.toString()
        if (shown != null && shown != now) grid.scrollToItem(0)
        shown = now
    }

    BoxWithConstraints(modifier.fillMaxSize().background(JourneyTheme.colors.bg)) {
        val width = maxWidth
        // 접은 화면과 펼친 화면의 열 수를 따로 기억한다.
        var narrow by rememberSaveable { mutableStateOf<Int?>(null) }
        var wide by rememberSaveable { mutableStateOf<Int?>(null) }
        val isWide = width >= WIDE
        val columns = (if (isWide) wide else narrow) ?: GridColumns.default(width)
        fun step(by: Int) = GridColumns.change(columns, by, width).let { if (isWide) wide = it else narrow = it }
        val bigger = stringResource(R.string.gallery_bigger)
        val smaller = stringResource(R.string.gallery_smaller)
        val moving = rememberGridPreview(preview, grid, enabled = !selecting, ::tiles)

        LazyVerticalGrid(
            columns = GridCells.Fixed(columns),
            modifier = Modifier.fillMaxSize().testTag("gallery").pinchColumns(::step).semantics {
                // 두 손가락을 쓰기 어려운 사람을 위한 같은 동작
                customActions = listOf(CustomAccessibilityAction(bigger) { step(-1).let { true } }, CustomAccessibilityAction(smaller) { step(1).let { true } })
            },
            state = grid,
            contentPadding = bottomPadding,
            horizontalArrangement = Arrangement.spacedBy(GAP),
            verticalArrangement = Arrangement.spacedBy(GAP),
        ) {
            head.forEach { row ->
                full(row) {
                    when (row) {
                        "title" -> Title(state.tripTitle ?: stringResource(Design.string.nav_photos), onAdd, onBack)
                        "links" -> Box(Modifier.padding(bottom = 8.dp)) { Links(links, onLink) }
                        "uploads" -> Uploads(state.uploads, onRetryUploads)
                        "filter" -> Filters(state, onFilter)
                        "notice" -> state.notice?.let { Notice(it, onReload) }
                    }
                }
            }
            val waiting = state.loading || photos.loadState.refresh is LoadState.Loading
            if (photos.itemCount == 0 && state.notice != GalleryNotice.HIGHLIGHT_FAILED) {
                full("empty") { if (waiting) Loading() else Empty(state.filter, onAdd) }
            }
            items(
                photos.itemCount,
                key = photos.itemKey { it.key },
                span = { if (photos.peek(it) is GalleryEntry.Header) GridItemSpan(maxLineSpan) else GridItemSpan(1) },
                contentType = { if (photos.peek(it) is GalleryEntry.Header) "title" else "photo" },
            ) { index ->
                when (val entry = photos[index]) {
                    is GalleryEntry.Header -> SectionHeader(entry.title.text(), Modifier.padding(horizontal = JourneySpace.page).padding(top = 8.dp))
                    is GalleryEntry.Photo -> GalleryTile(
                        photo = entry,
                        selecting = selecting,
                        selected = entry.item.id in state.selected,
                        compact = width / columns < 96.dp,
                        onClick = { onOpen(entry) },
                        onSelect = { onSelect(entry) },
                        onImageFailed = { onImageFailed(entry.item) },
                        preview = if (moving.playing == entry.item.id) ({ GridPreviewFrame(moving, it) }) else null,
                    )

                    null -> Box(Modifier.aspectRatio(1f).background(JourneyTheme.colors.bgSoft)) // 아직 읽지 않은 사진
                }
            }
        }
        if (!selecting) FastScroller(grid, state.dates, photos.itemCount, head.size, bottomPadding, Modifier.align(Alignment.TopEnd))
        if (selecting) SelectionBar(state.selected.toList(), actions, onClearSelection, onTrash)
    }
}

/** 고른 사진의 수와 동작. 격자 위에 고정한다. */
@Composable
private fun SelectionBar(selected: List<String>, actions: MediaActions, onClose: () -> Unit, onTrash: () -> Unit) {
    val c = JourneyTheme.colors
    FlowRow(
        Modifier.fillMaxWidth().background(c.bgRaised).padding(4.dp).testTag("selection"),
        horizontalArrangement = Arrangement.End,
        itemVerticalAlignment = Alignment.CenterVertically,
    ) {
        JourneyIconButton(JourneyIcons.Close, stringResource(R.string.gallery_select_clear), onClose, Modifier.testTag("selection-close"))
        Text(
            stringResource(R.string.gallery_selected_count, selected.size), Modifier.weight(1f).semantics { liveRegion = LiveRegionMode.Polite },
            color = c.text, style = JourneyType.title,
        )
        MediaActionButtons(selected, actions)
        JourneyIconButton(JourneyIcons.Trash, stringResource(Design.string.action_delete), onTrash, Modifier.testTag("selection-trash"), tint = c.error)
    }
}

/** 앨범, 공유, 내려받기 가운데 연결된 것만 */
@Composable
internal fun MediaActionButtons(ids: List<String>, actions: MediaActions, downloadable: Boolean = true) {
    actions.addToAlbum?.let { JourneyIconButton(JourneyIcons.Folder, stringResource(R.string.media_add_to_album), { it(ids) }, Modifier.testTag("media-album")) }
    actions.share?.let { JourneyIconButton(JourneyIcons.Share, stringResource(R.string.media_share), { it(ids) }, Modifier.testTag("media-share")) }
    actions.download?.let {
        JourneyIconButton(JourneyIcons.Download, stringResource(R.string.media_download), { it(ids) }, Modifier.testTag("media-download"), enabled = downloadable)
    }
}

/** 다른 사진 화면으로 가는 버튼 */
@Composable
private fun Links(links: List<NavKey>, onLink: (NavKey) -> Unit) = Chips {
    links.forEach { key ->
        val (label, icon) = when (key) {
            is AlbumsKey -> R.string.gallery_link_albums to JourneyIcons.Folder
            is MediaMapKey -> R.string.gallery_link_map to JourneyIcons.Map
            is CleanupKey -> R.string.gallery_link_cleanup to JourneyIcons.Checklist
            PendingPhotosKey -> R.string.gallery_link_pending to JourneyIcons.Eye
            UploadsKey -> R.string.gallery_link_uploads to JourneyIcons.CloudUpload
            ShareLinksKey -> R.string.gallery_link_shares to JourneyIcons.Share
            else -> return@forEach
        }
        JourneyButton(stringResource(label), { onLink(key) }, style = JourneyButtonStyle.Secondary, icon = icon)
    }
}

private val WIDE = 600.dp
private val GAP = 2.dp

/** 스크롤이 멈춘 뒤 주소를 확인하기까지의 시간 */
private const val SETTLE_MS = 300L
private const val RECHECK_MS = 60_000L

private fun LazyGridScope.full(key: String, content: @Composable () -> Unit) = item(key = key, span = { GridItemSpan(maxLineSpan) }) { content() }

@Composable
private fun Title(title: String, onAdd: () -> Unit, onBack: (() -> Unit)?) {
    Row(
        Modifier.fillMaxWidth().padding(start = if (onBack == null) JourneySpace.page else 4.dp, end = 4.dp, top = 8.dp, bottom = 8.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        if (onBack != null) JourneyIconButton(JourneyIcons.ArrowBack, stringResource(Design.string.action_back), onBack)
        Text(title, Modifier.weight(1f).semantics { heading() }, color = JourneyTheme.colors.text, style = JourneyType.titleLg)
        JourneyIconButton(JourneyIcons.Upload, stringResource(R.string.gallery_add), onAdd, Modifier.testTag("gallery-add"))
    }
}

@Composable
private fun Uploads(uploads: UploadSummary, onRetry: () -> Unit) {
    FlowRow(
        Modifier.fillMaxWidth().padding(horizontal = JourneySpace.page).semantics { liveRegion = LiveRegionMode.Polite },
        horizontalArrangement = Arrangement.spacedBy(8.dp),
        itemVerticalAlignment = Alignment.CenterVertically,
    ) {
        if (uploads.waiting > 0) StatusPill(stringResource(R.string.upload_waiting, uploads.waiting), icon = JourneyIcons.CloudUpload)
        if (uploads.failed > 0) {
            StatusPill(stringResource(R.string.upload_failed, uploads.failed), tone = StatusTone.Warning)
            JourneyButton(
                stringResource(R.string.gallery_retry), onRetry, Modifier.testTag("upload-retry"), JourneyButtonStyle.Ghost, icon = JourneyIcons.Refresh,
            )
        }
    }
}

@Composable
private fun Filters(state: GalleryState, onFilter: ((GalleryFilter) -> GalleryFilter) -> Unit) {
    val filter = state.filter
    Column(Modifier.fillMaxWidth(), verticalArrangement = Arrangement.spacedBy(4.dp)) {
        if (!state.single) {
            Chips {
                JourneyChip(stringResource(R.string.gallery_scope_current), filter.scope == GalleryScope.CURRENT, { onFilter { it.copy(scope = GalleryScope.CURRENT) } })
                JourneyChip(stringResource(R.string.gallery_scope_archive), filter.scope == GalleryScope.ARCHIVE, { onFilter { it.copy(scope = GalleryScope.ARCHIVE) } })
            }
        }
        Chips {
            GalleryAxis.entries.forEach { axis -> JourneyChip(stringResource(axis.label()), filter.axis == axis, { onFilter { it.copy(axis = axis) } }) }
        }
        when (filter.axis) {
            GalleryAxis.THEME -> {
                Search(filter.query.orEmpty()) { text -> onFilter { it.copy(query = text.trim().ifEmpty { null }) } }
                Chips {
                    THEMES.forEach { scene ->
                        val label = stringResource(scene?.let(::sceneLabel) ?: R.string.scene_all)
                        JourneyChip(label, filter.scene == scene, { onFilter { it.copy(scene = scene) } })
                    }
                }
            }

            GalleryAxis.BEST -> Chips {
                BestView.entries.forEach { best -> JourneyChip(stringResource(best.label()), filter.best == best, { onFilter { it.copy(best = best) } }) }
            }

            else -> Unit
        }
    }
}

/** 장면 필터. null은 전체이다. */
private val THEMES = listOf(null, "food", "scenery", "portrait", "lodging")

private fun GalleryAxis.label() = when (this) {
    GalleryAxis.DAY -> R.string.gallery_axis_day
    GalleryAxis.PLACE -> R.string.gallery_axis_place
    GalleryAxis.THEME -> R.string.gallery_axis_theme
    GalleryAxis.BEST -> R.string.gallery_axis_best
}

private fun BestView.label() = when (this) {
    BestView.BURST -> R.string.gallery_best_burst
    BestView.FAVORITE -> R.string.gallery_best_favorite
    BestView.HIGHLIGHT -> R.string.gallery_best_highlight
}

@Composable
private fun Chips(content: @Composable () -> Unit) {
    Row(
        Modifier.fillMaxWidth().horizontalScroll(rememberScrollState()).padding(horizontal = JourneySpace.page),
        horizontalArrangement = Arrangement.spacedBy(8.dp),
    ) { content() }
}

/** 자판의 검색 버튼을 누를 때 찾는다. */
@Composable
private fun Search(submitted: String, onSearch: (String) -> Unit) {
    var text by rememberSaveable(submitted) { mutableStateOf(submitted) }
    val keyboard = LocalSoftwareKeyboardController.current
    OutlinedTextField(
        value = text,
        onValueChange = { text = it },
        modifier = Modifier.fillMaxWidth().padding(horizontal = JourneySpace.page, vertical = 4.dp).testTag("gallery-search"),
        textStyle = JourneyType.body,
        placeholder = { Text(stringResource(R.string.gallery_search_hint), style = JourneyType.body) },
        leadingIcon = { JourneyIcon(JourneyIcons.Search, contentDescription = null, size = 20.dp) },
        trailingIcon = if (text.isEmpty()) {
            null
        } else {
            {
                JourneyIconButton(
                    JourneyIcons.Close, stringResource(R.string.gallery_search_clear),
                    onClick = {
                        text = ""
                        onSearch("")
                    },
                )
            }
        },
        keyboardOptions = KeyboardOptions(imeAction = ImeAction.Search),
        keyboardActions = KeyboardActions(
            onSearch = {
                keyboard?.hide()
                onSearch(text)
            },
        ),
        singleLine = true,
        shape = JourneyShape.input,
    )
}

@Composable
private fun Notice(notice: GalleryNotice, onReload: () -> Unit) {
    val c = JourneyTheme.colors
    Column(
        Modifier.fillMaxWidth().padding(horizontal = JourneySpace.page, vertical = 8.dp).background(c.bgWeak, JourneyShape.input)
            .padding(horizontal = 12.dp, vertical = 8.dp).semantics { liveRegion = LiveRegionMode.Polite },
    ) {
        Row(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically) {
            JourneyIcon(JourneyIcons.CloudOff, contentDescription = null, size = 20.dp, tint = c.textSub)
            val text = if (notice == GalleryNotice.SEARCH_OFFLINE) R.string.gallery_search_offline else R.string.gallery_highlight_failed
            Text(stringResource(text), color = c.text, style = JourneyType.sub)
        }
        JourneyButton(stringResource(R.string.gallery_retry), onReload, Modifier.align(Alignment.End), JourneyButtonStyle.Ghost)
    }
}

@Composable
private fun Loading() {
    val label = stringResource(R.string.gallery_loading)
    Box(Modifier.fillMaxWidth().heightIn(min = 160.dp), contentAlignment = Alignment.Center) {
        CircularProgressIndicator(Modifier.semantics { contentDescription = label })
    }
}

@Composable
private fun Empty(filter: GalleryFilter, onAdd: () -> Unit) {
    val title = when {
        filter.searching -> R.string.gallery_empty_search
        filter.highlights -> R.string.gallery_empty_highlight
        filter.axis == GalleryAxis.BEST && filter.best == BestView.FAVORITE -> R.string.gallery_empty_favorite
        else -> R.string.gallery_empty
    }
    val addable = title == R.string.gallery_empty
    EmptyState(
        stringResource(title), Modifier.testTag("gallery-empty"), icon = JourneyIcons.Photos,
        actionLabel = if (addable) stringResource(R.string.gallery_add) else null, onAction = if (addable) onAdd else null,
    )
}
