package com.seonology.journey.feature.media

import com.seonology.journey.core.designsystem.UNDO_MILLIS
import com.seonology.journey.core.sync.LocalChange
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.TestScope
import kotlinx.coroutines.test.advanceTimeBy
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

@OptIn(ExperimentalCoroutinesApi::class)
class MediaEditsTest {
    private val saved = mutableListOf<LocalChange>()
    private var synced = 0

    private fun TestScope.edits() = MediaEdits({ saved += it }, { synced++ }, backgroundScope)

    @Test
    fun `삭제는 5초 뒤에 전송하고 화면에서는 바로 숨긴다`() = runTest {
        val edits = edits()
        edits.delete("a", isVideo = false)
        assertEquals(setOf("a"), edits.hidden.value)
        assertEquals("a", edits.undoable.value?.id)
        advanceTimeBy(UNDO_MILLIS)
        assertTrue(saved.isEmpty())
        runCurrent()
        assertEquals(listOf("media/a"), saved.map { (it as LocalChange.Delete).path })
        assertEquals(setOf("a"), edits.hidden.value)
        assertNull(edits.undoable.value)
        assertEquals(1, synced)
        edits.undo("a") // 늦은 되돌리기는 무시한다
        assertEquals(setOf("a"), edits.hidden.value)
    }

    @Test
    fun `되돌리면 전송하지 않고 다시 보인다`() = runTest {
        val edits = edits()
        edits.delete("a", isVideo = false)
        edits.delete("b", isVideo = true)
        assertEquals("b", edits.undoable.value?.id)
        edits.undo("b")
        advanceTimeBy(UNDO_MILLIS + 1)
        assertEquals(listOf("a"), saved.map { it.id })
        assertEquals(setOf("a"), edits.hidden.value)
    }

    @Test
    fun `즐겨찾기는 바뀐 칸만 보낸다`() = runTest {
        edits().favorite("a", true)
        runCurrent()
        assertEquals("""{"is_favorite":true}""", (saved.single() as LocalChange.Update).fields.toString())
        assertEquals(1, synced)
    }
}
