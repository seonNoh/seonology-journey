package com.seonology.journey.feature.media.download

import com.seonology.journey.api.model.MediaItem
import com.seonology.journey.api.model.MediaType
import com.seonology.journey.feature.media.photo
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

class DownloadNamesTest {
    private fun item(
        name: String?,
        id: String = "a",
        mime: String = "image/jpeg",
        at: String? = "2027-01-10T01:02:03Z",
        zone: String? = "Asia/Tokyo",
        created: String = "2027-01-11T00:00:00Z",
    ): MediaItem = photo(id).copy(originalName = name, mimeType = mime, takenAt = at, takenTz = zone, createdAt = created)

    private fun name(name: String?, mime: String = "image/jpeg") = DownloadNames.of(item(name, mime = mime))

    @Test
    fun `이름은 찍은 곳의 시각으로 시작한다`() {
        assertEquals("20270110_100203_IMG_1.JPG", name("IMG_1.JPG"))
        assertEquals("20270110_020203_a.jpg", DownloadNames.of(item("a.jpg", zone = "Europe/Paris")))
        assertEquals("20270110_063203_a.jpg", DownloadNames.of(item("a.jpg", zone = "+05:30"))) // 4단계까지 올린 사진
        assertEquals("20270110_100203_a.jpg", DownloadNames.of(item("a.jpg", zone = "없는 시간대")))
        assertEquals("20270111_090000_a.jpg", DownloadNames.of(item("a.jpg", at = null, zone = null)))
    }

    @Test
    fun `이름이 없거나 확장자가 형식과 다르면 알맞게 붙인다`() {
        assertEquals("20270110_100203_photo.jpg", name(null))
        assertEquals("20270110_100203_photo.heic", name("///", "image/heic"))
        assertEquals("20270110_100203_video.mov", DownloadNames.of(item(null, mime = "video/quicktime").copy(mediaType = MediaType.VIDEO)))
        assertEquals("20270110_100203_사진 1.5배.jpg", name("사진 1.5배"))
        assertEquals("20270110_100203_a.heic.jpg", name("a.heic")) // 저장할 때 갤러리가 바꾸지 않는 이름
        assertEquals("20270110_100203_a.jpeg", name("a.jpeg"))
    }

    @Test
    fun `경로와 제어 문자를 없애고 길이를 줄인다`() {
        assertEquals("20270110_100203_etcpasswd.jpg", name("../../etc/passwd"))
        assertEquals("20270110_100203_agpj.exe.jpg", name("a\u202Egpj.exe\u0000"))
        val long = name("가".repeat(200) + ".jpg")
        assertTrue(long.toByteArray().size in 198..200, long)
        assertTrue(long.endsWith("가.jpg"))
        assertTrue(name("\uD83D\uDE00".repeat(100)).toByteArray().size <= 200)
    }

    @Test
    fun `폴더는 항상 여행별 하위 폴더이다`() {
        assertEquals("Pictures/Journey/겨울 여행/", DownloadNames.folder("겨울 여행", "x"))
        assertEquals("Pictures/Journey/도쿄오사카/", DownloadNames.folder("도쿄/오사카", "x"))
        listOf(null, "", " ", "..", "/", "../..").forEach { assertEquals("Pictures/Journey/여행 미지정/", DownloadNames.folder(it, "여행 미지정"), "$it") }
    }

    @Test
    fun `같은 초에 찍은 같은 이름에는 올린 순서로 번호를 붙인다`() {
        val first = item("a.jpg", "1", created = "2027-01-11T00:00:00Z")
        val second = item("A.JPG", "2", created = "2027-01-11T00:00:01Z")
        val third = item("a.jpg", "3", created = "2027-01-11T00:00:02Z")
        val names = DownloadNames.assign(listOf(third, second, first))
        assertEquals(listOf("20270110_100203_a.jpg", "20270110_100203_A_2.JPG", "20270110_100203_a_3.jpg"), listOf("1", "2", "3").map(names::getValue))
        assertEquals(names - "3", DownloadNames.assign(listOf(first, second))) // 나중에 올린 사진이 앞의 이름을 바꾸지 않는다
    }
}
