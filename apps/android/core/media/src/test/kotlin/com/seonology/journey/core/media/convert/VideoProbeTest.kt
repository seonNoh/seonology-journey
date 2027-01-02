package com.seonology.journey.core.media.convert

import android.media.MediaFormat
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class VideoProbeTest {
    private fun format(change: MediaFormat.() -> Unit = {}) = MediaFormat.createVideoFormat("video/avc", 1920, 1080)
        .apply { setLong(MediaFormat.KEY_DURATION, 10_000_000) }.apply(change)

    @Test
    fun `비트레이트가 없으면 파일의 크기를 길이로 나눈다`() {
        assertEquals(10_000_000L, VideoProbe.traits(format(), hasAudio = true, bytes = 12_500_000).bitrate)
        assertEquals(7_000_000L, VideoProbe.traits(format { setInteger(MediaFormat.KEY_BIT_RATE, 7_000_000) }, true, 12_500_000).bitrate)
        assertEquals(null, VideoProbe.traits(format { setLong(MediaFormat.KEY_DURATION, 0) }, true, 12_500_000).bitrate)
    }

    @Test
    fun `PQ와 HLG만 HDR이다`() {
        fun hdr(transfer: Int) = VideoProbe.traits(format { setInteger(MediaFormat.KEY_COLOR_TRANSFER, transfer) }, true, 1).hdr
        assertTrue(hdr(MediaFormat.COLOR_TRANSFER_ST2084))
        assertTrue(hdr(MediaFormat.COLOR_TRANSFER_HLG))
        assertFalse(hdr(MediaFormat.COLOR_TRANSFER_SDR_VIDEO))
        assertFalse(VideoProbe.traits(format(), true, 1).hdr)
    }

    @Test
    fun `세로로 찍은 동영상은 너비와 높이를 바꾼다`() {
        val video = VideoProbe.traits(format { setInteger(MediaFormat.KEY_ROTATION, 90) }, hasAudio = false, bytes = 1)
        assertEquals(1080 to 1920, video.width to video.height)
        assertFalse(video.hasAudio)
    }
}
