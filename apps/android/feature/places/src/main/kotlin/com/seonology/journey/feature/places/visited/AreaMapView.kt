package com.seonology.journey.feature.places.visited

import androidx.compose.foundation.Canvas
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.gestures.detectTransformGestures
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.runtime.Composable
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
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.PathFillType
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.drawscope.withTransform
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.toSize
import com.seonology.journey.core.designsystem.JourneyButton
import com.seonology.journey.core.designsystem.JourneyButtonStyle
import com.seonology.journey.core.designsystem.JourneyTheme
import com.seonology.journey.feature.places.R

/** 지도에서 보고 있는 자리. [zoom] 1은 [AreaMap.focus]가 화면에 꽉 차는 크기이다. */
@Stable
internal class AreaViewport(private val map: AreaMap) {
    var size by mutableStateOf(Size.Zero)
    var zoom by mutableFloatStateOf(1f)
        private set
    var pan by mutableStateOf(Offset.Zero)
        private set

    val moved: Boolean get() = zoom != 1f || pan != Offset.Zero
    val scale: Float get() = fit(map.focus) * zoom

    /** 먼 섬까지 모두 보이는 크기까지 줄일 수 있다. */
    private val smallest: Float get() = (fit(map.bounds) / fit(map.focus)).coerceAtMost(1f) * 0.8f

    private fun fit(bounds: AreaBounds): Float =
        if (size.isEmpty() || bounds.width <= 0f || bounds.height <= 0f) 1f else minOf(size.width / bounds.width, size.height / bounds.height) * FIT

    /** 평면 좌표의 원점이 놓이는 화면의 자리 */
    val origin: Offset
        get() = Offset(size.width / 2, size.height / 2) + pan - Offset((map.focus.left + map.focus.right) / 2, (map.focus.top + map.focus.bottom) / 2) * scale

    fun shapeAt(touch: Offset): AreaShape? = ((touch - origin) / scale).let { map.at(it.x, it.y) }

    /** [around]에 있던 곳이 손가락 아래에 그대로 남도록 키우고 옮긴다. */
    fun move(around: Offset, by: Offset, factor: Float) {
        val before = (around - origin) / scale
        zoom = (zoom * factor).coerceIn(smallest, LARGEST)
        pan += around + by - (origin + before * scale)
    }

    fun reset() {
        zoom = 1f
        pan = Offset.Zero
    }

    private companion object {
        const val FIT = 0.94f
        const val LARGEST = 16f
    }
}

/**
 * 시·군·구를 칠한 지도. Google 지도와 그 자료를 쓰지 않고 경계만 그린다.
 * 화면 읽기로는 지역을 고를 수 없으므로 같은 내용의 목록을 항상 함께 둔다.
 */
@Composable
internal fun AreaMapView(map: AreaMap, visited: Set<String>, selected: String?, onSelect: (String) -> Unit, modifier: Modifier = Modifier) {
    val c = JourneyTheme.colors
    val view = remember(map) { AreaViewport(map) }
    val select by rememberUpdatedState(onSelect)
    val paths = remember(map) { map.shapes.map { it.code to it.path() } }
    val description = stringResource(R.string.places_areas_map)
    Box(modifier.clipToBounds().onSizeChanged { view.size = it.toSize() }) {
        Canvas(
            Modifier.fillMaxSize().testTag("area-map").semantics { contentDescription = description }
                .pointerInput(map) { detectTransformGestures { centroid, pan, zoom, _ -> view.move(centroid, pan, zoom) } }
                .pointerInput(map) {
                    detectTapGestures(
                        onDoubleTap = { view.move(it, Offset.Zero, DOUBLE_TAP) },
                        onTap = { touch -> view.shapeAt(touch)?.code?.takeIf { it !in AreaMap.UNASSIGNED }?.let(select) },
                    )
                },
        ) {
            val (origin, scale) = view.origin to view.scale
            withTransform({
                translate(origin.x, origin.y)
                scale(scale, scale, Offset.Zero)
            }) {
                val line = Stroke(0.5.dp.toPx() / scale)
                paths.forEach { (code, path) ->
                    drawPath(path, if (code in AreaMap.UNASSIGNED) c.bg else if (code in visited) c.brand else c.bgSoft)
                    drawPath(path, if (code in visited) c.bg else c.iconSoft, style = line)
                }
                // 이웃한 지역의 선에 가려지지 않도록 고른 지역의 테두리를 마지막에 그린다
                paths.find { it.first == selected }?.let { drawPath(it.second, c.text, style = Stroke(2.dp.toPx() / scale)) }
            }
        }
        if (view.moved) {
            JourneyButton(
                stringResource(R.string.places_areas_fit), view::reset, Modifier.align(Alignment.BottomEnd).padding(8.dp).testTag("area-fit"), JourneyButtonStyle.Secondary,
            )
        }
    }
}

private fun AreaShape.path(): Path = Path().also { path ->
    path.fillType = PathFillType.EvenOdd
    rings.forEach { ring ->
        path.moveTo(ring[0], ring[1])
        for (i in 2 until ring.size step 2) path.lineTo(ring[i], ring[i + 1])
        path.close()
    }
}

private const val DOUBLE_TAP = 2f
