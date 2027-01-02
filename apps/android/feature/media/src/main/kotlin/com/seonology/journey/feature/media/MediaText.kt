package com.seonology.journey.feature.media

import android.text.format.Formatter
import androidx.annotation.StringRes
import androidx.compose.runtime.Composable
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import com.seonology.journey.api.model.MediaItem
import com.seonology.journey.api.model.MediaType
import com.seonology.journey.api.model.OriginalState
import com.seonology.journey.api.model.ProcessingStatus
import com.seonology.journey.core.model.TimeText
import java.time.OffsetDateTime
import java.time.ZoneId
import java.util.Locale

internal object TimeOrder {
    /** 찍은 시각. 없으면 올린 시각 */
    fun millis(item: MediaItem): Long =
        runCatching { OffsetDateTime.parse(item.takenAt ?: item.createdAt).toInstant().toEpochMilli() }.getOrDefault(0)
}

internal val MediaItem.isVideo get() = mediaType == MediaType.VIDEO

/** 서버가 값을 보내지 않으면 원본이 저장된 것으로 본다. */
internal val MediaItem.original get() = originalState ?: OriginalState.STORED

/** 서버가 값을 보내지 않으면 처리를 마친 것으로 본다. */
internal val MediaItem.processing get() = processingStatus ?: ProcessingStatus.READY

/** 촬영지의 날짜. 찍은 시각이 없으면 올린 날짜 */
internal fun MediaItem.localDate(): String = takenOn ?: runCatching {
    OffsetDateTime.parse(takenAt ?: createdAt).atZoneSameInstant(ZoneId.of(takenTz ?: DEFAULT_ZONE)).toLocalDate().toString()
}.getOrDefault(createdAt.take(10))

private const val DEFAULT_ZONE = "Asia/Tokyo"

/** 동영상의 시각과 길이. `1:05`, `1:02:05` */
internal fun clock(ms: Long): String {
    val seconds = ms.coerceAtLeast(0) / 1000
    val (hours, minutes) = seconds / 3600 to seconds / 60 % 60
    return if (hours > 0) "%d:%02d:%02d".format(Locale.ROOT, hours, minutes, seconds % 60) else "%d:%02d".format(Locale.ROOT, minutes, seconds % 60)
}

@StringRes
internal fun sceneLabel(scene: String): Int? = when (scene) {
    "food" -> R.string.scene_food
    "scenery" -> R.string.scene_scenery
    "portrait" -> R.string.scene_portrait
    "architecture" -> R.string.scene_architecture
    "transit" -> R.string.scene_transit
    "lodging" -> R.string.scene_lodging
    "night" -> R.string.scene_night
    else -> null
}

@Composable
internal fun SectionTitle.text(): String = when (this) {
    is SectionTitle.Day -> withTrip(trip, stringResource(R.string.section_day, number, TimeText.monthDay(date)))
    is SectionTitle.Date -> withTrip(trip, TimeText.monthDay(date))
    is SectionTitle.Place -> label
    SectionTitle.NoPlace -> stringResource(R.string.section_no_place)
    is SectionTitle.Trip -> title
    is SectionTitle.Highlights -> withTrip(trip, stringResource(R.string.section_highlights, count))
}

@Composable
private fun withTrip(trip: String?, text: String) = if (trip == null) text else stringResource(R.string.section_with_trip, trip, text)

@Composable
internal fun MediaItem.typeLabel(): String = stringResource(if (isVideo) R.string.media_video else R.string.media_photo)

/** 찍은 시각. 찍은 곳의 시간대로 표시한다. */
internal fun MediaItem.takenTime(): String? = takenAt?.let { TimeText.hourMinute(it, takenTz ?: DEFAULT_ZONE) }

/** 화면 낭독기가 읽을 설명 */
@Composable
internal fun MediaItem.description(): String = listOfNotNull(typeLabel(), aiCaption ?: placeLabel, takenTime()).joinToString(", ")

/** 촬영 정보. 위치는 넣지 않고, 동영상의 길이는 재생 조작에 있다. */
@Composable
internal fun MediaItem.fileInfo(): String {
    val context = LocalContext.current
    val size = if (widthPx != null && heightPx != null) "$widthPx × $heightPx" else null
    return listOfNotNull(cameraMakeModel, size, Formatter.formatShortFileSize(context, byteSize)).joinToString(" · ")
}
