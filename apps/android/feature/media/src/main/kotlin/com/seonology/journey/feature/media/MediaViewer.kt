package com.seonology.journey.feature.media

import android.content.ActivityNotFoundException
import android.content.Context
import android.content.Intent
import android.widget.Toast
import androidx.compose.foundation.background
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.gestures.rememberTransformableState
import androidx.compose.foundation.gestures.transformable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawingPadding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.pager.HorizontalPager
import androidx.compose.foundation.pager.rememberPagerState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clipToBounds
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.isSpecified
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.IntSize
import androidx.compose.ui.unit.dp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import androidx.core.net.toUri
import com.seonology.journey.api.model.MediaItem
import com.seonology.journey.core.designsystem.JourneyButton
import com.seonology.journey.core.designsystem.JourneyIconButton
import com.seonology.journey.core.designsystem.JourneyIcons
import com.seonology.journey.core.designsystem.JourneySpace
import com.seonology.journey.core.designsystem.JourneyTheme
import com.seonology.journey.core.designsystem.JourneyType
import com.seonology.journey.core.designsystem.StatusPill
import kotlinx.coroutines.launch
import com.seonology.journey.core.designsystem.R as Design

/** 화면 전체를 덮는 크게 보기. 뒤로 가기로 닫힌다. */
@Composable
internal fun MediaViewerDialog(
    items: List<MediaItem>,
    startId: String,
    onClose: () -> Unit,
    onFavorite: (MediaItem) -> Unit,
    onDelete: (MediaItem) -> Unit,
    playableUrl: suspend (MediaItem) -> String?,
    onImageFailed: () -> Unit,
) {
    val start = items.indexOfFirst { it.id == startId }
    if (start < 0) {
        // 다른 기기에서 지웠거나, 다시 열린 화면이 아직 목록을 받지 못했다.
        if (items.isNotEmpty()) LaunchedEffect(startId) { onClose() }
        return
    }
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    var opening by remember { mutableStateOf(false) }
    Dialog(onClose, DialogProperties(usePlatformDefaultWidth = false, decorFitsSystemWindows = false)) {
        MediaViewer(
            items = items,
            start = start,
            onClose = onClose,
            onFavorite = onFavorite,
            onDelete = onDelete,
            onPlay = { item ->
                opening = true
                scope.launch {
                    val url = playableUrl(item)
                    opening = false
                    if (url == null) context.toast(R.string.media_video_no_url) else openVideo(context, url, item.mimeType)
                }
            },
            playEnabled = !opening,
            onImageFailed = onImageFailed,
        )
    }
}

@Composable
internal fun MediaViewer(
    items: List<MediaItem>,
    start: Int,
    onClose: () -> Unit,
    onFavorite: (MediaItem) -> Unit,
    onDelete: (MediaItem) -> Unit,
    onPlay: (MediaItem) -> Unit,
    modifier: Modifier = Modifier,
    playEnabled: Boolean = true,
    onImageFailed: () -> Unit = {},
) {
    val pager = rememberPagerState(start) { items.size }
    val zoom = remember(pager.settledPage) { ZoomState() }
    val current = items.getOrNull(pager.currentPage) ?: return
    val pages: @Composable (Modifier) -> Unit = { area ->
        HorizontalPager(pager, area.testTag("viewer-pager"), key = { items[it].id }, userScrollEnabled = !zoom.zoomed) { page ->
            Page(items[page], zoom.takeIf { page == pager.settledPage }, playEnabled, onPlay, onImageFailed)
        }
    }
    val details: @Composable (Modifier) -> Unit = { area -> Details(current, zoom, onFavorite, onDelete, area) }

    BoxWithConstraints(modifier.fillMaxSize().background(JourneyTheme.colors.bg).safeDrawingPadding()) {
        val wide = maxWidth >= 600.dp
        val detailsMax = maxHeight * 0.45f // 글자를 크게 써도 사진이 절반 이상 보인다
        Column(Modifier.fillMaxSize()) {
            JourneyIconButton(JourneyIcons.Close, stringResource(Design.string.action_close), onClose, Modifier.padding(4.dp).testTag("viewer-close"))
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

@Composable
private fun Page(item: MediaItem, zoom: ZoomState?, playEnabled: Boolean, onPlay: (MediaItem) -> Unit, onImageFailed: () -> Unit) {
    val description = item.description()
    Box(Modifier.fillMaxSize().clipToBounds(), contentAlignment = Alignment.Center) {
        MediaImage(
            item, large = true, onImageFailed,
            Modifier.fillMaxSize().then(if (zoom != null && !item.isVideo) Modifier.zoomable(zoom) else Modifier)
                .semantics { contentDescription = description },
        )
        if (item.isVideo) {
            JourneyButton(
                stringResource(R.string.media_play), { onPlay(item) }, Modifier.testTag("viewer-play"), icon = JourneyIcons.PlayFilled, enabled = playEnabled,
            )
        }
    }
}

@Composable
private fun Details(item: MediaItem, zoom: ZoomState, onFavorite: (MediaItem) -> Unit, onDelete: (MediaItem) -> Unit, modifier: Modifier) {
    val c = JourneyTheme.colors
    Column(modifier.verticalScroll(rememberScrollState()).padding(JourneySpace.page), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        Text(item.aiCaption ?: item.typeLabel(), color = c.text, style = JourneyType.bodyStrong)
        val place = listOfNotNull(item.placeLabel, item.takenTime()).joinToString(" · ")
        if (place.isNotEmpty()) Text(place, color = c.textSub, style = JourneyType.sub)
        if (item.aiTags.isNotEmpty()) {
            FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                item.aiTags.forEach { StatusPill(it) }
            }
        }
        Row {
            JourneyIconButton(
                if (item.isFavorite) JourneyIcons.HeartFilled else JourneyIcons.Heart,
                stringResource(if (item.isFavorite) R.string.media_favorite_remove else R.string.media_favorite_add),
                { onFavorite(item) },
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
            JourneyIconButton(
                JourneyIcons.Trash, stringResource(Design.string.action_delete), { onDelete(item) }, Modifier.testTag("viewer-delete"), tint = c.error,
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

/** 다른 앱으로 동영상을 재생한다. */
private fun openVideo(context: Context, url: String, mime: String) {
    val intent = Intent(Intent.ACTION_VIEW).setDataAndType(url.toUri(), mime.takeIf { it.startsWith("video/") } ?: "video/*")
    try {
        context.startActivity(intent)
    } catch (_: ActivityNotFoundException) {
        context.toast(R.string.media_video_no_app)
    }
}

private fun Context.toast(text: Int) = Toast.makeText(this, text, Toast.LENGTH_SHORT).show()
