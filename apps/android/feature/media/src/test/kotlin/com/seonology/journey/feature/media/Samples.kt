package com.seonology.journey.feature.media

import com.seonology.journey.api.model.AIStatus
import com.seonology.journey.api.model.MediaItem
import com.seonology.journey.api.model.MediaType
import com.seonology.journey.api.model.Scene
import com.seonology.journey.core.database.TripDayRow
import com.seonology.journey.core.database.TripRow

/* 시험에 쓰는 자료. 모두 지어낸 값이다. */

internal fun photo(
    id: String,
    trip: String? = "t1",
    day: String? = null,
    at: String = "2027-01-10T01:00:00Z",
    place: String? = null,
    scene: Scene? = null,
    caption: String? = null,
    tags: List<String> = emptyList(),
    type: MediaType = MediaType.PHOTO,
    favorite: Boolean = false,
    primary: Boolean = true,
) = MediaItem(
    id = id, isFavorite = favorite, uploaderSub = "s", mediaType = type, sha256Hex = "0", mimeType = if (type == MediaType.VIDEO) "video/mp4" else "image/jpeg",
    byteSize = 1, aiStatus = AIStatus.DONE, aiTags = tags, isGroupPrimary = primary, createdAt = at, version = 1, tripId = trip, dayId = day,
    takenAt = at, takenTz = "Asia/Tokyo", placeLabel = place, aiScene = scene, aiCaption = caption,
)

internal fun trip(id: String, status: String = "ongoing", title: String = id) = TripRow(id, title, status, "2027-01-10", "2027-01-12", "Asia/Tokyo", "{}")

internal fun day(id: String, number: Int, trip: String = "t1") = TripDayRow(id, trip, number, "2027-01-${9 + number}", "{}")
