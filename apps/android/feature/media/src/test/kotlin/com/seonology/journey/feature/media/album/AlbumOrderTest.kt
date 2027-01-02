package com.seonology.journey.feature.media.album

import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Test

class AlbumOrderTest {
    private val ids = listOf("a", "b", "c", "d", "e")

    private fun move(move: AlbumMove, vararg selected: String, full: List<String> = ids, visible: Set<String> = full.toSet()) =
        AlbumOrder.move(full, visible, selected.toSet(), move).joinToString("")

    @Test
    fun `여러 장을 옮겨도 고른 사진끼리의 순서를 유지한다`() {
        assertEquals("bdace", move(AlbumMove.FIRST, "d", "b"))
        assertEquals("acebd", move(AlbumMove.LAST, "b", "d"))
        assertEquals("badce", move(AlbumMove.FORWARD, "b", "d"))
        assertEquals("acbed", move(AlbumMove.BACKWARD, "b", "d"))
    }

    @Test
    fun `끝에 닿은 사진은 그대로 두고 나머지만 옮긴다`() {
        assertEquals("abcde", move(AlbumMove.FORWARD, "a", "b"))
        assertEquals("acbde", move(AlbumMove.FORWARD, "a", "c"))
        assertEquals("abcde", move(AlbumMove.BACKWARD, "d", "e"))
        assertEquals("abcde", move(AlbumMove.LAST))
    }

    @Test
    fun `아직 받지 못한 사진은 제자리에 남는다`() {
        assertEquals("dbace", move(AlbumMove.FIRST, "d", visible = setOf("a", "c", "d", "e")))
        assertEquals(ids, AlbumOrder.move(ids, emptySet(), setOf("a"), AlbumMove.LAST))
    }
}
