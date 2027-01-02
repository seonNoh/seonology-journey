package com.seonology.journey.feature.media

import androidx.compose.foundation.background
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.gestures.calculateZoom
import androidx.compose.foundation.gestures.detectVerticalDragGestures
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.grid.LazyGridState
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.shadow
import androidx.compose.ui.input.pointer.PointerEventPass
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.ProgressBarRangeInfo
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.progressBarRangeInfo
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.setProgress
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.dp
import com.seonology.journey.core.database.MediaDate
import com.seonology.journey.core.designsystem.JourneyIcon
import com.seonology.journey.core.designsystem.JourneyIcons
import com.seonology.journey.core.designsystem.JourneyShape
import com.seonology.journey.core.designsystem.JourneySpace
import com.seonology.journey.core.designsystem.JourneyTheme
import com.seonology.journey.core.designsystem.JourneyType
import com.seonology.journey.core.designsystem.StatusPill
import com.seonology.journey.core.model.TimeText
import kotlinx.coroutines.delay
import kotlin.math.roundToInt

/** 격자의 열 수 */
internal object GridColumns {
    private val WIDE = 600.dp

    /** 펼친 화면에서 한 칸의 최소 폭 */
    private val CELL = 160.dp
    private val NARROW_RANGE = 2..6
    private val WIDE_RANGE = 3..10

    /** 휴대폰은 3열, 펼친 화면은 폭에 맞춘다. */
    fun default(width: androidx.compose.ui.unit.Dp): Int = if (width < WIDE) 3 else (width / CELL).toInt().coerceIn(WIDE_RANGE)

    /** [step]이 1이면 한 열을 늘려 사진이 작아지고, -1이면 커진다. */
    fun change(now: Int, step: Int, width: androidx.compose.ui.unit.Dp): Int = (now + step).coerceIn(if (width < WIDE) NARROW_RANGE else WIDE_RANGE)
}

/**
 * 두 손가락을 벌리면 [onStep]에 -1, 모으면 1을 넘긴다. 한 번에 여러 단계를 이어서 바꿀 수 있다.
 * 두 손가락이 닿은 동안에는 격자가 스크롤되거나 사진이 눌리지 않게 입력을 먼저 가져간다.
 */
@Composable
internal fun Modifier.pinchColumns(onStep: (Int) -> Unit): Modifier {
    val step by rememberUpdatedState(onStep)
    return pointerInput(Unit) {
        awaitEachGesture {
            awaitFirstDown(requireUnconsumed = false, pass = PointerEventPass.Initial)
            var zoom = 1f
            do {
                val event = awaitPointerEvent(PointerEventPass.Initial)
                if (event.changes.count { it.pressed } >= 2) {
                    zoom *= event.calculateZoom()
                    event.changes.forEach { it.consume() }
                    if (zoom > PINCH) {
                        step(-1)
                        zoom = 1f
                    } else if (zoom < 1 / PINCH) {
                        step(1)
                        zoom = 1f
                    }
                }
            } while (event.changes.any { it.pressed })
        }
    }
}

/** 이만큼 벌리거나 모을 때마다 한 열씩 바뀐다. */
private const val PINCH = 1.3f

/** 사진 한 장. [selecting]이면 눌러서 고른다. [compact]이면 칸이 좁아 길이를 적지 않는다. [preview]는 그림 위에 겹치는 짧은 미리보기이다. */
@Composable
internal fun GalleryTile(
    photo: GalleryEntry.Photo,
    selecting: Boolean,
    selected: Boolean,
    compact: Boolean,
    onClick: () -> Unit,
    onSelect: () -> Unit,
    onImageFailed: () -> Unit,
    preview: (@Composable (Modifier) -> Unit)?,
) {
    val c = JourneyTheme.colors
    val item = photo.item
    val description = item.description()
    val chosen = stringResource(R.string.gallery_selected)
    Box(
        Modifier.aspectRatio(1f).testTag("photo").combinedClickable(
            role = if (selecting) Role.Checkbox else Role.Button, onLongClickLabel = stringResource(R.string.gallery_select), onLongClick = onSelect,
            onClick = if (selecting) onSelect else onClick,
        ).semantics {
            contentDescription = description
            if (selecting) this.selected = selected
            if (selected) stateDescription = chosen
        },
    ) {
        MediaImage(item, large = false, onImageFailed, Modifier.fillMaxSize())
        preview?.invoke(Modifier.fillMaxSize())
        if (selected) Box(Modifier.fillMaxSize().background(c.text.copy(alpha = DIM)))
        if (item.isVideo) {
            val time = (photo.matchMs ?: item.durationMs?.toLong())?.takeIf { !compact }
            if (time == null) {
                Badge(JourneyIcons.PlayFilled, Modifier.align(Alignment.BottomStart))
            } else {
                StatusPill(clock(time), Modifier.align(Alignment.BottomStart).padding(4.dp), icon = JourneyIcons.PlayFilled)
            }
        }
        if (item.isFavorite) Badge(JourneyIcons.HeartFilled, Modifier.align(Alignment.BottomEnd))
        if (selected) Badge(JourneyIcons.Check, Modifier.align(Alignment.TopEnd))
    }
}

/** 고른 사진을 어둡게 하는 정도 */
private const val DIM = 0.4f

/** 어떤 사진 위에서도 보이도록 바탕을 깐 아이콘 */
@Composable
private fun Badge(icon: Int, modifier: Modifier) {
    val c = JourneyTheme.colors
    Box(modifier.padding(4.dp).size(24.dp).background(c.bg, JourneyShape.pill), contentAlignment = Alignment.Center) {
        JourneyIcon(icon, contentDescription = null, size = 16.dp, tint = c.text)
    }
}

/**
 * 오른쪽 가장자리의 빠른 스크롤. 스크롤하는 동안과 끝난 뒤 잠깐 나오고, 손잡이를 끌면 그 날짜로 뛴다.
 * [before]는 격자에서 사진보다 앞에 있는 줄(제목, 보기 선택)의 수이다.
 */
@Composable
internal fun FastScroller(grid: LazyGridState, dates: List<MediaDate>, count: Int, before: Int, padding: PaddingValues, modifier: Modifier = Modifier) {
    val total = remember(dates) { dates.sumOf { it.count } }
    if (count < MIN_PHOTOS || total == 0) return
    val c = JourneyTheme.colors
    var dragged by remember { mutableStateOf<Float?>(null) }
    var visible by remember { mutableStateOf(false) }
    LaunchedEffect(grid.isScrollInProgress, dragged != null) {
        if (grid.isScrollInProgress || dragged != null) {
            visible = true
        } else {
            delay(HIDE_MS)
            visible = false
        }
    }
    val scrolled by remember(grid, count, before) { derivedStateOf { ((grid.firstVisibleItemIndex - before).toFloat() / count).coerceIn(0f, 1f) } }
    val now = dragged ?: scrolled
    fun jump(fraction: Float) = grid.requestScrollToItem(before + (fraction * (count - 1)).roundToInt())

    val label = dateAt(dates, (now * (total - 1)).roundToInt())?.let(TimeText::monthDay).orEmpty()
    val name = stringResource(R.string.gallery_fast_scroll)
    BoxWithConstraints(modifier.padding(padding).fillMaxHeight()) {
        val height = with(LocalDensity.current) { (maxHeight - HANDLE).toPx() }.coerceAtLeast(1f)
        val position = Modifier.offset { IntOffset(0, (now * height).roundToInt()) }
        if (!visible) return@BoxWithConstraints
        if (dragged != null) {
            Box(
                Modifier.align(Alignment.TopEnd).then(position).padding(end = JourneySpace.touch + 8.dp).height(HANDLE)
                    .background(c.text, JourneyShape.pill).padding(horizontal = 16.dp),
                contentAlignment = Alignment.Center,
            ) { Text(label, color = c.bg, style = JourneyType.bodyStrong, maxLines = 1) }
        }
        Box(
            Modifier.align(Alignment.TopEnd).then(position).size(JourneySpace.touch, HANDLE).testTag("fast-scroll")
                .semantics {
                    contentDescription = name
                    stateDescription = label
                    progressBarRangeInfo = ProgressBarRangeInfo(now, 0f..1f)
                    setProgress { target ->
                        jump(target.coerceIn(0f, 1f))
                        true
                    }
                }
                .dragFraction({ now }, height, onMove = {
                    dragged = it
                    jump(it)
                }, onEnd = { dragged = null }),
            contentAlignment = Alignment.CenterEnd,
        ) {
            Box(Modifier.padding(end = 4.dp).shadow(if (c.isDark) 0.dp else 2.dp, JourneyShape.pill).background(c.textSub, JourneyShape.pill).width(8.dp).height(HANDLE))
        }
    }
}

@Composable
private fun Modifier.dragFraction(start: () -> Float, height: Float, onMove: (Float) -> Unit, onEnd: () -> Unit): Modifier {
    val from by rememberUpdatedState(start)
    val move by rememberUpdatedState(onMove)
    val end by rememberUpdatedState(onEnd)
    val length by rememberUpdatedState(height)
    var at by remember { mutableFloatStateOf(0f) }
    return pointerInput(Unit) {
        detectVerticalDragGestures(
            onDragStart = {
                at = from()
                move(at)
            },
            onDragEnd = { end() },
            onDragCancel = { end() },
        ) { change, amount ->
            change.consume()
            at = (at + amount / length).coerceIn(0f, 1f)
            move(at)
        }
    }
}

private val HANDLE = 48.dp
private const val HIDE_MS = 1_500L

/** 이보다 적으면 손으로 충분히 넘길 수 있어 손잡이를 두지 않는다. */
private const val MIN_PHOTOS = 60
