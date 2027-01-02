package com.seonology.journey.core.media.auto

import android.content.Context
import androidx.work.WorkInfo
import androidx.work.WorkManager
import androidx.work.testing.WorkManagerTestInitHelper
import com.seonology.journey.core.media.OriginalPolicy
import com.seonology.journey.core.media.UploadFixture
import com.seonology.journey.core.media.UploadPreferences
import com.seonology.journey.core.media.history.PhotoAccess
import kotlinx.coroutines.runBlocking
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class DeviceUploadSettingsTest {
    private val f = UploadFixture()
    private var started = 0
    private val settings get() = DeviceUploadSettings(f.context, f.scanner, f.photos, f.dao) { started++ }

    @Before
    fun start() {
        FakeMediaStore.install()
        WorkManagerTestInitHelper.initializeTestWorkManager(f.context)
    }

    @After
    fun stop() = f.close()

    private fun waiting(name: String) =
        WorkManager.getInstance(f.context).getWorkInfosForUniqueWork(name).get().count { it.state == WorkInfo.State.ENQUEUED }

    private fun stored(name: String) = f.context.getSharedPreferences(name, Context.MODE_PRIVATE).all

    @Test
    fun `기본은 꺼짐이고 모든 사진을 허용하지 않으면 켜지지 않는다`() = runBlocking {
        assertEquals(UploadPreferences(auto = false, photosWifiOnly = false, originals = OriginalPolicy.ALL), settings.state.value)
        (PhotoAccess.entries - PhotoAccess.ALL).forEach {
            f.access = it
            assertFalse(settings.setAuto(true))
        }
        assertFalse(settings.state.value.auto)
        assertEquals(0, waiting("media-scan"))
        assertTrue(stored("media_scan").isEmpty())
    }

    @Test
    fun `켜면 감시와 하루 한 번의 확인을 등록하고 끄면 취소한다`() = runBlocking {
        assertTrue(settings.setAuto(true))
        assertTrue(settings.state.value.auto) // 새로 만든 객체도 저장한 값을 읽는다
        assertEquals(listOf(1, 1), listOf(waiting("media-scan"), waiting("media-scan-daily")))
        assertEquals(100L, stored("media_scan")["generation"])
        assertTrue(settings.setAuto(false))
        assertFalse(settings.state.value.auto)
        assertEquals(listOf(0, 0), listOf(waiting("media-scan"), waiting("media-scan-daily")))
    }

    @Test
    fun `와이파이 설정은 기다리는 사진에도 적용하고 동영상은 바꾸지 않는다`() = runBlocking {
        val photo = f.add("a", 1)
        val video = f.add("v", 2, mime = "video/mp4")
        settings.setPhotosWifiOnly(true)
        assertTrue(f.dao.find(photo.id)!!.needsWifi)
        settings.setPhotosWifiOnly(false)
        assertFalse(f.dao.find(photo.id)!!.needsWifi)
        assertTrue(f.dao.find(video.id)!!.needsWifi)
        assertEquals(2, started)
    }

    @Test
    fun `로그아웃하면 기본값으로 되돌린다`() = runBlocking {
        val current = settings
        current.setAuto(true)
        current.setPhotosWifiOnly(true)
        current.setOriginals(OriginalPolicy.PLAYBACK)
        current.clear()
        assertEquals(UploadPreferences(), current.state.value)
        assertEquals(UploadPreferences(), settings.state.value)
        assertEquals(0, waiting("media-scan"))
        assertTrue(stored("media_scan").isEmpty() && stored("journey_upload").isEmpty())
    }
}
