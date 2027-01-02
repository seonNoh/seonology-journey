package com.seonology.journey.feature.media.album

import com.seonology.journey.api.model.MediaItem
import com.seonology.journey.feature.media.photo
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.launch
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.test.UnconfinedTestDispatcher
import kotlinx.coroutines.test.resetMain
import kotlinx.coroutines.test.setMain
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import java.lang.reflect.Proxy

/** 편집 초안과 저장의 순서 */
@OptIn(ExperimentalCoroutinesApi::class)
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class AlbumViewModelTest {
    private val fixtures = AlbumFixtures()
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Default)
    private val events = mutableListOf<AlbumEvent>()
    private lateinit var model: AlbumViewModel

    @Before
    fun start() {
        Dispatchers.setMain(UnconfinedTestDispatcher())
        runBlocking {
            fixtures.trip("t1", "겨울 여행")
            listOf("a", "b", "c").forEach { fixtures.photo(photo(it)) }
            fixtures.album(ALBUM, listOf("a", "b", "c"))
        }
        model = AlbumViewModel(ALBUM, fixtures.db.albums(), fixtures.db.media(), fixtures.db.trips(), fixtures.editor, AlbumUrls(unused(), unused(), {}))
        scope.launch { model.state.collect {} }
        scope.launch { model.events.collect { synchronized(events) { events += it } } }
    }

    @After
    fun stop() {
        scope.cancel()
        Dispatchers.resetMain()
        fixtures.db.close()
    }

    private inline fun <reified T> unused(): T =
        Proxy.newProxyInstance(T::class.java.classLoader, arrayOf(T::class.java)) { _, method, _ -> error("쓰지 않는 요청: ${method.name}") } as T

    private val shown get() = model.state.value.items.map(MediaItem::id)
    private suspend fun editing(vararg ids: String) {
        waitUntil("앨범") { shown.size == 3 }
        model.edit()
        waitUntil("편집") { model.state.value.draft != null }
        ids.forEach(model::toggle)
    }

    @Test
    fun `여러 번 옮겨도 완료할 때 한 번만 저장한다`() = runBlocking {
        editing("c")
        model.move(AlbumMove.FIRST)
        model.move(AlbumMove.BACKWARD)
        waitUntil("옮긴 순서") { shown == listOf("a", "c", "b") }
        assertTrue(fixtures.waiting(ALBUM).isEmpty())
        model.finishEdit()
        waitUntil("저장") { fixtures.ids(ALBUM) == listOf("a", "c", "b") }
        assertEquals("""{"order":["a","c","b"]}""", fixtures.waiting(ALBUM).single().body)
        assertTrue(events.isEmpty())
    }

    @Test
    fun `취소하면 바꾼 순서를 버린다`() = runBlocking {
        editing("c")
        model.move(AlbumMove.FIRST)
        model.cancelEdit()
        waitUntil("원래 순서") { shown == listOf("a", "b", "c") && model.state.value.draft == null }
        assertTrue(fixtures.waiting(ALBUM).isEmpty())
    }

    @Test
    fun `편집하는 사이 상대가 순서를 바꾸면 최신 순서를 보여 주고 다시 고르게 한다`() = runBlocking {
        editing("a")
        model.move(AlbumMove.LAST)
        fixtures.album(ALBUM, listOf("c", "b", "a"), version = 2)
        waitUntil("최신 순서") { shown == listOf("c", "b", "a") && model.state.value.draft == null }
        waitUntil("안내") { synchronized(events) { events.toList() } == listOf(AlbumEvent.Changed) }
        assertTrue(fixtures.waiting(ALBUM).isEmpty())
    }

    @Test
    fun `순서를 바꾸고 사진을 빼면 둘 다 저장하고 되돌릴 수 있다`() = runBlocking {
        editing("c")
        model.move(AlbumMove.FIRST)
        model.removeSelected()
        waitUntil("빼기") { fixtures.ids(ALBUM) == listOf("a", "b") }
        waitUntil("안내") { synchronized(events) { events.isNotEmpty() } }
        val removed = events.single() as AlbumEvent.Removed
        assertEquals(AlbumEvent.Removed(setOf("c"), listOf("c", "a", "b")), removed)
        model.restore(removed)
        waitUntil("되돌리기") { fixtures.ids(ALBUM) == listOf("c", "a", "b") }
    }

    @Test
    fun `표지를 고르고 앨범을 지우면 없는 앨범으로 표시한다`() = runBlocking {
        editing("b")
        model.coverSelected()
        waitUntil("표지") { model.state.value.cover?.id == "b" }
        assertEquals("겨울 여행", model.state.value.tripTitle)
        assertNull(model.state.value.draft)
        model.delete()
        waitUntil("삭제") { model.state.value.gone }
    }

    @Test
    fun `갤러리에서 고른 사진을 새 앨범에 넣는다`() = runBlocking {
        fixtures.uploading("new")
        val add = AddToAlbumViewModel(fixtures.db.albums(), fixtures.editor)
        add.create("모음", "t1", listOf("b", "new"))
        assertEquals(AddResult(1, 0, 1), add.done.first())
        val made = fixtures.db.albums().observeAll().first().find { it.album.title == "모음" }
        assertNotNull(made)
        assertEquals(listOf("b"), fixtures.ids(made!!.album.id))
        add.add(ALBUM, listOf("a"))
        assertEquals(AddResult(0, 1, 0), add.done.first())
    }

    private companion object {
        const val ALBUM = "album"
    }
}
