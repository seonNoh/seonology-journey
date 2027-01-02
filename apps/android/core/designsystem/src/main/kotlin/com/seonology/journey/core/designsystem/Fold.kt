package com.seonology.journey.core.designsystem

import androidx.compose.foundation.layout.Box
import androidx.compose.material3.adaptive.Posture
import androidx.compose.material3.adaptive.currentWindowAdaptiveInfoV2
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.remember
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clipToBounds
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.layout.Layout
import androidx.compose.ui.layout.positionInWindow
import androidx.compose.ui.unit.Constraints
import kotlin.math.ceil
import kotlin.math.floor

/** 펼친 휴대폰의 자세 */
enum class FoldPosture {
    /** 접히지 않는 휴대폰, 접은 화면, 완전히 펼친 화면 */
    FLAT,

    /** 책처럼 반쯤 접음. 접힘선이 세로이다. */
    BOOK,

    /** 세워서 반쯤 접음. 접힘선이 가로이다. */
    TABLETOP,
}

/** 화면의 자세. [hinge]는 접히는 부분의 창 좌표(px)이며 버튼을 놓지 않는다. [FoldPosture.FLAT]이면 null이다. */
@Immutable
data class JourneyFold(val posture: FoldPosture = FoldPosture.FLAT, val hinge: Rect? = null)

/** 시스템이 알려 준 자세를 바꾼다. 시험에서는 `Posture`나 [JourneyFold]를 직접 만들어 넣는다. */
fun foldOf(posture: Posture): JourneyFold {
    val bent = posture.hingeList.filterNot { it.isFlat }
    val vertical = bent.firstOrNull { it.isVertical }
    return when {
        vertical != null -> JourneyFold(FoldPosture.BOOK, vertical.bounds)
        posture.isTabletop -> JourneyFold(FoldPosture.TABLETOP, bent.firstOrNull()?.bounds)
        else -> JourneyFold()
    }
}

/** 지금 화면의 자세. 화면의 가장 바깥에서 한 번 읽고, 안쪽 화면에는 인자로 넘긴다. */
@Composable
fun rememberFold(): JourneyFold {
    val posture = currentWindowAdaptiveInfoV2().windowPosture
    return remember(posture) { foldOf(posture) }
}

/**
 * 책처럼 접은 화면. 접히는 부분을 비우고 [start]를 왼쪽에, [end]를 오른쪽에 놓는다. 다른 자세에서는 반씩 나눈다.
 * 받은 자리를 모두 채우므로 스크롤하는 영역처럼 크기가 정해지지 않은 곳에는 두지 않는다.
 */
@Composable
fun BookPanes(fold: JourneyFold, start: @Composable () -> Unit, end: @Composable () -> Unit, modifier: Modifier = Modifier) =
    FoldPanes(fold.hinge.takeIf { fold.posture == FoldPosture.BOOK }, vertical = true, start, end, modifier)

/**
 * 세워서 접은 화면. 접히는 부분을 비우고 [top]에는 사진이나 지도를, [bottom]에는 조작을 놓는다. 다른 자세에서는 반씩 나눈다.
 * 받은 자리를 모두 채우므로 스크롤하는 영역처럼 크기가 정해지지 않은 곳에는 두지 않는다.
 */
@Composable
fun TabletopPanes(fold: JourneyFold, top: @Composable () -> Unit, bottom: @Composable () -> Unit, modifier: Modifier = Modifier) =
    FoldPanes(fold.hinge.takeIf { fold.posture == FoldPosture.TABLETOP }, vertical = false, top, bottom, modifier)

/** 한쪽 칸이 차지하는 범위(px) */
internal data class PaneSpan(val from: Int, val to: Int) {
    val size: Int get() = to - from
}

/**
 * 길이가 [length]인 자리를 [hingeFrom]~[hingeTo]를 뺀 두 칸으로 나눈다. 좌표는 이 자리의 시작점을 0으로 한다.
 * 접히는 부분이 자리의 밖이나 끝에 걸쳐 한쪽에 남는 자리가 없으면, 남은 쪽을 반씩 나눈다.
 */
internal fun splitAround(length: Int, hingeFrom: Float, hingeTo: Float): Pair<PaneSpan, PaneSpan> {
    val before = floor(hingeFrom).toInt().coerceIn(0, length)
    val after = ceil(hingeTo).toInt().coerceIn(0, length)
    return when {
        before == 0 && after == length -> halves(0, length)
        before == 0 -> halves(after, length)
        after == length -> halves(0, before)
        else -> PaneSpan(0, before) to PaneSpan(after, length)
    }
}

private fun halves(from: Int, to: Int): Pair<PaneSpan, PaneSpan> {
    val middle = (from + to) / 2
    return PaneSpan(from, middle) to PaneSpan(middle, to)
}

/** 창 안의 위치를 알아야 [hinge]와 맞출 수 있으므로, 칸의 크기는 배치할 때 정한다. 왼쪽 메뉴나 안전 영역만큼 밀려 있어도 어긋나지 않는다. */
@Composable
private fun FoldPanes(hinge: Rect?, vertical: Boolean, first: @Composable () -> Unit, second: @Composable () -> Unit, modifier: Modifier) = Layout(
    content = {
        // 넘친 내용이 접히는 부분에 그려지거나 눌리지 않게 자른다.
        Box(Modifier.clipToBounds()) { first() }
        Box(Modifier.clipToBounds()) { second() }
    },
    modifier = modifier,
) { measurables, constraints ->
    val width = constraints.maxWidth
    val height = constraints.maxHeight
    layout(width, height) {
        val origin = coordinates?.positionInWindow() ?: Offset.Zero
        val length = if (vertical) width else height
        val (one, two) = when {
            hinge == null -> halves(0, length)
            vertical -> splitAround(length, hinge.left - origin.x, hinge.right - origin.x)
            else -> splitAround(length, hinge.top - origin.y, hinge.bottom - origin.y)
        }
        for ((measurable, span) in measurables.zip(listOf(one, two))) {
            val size = if (vertical) Constraints.fixed(span.size, height) else Constraints.fixed(width, span.size)
            measurable.measure(size).place(if (vertical) span.from else 0, if (vertical) 0 else span.from)
        }
    }
}
