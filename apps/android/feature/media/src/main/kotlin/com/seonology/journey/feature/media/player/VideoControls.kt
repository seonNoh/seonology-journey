package com.seonology.journey.feature.media.player

import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.material3.Slider
import androidx.compose.material3.SliderDefaults
import androidx.compose.material3.SliderState
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.SideEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import com.seonology.journey.core.designsystem.JourneyIconButton
import com.seonology.journey.core.designsystem.JourneyIcons
import com.seonology.journey.core.designsystem.JourneyTheme
import com.seonology.journey.core.designsystem.JourneyType
import com.seonology.journey.feature.media.R
import com.seonology.journey.feature.media.clock

/** 재생, 위치, 시각. 끄는 동안에는 시각만 바뀌고 손을 떼면 그곳으로 옮긴다. */
@Composable
internal fun VideoControls(playback: Playback, onToggle: () -> Unit, onSeek: (Long) -> Unit, modifier: Modifier = Modifier) {
    val c = JourneyTheme.colors
    var dragged by remember(playback.id) { mutableStateOf<Float?>(null) }
    val length = playback.durationMs.coerceAtLeast(0)
    val position = dragged?.toLong() ?: playback.positionMs.coerceIn(0, maxOf(length, playback.positionMs))
    val time = stringResource(R.string.media_time, clock(position), clock(length))
    val name = stringResource(R.string.media_position)
    val end = maxOf(length, 1L).toFloat()
    val slider = remember(end) { SliderState(position.toFloat().coerceIn(0f, end), trackRange = 0f..end) }
    SideEffect { if (dragged == null) slider.value = position.toFloat().coerceIn(0f, end) }
    Column(modifier.fillMaxWidth()) {
        Slider(
            state = slider,
            onValueChange = {
                slider.value = it
                dragged = it
            },
            modifier = Modifier.fillMaxWidth().testTag("video-position").semantics {
                contentDescription = name
                stateDescription = time
            },
            enabled = length > 0,
            onValueChangeFinished = {
                dragged?.let { onSeek(it.toLong()) }
                dragged = null
            },
            colors = SliderDefaults.colors(thumbColor = c.brand, activeTrackColor = c.brand, inactiveTrackColor = c.bgSoft),
        )
        Row(verticalAlignment = Alignment.CenterVertically) {
            JourneyIconButton(
                if (playback.active) JourneyIcons.Pause else JourneyIcons.PlayFilled,
                stringResource(if (playback.active) R.string.media_pause else R.string.media_play),
                onToggle, Modifier.testTag("video-toggle"), tint = c.text,
            )
            Text(time, color = c.textSub, style = JourneyType.sub)
        }
        if (playback.status == Playback.Status.FAILED) {
            Text(
                stringResource(R.string.media_video_failed), Modifier.semantics { liveRegion = LiveRegionMode.Polite }.testTag("video-failed"),
                color = c.error, style = JourneyType.sub,
            )
        }
    }
}
