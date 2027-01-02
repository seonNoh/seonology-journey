package com.seonology.journey.feature.media

import kotlinx.coroutines.test.runTest
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Test
import java.io.IOException
import java.time.Instant

class VisibleUrlsTest {
    private var now = Instant.parse("2027-01-01T00:10:00Z")
    private val asked = mutableListOf<List<String>>()
    private val urls = VisibleUrls({ items -> asked += items.map { it.id } }, { now })

    private fun item(id: String, at: String = "20270101T000000Z") = photo(id).copy(thumbSmUrl = signed(id, at))

    @Test
    fun `보이는 사진 가운데 만료된 것만 묻는다`() = runTest {
        urls.check(listOf(item("fresh"), item("old", "20261231T000000Z"), photo("no-thumb")))
        assertEquals(listOf(listOf("old")), asked)
        urls.check(listOf(item("fresh")))
        urls.check(emptyList())
        assertEquals(1, asked.size)
    }

    @Test
    fun `같은 사진은 1분에 한 번만 묻고 그림을 받지 못하면 만료 전에도 묻는다`() = runTest {
        urls.check(listOf(item("a")), failed = true)
        urls.check(listOf(item("a")), failed = true)
        assertEquals(listOf(listOf("a")), asked)
        now = now.plusSeconds(60)
        urls.check(listOf(item("a"), item("b")), failed = true)
        assertEquals(listOf(listOf("a"), listOf("a", "b")), asked)
    }

    @Test
    fun `연결되지 않아도 멈추지 않는다`() = runTest {
        VisibleUrls({ throw IOException("offline") }, { now }).check(listOf(item("a", "20261231T000000Z")))
    }
}
