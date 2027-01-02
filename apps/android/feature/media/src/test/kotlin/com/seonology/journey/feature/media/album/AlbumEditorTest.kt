package com.seonology.journey.feature.media.album

import com.seonology.journey.core.database.OutboxEntry
import com.seonology.journey.core.sync.SendResult
import com.seonology.journey.core.sync.SyncOutcome
import com.seonology.journey.feature.media.photo
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.runBlocking
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/** 인터넷 없이 고친 앨범과, 상대가 먼저 고쳤을 때의 처리 */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class AlbumEditorTest {
    private val fixtures = AlbumFixtures()
    private val editor = fixtures.editor

    @Before
    fun seed() = runBlocking {
        fixtures.trip("t1")
        listOf("a", "b", "c", "d").forEach { fixtures.photo(photo(it)) }
        fixtures.album(ALBUM, listOf("a", "hidden", "b", "c")) // hidden은 아직 받지 못한 사진
    }

    @After
    fun close() = fixtures.db.close()

    private suspend fun body() = json(fixtures.waiting(ALBUM).last().body!!).toString()

    @Test
    fun `인터넷 없이 만들고 고친 앨범은 화면에 바로 보이고 전송을 기다린다`() = runBlocking {
        val (id, result) = editor.create(" 새 앨범 ", "t1", listOf("a", "b", "a"))
        assertEquals(AddResult(2, 0, 0), result)
        editor.add(id, listOf("c"))
        editor.rename(id, "고친 이름")
        assertEquals(listOf("a", "b", "c"), fixtures.ids(id))
        assertEquals("고친 이름", fixtures.db.albums().find(id)?.title)
        assertTrue(fixtures.waiting(id).isNotEmpty())
        assertTrue(fixtures.server.sent.isEmpty())
        assertEquals(3, fixtures.syncs)
    }

    @Test
    fun `올리는 중인 사진은 넣지 않고 수를 알린다`() = runBlocking {
        fixtures.uploading("new")
        fixtures.uploading("a") // 재생본을 먼저 보내 서버가 이미 아는 사진
        assertEquals(1, editor.uploading.first())
        assertEquals(AddResult(1, 1, 1), editor.add(ALBUM, listOf("a", "d", "new", "d")))
        assertEquals("""{"add":["d"]}""", body())
        assertEquals(listOf("a", "hidden", "b", "c", "d"), fixtures.ids(ALBUM))

        val before = fixtures.waiting(ALBUM).size
        assertEquals(AddResult(0, 0, 1), editor.add(ALBUM, listOf("new")))
        assertEquals(before, fixtures.waiting(ALBUM).size) // 바뀐 것이 없으면 보내지 않는다
        assertEquals(AddResult(0, 0, 1), editor.create("빈 앨범", null, listOf("new")).second)
    }

    @Test
    fun `순서는 받지 못한 사진까지 모두 보낸다`() = runBlocking {
        val base = fixtures.ids(ALBUM)
        val order = AlbumOrder.move(base, setOf("a", "b", "c"), setOf("c"), AlbumMove.FIRST)
        assertTrue(editor.reorder(ALBUM, base, order))
        assertEquals("""{"order":["c","hidden","a","b"]}""", body())
        assertEquals(listOf("c", "hidden", "a", "b"), fixtures.ids(ALBUM))
    }

    @Test
    fun `편집하는 사이 순서가 바뀌었으면 저장하지 않는다`() = runBlocking {
        val base = fixtures.ids(ALBUM)
        fixtures.album(ALBUM, listOf("b", "a", "hidden", "c"), version = 2) // 상대의 수정을 받았다
        assertFalse(editor.reorder(ALBUM, base, base.reversed()))
        assertTrue(fixtures.waiting(ALBUM).isEmpty())
        assertEquals(listOf("b", "a", "hidden", "c"), fixtures.ids(ALBUM))
    }

    @Test
    fun `뺀 사진을 되돌리면 원래 자리로 돌아간다`() = runBlocking {
        val before = editor.remove(ALBUM, setOf("a", "b"))
        assertEquals(listOf("hidden", "c"), fixtures.ids(ALBUM))
        editor.add(ALBUM, listOf("d")) // 그사이 더한 사진은 뒤에 남는다
        editor.restore(ALBUM, setOf("a", "b"), before)
        assertEquals(listOf("a", "hidden", "b", "c", "d"), fixtures.ids(ALBUM))
    }

    @Test
    fun `상대가 먼저 고쳐 거절되면 최신 순서를 보여 주고 확인하면 상대의 수정이 남는다`() = runBlocking {
        editor.remove(ALBUM, setOf("a"))
        val theirs = listOf("c", "a", "b", "d")
        fixtures.server.answer = { SendResult.Conflict(fixtures.payload(ALBUM, theirs, version = 5)) }
        assertEquals(SyncOutcome.Done, fixtures.engine.run())
        assertEquals(theirs, fixtures.ids(ALBUM))
        val problem = editor.problems.first().single()
        assertEquals(AlbumProblem.Kind.CHANGED to ALBUM, problem.kind to problem.albumId)

        editor.dismiss(problem)
        assertEquals(theirs, fixtures.ids(ALBUM))
        assertTrue(editor.problems.first().isEmpty())

        // 최신 순서에서 다시 고르면 새 버전을 기준으로 보낸다.
        editor.remove(ALBUM, setOf("a"))
        assertEquals(5, fixtures.waiting(ALBUM).single().baseVersion)
        assertEquals(listOf("c", "b", "d"), fixtures.ids(ALBUM))
    }

    @Test
    fun `두 사람이 이름을 다르게 고치면 두 이름 가운데 고른다`() = runBlocking {
        editor.rename(ALBUM, "내 이름")
        fixtures.server.answer = { SendResult.Conflict(fixtures.payload(ALBUM, listOf("a"), title = "상대 이름", version = 2)) }
        fixtures.engine.run()
        val problem = editor.problems.first().single()
        assertEquals(listOf(AlbumProblem.Kind.TITLE, "내 이름", "상대 이름"), listOf(problem.kind, problem.mine, problem.theirs))
        editor.chooseTitle(problem, keepMine = false)
        assertEquals("상대 이름", fixtures.db.albums().find(ALBUM)?.title)
        assertTrue(fixtures.waiting(ALBUM).isEmpty())
    }

    @Test
    fun `서버가 받지 않은 변경을 버리면 고치기 전으로 돌아간다`() = runBlocking {
        editor.add(ALBUM, listOf("d"))
        fixtures.server.answer = { SendResult.Rejected("400") }
        fixtures.engine.run()
        val problem = editor.problems.first().single()
        assertEquals(AlbumProblem.Kind.REJECTED, problem.kind)
        editor.dismiss(problem)
        assertEquals(listOf("a", "hidden", "b", "c"), fixtures.ids(ALBUM))
    }

    @Test
    fun `앨범을 지워도 사진은 남는다`() = runBlocking {
        editor.setCover(ALBUM, "b")
        assertEquals("b", fixtures.db.albums().find(ALBUM)?.coverMediaId)
        editor.delete(ALBUM)
        assertNull(fixtures.db.albums().find(ALBUM))
        assertEquals(4, fixtures.db.media().observeCount().first())
        assertEquals("DELETE" to OutboxEntry.PENDING, fixtures.waiting(ALBUM).single().let { it.method to it.state })
    }

    private companion object {
        const val ALBUM = "album"
    }
}
