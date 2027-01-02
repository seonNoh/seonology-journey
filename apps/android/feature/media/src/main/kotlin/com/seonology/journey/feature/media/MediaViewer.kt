package com.seonology.journey.feature.media

import android.view.WindowManager
import androidx.activity.compose.LocalActivity
import androidx.annotation.OptIn
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.gestures.rememberTransformableState
import androidx.compose.foundation.gestures.transformable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.WindowInsetsSides
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.only
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.safeDrawingPadding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.pager.HorizontalPager
import androidx.compose.foundation.pager.PagerState
import androidx.compose.foundation.pager.rememberPagerState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clipToBounds
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.isSpecified
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.IntSize
import androidx.compose.ui.unit.dp
import androidx.hilt.lifecycle.viewmodel.compose.hiltViewModel
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LifecycleEventEffect
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.media3.common.Player
import androidx.media3.common.util.UnstableApi
import androidx.media3.ui.compose.ContentFrame
import androidx.media3.ui.compose.SURFACE_TYPE_TEXTURE_VIEW
import androidx.paging.LoadState
import androidx.paging.compose.LazyPagingItems
import androidx.paging.compose.collectAsLazyPagingItems
import androidx.paging.compose.itemKey
import com.seonology.journey.api.model.MediaItem
import com.seonology.journey.api.model.OriginalState
import com.seonology.journey.api.model.ProcessingStatus
import com.seonology.journey.core.designsystem.BookPanes
import com.seonology.journey.core.designsystem.FoldPosture
import com.seonology.journey.core.designsystem.JourneyButton
import com.seonology.journey.core.designsystem.JourneyButtonStyle
import com.seonology.journey.core.designsystem.JourneyFold
import com.seonology.journey.core.designsystem.JourneyIconButton
import com.seonology.journey.core.designsystem.JourneyIcons
import com.seonology.journey.core.designsystem.JourneySnackbarHost
import com.seonology.journey.core.designsystem.JourneySpace
import com.seonology.journey.core.designsystem.JourneyTheme
import com.seonology.journey.core.designsystem.JourneyType
import com.seonology.journey.core.designsystem.StatusPill
import com.seonology.journey.core.designsystem.StatusTone
import com.seonology.journey.core.designsystem.TabletopPanes
import com.seonology.journey.core.designsystem.rememberFold
import com.seonology.journey.core.designsystem.showUndo
import com.seonology.journey.feature.media.player.MediaLinks
import com.seonology.journey.feature.media.player.MediaViewerViewModel
import com.seonology.journey.feature.media.player.Playback
import com.seonology.journey.feature.media.player.VideoControls
import com.seonology.journey.feature.media.player.ViewerList
import com.seonology.journey.core.designsystem.R as Design

/** 크게 보기의 화면 묶음. [mediaEntries]에 넣는다. [actions]는 갤러리와 같은 것을 넘긴다. */
fun viewerEntries(actions: MediaActions = MediaActions()): MediaEntries = { nav ->
    entry<MediaViewerKey> { key -> MediaViewerRoute(key, nav, actions) }
}

/** 화면 전체를 쓰는 크게 보기. 별도의 창이 아니므로 접힘선의 좌표가 그대로 맞고, 접거나 펼쳐도 보던 사진과 재생 위치가 남는다. */
@Composable
internal fun MediaViewerRoute(
    key: MediaViewerKey,
    nav: MediaNavigation,
    actions: MediaActions,
    viewModel: MediaViewerViewModel = hiltViewModel<MediaViewerViewModel, MediaViewerViewModel.Factory>(creationCallback = { it.create(key) }),
) {
    val list by viewModel.list.collectAsStateWithLifecycle()
    val photos = viewModel.photos.collectAsLazyPagingItems()
    val links by viewModel.links.collectAsStateWithLifecycle()
    val playback by viewModel.playback.collectAsStateWithLifecycle()
    val player by viewModel.surface.collectAsStateWithLifecycle()
    val undoable by viewModel.undoable.collectAsStateWithLifecycle()
    val snackbar = remember { SnackbarHostState() }
    val undo = stringResource(Design.string.action_undo)
    val photoDeleted = stringResource(R.string.media_deleted)
    val videoDeleted = stringResource(R.string.media_video_deleted)

    LifecycleEventEffect(Lifecycle.Event.ON_STOP) { viewModel.pause() }
    KeepScreenOn(playback.active)
    LaunchedEffect(undoable) {
        undoable?.let { if (snackbar.showUndo(if (it.isVideo) videoDeleted else photoDeleted, undo)) viewModel.undo(it.id) }
    }
    val ready = list as? ViewerList.Ready
    // 마지막 사진을 지웠거나, 다른 기기에서 지운 사진을 열었다.
    val empty = list == ViewerList.Gone || ready != null && photos.itemCount == 0 && photos.loadState.refresh is LoadState.NotLoading
    val back by rememberUpdatedState(nav.back)
    LaunchedEffect(empty) { if (empty) back() }

    Box(Modifier.fillMaxSize().background(JourneyTheme.colors.bg)) {
        // 첫 쪽을 받기 전에 그리면 시작 위치를 잃는다.
        if (ready != null && photos.itemCount > 0) {
            val pager = rememberPagerState(ready.start.coerceAtMost(photos.itemCount - 1)) { photos.itemCount }
            val current = photos.at(pager.settledPage)
            LaunchedEffect(current?.id, current?.version) { current?.let(viewModel::onShown) }
            MediaViewer(
                photos = photos,
                pager = pager,
                links = links?.takeIf { it.first == photos.at(pager.currentPage)?.id }?.second ?: MediaLinks(),
                playback = playback,
                player = player,
                fold = rememberFold(),
                actions = actions,
                on = ViewerEvents(
                    close = nav.back, favorite = viewModel::favorite, delete = viewModel::delete, toggle = viewModel::toggle, seek = viewModel::seek,
                    openPlace = nav.openPlace, openTransaction = nav.openTransaction, imageFailed = viewModel::onImageFailed,
                ),
            )
        } else {
            Box(Modifier.fillMaxSize().safeDrawingPadding()) {
                CloseButton(nav.back)
                CircularProgressIndicator(Modifier.align(Alignment.Center))
            }
        }
        JourneySnackbarHost(snackbar, Modifier.align(Alignment.BottomCenter).safeDrawingPadding())
    }
}

/** 재생하는 동안 화면이 꺼지지 않게 한다. */
@Composable
private fun KeepScreenOn(on: Boolean) {
    val window = LocalActivity.current?.window ?: return
    DisposableEffect(window, on) {
        if (on) window.addFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON)
        onDispose { if (on) window.clearFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON) }
    }
}

/** 크게 보기에서 누른 것 */
internal class ViewerEvents(
    val close: () -> Unit = {},
    val favorite: (MediaItem) -> Unit = {},
    val delete: (MediaItem) -> Unit = {},
    val toggle: (MediaItem) -> Unit = {},
    val seek: (MediaItem, Long) -> Unit = { _, _ -> },
    val openPlace: (String) -> Unit = {},
    val openTransaction: (String) -> Unit = {},
    val imageFailed: (MediaItem) -> Unit = {},
)

/** 목록이 줄어든 직후에는 쪽 번호가 목록을 벗어날 수 있다. */
private fun LazyPagingItems<MediaItem>.at(index: Int): MediaItem? = if (index in 0 until itemCount) peek(index) else null

/**
 * 세워서 접으면 위에 사진, 아래에 조작을 두고, 책처럼 접으면 좌우로 나눈다. 펼친 화면은 오른쪽에 설명을 둔다.
 * 어느 배치에서도 [pager]와 확대 상태는 그대로 이어진다.
 */
@Composable
internal fun MediaViewer(
    photos: LazyPagingItems<MediaItem>,
    pager: PagerState,
    modifier: Modifier = Modifier,
    links: MediaLinks = MediaLinks(),
    playback: Playback = Playback(),
    player: Player? = null,
    fold: JourneyFold = JourneyFold(),
    actions: MediaActions = MediaActions(),
    on: ViewerEvents = ViewerEvents(),
) {
    val zoom = remember(pager.settledPage) { ZoomState() }
    val current = photos.at(pager.currentPage)
    val pages: @Composable (Modifier) -> Unit = { area ->
        HorizontalPager(pager, area.testTag("viewer-pager"), key = photos.itemKey { it.id }, userScrollEnabled = !zoom.zoomed) { page ->
            val item = if (page < photos.itemCount) photos[page] else null
            if (item == null) {
                Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) { CircularProgressIndicator() }
            } else {
                Page(item, zoom.takeIf { page == pager.settledPage }, playback, player, on)
            }
        }
    }
    val details: @Composable (Modifier) -> Unit = { area -> current?.let { Details(it, zoom, links, playback, actions, on, area) } }

    Box(modifier.fillMaxSize().background(JourneyTheme.colors.bg)) {
        when (fold.posture) {
            // 접히는 부분의 좌표는 창 기준이므로 바깥에 여백을 두지 않고 칸마다 둔다.
            FoldPosture.TABLETOP -> TabletopPanes(
                fold,
                top = { Framed(on.close, WindowInsetsSides.Top + WindowInsetsSides.Horizontal, pages) },
                bottom = { details(Modifier.fillMaxSize().safeSides(WindowInsetsSides.Bottom + WindowInsetsSides.Horizontal)) },
                modifier = Modifier.fillMaxSize(),
            )

            FoldPosture.BOOK -> BookPanes(
                fold,
                start = { Framed(on.close, WindowInsetsSides.Vertical + WindowInsetsSides.Start, pages) },
                end = { details(Modifier.fillMaxSize().safeSides(WindowInsetsSides.Vertical + WindowInsetsSides.End)) },
                modifier = Modifier.fillMaxSize(),
            )

            FoldPosture.FLAT -> BoxWithConstraints(Modifier.fillMaxSize().safeDrawingPadding()) {
                val wide = maxWidth >= 600.dp
                val detailsMax = maxHeight * 0.45f // 글자를 크게 써도 사진이 절반 이상 보인다
                Column(Modifier.fillMaxSize()) {
                    CloseButton(on.close)
                    if (wide) {
                        Row(Modifier.weight(1f)) {
                            pages(Modifier.weight(1f).fillMaxHeight())
                            details(Modifier.width(320.dp).fillMaxHeight())
                        }
                    } else {
                        pages(Modifier.weight(1f).fillMaxWidth())
                        details(Modifier.fillMaxWidth().heightIn(max = detailsMax))
                    }
                }
            }
        }
    }
}

@Composable
private fun Modifier.safeSides(sides: WindowInsetsSides) = windowInsetsPadding(WindowInsets.safeDrawing.only(sides))

/** 닫기 버튼과 사진. 접은 화면의 위쪽이나 왼쪽 칸에 놓는다. */
@Composable
private fun Framed(onClose: () -> Unit, sides: WindowInsetsSides, pages: @Composable (Modifier) -> Unit) {
    Column(Modifier.fillMaxSize().safeSides(sides)) {
        CloseButton(onClose)
        pages(Modifier.weight(1f).fillMaxWidth())
    }
}

@Composable
private fun CloseButton(onClose: () -> Unit) =
    JourneyIconButton(JourneyIcons.Close, stringResource(Design.string.action_close), onClose, Modifier.padding(4.dp).testTag("viewer-close"))

@Composable
private fun Page(item: MediaItem, zoom: ZoomState?, playback: Playback, player: Player?, on: ViewerEvents) {
    val description = item.description()
    val picture: @Composable () -> Unit = {
        MediaImage(
            item, large = true, { on.imageFailed(item) },
            Modifier.fillMaxSize().then(if (zoom != null && !item.isVideo) Modifier.zoomable(zoom) else Modifier)
                .semantics { contentDescription = description },
        )
    }
    val opened = item.isVideo && zoom != null && playback.id == item.id
    Box(Modifier.fillMaxSize().clipToBounds(), contentAlignment = Alignment.Center) {
        if (opened && player != null) Video(player, item, playback, on, picture) else picture()
        if (!item.isVideo) return@Box
        when {
            opened && playback.status == Playback.Status.LOADING -> CircularProgressIndicator()
            opened && playback.status != Playback.Status.FAILED -> Unit
            else -> JourneyButton(stringResource(R.string.media_play), { on.toggle(item) }, Modifier.testTag("viewer-play"), icon = JourneyIcons.PlayFilled)
        }
    }
}

/** 첫 장면이 나올 때까지 [poster]를 보여 준다. 화면을 누르면 멈추거나 이어서 재생한다. */
@OptIn(UnstableApi::class)
@Composable
private fun Video(player: Player, item: MediaItem, playback: Playback, on: ViewerEvents, poster: @Composable () -> Unit) {
    val label = stringResource(if (playback.active) R.string.media_pause else R.string.media_play)
    ContentFrame(
        player, Modifier.fillMaxSize().clickable(interactionSource = null, indication = null, onClickLabel = label) { on.toggle(item) }.testTag("viewer-video"),
        surfaceType = SURFACE_TYPE_TEXTURE_VIEW, contentScale = ContentScale.Fit, shutter = poster,
    )
}

@Composable
private fun Details(
    item: MediaItem,
    zoom: ZoomState,
    links: MediaLinks,
    playback: Playback,
    actions: MediaActions,
    on: ViewerEvents,
    modifier: Modifier,
) {
    val c = JourneyTheme.colors
    Column(modifier.verticalScroll(rememberScrollState()).padding(JourneySpace.page), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        if (item.isVideo) {
            val now = playback.takeIf { it.id == item.id } ?: Playback(durationMs = item.durationMs?.toLong() ?: 0)
            VideoControls(now, { on.toggle(item) }, { on.seek(item, it) })
        }
        Text(item.aiCaption ?: item.typeLabel(), color = c.text, style = JourneyType.bodyStrong)
        val place = listOfNotNull(item.placeLabel, item.takenTime()).joinToString(" · ")
        if (place.isNotEmpty()) Text(place, color = c.textSub, style = JourneyType.sub)
        Text(item.fileInfo(), color = c.textSub, style = JourneyType.sub)
        States(item)
        if (item.aiTags.isNotEmpty()) {
            FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                item.aiTags.forEach { StatusPill(it) }
            }
        }
        FlowRow {
            JourneyIconButton(
                if (item.isFavorite) JourneyIcons.HeartFilled else JourneyIcons.Heart,
                stringResource(if (item.isFavorite) R.string.media_favorite_remove else R.string.media_favorite_add),
                { on.favorite(item) },
                Modifier.testTag("viewer-favorite"),
                tint = if (item.isFavorite) c.brandText else c.textSub,
            )
            if (!item.isVideo) {
                JourneyIconButton(
                    JourneyIcons.Search,
                    stringResource(if (zoom.zoomed) R.string.media_zoom_out else R.string.media_zoom_in),
                    zoom::toggle,
                    Modifier.testTag("viewer-zoom"),
                )
            }
            MediaActionButtons(listOf(item.id), actions, downloadable = item.original == OriginalState.STORED)
            JourneyIconButton(
                JourneyIcons.Trash, stringResource(Design.string.action_delete), { on.delete(item) }, Modifier.testTag("viewer-delete"), tint = c.error,
            )
        }
        Links(links, on)
    }
}

/** 원본이나 처리에 남은 일이 있을 때만 나온다. */
@Composable
private fun States(item: MediaItem) {
    val states = listOfNotNull(
        when (item.original) {
            OriginalState.PENDING -> R.string.media_original_pending to StatusTone.Neutral
            OriginalState.SKIPPED -> R.string.media_original_skipped to StatusTone.Neutral
            OriginalState.STORED -> null
        },
        when (item.processing) {
            ProcessingStatus.PENDING -> R.string.media_processing to StatusTone.Neutral
            ProcessingStatus.FAILED -> R.string.media_processing_failed to StatusTone.Warning
            ProcessingStatus.READY -> null
        },
    )
    if (states.isEmpty()) return
    FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        states.forEach { (text, tone) -> StatusPill(stringResource(text), tone = tone) }
    }
}

/** 연결된 방문과 지출. 지출의 금액은 적지 않는다. 가계부 잠금은 거래 화면이 처리한다. */
@Composable
private fun Links(links: MediaLinks, on: ViewerEvents) {
    if (links.placeId == null && links.transactionIds.isEmpty()) return
    FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        links.placeId?.let { id ->
            JourneyButton(
                stringResource(R.string.media_open_place), { on.openPlace(id) }, Modifier.testTag("viewer-place"), JourneyButtonStyle.Secondary,
                icon = JourneyIcons.Places,
            )
        }
        links.transactionIds.forEachIndexed { index, id ->
            val label = if (links.transactionIds.size == 1) {
                stringResource(R.string.media_open_transaction)
            } else {
                stringResource(R.string.media_open_transaction_number, index + 1)
            }
            JourneyButton(
                label, { on.openTransaction(id) }, Modifier.testTag("viewer-transaction-$index"), JourneyButtonStyle.Secondary, icon = JourneyIcons.Ledger,
            )
        }
    }
}

/** 확대 배율과 위치. 사진이 화면 밖으로 벗어나지 않게 제한한다. */
@Stable
internal class ZoomState {
    var scale by mutableFloatStateOf(1f)
        private set
    var offset by mutableStateOf(Offset.Zero)
        private set
    var size = IntSize.Zero
    val zoomed get() = scale > 1f

    /** 두 손가락의 가운데([center])가 가리키는 곳이 움직이지 않게 확대한다. */
    fun change(center: Offset, zoom: Float, pan: Offset) {
        val next = (scale * zoom).coerceIn(1f, MAX)
        val from = if (center.isSpecified) center - Offset(size.width / 2f, size.height / 2f) else Offset.Zero
        move(next, offset + pan + (from - offset) * (1 - next / scale))
    }

    fun toggle() = move(if (zoomed) 1f else DOUBLE_TAP, Offset.Zero)

    private fun move(next: Float, to: Offset) {
        val x = size.width * (next - 1) / 2
        val y = size.height * (next - 1) / 2
        scale = next
        offset = Offset(to.x.coerceIn(-x, x), to.y.coerceIn(-y, y))
    }

    private companion object {
        const val MAX = 5f
        const val DOUBLE_TAP = 2.5f
    }
}

/** 두 손가락으로 확대하고, 두 번 두드리면 확대하거나 되돌린다. 확대하지 않았을 때는 옆으로 밀어 사진을 넘긴다. */
@Composable
private fun Modifier.zoomable(zoom: ZoomState): Modifier {
    val state = rememberTransformableState { center, change, pan, _ -> zoom.change(center, change, pan) }
    return onSizeChanged { zoom.size = it }
        .pointerInput(zoom) { detectTapGestures(onDoubleTap = { zoom.toggle() }) }
        .transformable(state, canPan = { zoom.zoomed })
        .graphicsLayer {
            scaleX = zoom.scale
            scaleY = zoom.scale
            translationX = zoom.offset.x
            translationY = zoom.offset.y
        }
}
