package com.seonology.journey.feature.media

import com.seonology.journey.api.model.MediaType
import com.seonology.journey.api.model.Scene
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Test

class GallerySectionsTest {
    private val single = GalleryLibrary(
        trips = listOf(trip("t1")), days = listOf(day("d1", 1), day("d2", 2)), single = true,
        media = listOf(
            photo("c", day = "d2", at = "2027-01-11T01:00:00Z", place = "역", scene = Scene.FOOD, caption = "라멘 한 그릇", tags = listOf("점심")),
            photo("a", day = "d1", at = "2027-01-10T01:00:00Z", place = "공원", scene = Scene.SCENERY, favorite = true),
            photo("b", day = "d1", at = "2027-01-10T02:00:00Z", place = "공원", scene = Scene.SCENERY, primary = false),
            photo("d", at = "2027-01-12T01:00:00Z", type = MediaType.VIDEO),
            photo("voucher", day = "d1", type = MediaType.VOUCHER),
        ),
    )

    private fun build(filter: GalleryFilter, library: GalleryLibrary = single, remote: GalleryRemote? = null, hidden: Set<String> = emptySet()) =
        GallerySections.build(library, filter, remote, hidden).map { section -> section.title to section.items.map { it.id } }

    @Test
    fun `일자별로 찍은 순서대로 묶고 예약표는 뺀다`() {
        assertEquals(
            listOf(
                SectionTitle.Day(1, "2027-01-10", null) to listOf("a", "b"), SectionTitle.Day(2, "2027-01-11", null) to listOf("c"),
                SectionTitle.NoDay(null) to listOf("d"),
            ),
            build(GalleryFilter()),
        )
    }

    @Test
    fun `장소와 장면으로 묶고 장면을 고른다`() {
        assertEquals(
            listOf(SectionTitle.Place("공원") to listOf("a", "b"), SectionTitle.Place("역") to listOf("c"), SectionTitle.NoPlace to listOf("d")),
            build(GalleryFilter(axis = GalleryAxis.PLACE)),
        )
        assertEquals(
            listOf(SectionTitle.Theme("scenery") to listOf("a", "b"), SectionTitle.Theme("food") to listOf("c"), SectionTitle.NoTheme to listOf("d")),
            build(GalleryFilter(axis = GalleryAxis.THEME)),
        )
        assertEquals(listOf(SectionTitle.Theme("food") to listOf("c")), build(GalleryFilter(axis = GalleryAxis.THEME, scene = "food")))
    }

    @Test
    fun `연사는 대표만 보이고 즐겨찾기를 고른다`() {
        assertEquals(listOf("a", "c", "d"), build(GalleryFilter(axis = GalleryAxis.BEST)).flatMap { it.second })
        assertEquals(listOf("a"), build(GalleryFilter(axis = GalleryAxis.BEST, best = BestView.FAVORITE)).flatMap { it.second })
    }

    @Test
    fun `하이라이트는 서버의 순서를 지키고 저장된 내용을 쓴다`() {
        val filter = GalleryFilter(axis = GalleryAxis.BEST, best = BestView.HIGHLIGHT)
        val remote = GalleryRemote.Highlights(listOf("t1" to listOf(photo("c"), photo("a"), photo("deleted"))))
        val sections = GallerySections.build(single, filter, remote, hidden = setOf("deleted"))
        assertEquals(listOf(SectionTitle.Highlights(2, null) to listOf("c", "a")), sections.map { s -> s.title to s.items.map { it.id } })
        assertEquals(listOf(false, true), sections.single().items.map { it.isFavorite })
        assertEquals(emptyList<Any>(), build(filter, remote = GalleryRemote.Loading))
    }

    @Test
    fun `문장 검색은 서버의 결과를 쓰고 연결되지 않으면 저장된 설명에서 찾는다`() {
        val filter = GalleryFilter(axis = GalleryAxis.THEME, query = "점심 라멘")
        assertEquals(listOf("a"), build(filter, remote = GalleryRemote.Found(listOf(photo("a")))).flatMap { it.second })
        assertEquals(listOf("c"), build(filter, remote = GalleryRemote.Failed).flatMap { it.second })
        assertEquals(emptyList<String>(), build(filter.copy(query = "우동"), remote = GalleryRemote.Failed).flatMap { it.second })
    }

    @Test
    fun `모든 여행은 진행과 아카이브로 나누고 아카이브는 여행별로 묶는다`() {
        val all = GalleryLibrary(
            trips = listOf(trip("t1", title = "교토"), trip("t2", "completed", "부산"), trip("t3", "planning", "오사카")), days = listOf(day("d1", 1)),
            media = listOf(photo("a", day = "d1"), photo("b", trip = "t2"), photo("c", trip = "t3", at = "2027-02-01T00:00:00Z")),
        )
        assertEquals(
            listOf(SectionTitle.Day(1, "2027-01-10", "교토") to listOf("a"), SectionTitle.NoDay("오사카") to listOf("c")), build(GalleryFilter(), all),
        )
        assertEquals(listOf(SectionTitle.Trip("부산") to listOf("b")), build(GalleryFilter(scope = GalleryScope.ARCHIVE), all))
    }

    @Test
    fun `삭제한 사진은 바로 숨긴다`() {
        assertEquals(listOf("b", "c", "d"), build(GalleryFilter(), hidden = setOf("a")).flatMap { it.second })
    }
}
