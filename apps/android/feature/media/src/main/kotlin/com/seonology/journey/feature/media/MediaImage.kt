package com.seonology.journey.feature.media

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalContext
import coil3.compose.AsyncImage
import coil3.request.ImageRequest
import com.seonology.journey.api.model.MediaItem
import com.seonology.journey.core.designsystem.JourneyIcon
import com.seonology.journey.core.designsystem.JourneyIcons
import com.seonology.journey.core.designsystem.JourneyTheme

/**
 * 사진 한 장. 주소가 15분마다 바뀌므로 캐시 키는 `사진 번호:종류`로 고정한다.
 * 썸네일이 없는 동영상과 아직 받지 못한 사진은 아이콘으로 표시한다.
 */
@Composable
internal fun MediaImage(item: MediaItem, large: Boolean, onFailed: () -> Unit, modifier: Modifier = Modifier) {
    val c = JourneyTheme.colors
    val context = LocalContext.current
    val source = if (large) item.largeSource() else item.gridSource()
    Box(modifier.background(if (large) c.bg else c.bgSoft), contentAlignment = Alignment.Center) {
        JourneyIcon(if (item.isVideo) JourneyIcons.Video else JourneyIcons.Image, contentDescription = null, tint = c.iconSoft)
        if (source != null) {
            val (kind, url) = source
            val request = remember(item.id, kind, url) {
                ImageRequest.Builder(context).data(url).memoryCacheKey("${item.id}:$kind").diskCacheKey("${item.id}:$kind")
                    .placeholderMemoryCacheKey("${item.id}:sm").build()
            }
            AsyncImage(
                model = request,
                contentDescription = null, // 설명은 바깥의 버튼이나 아래 글자가 맡는다
                modifier = Modifier.fillMaxSize(),
                onError = { onFailed() },
                contentScale = if (large) ContentScale.Fit else ContentScale.Crop,
            )
        }
    }
}

private fun MediaItem.gridSource() = first("sm" to thumbSmUrl, "lg" to thumbLgUrl)

/** 동영상의 원본은 그림이 아니므로 썸네일만 쓴다. */
private fun MediaItem.largeSource() =
    if (isVideo) first("lg" to thumbLgUrl, "sm" to thumbSmUrl) else first("lg" to thumbLgUrl, "original" to originalUrl, "sm" to thumbSmUrl)

private fun first(vararg sources: Pair<String, String?>): Pair<String, String>? =
    sources.firstNotNullOfOrNull { (kind, url) -> url?.takeIf { it.isNotBlank() }?.let { kind to it } }
