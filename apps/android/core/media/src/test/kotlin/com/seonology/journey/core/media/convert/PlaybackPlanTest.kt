package com.seonology.journey.core.media.convert

import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Test

class PlaybackPlanTest {
    private fun video(mime: String = "video/avc", hdr: Boolean = false, width: Int = 1920, height: Int = 1080, bitrate: Long? = 10_000_000) =
        VideoTraits(mime, hdr, width, height, bitrate)

    @Test
    fun `1080p H264 SDR 10Mbps는 다시 인코딩하지 않는다`() {
        assertEquals(PlaybackPlan.Transmux, PlaybackPlan.of(video()))
        assertEquals(PlaybackPlan.Transmux, PlaybackPlan.of(video(width = 1080, height = 1920)))
        assertEquals(PlaybackPlan.Transmux, PlaybackPlan.of(video(width = 2400, height = 1080)))
        assertEquals(PlaybackPlan.Transmux, PlaybackPlan.of(video(width = 640, height = 480, bitrate = 1_000_000)))
    }

    @Test
    fun `10Mbps를 넘으면 다시 인코딩한다`() {
        assertEquals(PlaybackPlan.Transcode(1080), PlaybackPlan.of(video(bitrate = 10_000_001)))
        assertEquals(PlaybackPlan.Transcode(1080), PlaybackPlan.of(video(bitrate = 10_100_000)))
        assertEquals(PlaybackPlan.Transcode(720), PlaybackPlan.of(video(width = 1280, height = 720, bitrate = 10_100_000)))
    }

    @Test
    fun `HDR과 HEVC와 4K는 다시 인코딩한다`() {
        assertEquals(PlaybackPlan.Transcode(1080), PlaybackPlan.of(video(hdr = true)))
        assertEquals(PlaybackPlan.Transcode(1080), PlaybackPlan.of(video(mime = "video/hevc", bitrate = 5_000_000)))
        assertEquals(PlaybackPlan.Transcode(1080), PlaybackPlan.of(video(mime = "video/dolby-vision", bitrate = 5_000_000)))
        assertEquals(PlaybackPlan.Transcode(1080), PlaybackPlan.of(video(width = 3840, height = 2160, bitrate = 9_000_000)))
        assertEquals(PlaybackPlan.Transcode(1080), PlaybackPlan.of(video(width = 1920, height = 1088, bitrate = 9_000_000)))
    }

    @Test
    fun `크기나 비트레이트를 모르면 다시 인코딩한다`() {
        assertEquals(PlaybackPlan.Transcode(1080), PlaybackPlan.of(video(bitrate = null)))
        assertEquals(PlaybackPlan.Transcode(1080), PlaybackPlan.of(video(width = 0, height = 0)))
    }
}
