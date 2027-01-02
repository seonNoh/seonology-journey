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

    /** 서버에서 받은 순서대로 보여 준다. */
    val remote get() = searching || highlights

    /* 저장된 사진을 읽는 조건 */
    val storedScene get() = scene.takeIf { axis == GalleryAxis.THEME }
    val favorite get() = axis == GalleryAxis.BEST && best == BestView.FAVORITE

    /** 연사로 찍은 사진은 대표 한 장만 보인다. 서버의 `collapseBursts`와 같은 조건이다. */
    val collapse get() = axis == GalleryAxis.BEST
}

/** 묶음 제목. 문장은 화면이 언어에 맞게 만든다. */
sealed interface SectionTitle {
    /** [trip]은 여러 여행을 함께 볼 때만 있다. */
    data class Day(val number: Int, val date: String, val trip: String?) : SectionTitle

    /** 일정에 없는 날짜. 여행 앞뒤에 찍은 사진과, 찍은 시각이 없어 올린 날짜로 보는 사진이 있다. */
    data class Date(val date: String, val trip: String?) : SectionTitle
    data class Place(val label: String) : SectionTitle
    data object NoPlace : SectionTitle
    data class Trip(val id: String?, val title: String) : SectionTitle

    /** 서버가 고른 순서를 그대로 보여 준다. */
    data class Highlights(val count: Int, val trip: String?) : SectionTitle
}

/** 휴대폰에 저장된 여행과 일차. [single]이면 여행 하나만 보고 있다. 사진은 쪽 단위로 따로 읽는다. */
data class GalleryLibrary(val trips: List<TripRow> = emptyList(), val days: List<TripDayRow> = emptyList(), val single: Boolean = false)

/** 서버에서 받은 결과 */
sealed interface GalleryRemote {
    data object Loading : GalleryRemote

    /** 문장 검색의 결과. 관련이 큰 것부터 */
    data class Found(val items: List<MediaItem>) : GalleryRemote

    /** 여행 ID와 하이라이트 */
    data class Highlights(val byTrip: List<Pair<String, List<MediaItem>>>) : GalleryRemote
    data object Failed : GalleryRemote
}

object GallerySections {
    /** 고른 범위에 드는 여행. 최근 여행부터 */
    fun tripsIn(library: GalleryLibrary, scope: GalleryScope): List<TripRow> = if (library.single) {
        library.trips
    } else {
        library.trips.filter { (it.status == TripStatus.COMPLETED.value) == (scope == GalleryScope.ARCHIVE) }.sortedByDescending { it.startDate }
    }

    /** 저장된 사진의 묶음 제목을 정하는 함수. 사진은 최근에 찍은 것부터 나오고, 제목이 바뀌는 곳에 제목을 넣는다. */
    fun titles(library: GalleryLibrary, filter: GalleryFilter): (MediaItem) -> SectionTitle {
        val trips = library.trips.associateBy { it.id }
        val days = library.days.associateBy { it.id }
        val dates = library.days.associateBy { it.tripId to it.travelDate }
        val byTrip = !library.single && filter.scope == GalleryScope.ARCHIVE
        return { item ->
            val trip = trips[item.tripId]
            val name = trip?.title?.takeIf { !library.single }
            val day = item.dayId?.let(days::get) ?: dates[item.tripId.orEmpty() to item.localDate()]
            when {
                byTrip -> SectionTitle.Trip(item.tripId, trip?.title.orEmpty())
                filter.axis == GalleryAxis.PLACE -> item.placeLabel?.takeIf(String::isNotBlank)?.let(SectionTitle::Place) ?: SectionTitle.NoPlace
                day != null -> SectionTitle.Day(day.dayNumber, day.travelDate, name)
                else -> SectionTitle.Date(item.localDate(), name)
            }
        }
    }

    /**
     * 서버의 결과. 순서를 바꾸지 않는다.
     * [saved]는 휴대폰에 저장된 같은 사진이며, 즐겨찾기처럼 휴대폰에서 고친 내용과 새 주소를 반영한다.
     */
    fun remote(library: GalleryLibrary, filter: GalleryFilter, remote: GalleryRemote, saved: Map<String, MediaItem>, hidden: Set<String>): List<GalleryEntry.Photo> {
        val trips = tripsIn(library, filter.scope).associateBy { it.id }
        // 여행을 정하지 않은 사진은 아카이브가 아닌 쪽에 보인다.
        val loose = !library.single && filter.scope == GalleryScope.CURRENT
        fun visible(items: List<MediaItem>) = items.filter {
            it.id !in hidden && it.mediaType != MediaType.VOUCHER && (it.tripId in trips || it.tripId == null && loose)
        }
        return when (remote) {
            is GalleryRemote.Found -> visible(remote.items).distinctBy { it.id }.map { found ->
                GalleryEntry.Photo(saved[found.id] ?: found, matchMs = found.matchMs?.toLong())
            }

            is GalleryRemote.Highlights -> remote.byTrip.flatMap { (tripId, items) ->
                val shown = visible(items)
                val title = SectionTitle.Highlights(shown.size, trips[tripId]?.title?.takeIf { !library.single })
                shown.map { GalleryEntry.Photo(saved[it.id] ?: it, title) }
            }

            GalleryRemote.Loading, GalleryRemote.Failed -> emptyList()
        }
    }

    /** 서버에 연결되지 않을 때 저장된 설명, 장소, 태그에서 찾는다. 낱말이 모두 있어야 한다. */
    fun describes(item: MediaItem, query: String): Boolean {
        val text = (listOfNotNull(item.aiCaption, item.placeLabel) + item.aiTags).joinToString(" ")
        return query.trim().split(Regex("\\s+")).all { text.contains(it, ignoreCase = true) }
    }
}
