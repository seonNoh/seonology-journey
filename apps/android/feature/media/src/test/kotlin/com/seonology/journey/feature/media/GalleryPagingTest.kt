package com.seonology.journey.feature.media

import androidx.paging.PagingConfig
import androidx.paging.PagingSource
import androidx.paging.PagingState
import androidx.room3.Room
import androidx.sqlite.driver.AndroidSQLiteDriver
import com.seonology.journey.core.database.JourneyDatabase
import com.seonology.journey.core.database.MediaDate
import com.seonology.journey.core.database.MediaRow
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.toList
import kotlinx.coroutines.runBlocking
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.RuntimeEnvironment
import org.robolectric.annotation.Config
import java.time.Instant

/** 여러 여행을 이어 붙인 목록과 사진의 위치 찾기 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class GalleryPagingTest {
    private val db = Room.inMemoryDatabaseBuilder<JourneyDatabase>(RuntimeEnvironment.getApplication()).setDriver(AndroidSQLiteDriver()).build()

    @After
    fun close() = db.close()

    /** `여행-번호`. 번호가 클수록 최근에 찍었다. */
    private suspend fun fill(trip: String, count: Int) = repeat(count) { n ->
        db.media().save(photo("$trip-${"%04d".format(n)}", trip, at = Instant.ofEpochSecond(1_800_000_000L + n).toString()).row())
    }

    private fun joined(vararg trips: String) = JoinedSource(trips.map { db.media().page(it) })
    private fun PagingSource.LoadResult<Int, MediaRow>.page() = this as PagingSource.LoadResult.Page
    private fun refresh(key: Int?, size: Int) = PagingSource.LoadParams.Refresh(key, size, true)

    @Test
    fun `여행의 경계를 넘어 이어서 읽는다`() = runBlocking {
        fill("a", 5)
        fill("b", 7)
        fill("other", 3)
        val source = joined("b", "empty", "a")
        val first = source.load(refresh(null, 6)).page()
        assertEquals((6 downTo 1).map { "b-000$it" }, first.data.map { it.id })
        assertEquals(listOf(0, 6, null, 6), listOf(first.itemsBefore, first.itemsAfter, first.prevKey, first.nextKey))
        val next = source.load(PagingSource.LoadParams.Append(6, 4, true)).page()
        assertEquals(listOf("b-0000", "a-0004", "a-0003", "a-0002"), next.data.map { it.id })
        assertEquals(10, next.nextKey)
        val last = source.load(PagingSource.LoadParams.Append(10, 4, true)).page()
        assertEquals(listOf("a-0001", "a-0000"), last.data.map { it.id })
        assertNull(last.nextKey)
        val before = source.load(PagingSource.LoadParams.Prepend(10, 4, true)).page()
        assertEquals(next.data.map { it.id }, before.data.map { it.id })
        assertEquals(12, source.size())
    }

    @Test
    fun `멀리 뛰면 그 앞뒤만 읽고 빈 자리의 수를 알려 준다`() = runBlocking {
        fill("a", 300)
        val source = joined("a")
        assertTrue(source.jumpingSupported)
        val page = source.load(refresh(200, 20)).page()
        assertEquals(20, page.data.size)
        assertEquals("a-0099", page.data.first().id)
        assertEquals(200 to 80, page.itemsBefore to page.itemsAfter)
        // 목록이 줄어 위치가 끝을 넘으면 마지막 쪽을 준다
        assertEquals("a-0000", source.load(refresh(900, 20)).page().data.last().id)
        val state = PagingState(listOf(page), anchorPosition = 205, PagingConfig(20, initialLoadSize = 20), leadingPlaceholderCount = 200)
        assertEquals(195, source.getRefreshKey(state))
    }

    @Test
    fun `사진이 바뀌면 목록을 다시 읽게 한다`() = runBlocking {
        fill("a", 2)
        val source = joined("a", "b")
        source.load(refresh(null, 10))
        fill("b", 1)
        repeat(100) { if (!source.invalid) kotlinx.coroutines.delay(20) }
        assertTrue(source.invalid)
    }

    @Test
    fun `사진의 위치를 절반씩 좁혀 찾는다`() = runBlocking {
        fill("a", 130)
        // 같은 시각에 찍은 사진은 번호로 구분한다
        listOf("x1", "x2", "x3").forEach { db.media().save(photo(it, "a", at = Instant.ofEpochSecond(1_800_000_050).toString()).row()) }
        val order = joined("a").chunks(50).toList().flatten()
        assertEquals(133, order.size)
        for (index in listOf(0, 1, 66, 79, 80, 81, 82, 83, 131, 132)) assertEquals(index, db.media().page("a").positionOf(order[index]))
        assertNull(db.media().page("a").positionOf(photo("gone", "a").row()))
        assertNull(db.media().page("none").positionOf(order[0]))
    }

    @Test
    fun `날짜별 사진 수로 위치의 날짜를 안다`() = runBlocking {
        val dates = listOf(MediaDate("2027-01-12", 3), MediaDate("2027-01-11", 1), MediaDate("2027-01-10", 2))
        assertEquals(listOf("2027-01-12", "2027-01-12", "2027-01-11", "2027-01-10", "2027-01-10"), listOf(0, 2, 3, 4, 99).map { dateAt(dates, it) })
        assertNull(dateAt(emptyList(), 0))
        fill("a", 3)
        assertEquals(3, db.media().observeDates("a").first().sumOf { it.count })
    }
}
