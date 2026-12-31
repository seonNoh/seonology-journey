package com.seonology.journey.feature.trips

import com.seonology.journey.api.model.HereContext
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.TestScope
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertSame
import org.junit.jupiter.api.Test

@OptIn(ExperimentalCoroutinesApi::class)
class HereLoaderTest {
    private data class Call(val tripId: String, val lat: Double, val lng: Double) {
        val reply = CompletableDeferred<HereContext?>()
    }

    /** 요청을 쌓아 두고, 테스트가 원하는 순서로 응답을 돌려준다. */
    private class FakeServer {
        val calls = mutableListOf<Call>()
        suspend fun fetch(tripId: String, lat: Double, lng: Double): HereContext? {
            val call = Call(tripId, lat, lng)
            calls += call
            return call.reply.await()
        }
    }

    /** 응답 내용은 같아도 여행마다 다른 인스턴스로 두고, 어느 응답이 남았는지 동일성으로 본다. */
    private val replies = mutableMapOf<String, HereContext>()
    private fun context(tripId: String) = replies.getOrPut(tripId) { HereContext(nearbyCards = emptyList()) }

    private fun TestScope.loader(server: FakeServer) = HereLoader(backgroundScope, server::fetch)

    @Test
    fun `여행을 바꾸면 이전 브리핑을 바로 지우고 마지막 위치로 새 여행을 다시 조회한다`() = runTest {
        val server = FakeServer()
        val loader = loader(server)
        loader.onTrip("trip-a")
        loader.onLocated(35.68, 139.76)
        runCurrent()
        server.calls.single().reply.complete(context("trip-a"))
        runCurrent()
        assertSame(context("trip-a"), loader.here.value)

        loader.onTrip("trip-b")
        assertNull(loader.here.value, "새 여행 응답 전에는 이전 여행 브리핑을 보이지 않는다")
        runCurrent()
        val requery = server.calls.last()
        assertEquals(Call("trip-b", 35.68, 139.76), requery)

        requery.reply.complete(context("trip-b"))
        runCurrent()
        assertSame(context("trip-b"), loader.here.value)
    }

    @Test
    fun `여행을 바꾼 뒤 늦게 도착한 이전 여행 응답은 버린다`() = runTest {
        val server = FakeServer()
        val loader = loader(server)
        loader.onTrip("trip-a")
        loader.onLocated(35.68, 139.76)
        runCurrent()
        val stale = server.calls.single()

        loader.onTrip("trip-b")
        runCurrent()
        val fresh = server.calls.last()
        fresh.reply.complete(context("trip-b"))
        runCurrent()
        stale.reply.complete(context("trip-a"))
        runCurrent()

        assertSame(context("trip-b"), loader.here.value)
    }

    @Test
    fun `새 여행 응답보다 이전 여행 응답이 먼저 와도 반영하지 않는다`() = runTest {
        val server = FakeServer()
        val loader = loader(server)
        loader.onTrip("trip-a")
        loader.onLocated(35.68, 139.76)
        runCurrent()
        val stale = server.calls.single()

        loader.onTrip("trip-b")
        runCurrent()
        stale.reply.complete(context("trip-a"))
        runCurrent()
        assertNull(loader.here.value)

        server.calls.last().reply.complete(context("trip-b"))
        runCurrent()
        assertSame(context("trip-b"), loader.here.value)
    }

    @Test
    fun `위치를 모르면 여행을 바꿔도 조회하지 않고 위치를 얻으면 그때 조회한다`() = runTest {
        val server = FakeServer()
        val loader = loader(server)
        loader.onTrip("trip-a")
        loader.onTrip("trip-b")
        runCurrent()
        assertEquals(0, server.calls.size)

        loader.onLocated(34.69, 135.50)
        runCurrent()
        assertEquals(Call("trip-b", 34.69, 135.50), server.calls.single())
    }

    @Test
    fun `같은 여행에서 위치가 바뀌면 마지막 위치의 응답만 남긴다`() = runTest {
        val server = FakeServer()
        val loader = loader(server)
        loader.onTrip("trip-a")
        loader.onLocated(35.68, 139.76)
        runCurrent()
        loader.onLocated(35.70, 139.77)
        runCurrent()
        val (first, second) = server.calls
        second.reply.complete(context("trip-a"))
        runCurrent()
        first.reply.complete(null)
        runCurrent()
        assertSame(context("trip-a"), loader.here.value)
    }

    @Test
    fun `로그아웃하면 브리핑과 마지막 위치를 버리고 진행 중 응답도 반영하지 않는다`() = runTest {
        val server = FakeServer()
        val loader = loader(server)
        loader.onTrip("trip-a")
        loader.onLocated(35.68, 139.76)
        runCurrent()
        val pending = server.calls.single()

        loader.clear()
        pending.reply.complete(context("trip-a"))
        runCurrent()
        assertNull(loader.here.value)

        loader.onTrip("trip-b")
        runCurrent()
        assertEquals(1, server.calls.size, "로그아웃 뒤에는 이전 위치로 조회하지 않는다")
    }
}
