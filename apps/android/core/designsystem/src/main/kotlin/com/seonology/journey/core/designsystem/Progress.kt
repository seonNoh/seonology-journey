package com.seonology.journey.core.designsystem

import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.tween
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.size
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.semantics.ProgressBarRangeInfo
import androidx.compose.ui.semantics.progressBarRangeInfo
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp

enum class ProgressTone { Brand, Success, Warning, Error }

@Composable
private fun ProgressTone.color(): Color = when (this) {
    ProgressTone.Brand -> JourneyTheme.colors.brand
    ProgressTone.Success -> JourneyTheme.colors.success
    ProgressTone.Warning -> JourneyTheme.colors.warning
    ProgressTone.Error -> JourneyTheme.colors.error
}

/** 계산할 수 없는 값(0으로 나눈 값)은 0으로 본다. */
internal fun safeProgress(value: Float): Float = if (value.isNaN()) 0f else value.coerceIn(0f, 1f)

private fun Modifier.progressSemantics(value: Float): Modifier =
    semantics(mergeDescendants = true) { progressBarRangeInfo = ProgressBarRangeInfo(value, 0f..1f) }

/**
 * 높이 8의 진행 막대. [progress]는 0에서 1.
 * [valueText]에는 값과 남은 양을 글자로 적는다. 색과 길이만으로 뜻을 전하지 않는다.
 */
@Composable
fun ProgressBar(
    progress: Float,
    label: String,
    valueText: String,
    modifier: Modifier = Modifier,
    tone: ProgressTone = ProgressTone.Brand,
) {
    val c = JourneyTheme.colors
    val target = safeProgress(progress)
    val shown by animateFloatAsState(target, tween(JourneyMotion.CHANGE), label = "progress")
    Column(modifier.fillMaxWidth().progressSemantics(target), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        if (isLargeText()) {
            Text(label, color = c.text, style = JourneyType.sub)
            Text(valueText, color = c.textSub, style = JourneyType.sub)
        } else {
            Row(horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                Text(label, Modifier.weight(1f), color = c.text, style = JourneyType.sub)
                Text(valueText, color = c.textSub, style = JourneyType.sub)
            }
        }
        Box(Modifier.fillMaxWidth().height(8.dp).clip(JourneyShape.pill).background(c.bgSoft)) {
            Box(Modifier.fillMaxWidth(shown).fillMaxHeight().background(tone.color(), JourneyShape.pill))
        }
    }
}

/** 지름 48의 진행 고리 */
@Composable
fun ProgressRing(
    progress: Float,
    label: String,
    valueText: String,
    modifier: Modifier = Modifier,
    tone: ProgressTone = ProgressTone.Brand,
) {
    val c = JourneyTheme.colors
    val color = tone.color()
    val target = safeProgress(progress)
    val shown by animateFloatAsState(target, tween(JourneyMotion.CHANGE), label = "progress")
    Row(
        modifier.progressSemantics(target),
        horizontalArrangement = Arrangement.spacedBy(12.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Canvas(Modifier.size(48.dp)) {
            val stroke = Stroke(width = 6.dp.toPx(), cap = StrokeCap.Round)
            val inset = stroke.width / 2
            val topLeft = Offset(inset, inset)
            val arc = Size(size.width - stroke.width, size.height - stroke.width)
            drawArc(c.bgSoft, startAngle = 0f, sweepAngle = 360f, useCenter = false, topLeft = topLeft, size = arc, style = stroke)
            if (shown > 0f) {
                drawArc(color, startAngle = -90f, sweepAngle = 360f * shown, useCenter = false, topLeft = topLeft, size = arc, style = stroke)
            }
        }
        Column(Modifier.weight(1f, fill = false)) {
            Text(label, color = c.textSub, style = JourneyType.sub)
            Text(valueText, color = c.text, style = JourneyType.bodyStrong)
        }
    }
}
