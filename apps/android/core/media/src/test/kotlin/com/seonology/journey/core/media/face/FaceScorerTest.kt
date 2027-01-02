package com.seonology.journey.core.media.face

import android.net.Uri
import kotlinx.coroutines.runBlocking
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class FaceScorerTest {
    private fun face(left: Float? = 1f, right: Float? = 1f, yaw: Float = 0f, pitch: Float = 0f, area: Float = 100f) = FaceTraits(left, right, yaw, pitch, area)
    private fun score(vararg faces: FaceTraits) = FaceScore.of(faces.toList())!!

    private class Finder(val ready: Boolean, val faces: () -> List<FaceTraits>) : FaceFinder {
        override suspend fun isReady() = ready
        override suspend fun find(photo: Uri) = faces()
    }

    @Test
    fun `눈을 뜨고 정면을 보면 1이다`() {
        assertEquals(1.0, score(face()), 0.001)
        assertEquals(0.1, score(face(left = 0.1f)), 0.001)
        assertEquals(0.5, score(face(yaw = -22.5f)), 0.001)
        assertEquals(0.0, score(face(yaw = 80f)), 0.001)
        assertEquals(0.5, score(face(left = null, right = null)), 0.001)
    }

    @Test
    fun `크게 찍힌 얼굴의 비중이 크다`() {
        val closed = face(left = 0f, right = 0f)
        assertEquals(0.5, score(face(), closed), 0.001)
        assertTrue(score(face(area = 900f), closed) > score(face(), closed.copy(area = 900f)))
    }

    @Test
    fun `얼굴이나 모델이 없거나 읽지 못하면 null이다`() = runBlocking {
        assertNull(FaceScorer(Finder(true) { emptyList() }).score(Uri.EMPTY))
        assertNull(FaceScorer(Finder(false) { error("부르지 않는다") }).score(Uri.EMPTY))
        assertNull(FaceScorer(Finder(true) { throw IllegalStateException() }).score(Uri.EMPTY))
        assertEquals(1.0, FaceScorer(Finder(true) { listOf(face()) }).score(Uri.EMPTY)!!, 0.001)
    }
}
