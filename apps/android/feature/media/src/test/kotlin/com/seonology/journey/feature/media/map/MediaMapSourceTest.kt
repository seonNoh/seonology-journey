package com.seonology.journey.feature.media.map

import com.seonology.journey.api.model.Coordinates
import com.seonology.journey.api.model.MediaCluster
import com.seonology.journey.api.model.MediaClusterPage
import com.seonology.journey.core.database.MediaPoint
import com.seonology.journey.feature.media.cleanup.FakeMediaApi
import com.seonology.journey.feature.media.cleanup.memoryDatabase
import com.seonology.journey.feature.media.cleanup.row
import com.seonology.journey.feature.media.photo
import kotlinx.coroutines.runBlocking
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class MediaMapSourceTest {
    private val db = memoryDatabase()
    private val api = FakeMediaApi()
    private val source = MediaMapSource(api, db.media())
    private val pacific = MapViewport(MapBounds(west = 170.0, south = -20.0, east = -170.0, north = 20.0), 4)

    @After
    fun close() = db.close()

    private fun point(id: String, lat: Double, lng: Double, at: Long = 0, favorite: Boolean = false) = MediaPoint(id, lat, lng, at, favorite)

    @Test
    fun `날짜 변경선을 넘으면 서쪽 남쪽 동쪽 북쪽 순서의 사각형 둘로 나눠 요청한다`() = runBlocking {
        api.onMap = { box ->
            val west = box.startsWith("170")
            MediaClusterPage(listOf(MediaCluster(Coordinates(1.0, if (west) 175.0 else -175.0), 2, if (west) "w" else "e")), null)
        }
        val found = source.clusters(pacific, null)
        assertEquals(listOf("170.0,-20.0,180.0,20.0", "-180.0,-20.0,-170.0,20.0"), api.boxes)
        assertEquals(listOf("w", "e"), found.items.map { it.mediaId })
        assertFalse(found.local)

        api.boxes.clear()
        source.clusters(MapViewport(MapBounds(west = 135.0, south = 34.0, east = 136.0, north = 35.0), 10), "t1")
        assertEquals(listOf("135.0,34.0,136.0,35.0"), api.boxes)
    }

    @Test
    fun `서버에서 받지 못하면 Room의 좌표로 묶고 날짜 변경선 양쪽을 모두 읽는다`() = runBlocking {
        db.media().save(photo("west").row(lat = 1.0, lng = 175.0))
        db.media().save(photo("east").row(lat = 1.0, lng = -175.0))
        db.media().save(photo("other", trip = "t2").row(lat = 1.0, lng = -175.0))
        db.media().save(photo("far").row(lat = 1.0, lng = 100.0))
        db.media().save(photo("north").row(lat = 50.0, lng = 175.0))
        db.media().save(photo("none").row())
        val found = source.clusters(pacific, "t1")
        assertTrue(found.local)
        assertEquals(setOf("west", "east"), found.items.map { it.mediaId }.toSet())
    }

    @Test
    fun `위도와 경도를 바꿔 넣지 않는다`() = runBlocking {
        db.media().save(photo("a").row(lat = 35.0, lng = 139.0))
        val found = source.clusters(MapViewport(MapBounds(west = 138.0, south = 34.0, east = 140.0, north = 36.0), 8), null)
        assertEquals(listOf(35.0 to 139.0), found.items.map { it.lat to it.lng })
    }

    @Test
    fun `같은 칸의 사진을 묶고 즐겨찾기와 최근 사진을 대표로 쓴다`() {
        val points = listOf(point("old", 0.1, 0.1, 1), point("new", -0.1, -0.1, 3), point("other", 0.1, 90.0, 9))
        val clusters = MapGrid.cluster(points, 3).associateBy { it.mediaId } // 칸 하나가 11.25도
        assertEquals(mapOf("new" to 2, "other" to 1), clusters.mapValues { it.value.count }) // 적도와 본초 자오선의 양쪽도 한 칸이다
        assertEquals(0.0, clusters.getValue("new").lat, 1e-9)
        assertEquals("old", MapGrid.cluster(listOf(point("old", 0.1, 0.1, 1, favorite = true), point("new", 0.1, 0.1, 3)), 3).single().mediaId)
    }

    @Test
    fun `묶음을 누르면 그 칸의 사진만 최근 순서로 나온다`() = runBlocking {
        db.media().save(photo("a").row(lat = 1.0, lng = 1.0, at = 1))
        db.media().save(photo("b").row(lat = 2.0, lng = 2.0, at = 2))
        db.media().save(photo("c").row(lat = 1.0, lng = 30.0, at = 3))
        val cluster = MapGrid.cluster(listOf(point("a", 1.0, 1.0), point("b", 2.0, 2.0)), 3).single()
        assertEquals(listOf("b", "a"), source.photos(cluster, 3, null).map { it.id })
    }

    @Test
    fun `처음 범위는 모든 사진을 담고 날짜 변경선에서는 태평양 쪽으로 잇는다`() {
        assertNull(MapGrid.around(emptyList()))
        assertEquals(MapBounds(135.0, 34.0, 139.0, 36.0), MapGrid.around(listOf(point("a", 34.0, 139.0), point("b", 36.0, 135.0))))
        assertEquals(MapBounds(175.0, 1.0, -175.0, 2.0), MapGrid.around(listOf(point("a", 1.0, -175.0), point("b", 2.0, 175.0))))
        assertEquals(MapBounds(139.0, 34.0, 139.0, 34.0), MapGrid.around(listOf(point("a", 34.0, 139.0))))
    }

    @Test
    fun `좌표는 로그에 남는 글자에 들어가지 않는다`() {
        assertFalse(MapCluster("a", 12.5, 34.5, 1, null).toString().contains("12.5"))
        assertFalse(pacific.toString().contains("170"))
    }
}
