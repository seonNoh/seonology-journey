package com.seonology.journey.feature.trips

import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonPrimitive
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

class ProblemDiffTest {
    @Test
    fun `내가 고친 칸 가운데 값이 다른 것만 나란히 보여 준다`() {
        val diffs = ProblemDiff.of(json("""{"title":"내 제목","notes":"같음","version":3}"""), json("""{"title":"상대 제목","notes":"같음","status":"planned","version":5}"""))
        assertEquals(listOf(FieldDiff("title", JsonPrimitive("내 제목"), JsonPrimitive("상대 제목"))), diffs)
    }

    @Test
    fun `상세는 안쪽 칸까지 나눈다`() {
        val diffs = ProblemDiff.of(json("""{"details":{"mode":"rail","dep_platform":"3"}}"""), json("""{"details":{"mode":"rail","dep_platform":"5","seat_info":"1A"}}"""))
        assertEquals(listOf("details.dep_platform", "details.seat_info"), diffs.map { it.key })
        assertEquals(JsonNull, diffs[1].mine)
    }

    @Test
    fun `표기만 다른 같은 시각은 충돌로 보이지 않는다`() {
        assertTrue(ProblemDiff.of(json("""{"start_at":"2020-12-24T09:05:00+09:00"}"""), json("""{"start_at":"2020-12-24T00:05:00Z"}""")).isEmpty())
    }

    @Test
    fun `지운 값과 위치는 통째로 비교한다`() {
        val diffs = ProblemDiff.of(json("""{"notes":null,"geom":{"lat":1.0,"lng":2.0}}"""), json("""{"notes":"메모","geom":{"lat":1.0,"lng":3.0}}"""))
        assertEquals(listOf("notes", "geom"), diffs.map { it.key })
    }
}
