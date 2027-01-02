package com.seonology.journey.feature.media

import android.os.Looper
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.test.junit4.ComposeTestRule
import androidx.paging.compose.LazyPagingItems
import androidx.paging.compose.collectAsLazyPagingItems
import com.seonology.journey.api.model.AIStatus
import com.seonology.journey.api.model.MediaItem
import com.seonology.journey.api.model.MediaType
import com.seonology.journey.api.model.MediaVariant
import com.seonology.journey.api.model.Scene
import com.seonology.journey.core.database.MediaRow
import com.seonology.journey.core.database.TripDayRow
import com.seonology.journey.core.database.TripRow
import com.seonology.journey.core.network.ApiJson
import kotlinx.coroutines.flow.flowOf
import org.junit.rules.ExternalResource
import org.robolectric.Shadows.shadowOf
import java.time.OffsetDateTime
import java.util.concurrent.TimeUnit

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

internal fun trip(id: String, status: String = "ongoing", title: String = id, start: String = "2027-01-10") =
    TripRow(id, title, status, start, "2027-01-12", "Asia/Tokyo", "{}")

internal fun day(id: String, number: Int, trip: String = "t1") = TripDayRow(id, trip, number, "2027-01-${9 + number}", "{}")

/** 동기화가 저장하는 것과 같은 모양 */
internal fun MediaItem.row() = MediaRow(
    id, tripId, dayId, cardId, mediaType.value, OffsetDateTime.parse(takenAt ?: createdAt).toInstant().toEpochMilli(), isFavorite, burstGroupId, isGroupPrimary,
    aiScene?.value, ApiJson.encodeToString(MediaItem.serializer(), this),
)

internal fun variant(kind: MediaVariant.Kind, url: String) = MediaVariant(kind, url, "video/mp4", 1)

/** 2027-01-01 09:00에 서명한 주소. 15분 동안 쓸 수 있다. */
internal fun signed(key: String, at: String = "20270101T000000Z", expires: Int = 900) =
    "https://r2.test/$key?X-Amz-Date=$at&X-Amz-Expires=$expires&X-Amz-Signature=abc"

/** 모두 받은 목록 */
@Composable
internal fun <T : Any> pages(items: List<T>): LazyPagingItems<T> = remember(items) { flowOf(loaded(items)) }.collectAsLazyPagingItems()

/** 저장된 사진을 격자의 칸으로 바꾼 것. [media]는 최근 것부터 넣는다. */
@Composable
internal fun entries(library: GalleryLibrary, filter: GalleryFilter, media: List<MediaItem>): LazyPagingItems<GalleryEntry> = remember(library, filter, media) {
    val title = GallerySections.titles(library, filter)
    flowOf(loaded(media.map { GalleryEntry.Photo(it, title(it)) }).withTitles())
}.collectAsLazyPagingItems()

/** 목록은 다른 스레드를 거쳐 들어온다. 주 스레드를 돌리며 [condition]을 기다리고, 끝내 맞지 않으면 false이다. */
internal fun ComposeTestRule.settle(condition: () -> Boolean): Boolean {
    repeat(400) {
        waitForIdle()
        shadowOf(Looper.getMainLooper()).idle()
        if (condition()) return true
        Thread.sleep(20)
    }
    return false
}

/**
 * 화면을 닫은 뒤에 주 스레드의 예약을 모두 실행한다. Compose 규칙보다 바깥(`order`가 더 작은 쪽)에 둔다.
 * Paging이 쓰는 `AndroidUiDispatcher.Main`은 프로세스에 하나라서, 예약이 남은 채로 Robolectric이 루퍼를 초기화하면 다음 시험부터 목록이 들어오지 않는다.
 */
class DrainRule : ExternalResource() {
    override fun after() = shadowOf(Looper.getMainLooper()).idleFor(200, TimeUnit.MILLISECONDS)
}
