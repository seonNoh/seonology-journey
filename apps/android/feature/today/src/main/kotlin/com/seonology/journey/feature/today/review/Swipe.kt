package com.seonology.journey.feature.today.review

import androidx.compose.animation.core.animateOffsetAsState
import androidx.compose.animation.core.snap
import androidx.compose.animation.core.tween
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.gestures.awaitTouchSlopOrCancellation
import androidx.compose.foundation.gestures.drag
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxScope
import androidx.compose.foundation.layout.offset
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.input.pointer.positionChange
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.round
import com.seonology.journey.core.designsystem.JourneyMotion
import kotlin.math.abs

internal enum class SwipeTo { RIGHT, LEFT, UP }

/** 이만큼 밀면 손을 뗄 때 처리한다. */
private val SWIPE_DISTANCE = 96.dp

/**
 * 카드를 오른쪽, 왼쪽, 위로 민다. [allowed]에 없는 방향으로는 움직이지 않는다.
 * 위로 미는 동작은 화면의 스크롤과 겹치므로, 화면을 끝까지 내려 [atEnd]일 때만 카드를 움직인다.
 * 버튼 위에서 시작한 손가락은 밀기로 보지 않는다. [onAim]은 지금 손을 떼면 할 일이다.
 */
@Composable
internal fun SwipeBox(
    key: String,
    allowed: Set<SwipeTo>,
    atEnd: () -> Boolean,
    onAim: (SwipeTo?) -> Unit,
    onSwipe: (SwipeTo) -> Unit,
    modifier: Modifier = Modifier,
    content: @Composable BoxScope.() -> Unit,
) {
    var moved by remember(key) { mutableStateOf(Offset.Zero) }
    var dragging by remember(key) { mutableStateOf(false) }
    val shown by animateOffsetAsState(moved, if (dragging) snap() else tween(JourneyMotion.CHANGE), label = "swipe")
    val directions by rememberUpdatedState(allowed)
    val end by rememberUpdatedState(atEnd)
    val aim by rememberUpdatedState(onAim)
    val swipe by rememberUpdatedState(onSwipe)

    // 움직이는 카드 안에서 좌표를 재면 값이 흔들리므로 `offset`보다 바깥에서 손가락을 읽는다.
    val gesture = Modifier.pointerInput(key) {
        val distance = SWIPE_DISTANCE.toPx()
        awaitEachGesture {
            val down = awaitFirstDown()
            var total = Offset.Zero
            var vertical = false
            val start = awaitTouchSlopOrCancellation(down.id) { change, over ->
                vertical = abs(over.y) > abs(over.x)
                if (!vertical || over.y < 0 && SwipeTo.UP in directions && end()) {
                    change.consume()
                    total = over
                }
            } ?: return@awaitEachGesture

            fun follow() {
                moved = when {
                    vertical -> Offset(x = 0f, y = total.y.coerceAtMost(0f))
                    SwipeTo.RIGHT in directions -> Offset(x = total.x, y = 0f)
                    else -> Offset(x = total.x.coerceAtMost(0f), y = 0f)
                }
            }

            fun target(): SwipeTo? = when {
                moved.x >= distance -> SwipeTo.RIGHT
                moved.x <= -distance -> SwipeTo.LEFT
                moved.y <= -distance -> SwipeTo.UP
                else -> null
            }

            dragging = true
            follow()
            val lifted = drag(start.id) { change ->
                total += change.positionChange()
                change.consume()
                follow()
                aim(target())
            }
            val chosen = if (lifted) target() else null
            dragging = false
            moved = Offset.Zero
            aim(null)
            if (chosen != null) swipe(chosen)
        }
    }
    Box(modifier.then(gesture).offset { shown.round() }, content = content)
}
