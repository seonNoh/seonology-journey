package com.seonology.journey.feature.media

import com.seonology.journey.api.model.MediaItem
import com.seonology.journey.api.model.MediaType
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

class GallerySectionsTest {
    private val single = GalleryLibrary(trips = listOf(trip("t1")), days = listOf(day("d1", 1), day("d2", 2)), single = true)
    private val all = GalleryLibrary(
        trips = listOf(trip("t1", title = "교토"), trip("t2", "completed", "부산", "2026-05-01"), trip("t3", "planning", "오사카", "2027-02-01")),
        days = listOf(day("d1", 1)),
    )
    private val search = GalleryFilter(axis = GalleryAxis.THEME, query = "점심 라멘")

    private fun title(item: MediaItem, filter: GalleryFilter = GalleryFilter(), library: GalleryLibrary = single) = GallerySections.titles(library, filter)(item)

    private fun remote(filter: GalleryFilter, remote: GalleryRemote, library: GalleryLibrary = single, saved: List<MediaItem> = emptyList(), hidden: Set<String> = emptySet()) =
        GallerySections.remote(library, filter, remote, saved.associateBy { it.id }, hidden)

    @Test
    fun `일차로 묶고 일차를 정하지 않은 사진은 날짜로 맞춘다`() {
        assertEquals(SectionTitle.Day(1, "2027-01-10", null), title(photo("a", day = "d1")))
        assertEquals(SectionTitle.Day(2, "2027-01-11", null), title(photo("b", at = "2027-01-10T16:00:00Z"))) // 일본 시각으로는 11일
        assertEquals(SectionTitle.Date("2027-01-20", null), title(photo("c", at = "2027-01-20T01:00:00Z")))
        assertEquals(SectionTitle.Date("2027-01-20", null), title(photo("d", day = "deleted", at = "2027-01-20T01:00:00Z")))
        assertEquals(SectionTitle.Date("2027-03-01", null), title(photo("e").copy(takenAt = null, createdAt = "2027-03-01T00:00:00Z")))
    }

    @Test
    fun `장소와 지난 여행으로 묶는다`() {
        val place = GalleryFilter(axis = GalleryAxis.PLACE)
        assertEquals(SectionTitle.Place("공원"), title(photo("a", place = "공원"), place))
        assertEquals(SectionTitle.NoPlace, title(photo("a", place = " "), place))
        assertEquals(SectionTitle.Trip("t2", "부산"), title(photo("a", trip = "t2"), GalleryFilter(scope = GalleryScope.ARCHIVE), all))
        assertEquals(SectionTitle.Day(1, "2027-01-10", "교토"), title(photo("a", day = "d1"), library = all))
    }

    @Test
    fun `모든 여행은 진행과 아카이브로 나누고 최근 여행부터 보인다`() {
        assertEquals(listOf("t3", "t1"), GallerySections.tripsIn(all, GalleryScope.CURRENT).map { it.id })
        assertEquals(listOf("t2"), GallerySections.tripsIn(all, GalleryScope.ARCHIVE).map { it.id })
    }

    @Test
    fun `문장 검색은 서버의 관련도 순서를 지키고 묶지 않는다`() {
        // 관련도 순서가 촬영 시각의 순서와도, 거꾸로 한 순서와도 다르다.
        val found = listOf(
            photo("middle", day = "d1", at = "2027-01-10T05:00:00Z"), photo("newest", day = "d2", at = "2027-01-11T05:00:00Z"),
            photo("oldest", day = "d1", at = "2027-01-10T01:00:00Z").copy(matchMs = 12_000), photo("newest", day = "d2"),
        )
        val shown = remote(search, GalleryRemote.Found(found), saved = listOf(photo("oldest", favorite = true)))
        assertEquals(listOf("middle", "newest", "oldest"), shown.map { it.item.id })
        assertTrue(shown.all { it.title == null })
        assertEquals(listOf(null, null, 12_000L), shown.map { it.matchMs })
        assertTrue(shown.last().item.isFavorite) // 휴대폰에서 고친 내용을 반영한다
    }

    @Test
    fun `서버의 결과에서 예약표와 지운 사진과 다른 범위의 여행을 뺀다`() {
        val found = GalleryRemote.Found(listOf(photo("a"), photo("v", type = MediaType.VOUCHER), photo("gone"), photo("old", trip = "t2"), photo("loose", trip = null)))
        assertEquals(listOf("a", "loose"), remote(search, found, all, hidden = setOf("gone")).map { it.item.id })
        assertEquals(listOf("old"), remote(search.copy(scope = GalleryScope.ARCHIVE), found, all).map { it.item.id })
    }

    @Test
    fun `하이라이트는 서버의 순서를 지키고 저장된 내용을 쓴다`() {
        val filter = GalleryFilter(axis = GalleryAxis.BEST, best = BestView.HIGHLIGHT)
        val highlights = GalleryRemote.Highlights(listOf("t1" to listOf(photo("c"), photo("a"), photo("deleted"))))
        val shown = remote(filter, highlights, saved = listOf(photo("a", favorite = true)), hidden = setOf("deleted"))
        assertEquals(listOf("c" to false, "a" to true), shown.map { it.item.id to it.item.isFavorite })
        assertEquals(setOf(SectionTitle.Highlights(2, null)), shown.map { it.title }.toSet())
        assertEquals(emptyList<Any>(), remote(filter, GalleryRemote.Loading))
    }

    @Test
    fun `저장된 설명에서는 낱말이 모두 있어야 찾는다`() {
        val ramen = photo("c", place = "역", caption = "라멘 한 그릇", tags = listOf("점심"))
        assertTrue(GallerySections.describes(ramen, " 점심  라멘 "))
        assertFalse(GallerySections.describes(ramen, "점심 우동"))
    }

    @Test
    fun `보기마다 저장된 사진을 읽는 조건이 다르다`() {
        val best = GalleryFilter(axis = GalleryAxis.BEST, scene = "food")
        assertTrue(best.collapse)
        assertFalse(best.favorite)
        assertNull(best.storedScene) // 장면은 AI 테마에서만 쓴다
        assertTrue(best.copy(best = BestView.FAVORITE).favorite)
        assertEquals("food", best.copy(axis = GalleryAxis.THEME).storedScene)
    }
}
