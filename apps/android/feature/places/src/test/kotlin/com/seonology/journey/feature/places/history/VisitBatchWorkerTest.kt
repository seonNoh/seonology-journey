package com.seonology.journey.feature.places.history

import android.content.Context
import androidx.work.Configuration
import androidx.work.ListenableWorker
import androidx.work.NetworkType
import androidx.work.WorkInfo
import androidx.work.WorkManager
import androidx.work.WorkerFactory
import androidx.work.WorkerParameters
import androidx.work.testing.SynchronousExecutor
import androidx.work.testing.WorkManagerTestInitHelper
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withTimeout
import mockwebserver3.MockResponse
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/** 실제 WorkManager에 예약한다. 연결 조건은 시험이 채운다. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class VisitBatchWorkerTest {
    private val f = HistoryFixtures()
    private val starter = WorkManagerVisitBatchStarter(f.context)

    @Before
    fun start() {
        val factory = object : WorkerFactory() {
            override fun createWorker(appContext: Context, workerClassName: String, workerParameters: WorkerParameters): ListenableWorker? =
                if (workerClassName == VisitBatchWorker::class.java.name) VisitBatchWorker(appContext, workerParameters, f.runner) else null
        }
        WorkManagerTestInitHelper.initializeTestWorkManager(f.context, Configuration.Builder().setExecutor(SynchronousExecutor()).setWorkerFactory(factory).build())
    }

    @After
    fun close() = f.close()

    private suspend fun info(ready: (WorkInfo) -> Boolean = { true }) = withTimeout(10_000) {
        WorkManager.getInstance(f.context).getWorkInfosForUniqueWorkFlow(VisitBatchWorker.WORK).first { all -> all.isNotEmpty() && ready(all.last()) }.last()
    }

    private fun connect(info: WorkInfo) = WorkManagerTestInitHelper.getTestDriver(f.context)!!.setAllConstraintsMet(info.id)
    private suspend fun queue() {
        f.photos.photos = days(1)
        f.importer.confirm(f.importer.find { _, _ -> }.visits)
        starter.start()
    }

    @Test
    fun `인터넷에 연결되면 보낸다`() = runBlocking {
        queue()
        val waiting = info()
        assertEquals(WorkInfo.State.ENQUEUED to NetworkType.CONNECTED, waiting.state to waiting.constraints.requiredNetworkType)
        assertTrue(f.requests.isEmpty())
        connect(waiting)
        info { it.state == WorkInfo.State.SUCCEEDED }
        assertEquals(1, f.requests.size)
    }

    @Test
    fun `보내지 못하면 다시 예약하고 앱을 열 때 기존 예약을 유지한다`() = runBlocking {
        f.answers += MockResponse(code = 503)
        queue()
        connect(info())
        val retry = info { it.runAttemptCount == 1 && it.state == WorkInfo.State.ENQUEUED }
        starter.resume()
        assertEquals(retry.id, info().id)
    }

    @Test
    fun `로그아웃하면 예약을 취소한다`() = runBlocking {
        queue()
        starter.cancel()
        assertEquals(WorkInfo.State.CANCELLED, info { it.state.isFinished }.state)
    }
}
