package com.seonology.journey.data

import com.seonology.journey.api.model.MediaItem
import com.seonology.journey.api.model.MediaItemPage
import com.seonology.journey.data.remote.ApiJson
import kotlinx.coroutines.test.runTest
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Test
import java.time.Instant

class VideoSourceTest {
    private val now = Instant.parse("2026-11-30T00:10:00Z")

    /** R2 서명 URL 모양. 00:00:00 에 서명해 [expires] 초 동안 유효하다. */
    private fun signed(key: String, signedAt: String = "20261130T000000Z", expires: Int = 900) =
        "https://acc.r2.cloudflarestorage.com/journey/$key?X-Amz-Algorithm=AWS4-HMAC-SHA256" +
            "&X-Amz-Credential=k%2F20261130%2Fauto%2Fs3%2Faws4_request&X-Amz-Date=$signedAt&X-Amz-Expires=$expires" +
            "&X-Amz-SignedHeaders=host&X-Amz-Signature=abc"

    private fun video(id: String, url: String?) = ApiJson.decodeFromString(
        MediaItem.serializer(),
        """{"id":"$id","trip_id":"t","day_id":"d1","uploader_sub":"s","media_type":"video","sha256_hex":"${"a".repeat(64)}",
        "mime_type":"video/mp4","byte_size":10,"ai_status":"done","ai_tags":[],"is_group_primary":true,"is_favorite":false,
        "created_at":"2026-11-30T00:00:00Z","version":1${if (url != null) ""","original_url":"$url"""" else ""}}""",
    )

    private class FakeList(private val pages: List<MediaItemPage>) {
        val cursors = mutableListOf<String?>()
        suspend fun fetch(item: MediaItem, cursor: String?): MediaItemPage {
            cursors += cursor
            return pages[cursors.size - 1]
        }
    }

    private fun source(list: FakeList) = VideoSource(list::fetch, clock = { now })

    @Test
    fun `만료 시각 계산`() {
        assertEquals(Instant.parse("2026-11-30T00:15:00Z"), SignedUrlExpiry.expiresAt(signed("a.mp4")))
        assertNull(SignedUrlExpiry.expiresAt("http://10.0.2.2:8787/files/a.png"))
        assertNull(SignedUrlExpiry.expiresAt("https://x/a.mp4?X-Amz-Date=bad&X-Amz-Expires=900"))
    }

    @Test
    fun `유효 시간이 넉넉하면 들고 있는 주소를 그대로 쓴다`() = runTest {
        val list = FakeList(emptyList())
        val url = signed("a.mp4") // 00:15 만료, 지금 00:10
        assertEquals(url, source(list).playableUrl(video("m1", url)))
        assertEquals(0, list.cursors.size)
    }

    @Test
    fun `만료가 1분 안이면 목록을 다시 불러 새 주소를 쓴다`() = runTest {
        val fresh = signed("a.mp4", signedAt = "20261130T001000Z")
        val list = FakeList(listOf(MediaItemPage(listOf(video("m1", fresh)), null)))
        val held = signed("a.mp4", signedAt = "20261129T235530Z") // 00:10:30 만료
        assertEquals(fresh, source(list).playableUrl(video("m1", held)))
        assertEquals(listOf<String?>(null), list.cursors)
    }

    @Test
    fun `만료된 주소는 다음 쪽까지 찾아 같은 항목의 새 주소를 쓴다`() = runTest {
        val fresh = signed("b.mp4", signedAt = "20261130T001000Z")
        val list = FakeList(
            listOf(
                MediaItemPage(listOf(video("other", signed("o.mp4"))), "c2"),
                MediaItemPage(listOf(video("m2", fresh)), null),
            ),
        )
        val held = signed("b.mp4", signedAt = "20261129T120000Z")
        assertEquals(fresh, source(list).playableUrl(video("m2", held)))
        assertEquals(listOf(null, "c2"), list.cursors)
    }

    @Test
    fun `만료 시각을 모르는 주소는 다시 받는다`() = runTest {
        val fresh = signed("c.mp4", signedAt = "20261130T001000Z")
        val list = FakeList(listOf(MediaItemPage(listOf(video("m3", fresh)), null)))
        assertEquals(fresh, source(list).playableUrl(video("m3", "http://10.0.2.2:8787/r2/c.mp4")))
    }

    @Test
    fun `목록에서 항목을 찾지 못하면 null`() = runTest {
        val list = FakeList(listOf(MediaItemPage(listOf(video("other", signed("o.mp4"))), null)))
        assertNull(source(list).playableUrl(video("gone", signed("g.mp4", signedAt = "20261129T000000Z"))))
    }
}
