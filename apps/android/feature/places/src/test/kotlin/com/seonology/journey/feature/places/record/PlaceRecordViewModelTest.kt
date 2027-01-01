package com.seonology.journey.feature.places.record

import androidx.lifecycle.SavedStateHandle
import com.seonology.journey.api.model.Coordinates
import com.seonology.journey.api.model.LocalizedName
import com.seonology.journey.api.model.PlaceCandidate
import com.seonology.journey.api.model.PlaceResolveRequest
import com.seonology.journey.core.sync.Entities
import com.seonology.journey.core.sync.LocalChange
import com.seonology.journey.feature.places.FakePlacesRepository
import com.seonology.journey.feature.places.PlaceFixtures
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.launch
import kotlinx.coroutines.test.TestScope
import kotlinx.coroutines.test.UnconfinedTestDispatcher
import kotlinx.coroutines.test.resetMain
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.test.setMain
import kotlinx.serialization.json.JsonPrimitive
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
import java.io.IOException
import java.time.OffsetDateTime

@OptIn(ExperimentalCoroutinesApi::class)
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class PlaceRecordViewModelTest {
    private val fixtures = PlaceFixtures()
    private val repository = FakePlacesRepository(fixtures).apply { failure = null }
    private val handle = SavedStateHandle()
    private val fresh = PlaceCandidate(LocalizedName("別の店"), 0.9, address = "波の町 3", geom = Coordinates(30.0, 150.0), catalogId = "p9")
    private val google = PlaceCandidate(LocalizedName("地図食堂"), 0.9, geom = Coordinates(30.0, 150.0), googlePlaceId = "g1")
    private val link = "파도 식당\nhttps://maps.app.goo.gl/AbC"

    @Before
    fun main() = Dispatchers.setMain(UnconfinedTestDispatcher())

    @After
    fun reset() = Dispatchers.resetMain()

    private fun TestScope.model(): PlaceRecordViewModel {
        val model = PlaceRecordViewModel(repository, handle).apply { now = { OffsetDateTime.parse("2027-01-05T12:00:00+09:00") } }
        backgroundScope.launch(UnconfinedTestDispatcher(testScheduler)) { model.state.collect { } }
        return model
    }

    private fun create(index: Int = 0) = repository.changes[index] as LocalChange.Create

    @Test
    fun `공유한 곳이 하나로 정해지면 누르지 않아도 찜하고 되돌릴 수 있다`() = runTest {
        repository.candidates = listOf(fresh)
        val model = model()
        model.openShared(link)
        assertEquals("https://maps.app.goo.gl/AbC", (repository.requests.single() as PlaceResolveRequest).url)
        assertEquals("p9" to 0, repository.remembered.single().let { it.id to it.version }) // 휴대폰에 없는 장소를 먼저 넣는다
        assertEquals(Entities.WISH_PLACE, create().entity)
        assertEquals(JsonPrimitive("p9"), create().body["place_id"])
        assertEquals(JsonPrimitive("https://maps.app.goo.gl/AbC"), create().body["source_url"])
        assertEquals(RecordAs.WISH, model.state.value.done?.kind)

        model.undo()
        assertEquals(create().id, (repository.changes[1] as LocalChange.Delete).id)
        assertNull(model.state.value.done)
        assertEquals(listOf(fresh), model.state.value.found) // 되돌리면 찾은 목록이 남는다

        // 앱이 꺼졌다 켜져도 되돌린 장소를 다시 찜하지 않는다.
        model().openShared(link)
        assertEquals(2, repository.changes.size)
    }

    @Test
    fun `이미 찜한 곳은 다시 만들지 않고 상대만 찜한 곳에는 내 찜을 더한다`() = runTest {
        repository.candidates = listOf(fresh.copy(catalogId = "p1"))
        model().openShared(link) // p1은 상대(b)만 찜했다
        val like = repository.changes.single() as LocalChange.Update
        assertEquals("w1" to JsonPrimitive(true), like.id to like.fields["liked"])
        assertTrue(repository.remembered.isEmpty())

        repository.changes.clear()
        repository.wishRows.value = listOf(PlaceFixtures.wish("w1", "p1", liked = listOf("a")))
        handle.remove<Boolean>("saved")
        val model = model()
        model.openShared(link)
        assertTrue(repository.changes.isEmpty())
        assertNull(model.state.value.done!!.undo)
    }

    @Test
    fun `여러 곳이면 세 곳까지 보여 주고 고르면 바로 저장한다`() = runTest {
        repository.candidates = List(5) { fresh.copy(catalogId = "c$it") }
        val model = model()
        model.openShared("맛집 모음")
        assertEquals(listOf("c0", "c1", "c2"), model.state.value.found?.map { it.catalogId })
        assertTrue(repository.changes.isEmpty())
        model.pick(model.state.value.found!![1])
        assertEquals(JsonPrimitive("c1"), create().body["place_id"])
        assertNull(create().body["source_url"])
    }

    @Test
    fun `Google에만 있는 곳은 이름과 핀을 정하기 전에 저장하지 않는다`() = runTest {
        repository.candidates = listOf(google)
        val model = model()
        model.openShared(link)
        val draft = model.state.value.target as RecordTarget.Draft
        model.save()
        model.edit(draft.copy(name = "바다 식당"))
        model.save()
        assertTrue(repository.changes.isEmpty())

        model.edit(draft.copy(name = "바다 식당", pin = Coordinates(31.0, 151.0)))
        model.save()
        val (place, wish) = repository.changes.map { it as LocalChange.Create }
        assertEquals(Entities.PLACE to Entities.WISH_PLACE, place.entity to wish.entity)
        assertEquals(JsonPrimitive("바다 식당") to JsonPrimitive("g1"), place.body["name"] to place.body["google_place_id"])
        assertEquals(JsonPrimitive("user"), place.shown["source"])
        assertEquals(JsonPrimitive(place.id), wish.body["place_id"])
    }

    @Test
    fun `인터넷이 없으면 글을 남기고 다시 시도하면 이어서 찜한다`() = runTest {
        repository.failure = IOException("offline")
        repository.candidates = listOf(fresh)
        val model = model()
        model.openShared(link)
        assertEquals(link to RecordProblem.OFFLINE, model.state.value.let { it.shared to it.problem })
        repository.failure = null
        model.retry()
        assertNotNull(model.state.value.done)
    }

    @Test
    fun `후보가 없으면 글을 남기고 이름으로 다시 찾는다`() = runTest {
        repository.candidates = emptyList()
        val model = model()
        model.openShared("아무 글")
        assertEquals("아무 글" to emptyList<PlaceCandidate>(), model.state.value.let { it.shared to it.found })
        model.type("라멘")
        assertEquals(listOf("p2"), model.state.value.saved.map { it.place.id }) // 저장한 장소는 바로 나온다
        repository.candidates = listOf(fresh)
        model.find()
        assertTrue(repository.changes.isEmpty()) // 직접 찾은 결과는 하나여도 고른 뒤에 저장한다
    }

    @Test
    fun `장소 기록은 고른 곳의 지난 방문을 보여 주고 지금의 방문으로 저장한다`() = runTest {
        val model = model()
        model.open(null)
        model.type("라멘")
        model.find(Coordinates(30.123456, 150.987654))
        assertEquals(Coordinates(30.123, 150.988), (repository.requests.single() as PlaceResolveRequest).near)
        model.pick(fixtures.cafe)
        assertTrue(repository.changes.isEmpty())
        assertEquals("2020-12-01", model.state.value.last?.visitedOn)
        model.save()
        assertEquals(Entities.VISIT, create().entity)
        assertEquals(listOf("p1", "manual", "confirmed", "2027-01-05T12:00:00+09:00"), listOf("place_id", "source", "state", "arrived_at").map { (create().body[it] as JsonPrimitive).content })
        assertEquals(create().id, model.state.value.done?.visitId)
        model.save()
        assertEquals(1, repository.changes.size)
    }

    @Test
    fun `장소를 정해서 열면 고른 채로 시작한다`() = runTest {
        val model = model()
        model.open("p2")
        assertEquals("p2", (model.state.value.target as RecordTarget.Known).placeId)
    }
}
