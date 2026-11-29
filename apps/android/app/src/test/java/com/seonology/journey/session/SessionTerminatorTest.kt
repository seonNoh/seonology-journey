package com.seonology.journey.session

import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.async
import kotlinx.coroutines.test.runTest
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

class SessionTerminatorTest {
    /** 각 단계 호출을 순서대로 남기고, 업로드 대기열은 따로 들고 있어 지워지지 않는지 본다. */
    private class RecordingSteps(
        private val failOn: String? = null,
        private val pushGate: CompletableDeferred<Unit>? = null,
    ) : SessionSteps {
        val calls = mutableListOf<String>()
        var tokenPresentAtPushDelete: Boolean? = null
        var token: String? = "access"
        var shareOn = true
        var socketHolders = mutableSetOf("foreground", "share-service")
        val mirror = mutableListOf("trip", "cards", "vouchers")
        val uploadQueue = mutableListOf("queued-photo.jpg")
        var geofences = 3

        private fun record(name: String) {
            calls += name
            if (name == failOn) throw IllegalStateException("$name 실패")
        }

        override fun stopLocationShare() {
            shareOn = false
            record("share")
        }

        override fun releaseRealtime() {
            socketHolders.clear()
            record("realtime")
        }

        override suspend fun clearLocationGuide() {
            geofences = 0
            record("geofence")
        }

        override suspend fun unregisterPush() {
            tokenPresentAtPushDelete = token != null
            pushGate?.await()
            record("push")
        }

        override fun clearAuth() {
            token = null
            record("auth")
        }

        override suspend fun clearMirror() {
            mirror.clear()
            record("mirror")
        }
    }

    @Test
    fun `모든 정리 단계를 거치고 업로드 대기열은 남긴다`() = runTest {
        val steps = RecordingSteps()
        assertTrue(SessionTerminator(steps).terminate(SignOutReason.USER))

        assertEquals(listOf("share", "realtime", "geofence", "push", "auth", "mirror"), steps.calls)
        assertFalse(steps.shareOn)
        assertTrue(steps.socketHolders.isEmpty())
        assertEquals(0, steps.geofences)
        assertEquals(null, steps.token)
        assertTrue(steps.mirror.isEmpty())
        assertEquals(listOf("queued-photo.jpg"), steps.uploadQueue)
    }

    @Test
    fun `서버 기기 등록 삭제는 토큰을 지우기 전에 한다`() = runTest {
        val steps = RecordingSteps()
        SessionTerminator(steps).terminate(SignOutReason.USER)
        assertEquals(true, steps.tokenPresentAtPushDelete)
        assertTrue(steps.calls.indexOf("push") < steps.calls.indexOf("auth"))
    }

    @Test
    fun `401 강제 로그아웃도 같은 단계를 거친다`() = runTest {
        for (reason in SignOutReason.entries) {
            val steps = RecordingSteps()
            val terminator = SessionTerminator(steps)
            terminator.terminate(reason)
            assertEquals(listOf("share", "realtime", "geofence", "push", "auth", "mirror"), steps.calls, reason.name)
            assertEquals(reason, terminator.lastReason)
        }
    }

    @Test
    fun `한 단계가 실패해도 나머지 정리는 계속한다`() = runTest {
        val steps = RecordingSteps(failOn = "push")
        SessionTerminator(steps).terminate(SignOutReason.UNAUTHORIZED)
        assertEquals(listOf("share", "realtime", "geofence", "push", "auth", "mirror"), steps.calls)
        assertEquals(null, steps.token)
        assertTrue(steps.mirror.isEmpty())
    }

    @Test
    fun `동시에 겹친 401 은 한 번만 정리한다`() = runTest {
        val gate = CompletableDeferred<Unit>()
        val steps = RecordingSteps(pushGate = gate)
        val terminator = SessionTerminator(steps)
        val first = async { terminator.terminate(SignOutReason.UNAUTHORIZED) }
        testScheduler.runCurrent()
        // 첫 정리가 기기 등록 삭제에서 기다리는 동안 들어온 두 번째 401 은 건너뛴다.
        assertFalse(terminator.terminate(SignOutReason.UNAUTHORIZED))
        gate.complete(Unit)
        assertTrue(first.await())
        assertEquals(1, steps.calls.count { it == "mirror" })
    }
}
