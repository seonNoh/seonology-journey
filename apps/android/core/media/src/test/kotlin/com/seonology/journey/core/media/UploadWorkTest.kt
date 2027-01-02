package com.seonology.journey.core.media

import android.app.job.JobScheduler
import android.content.Context
import android.net.NetworkCapabilities
import android.os.Build
import androidx.work.Configuration
import androidx.work.ListenableWorker
import androidx.work.NetworkType
import androidx.work.WorkInfo
import androidx.work.WorkManager
import androidx.work.WorkerFactory
import androidx.work.WorkerParameters
import androidx.work.testing.SynchronousExecutor
import androidx.work.testing.WorkManagerTestInitHelper
import com.seonology.journey.api.model.UploadRole
import com.seonology.journey.core.database.UploadLane
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.cancelAndJoin
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.launch
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withTimeout
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.util.ReflectionHelpers
import java.net.UnknownHostException

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class UploadWorkTest {
    private val f = UploadFixture()
    private val starter = UploadWorkStarter(f.context, f.dao)
    private val work get() = WorkManager.getInstance(f.context)
    private val driver get() = WorkManagerTestInitHelper.getTestDriver(f.context)!!

    private val jobs get() = f.context.getSystemService(JobScheduler::class.java)

    private val photos = UploadLane(false, false)
    private val derived = UploadLane(true, false)
    private val originals = UploadLane(true, true)

    @Before
    fun start() {
        val factory = object : WorkerFactory() {
            override fun createWorker(appContext: Context, workerClassName: String, workerParameters: WorkerParameters): ListenableWorker =
                MediaUploadWorker(appContext, workerParameters, f.runner, starter, f.dao)
        }
        WorkManagerTestInitHelper.initializeTestWorkManager(
            f.context, Configuration.Builder().setExecutor(SynchronousExecutor()).setWorkerFactory(factory).build(),
        )
    }

    @After
    fun stop() {
        work.cancelAllWork().result.get()
        f.close()
    }

    /** `get()`으로 기다리면 같은 스레드에서 등록하던 WorkManager와 서로 기다리게 된다. */
    private suspend fun infos(name: String) = work.getWorkInfosForUniqueWorkFlow(name).first()
    private suspend fun waiting(lane: UploadLane) = infos(MediaUploadWorker.name(lane)).filter { it.state == WorkInfo.State.ENQUEUED }

    private suspend fun meet(lane: UploadLane) = driver.setAllConstraintsMet(waiting(lane).single().id)
    private suspend fun until(what: suspend () -> Boolean) = withTimeout(20_000) { while (!what()) delay(20) }

    private suspend fun fill() {
        f.add("photo", 1)
        val video = f.add("video", 2, mime = "video/mp4")
        f.queue.addDerived(video, listOf(DerivedFile(UploadRole.PLAYBACK, f.file("playback", "mp4"), "video/mp4")))
    }

    @Test
    fun `남은 파일의 조건마다 작업을 하나씩 등록한다`() = runBlocking {
        fill()
        repeat(3) { starter.start() }
        val constraints = listOf(photos, derived, originals).map { waiting(it).single().constraints }
        assertEquals(listOf(NetworkType.CONNECTED, NetworkType.UNMETERED, NetworkType.UNMETERED), constraints.map { it.requiredNetworkType })
        assertEquals(listOf(false, false, true), constraints.map { it.requiresCharging() })
        assertTrue(constraints.all { it.requiresBatteryNotLow() })
    }

    @Test
    fun `와이파이에 다시 연결되면 기다리던 파일만 이어서 보낸다`() = runBlocking {
        fill()
        starter.start()
        meet(photos)
        until { "photo" in f.sent }
        assertEquals(listOf("photo"), f.sent.toList())
        meet(derived)
        until { "playback" in f.sent }
        assertEquals(listOf("photo", "playback"), f.sent.toList())
        meet(originals)
        until { "video" in f.sent }
    }

    @Test
    fun `연결이 끊기면 다시 보낼 작업을 등록하고 그때 이어서 보낸다`() = runBlocking {
        f.add("photo", 1)
        f.send = { throw UnknownHostException("offline") }
        starter.start()
        meet(photos)
        until { infos("upload-retry").any { it.state == WorkInfo.State.ENQUEUED } }
        assertEquals(NetworkType.CONNECTED, infos("upload-retry").single().constraints.requiredNetworkType)
        f.send = { }
        f.dao.wake()
        val retry = infos("upload-retry").single().id
        driver.setInitialDelayMet(retry)
        driver.setAllConstraintsMet(retry)
        until { waiting(photos).isNotEmpty() }
        meet(photos)
        until { f.sent.isNotEmpty() }
        assertEquals(listOf("photo"), f.sent.toList())
    }

    @Test
    fun `이번만 허용하면 연결만 기다리는 작업을 등록한다`() = runBlocking {
        val video = f.add("video", 1, mime = "video/mp4")
        f.queue.addDerived(video, listOf(DerivedFile(UploadRole.PLAYBACK, f.file("playback", "mp4"), "video/mp4")))
        starter.start()
        assertTrue(waiting(photos).isEmpty())
        val watching = launch(Dispatchers.Default) { queueWithWork().watch() }
        f.dao.setAllowMetered(listOf(f.active().first { it.role == "playback" }.id), true) // 화면이 대기열을 직접 바꾼 경우
        until { waiting(photos).isNotEmpty() }
        watching.cancelAndJoin()
        meet(photos)
        until { "playback" in f.sent }
    }

    @Test
    fun `로그아웃하면 예약한 전송을 모두 취소한다`() = runBlocking {
        fill()
        starter.start()
        f.queue.clear { f.db.wipe() }
        assertTrue(listOf(photos, derived, originals).all { waiting(it).isEmpty() })
        assertTrue(f.active().isEmpty())
    }

    /** 모바일 데이터로 보내는지, 요금이 들지 않는 연결만 쓰는지, 보낼 용량 */
    private fun now() = jobs.getPendingJob(UploadNow.JOB_ID)?.run {
        Triple(extras.getBoolean(UploadNow.METERED), requiredNetwork!!.hasCapability(NetworkCapabilities.NET_CAPABILITY_NOT_METERED), estimatedNetworkUploadBytes)
    }

    @Test
    fun `와이파이에서 지금 올리면 연결이 끊겨도 모바일 데이터를 쓰지 않는다`() = runBlocking {
        fill()
        f.queue.sendNow(metered = false)
        assertEquals(Triple(false, true, 18L), now()) // photo, video, playback
    }

    @Test
    fun `모바일 데이터로 지금 올리면 보낼 파일이 있을 때만 시작한다`() = runBlocking {
        val video = f.add("video", 2, mime = "video/mp4")
        f.queue.addDerived(video, listOf(DerivedFile(UploadRole.PLAYBACK, f.file("playback", "mp4"), "video/mp4")))
        f.queue.sendNow(metered = true)
        assertNull("와이파이를 기다리는 파일뿐이다", now())
        f.queue.allowMetered(f.active().map { it.id })
        f.queue.sendNow(metered = true)
        assertEquals(Triple(true, false, 8L), now()) // playback. 동영상 원본은 세지 않는다
    }

    @Test
    fun `안드로이드 13까지는 지금 올리기를 WorkManager로 실행하고 연결 조건을 바꾼다`() = runBlocking {
        fill()
        ReflectionHelpers.setStaticField(Build.VERSION::class.java, "SDK_INT", 33)
        try {
            f.queue.sendNow(metered = false)
            assertEquals(NetworkType.UNMETERED, infos("upload-now").single().constraints.requiredNetworkType)
            f.queue.sendNow(metered = true)
            assertEquals(NetworkType.CONNECTED, infos("upload-now").single().constraints.requiredNetworkType)
            driver.setAllConstraintsMet(infos("upload-now").single().id)
            until { "photo" in f.sent }
            until { infos("upload-now").all { it.state == WorkInfo.State.SUCCEEDED } }
            assertEquals(listOf("photo"), f.sent.toList())
        } finally {
            ReflectionHelpers.setStaticField(Build.VERSION::class.java, "SDK_INT", 36)
        }
    }

    private fun queueWithWork() = UploadQueue(
        f.context, f.dao, f.db.scanItems(), f.db.sync(), f.db.media(), f.runner, starter, f.registrar, f.settings,
        com.seonology.journey.core.media.auto.CaptureStore(f.context), { }, java.util.Optional.empty(),
    )
}
