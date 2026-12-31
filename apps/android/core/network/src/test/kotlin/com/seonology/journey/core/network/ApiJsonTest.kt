package com.seonology.journey.core.network

import kotlinx.serialization.Serializable
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Test

class ApiJsonTest {
    @Serializable
    private data class Sample(val id: String, val note: String? = null)

    @Test
    fun `서버가 추가한 칸은 무시한다`() {
        assertEquals(Sample("a"), ApiJson.decodeFromString<Sample>("""{"id":"a","added":{"x":1}}"""))
    }

    @Test
    fun `null인 칸은 보내지 않는다`() {
        assertEquals("""{"id":"a"}""", ApiJson.encodeToString(Sample("a")))
    }
}
