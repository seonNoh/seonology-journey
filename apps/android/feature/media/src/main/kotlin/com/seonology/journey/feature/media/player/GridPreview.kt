package com.seonology.journey.feature.media.player

import android.animation.ValueAnimator
import androidx.annotation.OptIn
import androidx.compose.foundation.lazy.grid.LazyGridState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.Modifier
import androidx.compose.ui.layout.ContentScale
import androidx.lifecycle.compose.LifecycleResumeEffect
import androidx.media3.common.PlaybackException
import androidx.media3.common.Player
import androidx.media3.common.util.UnstableApi
import androidx.media3.exoplayer.ExoPlayer
import androidx.media3.ui.compose.ContentFrame
import androidx.media3.ui.compose.SURFACE_TYPE_TEXTURE_VIEW
import com.seonology.journey.api.model.MediaItem
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.collectLatest
import kotlinx.coroutines.flow.distinctUntilChanged

/** 격자에서 완전히 보이는 칸. [top]과 [bottom]은 격자 안의 위치이다. */
internal data class VisibleTile(val item: MediaItem, val top: Int, val bottom: Int)

/** 미리 볼 동영상. 위아래가 모두 보이는 칸 가운데 맨 위에 있고 미리보기 파일이 있는 것 */
internal fun previewTarget(tiles: List<VisibleTile>, start: Int, end: Int): MediaItem? =
    tiles.firstOrNull { it.top >= start && it.bottom <= end && it.item.previewSource() != null }?.item

/** 격자에서 소리 없이 한 번 재생하는 동영상. 한 번에 하나만 재생한다. */
@Stable
internal class GridPreview {
    /** 재생 중인 동영상의 번호. 첫 장면이 나온 뒤에 바뀐다. */
    var playing by mutableStateOf<String?>(null)
    var player by mutableStateOf<ExoPlayer?>(null)
}

/** 화면에 붙인다. 재생 중인 칸에만 부른다. */
@OptIn(UnstableApi::class)
@Composable
internal fun GridPreviewFrame(preview: GridPreview, modifier: Modifier) =
    ContentFrame(preview.player, modifier, surfaceType = SURFACE_TYPE_TEXTURE_VIEW, contentScale = ContentScale.Crop, shutter = {})

/**
 * 스크롤이 멈추면 [tiles]에서 하나를 골라 재생한다.
 * 기기의 애니메이션을 꺼 두었거나 사진을 고르는 동안([enabled]가 false)에는 재생하지 않는다.
 */
@OptIn(UnstableApi::class)
@Composable
internal fun rememberGridPreview(cache: PlaybackCache?, grid: LazyGridState, enabled: Boolean, tiles: () -> List<VisibleTile>): GridPreview {
    val preview = remember { GridPreview() }
    val visible by rememberUpdatedState(tiles)
    var resumed by remember { mutableStateOf(false) }
    LifecycleResumeEffect(Unit) {
        resumed = true
        onPauseOrDispose { resumed = false }
    }
    val on = cache != null && enabled && resumed && ValueAnimator.areAnimatorsEnabled()

    LaunchedEffect(cache, on) {
        if (cache == null || !on) return@LaunchedEffect
        snapshotFlow {
            val layout = grid.layoutInfo
            if (grid.isScrollInProgress) null else previewTarget(visible(), layout.viewportStartOffset, layout.viewportEndOffset - layout.afterContentPadding)
        }.distinctUntilChanged { old, new -> old?.id == new?.id }.collectLatest { item ->
            preview.playing = null
            preview.player?.stop()
            val source = item?.previewSource() ?: return@collectLatest
            delay(SETTLE_MS)
            val player = preview.player ?: cache.player(silent = true).also { preview.player = it }
            player.setMediaItem(source.mediaItem(item.id))
            player.prepare()
            player.play()
            preview.playing = item.id
        }
    }
    val player = preview.player
    DisposableEffect(player, cache) {
        val listener = object : Player.Listener {
            override fun onPlaybackStateChanged(state: Int) {
                if (state == Player.STATE_ENDED) preview.playing = null
            }

            override fun onPlayerError(error: PlaybackException) {
                preview.playing = null // 미리보기는 없어도 되므로 알리지 않고 그림만 보인다
            }
        }
        player?.addListener(listener)
        onDispose { player?.removeListener(listener) }
    }
    // 화면을 떠나거나 미리보기를 끄면 디코더를 돌려준다.
    DisposableEffect(cache, on) {
        onDispose {
            preview.playing = null
            preview.player?.let { cache?.release(it) }
            preview.player = null
        }
    }
    return preview
}

/** 멈춘 뒤 이만큼 기다렸다가 재생한다. */
private const val SETTLE_MS = 500L
