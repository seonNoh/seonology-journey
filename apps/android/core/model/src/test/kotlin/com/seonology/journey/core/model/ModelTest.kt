package com.seonology.journey.core.model

import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test
import java.util.UUID

class ModelTest {
    private fun json(vararg pairs: Pair<String, String>): JsonObject = buildJsonObject { pairs.forEach { (k, v) -> put(k, v) } }

    @Test
    fun `UUIDv7은 만든 순서대로 정렬된다`() {
        val ids = List(10_000) { Uuid7.next(1_800_000_000_000) }
        assertEquals(ids.sorted(), ids)
        assertEquals(ids.size, ids.toSet().size)
        assertTrue(ids.all { UUID.fromString(it).version() == 7 && UUID.fromString(it).variant() == 2 })
    }

    @Test
    fun `서로 다른 칸을 고치면 그대로 합친다`() {
        val r = FieldMerge.merge(json("title" to "점심", "memo" to ""), json("memo" to "창가 자리"), json("title" to "저녁", "memo" to ""))
        assertEquals(json("memo" to "창가 자리"), r.body)
        assertTrue(r.conflicts.isEmpty())
    }

    @Test
    fun `같은 칸을 다르게 고치면 사람이 고른다`() {
        val r = FieldMerge.merge(json("title" to "점심"), json("title" to "브런치"), json("title" to "저녁"))
        assertEquals(setOf("title"), r.conflicts)
    }

    @Test
    fun `같은 칸을 똑같이 고치면 보낼 것이 없다`() {
        val r = FieldMerge.merge(json("title" to "점심"), json("title" to "저녁"), json("title" to "저녁"))
        assertTrue(r.body.isEmpty() && r.conflicts.isEmpty())
    }
}
