package com.seonology.journey.core.media

import com.seonology.journey.api.model.MediaItem
import com.seonology.journey.api.model.MediaItemPage
import com.seonology.journey.core.network.ApiJson
import kotlinx.coroutines.test.runTest
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test
import java.time.Instant

class VideoSourceTest {
    private val now = Instant.parse("2027-01-01T00:10:00Z")
    private val cursors = mutableListOf<String?>()
    private val saved = mutableListOf<String>()

    private fun signed(key: String, at: String = "20270101T000000Z", expires: Int = 900) =
        "https://r2.test/journey/$key?X-Amz-Algorithm=AWS4-HMAC-SHA256&X-Amz-Date=$at&X-Amz-Expires=$expires&X-Amz-Signature=abc"

    private fun video(id: String, url: String?) = ApiJson.decodeFromString(
        MediaItem.serializer(),
        """{"id":"$id","trip_id":"t","uploader_sub":"s","media_type":"video","sha256_hex":"0","mime_type":"video/mp4","byte_size":10,"ai_status":"done",
        "ai_tags":[],"is_group_primary":true,"is_favorite":false,"created_at":"2027-01-01T00:00:00Z","version":1${url?.let { ""","original_url":"$it"""" }.orEmpty()}}""",
    )

    private fun source(vararg pages: MediaItemPage) = VideoSource(
        fetch = { _, cursor -> pages[cursors.size].also { cursors += cursor } },
        fresh = { items -> saved += items.map { it.id } },
        clock = { now },
    )

    @Test
    fun `만료 시각을 계산한다`() {
        assertEquals(Instant.parse("2027-01-01T00:15:00Z"), SignedUrlExpiry.expiresAt(signed("a.mp4")))
        assertNull(SignedUrlExpiry.expiresAt("http://10.0.2.2:8787/files/a.png"))
        assertNull(SignedUrlExpiry.expiresAt("https://x/a.mp4?X-Amz-Date=bad&X-Amz-Expires=900"))
        assertFalse(SignedUrlExpiry.isExpired(signed("a.mp4"), now))
        assertTrue(SignedUrlExpiry.isExpired(signed("a.mp4"), now.plusSeconds(301)))
    }

    @Test
    fun `시간이 넉넉하면 저장된 주소를 쓴다`() = runTest {
        assertEquals(signed("a.mp4"), source().playableUrl(video("m1", signed("a.mp4"))))
        assertTrue(cursors.isEmpty())
    }

    @Test
    fun `만료가 1분 안이면 새 주소를 받아 저장한다`() = runTest {
        val fresh = signed("a.mp4", at = "20270101T001000Z")
        val url = source(MediaItemPage(listOf(video("m1", fresh)), null)).playableUrl(video("m1", signed("a.mp4", at = "20261231T235530Z")))
        assertEquals(fresh, url)
        assertEquals(listOf("m1"), saved)
    }

    @Test
    fun `다음 쪽까지 찾고 찾은 뒤에는 멈춘다`() = runTest {
        val fresh = signed("b.mp4", at = "20270101T001000Z")
        val pages = arrayOf(
            MediaItemPage(listOf(video("other", signed("o.mp4"))), "c2"), MediaItemPage(listOf(video("m2", fresh)), "c3"), MediaItemPage(emptyList(), null),
        )
        assertEquals(fresh, source(*pages).playableUrl(video("m2", null)))
        assertEquals(listOf(null, "c2"), cursors)
    }

    @Test
    fun `목록에 없으면 null이고 10쪽까지만 찾는다`() = runTest {
        val pages = Array(20) { MediaItemPage(emptyList(), "c$it") }
        assertNull(source(*pages).playableUrl(video("gone", null)))
        assertEquals(10, cursors.size)
    }
}
