package com.seonology.journey.feature.media.uploads

import com.seonology.journey.api.model.UploadRole
import com.seonology.journey.core.database.UploadItem
import com.seonology.journey.feature.media.cleanup.upload
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class UploadRowsTest {
    private val online = DeviceConditions(online = true, unmetered = false, charging = false)

    private fun queued(id: String, role: UploadRole = UploadRole.ORIGINAL, wifi: Boolean = false, charging: Boolean = false, mime: String = "image/jpeg", size: Long = 1_000) =
        upload(id, role = role, state = UploadItem.QUEUED, wifi = wifi, charging = charging, mime = mime, size = size, name = "$id.jpg")

    private fun rows(vararg items: UploadItem, device: DeviceConditions = online, speed: UploadSpeed = UploadSpeed(), now: Long = 0) =
        UploadRows.build(items.toList(), device, speed, now)

    @Test
    fun `전송 중과 실패를 먼저 보여 주고 보낸 파일은 뺀다`() {
        val speed = UploadSpeed()
        val sending = queued("sending")
        speed.observe(listOf(sending), 0)
        speed.observe(listOf(sending.copy(sentBytes = 100)), 1_000)
        val rows = rows(
            queued("paused").copy(paused = true), queued("waiting"), queued("failed").copy(state = UploadItem.FAILED), sending.copy(sentBytes = 100),
            upload("done"), speed = speed, now = 2_000,
        )
        assertEquals(listOf("sending", "failed", "waiting", "paused"), rows.map { it.item.id })
        assertEquals(UploadStatus.entries, rows.map { it.status })
        assertEquals("sending.jpg", rows.first().name)
        assertEquals(0.1f, rows.first().progress)
    }

    @Test
    fun `기다리는 이유는 휴대폰의 상태와 파일의 조건으로 정한다`() {
        fun wait(item: UploadItem, device: DeviceConditions = online, now: Long = 0) = UploadRows.wait(item, device, now)
        val playback = queued("p", UploadRole.PLAYBACK, wifi = true)
        val video = queued("v", wifi = true, charging = true)
        assertEquals(UploadWait.NETWORK, wait(playback, online.copy(online = false)))
        assertEquals(UploadWait.WIFI, wait(playback))
        assertEquals(UploadWait.TURN, wait(playback.copy(allowMetered = true)))
        assertEquals(UploadWait.TURN, wait(playback, online.copy(unmetered = true)))
        assertEquals(UploadWait.WIFI_AND_CHARGING, wait(video))
        assertEquals(UploadWait.CHARGING, wait(video, online.copy(unmetered = true)))
        assertEquals(UploadWait.RETRY, wait(queued("r").copy(nextAttemptAt = 10)))
        assertEquals(UploadWait.TURN, wait(queued("r").copy(nextAttemptAt = 10), now = 10))
    }

    @Test
    fun `이번만 허용은 와이파이를 기다리는 파일에만 쓰고 동영상 원본에는 쓰지 않는다`() {
        val playback = queued("playback", UploadRole.PLAYBACK, wifi = true, mime = "video/mp4")
        val rows = rows(
            playback, queued("photo"), queued("wifi-photo", wifi = true), queued("video", wifi = true, charging = true, mime = "video/mp4"),
            playback.copy(id = "allowed", allowMetered = true), playback.copy(id = "failed", state = UploadItem.FAILED),
        )
        assertEquals(setOf("playback", "wifi-photo"), rows.filter { it.canAllowMetered }.map { it.item.id }.toSet())
        assertEquals(2, UploadsState(rows, online).metered.size)
        assertTrue(UploadsState(rows, online.copy(unmetered = true)).metered.isEmpty())
    }

    @Test
    fun `다시 보내도 결과가 같은 실패는 재시도하지 않는다`() {
        fun failed(error: String?) = rows(queued("f").copy(state = UploadItem.FAILED, lastError = error)).single().canRetry
        listOf("file_missing", "file_changed", "unsupported_type").forEach { assertFalse(it, failed(it)) }
        listOf("file_denied", "http_400", "storage_404", null).forEach { assertTrue("$it", failed(it)) }
        assertFalse(rows(queued("w")).single().canRetry)
    }

    @Test
    fun `파일의 종류를 구분한다`() {
        assertEquals(
            listOf(UploadKind.PHOTO, UploadKind.VIDEO, UploadKind.POSTER, UploadKind.PLAYBACK, UploadKind.PREVIEW, UploadKind.MOTION),
            listOf(
                queued("1"), queued("2", mime = "video/mp4"), queued("3", UploadRole.POSTER), queued("4", UploadRole.PLAYBACK),
                queued("5", UploadRole.PREVIEW), queued("6", UploadRole.MOTION),
            ).map { rows(it).single().kind },
        )
        val broken = rows(queued("x").copy(request = "깨진 값")).single()
        assertEquals(UploadKind.PHOTO to null, broken.kind to broken.name)
    }

    @Test
    fun `보낸 양이 늘어난 속도로 남은 시간을 구하고 멈추면 전송 중이 아니다`() {
        val speed = UploadSpeed()
        val item = queued("a", size = 1_000)
        speed.observe(listOf(item.copy(sentBytes = 100)), 0)
        assertFalse("화면을 열 때 이미 보낸 양은 전송 중의 증거가 아니다", speed.moving("a", 0))
        speed.observe(listOf(item.copy(sentBytes = 300)), 2_000)
        assertTrue(speed.moving("a", 2_000))
        assertEquals(7_000L, speed.remaining(item.copy(sentBytes = 300), 2_000))
        assertFalse(speed.moving("a", 20_000))
        assertNull(speed.remaining(item.copy(sentBytes = 300), 20_000))

        speed.observe(listOf(item), 21_000) // 처음부터 다시 보낸다
        assertFalse(speed.moving("a", 21_000))
        speed.observe(emptyList(), 22_000)
        assertFalse(speed.moving("a", 22_000))
    }
}
