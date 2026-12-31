package com.seonology.journey.core.auth

import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.async
import kotlinx.coroutines.test.runTest
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class SessionTerminatorTest {
    private class RecordingSteps(private val failOn: String? = null, private val pushGate: CompletableDeferred<Unit>? = null) : SessionSteps {
        val calls = mutableListOf<String>()
        fun record(name: String) {
            calls += name
            check(name != failOn) { "$name 실패" }
        }

        override suspend fun stopLocationShare() = record("location")
        override suspend fun releaseRealtime() = record("realtime")
        override suspend fun clearLocationGuide() = record("guide")
        override suspend fun unregisterPush() {
            pushGate?.await()
            record("push")
        }
        override suspend fun clearData() = record("data")
    }

    private fun terminator(steps: RecordingSteps) = SessionTerminator(steps) { steps.record("auth") }
    private val order = listOf("location", "realtime", "guide", "push", "auth", "data")

    @Test
    fun `푸시 기기를 지운 뒤에 토큰을 지우고 자료는 마지막에 지운다`() = runTest {
        val steps = RecordingSteps()
        assertTrue(terminator(steps).signOut())
        assertEquals(order, steps.calls)
    }

    @Test
    fun `한 단계가 실패해도 나머지 정리는 계속한다`() = runTest {
        for (name in order) {
            val steps = RecordingSteps(failOn = name)
            assertTrue(terminator(steps).signOut())
            assertEquals(order, steps.calls)
        }
    }

    @Test
    fun `두 번 눌러도 한 번만 정리한다`() = runTest {
        val gate = CompletableDeferred<Unit>()
        val steps = RecordingSteps(pushGate = gate)
        val terminator = terminator(steps)
        val first = async { terminator.signOut() }
        testScheduler.runCurrent()
        assertFalse(terminator.signOut())
        gate.complete(Unit)
        assertTrue(first.await())
        assertEquals(1, steps.calls.count { it == "data" })
    }
}
