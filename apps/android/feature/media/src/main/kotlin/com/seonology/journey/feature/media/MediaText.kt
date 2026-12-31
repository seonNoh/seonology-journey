package com.seonology.journey.feature.media

import androidx.annotation.StringRes
import androidx.compose.runtime.Composable
import androidx.compose.ui.res.stringResource
import com.seonology.journey.api.model.MediaItem
import com.seonology.journey.api.model.MediaType
import com.seonology.journey.core.model.TimeText
import java.time.OffsetDateTime

internal object TimeOrder {
    /** 찍은 시각. 없으면 올린 시각 */
    fun millis(item: MediaItem): Long =
        runCatching { OffsetDateTime.parse(item.takenAt ?: item.createdAt).toInstant().toEpochMilli() }.getOrDefault(0)
}

internal val MediaItem.isVideo get() = mediaType == MediaType.VIDEO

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
    is SectionTitle.NoDay -> withTrip(trip, stringResource(R.string.section_no_day))
    is SectionTitle.Place -> label
    SectionTitle.NoPlace -> stringResource(R.string.section_no_place)
    is SectionTitle.Theme -> sceneLabel(scene)?.let { stringResource(it) } ?: scene
    SectionTitle.NoTheme -> stringResource(R.string.section_no_scene)
    is SectionTitle.Trip -> title
    is SectionTitle.Highlights -> withTrip(trip, stringResource(R.string.section_highlights, count))
}

@Composable
private fun withTrip(trip: String?, text: String) = if (trip == null) text else stringResource(R.string.section_with_trip, trip, text)

@Composable
internal fun MediaItem.typeLabel(): String = stringResource(if (isVideo) R.string.media_video else R.string.media_photo)

/** 찍은 시각. 찍은 곳의 시간대로 표시한다. */
internal fun MediaItem.takenTime(): String? = takenAt?.let { TimeText.hourMinute(it, takenTz ?: "Asia/Tokyo") }

/** 화면 낭독기가 읽을 설명 */
@Composable
internal fun MediaItem.description(): String = listOfNotNull(typeLabel(), aiCaption ?: placeLabel, takenTime()).joinToString(", ")
