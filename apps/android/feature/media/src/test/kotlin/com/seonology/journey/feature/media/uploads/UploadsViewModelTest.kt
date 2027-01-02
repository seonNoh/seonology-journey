package com.seonology.journey.feature.media.uploads

import androidx.lifecycle.viewModelScope
import com.seonology.journey.api.model.UploadRole
import com.seonology.journey.core.database.UploadItem
import com.seonology.journey.feature.media.cleanup.FakeControl
import com.seonology.journey.feature.media.cleanup.memoryDatabase
import com.seonology.journey.feature.media.cleanup.upload
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.Job
import kotlinx.coroutines.cancelAndJoin
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.test.resetMain
import kotlinx.coroutines.test.setMain
import kotlinx.coroutines.withTimeout
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Before
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

@OptIn(ExperimentalCoroutinesApi::class)
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class UploadsViewModelTest {
    private val db = memoryDatabase()
    private val control = FakeControl()
    private val device = object : UploadDevice {
        override val conditions = MutableStateFlow(DeviceConditions(unmetered = false))
    }
    private lateinit var model: UploadsViewModel

    @Before
    fun open() {
        Dispatchers.setMain(Dispatchers.Default.limitedParallelism(1))
        model = UploadsViewModel(db.uploads(), device, control)
    }

    @After
    fun close() {
        runBlocking { model.viewModelScope.coroutineContext[Job]!!.cancelAndJoin() }
        Dispatchers.resetMain()
        db.close()
    }

    @Test
    fun `고른 파일의 번호로 멈추고 허용하고 다시 보내고 사진 단위로 취소한다`() = runBlocking {
        db.uploads().save(upload("play", mediaId = "m", role = UploadRole.PLAYBACK, state = UploadItem.QUEUED, wifi = true))
        db.uploads().save(upload("bad", state = UploadItem.FAILED))
        val state = withTimeout(10_000) { model.state.first { it.rows.size == 2 } }
        model.pause(state.running, true)
        model.allowMetered(state.metered, true)
        model.retry(state.retryable)
        model.retry(emptyList())
        model.cancel(state.rows.single { it.item.id == "play" })
        withTimeout(10_000) { while (control.calls.size < 4) delay(10) }
        assertEquals(listOf("paused=true [play]", "metered=true [play]", "retry [bad]", "cancel m"), control.calls)

        device.conditions.value = DeviceConditions(unmetered = true)
        withTimeout(10_000) { model.state.first { it.metered.isEmpty() && it.rows.size == 2 } }
        Unit
    }

    @Test
    fun `모바일 데이터에서 지금 올리면 물어본 파일을 먼저 허용하고 동영상 원본은 뺀다`() = runBlocking {
        db.uploads().save(upload("photo", state = UploadItem.QUEUED))
        db.uploads().save(upload("play", mediaId = "m", role = UploadRole.PLAYBACK, state = UploadItem.QUEUED, wifi = true))
        db.uploads().save(upload("video", mediaId = "m", state = UploadItem.QUEUED, wifi = true, charging = true))
        db.uploads().save(upload("paused", state = UploadItem.QUEUED, wifi = true).copy(paused = true))
        fun UploadsState.ids() = sendable.map { it.item.id }.toSet() to asking.map { it.item.id }
        val state = withTimeout(10_000) { model.state.first { it.rows.size == 4 } }
        assertEquals(setOf("photo", "play") to listOf("play"), state.ids())
        model.sendNow(state.asking)
        withTimeout(10_000) { while (control.calls.size < 2) delay(10) }

        device.conditions.value = DeviceConditions(unmetered = true)
        val wifi = withTimeout(10_000) { model.state.first { it.device.unmetered } }
        assertEquals(setOf("photo", "play", "video") to emptyList<String>(), wifi.ids())
        model.sendNow(emptyList())
        withTimeout(10_000) { while (control.calls.size < 3) delay(10) }
        assertEquals(listOf("metered=true [play]", "now=true", "now=false"), control.calls)

        device.conditions.value = DeviceConditions(online = false, unmetered = false)
        assertEquals(emptySet<String>(), withTimeout(10_000) { model.state.first { !it.device.online } }.ids().first)
    }
}
