package com.seonology.journey.feature.ledger.receipt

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
import com.seonology.journey.core.database.ReceiptUploadRow
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withTimeout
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
class ReceiptUploadWorkerTest {
    private val f = ReceiptFixtures()
    private val starter = WorkManagerReceiptStarter(f.context)
    private val work get() = WorkManager.getInstance(f.context)

    @Before
    fun start() {
        val factory = object : WorkerFactory() {
            override fun createWorker(appContext: Context, workerClassName: String, workerParameters: WorkerParameters): ListenableWorker? =
                if (workerClassName == ReceiptUploadWorker::class.java.name) ReceiptUploadWorker(appContext, workerParameters, f.runner, f.settler, starter) else null
        }
        WorkManagerTestInitHelper.initializeTestWorkManager(
            f.context, Configuration.Builder().setExecutor(SynchronousExecutor()).setWorkerFactory(factory).build(),
        )
        f.restart(starter)
    }

    @After
    fun close() = f.close()

    private suspend fun infos(name: String) = work.getWorkInfosForUniqueWorkFlow(name).first()
    private fun connect(info: WorkInfo) = WorkManagerTestInitHelper.getTestDriver(f.context)!!.setAllConstraintsMet(info.id)
    private suspend fun finished(name: String) = withTimeout(10_000) {
        work.getWorkInfosForUniqueWorkFlow(name).first { all -> all.isNotEmpty() && all.all { it.state.isFinished } }
    }

    @Test
    fun `저장이 끝나면 작업이 예약되어 있고, 화면과 객체가 없어져도 연결되면 보낸다`() = runBlocking {
        val receipt = f.send(pages = 2)
        val waiting = infos(ReceiptUploadWorker.WORK).single()
        assertEquals(WorkInfo.State.ENQUEUED, waiting.state)
        assertEquals(NetworkType.CONNECTED, waiting.constraints.requiredNetworkType)

        f.restart(starter) // 앱을 새로 시작한 것과 같다. DB와 예약된 작업만 남는다
        connect(waiting)
        assertEquals(WorkInfo.State.SUCCEEDED, finished(ReceiptUploadWorker.WORK).single().state)
        assertEquals(ReceiptUploadRow.SUBMITTED, f.state(receipt.id))
    }

    @Test
    fun `보내지 못하면 나중에 다시 시작하도록 예약한다`() = runBlocking {
        f.send()
        f.airplane = true
        connect(infos(ReceiptUploadWorker.WORK).single())
        finished(ReceiptUploadWorker.WORK)
        assertEquals(WorkInfo.State.ENQUEUED, infos(ReceiptUploadWorker.WAKE_WORK).single().state)
        assertEquals(30_000L, infos(ReceiptUploadWorker.WAKE_WORK).single().initialDelayMillis)
    }

    @Test
    fun `저장하지 않은 영수증도 10분 뒤의 작업이 예약되어 있다`() = runBlocking {
        f.queue.hold(f.captured(), CaptureOptions())
        assertTrue(infos(ReceiptUploadWorker.WORK).isEmpty())
        assertEquals(ReceiptQueue.HOLD_MS, infos(ReceiptUploadWorker.WAKE_WORK).single().initialDelayMillis)
    }

    @Test
    fun `로그아웃하면 예약된 작업을 모두 취소한다`() = runBlocking {
        f.queue.hold(f.captured(), CaptureOptions())
        f.send()
        f.queue.clearAll()
        for (name in listOf(ReceiptUploadWorker.WORK, ReceiptUploadWorker.WAKE_WORK)) {
            assertEquals(setOf(WorkInfo.State.CANCELLED), finished(name).map { it.state }.toSet())
        }
    }
}
