package com.seonology.journey.feature.media

import com.seonology.journey.api.model.MediaItem
import com.seonology.journey.api.model.MediaType
import com.seonology.journey.core.database.TripDayRow
import com.seonology.journey.core.database.TripRow
import com.seonology.journey.core.model.TripStatus
import kotlinx.serialization.Serializable

/** 모든 여행을 볼 때 고르는 범위 */
@Serializable
enum class GalleryScope { CURRENT, ARCHIVE }

@Serializable
enum class GalleryAxis { DAY, PLACE, THEME, BEST }

@Serializable
enum class BestView { BURST, FAVORITE, HIGHLIGHT }

/** [scene]과 [query]는 AI 테마, [best]는 베스트 컷에서만 쓴다. */
@Serializable
data class GalleryFilter(
    val scope: GalleryScope = GalleryScope.CURRENT,
    val axis: GalleryAxis = GalleryAxis.DAY,
    val scene: String? = null,
    val query: String? = null,
    val best: BestView = BestView.BURST,
) {
    val searching get() = axis == GalleryAxis.THEME && !query.isNullOrBlank()
    val highlights get() = axis == GalleryAxis.BEST && best == BestView.HIGHLIGHT
}

/** 묶음 제목. 문장은 화면이 언어에 맞게 만든다. */
sealed interface SectionTitle {
    /** [trip]은 여러 여행을 함께 볼 때만 있다. */
    data class Day(val number: Int, val date: String, val trip: String?) : SectionTitle
    data class NoDay(val trip: String?) : SectionTitle
    data class Place(val label: String) : SectionTitle
    data object NoPlace : SectionTitle
    data class Theme(val scene: String) : SectionTitle
    data object NoTheme : SectionTitle
    data class Trip(val title: String) : SectionTitle

    /** 서버가 고른 순서를 그대로 보여 준다. */
    data class Highlights(val count: Int, val trip: String?) : SectionTitle
}

data class GallerySection(val key: String, val title: SectionTitle, val items: List<MediaItem>)

/** 휴대폰에 저장된 여행과 사진. [single]이면 여행 하나만 보고 있다. */
data class GalleryLibrary(
    val trips: List<TripRow> = emptyList(),
    val days: List<TripDayRow> = emptyList(),
    val media: List<MediaItem> = emptyList(),
    val single: Boolean = false,
)

/** 서버에서 받은 결과. 저장된 자료만으로 그리면 null이다. */
sealed interface GalleryRemote {
    data object Loading : GalleryRemote

    /** 문장 검색의 결과 */
    data class Found(val items: List<MediaItem>) : GalleryRemote

    /** 여행 ID와 하이라이트 */
    data class Highlights(val byTrip: List<Pair<String, List<MediaItem>>>) : GalleryRemote
    data object Failed : GalleryRemote
}

object GallerySections {
    /** 고른 범위에 드는 여행 */
    fun tripsIn(library: GalleryLibrary, scope: GalleryScope): List<TripRow> = if (library.single) {
        library.trips
    } else {
        library.trips.filter { (it.status == TripStatus.COMPLETED.value) == (scope == GalleryScope.ARCHIVE) }
    }

    fun build(library: GalleryLibrary, filter: GalleryFilter, remote: GalleryRemote?, hidden: Set<String> = emptySet()): List<GallerySection> {
        val trips = tripsIn(library, filter.scope).associateBy { it.id }
        val saved = library.media.associateBy { it.id }

        /** 서버의 결과에도 즐겨찾기처럼 휴대폰에서 고친 내용을 반영한다. */
        fun visible(items: List<MediaItem>) = items.map { saved[it.id] ?: it }
            .filter { it.id !in hidden && it.mediaType != MediaType.VOUCHER && it.tripId in trips }

        if (filter.highlights) {
            val byTrip = (remote as? GalleryRemote.Highlights)?.byTrip.orEmpty()
            return byTrip.mapNotNull { (tripId, items) ->
                val shown = visible(items).ifEmpty { return@mapNotNull null }
                GallerySection("highlight-$tripId", SectionTitle.Highlights(shown.size, trips.getValue(tripId).title.takeIf { !library.single }), shown)
            }
        }
        val items = visible((remote as? GalleryRemote.Found)?.items ?: library.media).filter { matches(it, filter, remote) }
        val days = library.days.associateBy { it.id }
        // 서버의 결과와 저장된 자료의 순서가 달라도 찍은 순서로 보인다.
        val sorted = items.sortedWith(compareBy({ TimeOrder.millis(it) }, { it.id }))
        if (!library.single && filter.scope == GalleryScope.ARCHIVE) {
            return sorted.groupBy { it.tripId }.map { (id, group) -> GallerySection("trip-$id", SectionTitle.Trip(trips.getValue(id!!).title), group) }
        }
        return when (filter.axis) {
            GalleryAxis.DAY, GalleryAxis.BEST -> sorted.groupBy { it.tripId to it.dayId?.takeIf(days::containsKey) }.map { (key, group) ->
                val trip = trips.getValue(key.first!!).title.takeIf { !library.single }
                val day = key.second?.let(days::getValue)
                GallerySection(
                    "day-${key.first}-${key.second}",
                    if (day == null) SectionTitle.NoDay(trip) else SectionTitle.Day(day.dayNumber, day.travelDate, trip),
                    group,
                )
            }

            GalleryAxis.PLACE -> sorted.groupBy { it.placeLabel?.takeIf(String::isNotBlank) }.map { (place, group) ->
                GallerySection("place-$place", place?.let(SectionTitle::Place) ?: SectionTitle.NoPlace, group)
            }

            GalleryAxis.THEME -> sorted.groupBy { it.aiScene?.value }.map { (scene, group) ->
                GallerySection("scene-$scene", scene?.let(SectionTitle::Theme) ?: SectionTitle.NoTheme, group)
            }
        }
    }

    private fun matches(item: MediaItem, filter: GalleryFilter, remote: GalleryRemote?): Boolean = when (filter.axis) {
        GalleryAxis.THEME -> (filter.scene == null || item.aiScene?.value == filter.scene) &&
            (!filter.searching || remote is GalleryRemote.Found || describes(item, filter.query.orEmpty()))
        // 연사로 찍은 사진은 대표 한 장만 보인다. 서버의 `collapseBursts`와 같은 조건이다.
        GalleryAxis.BEST -> item.isGroupPrimary && (filter.best != BestView.FAVORITE || item.isFavorite)
        else -> true
    }

    /** 서버에 연결되지 않을 때 저장된 설명, 장소, 태그에서 찾는다. 낱말이 모두 있어야 한다. */
    private fun describes(item: MediaItem, query: String): Boolean {
        val text = (listOfNotNull(item.aiCaption, item.placeLabel) + item.aiTags).joinToString(" ")
        return query.trim().split(Regex("\\s+")).all { text.contains(it, ignoreCase = true) }
    }
}
