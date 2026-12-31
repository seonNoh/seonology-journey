package com.seonology.journey.core.location

import android.content.Context
import android.content.Intent
import androidx.work.Configuration
import androidx.work.ListenableWorker
import androidx.work.WorkInfo
import androidx.work.WorkManager
import androidx.work.WorkerFactory
import androidx.work.WorkerParameters
import androidx.work.testing.SynchronousExecutor
import androidx.work.testing.WorkManagerTestInitHelper
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withTimeout
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import java.time.Instant

@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36])
class LocationGuideTest {
    private val f = Fixtures()

    @After
    fun close() = f.db.close()

    private fun ids() = f.geofences.active.map { it.cardId }.toSet()

    private fun workManager(guide: LocationGuide): WorkManager {
        val factory = object : WorkerFactory() {
            override fun createWorker(appContext: Context, workerClassName: String, workerParameters: WorkerParameters): ListenableWorker? =
                if (workerClassName == GeofenceRefreshWorker::class.java.name) GeofenceRefreshWorker(appContext, workerParameters, guide) else null
        }
        WorkManagerTestInitHelper.initializeTestWorkManager(
            f.context, Configuration.Builder().setExecutor(SynchronousExecutor()).setWorkerFactory(factory).build(),
        )
        return WorkManager.getInstance(f.context)
    }

    private suspend fun WorkManager.finished(): WorkInfo = withTimeout(10_000) {
        getWorkInfosForUniqueWorkFlow(GeofenceRefreshWorker.WORK).first { infos -> infos.singleOrNull()?.state?.isFinished == true }.single()
    }

    @Test
    fun `재부팅한 뒤 저장된 여행, 날짜, 일정으로 지오펜스를 다시 등록한다`() = runBlocking {
        f.trip()
        f.card("숙소", "lodging", day = "day-1")
        f.card("시장")
        f.card("내일 식당", "dining", day = "day-2")
        assertEquals(GuideState.Registered, f.guide().sync())
        val before = f.geofences.active
        assertEquals(setOf("숙소", "시장"), ids())

        f.geofences.reboot()
        // 앱을 새로 시작한 것과 같다. 저장된 상태만 남고 객체는 모두 새로 만든다.
        val work = workManager(f.guide())
        GeofenceBootReceiver().onReceive(f.context, Intent(Intent.ACTION_BOOT_COMPLETED))
        assertEquals(WorkInfo.State.SUCCEEDED, work.finished().state)
        assertEquals(before, f.geofences.active)
        assertTrue(f.checks.running)
        assertEquals(0, f.located)
    }

    @Test
    fun `앱을 업데이트한 뒤에도 다시 등록하고 다른 방송은 무시한다`() = runBlocking {
        f.trip()
        f.card("시장")
        val work = workManager(f.guide())
        GeofenceBootReceiver().onReceive(f.context, Intent(Intent.ACTION_POWER_CONNECTED))
        assertTrue(work.getWorkInfosForUniqueWorkFlow(GeofenceRefreshWorker.WORK).first().isEmpty())
        GeofenceBootReceiver().onReceive(f.context, Intent(Intent.ACTION_MY_PACKAGE_REPLACED))
        work.finished()
        assertEquals(setOf("시장"), ids())
    }

    @Test
    fun `매니페스트의 수신기가 재부팅과 업데이트를 받는다`() {
        for (action in listOf(Intent.ACTION_BOOT_COMPLETED, Intent.ACTION_MY_PACKAGE_REPLACED)) {
            val found = f.context.packageManager.queryBroadcastReceivers(Intent(action).setPackage(f.context.packageName), 0)
            assertEquals(listOf(GeofenceBootReceiver::class.java.name), found.map { it.activityInfo.name }.filter { it.contains("journey") })
        }
    }

    @Test
    fun `등록한 내용이 같으면 다시 등록하지 않고, 일정이나 날짜가 바뀌면 다시 등록한다`() = runBlocking {
        f.trip()
        f.card("시장")
        f.card("내일 식당", "dining", day = "day-2")
        assertEquals(GuideState.Registered, f.guide().sync())
        assertEquals(GuideState.Unchanged, f.guide().sync())
        assertEquals(1, f.geofences.registrations)

        f.card("온천")
        assertEquals(GuideState.Registered, f.guide().sync())
        assertEquals(setOf("시장", "온천"), ids())

        f.now = Instant.parse("2027-01-10T15:00:00Z") // 여행지는 1월 11일 0시
        assertEquals(GuideState.Registered, f.guide().sync())
        assertEquals(setOf("시장", "온천", "내일 식당"), ids())
    }

    @Test
    fun `등록하지 못했거나 시스템이 지웠다고 알리면 다음 확인 때 다시 등록한다`() = runBlocking {
        f.trip()
        f.card("시장")
        f.geofences.broken = true
        assertEquals(GuideState.Failed, f.guide().sync())
        f.geofences.broken = false
        assertEquals(GuideState.Registered, f.guide().sync())
        f.guide().invalidate()
        assertEquals(GuideState.Registered, f.guide().sync())
    }

    @Test
    fun `진행 중인 여행이나 위치 권한이 없으면 모두 끈다`() = runBlocking {
        f.trip()
        f.card("시장")
        f.guide().sync()
        f.access.fine = false
        assertEquals(GuideState.Off, f.guide().sync())
        assertTrue(ids().isEmpty())
        assertFalse(f.checks.running)

        f.access.fine = true
        f.trip(status = "completed")
        assertEquals(GuideState.Off, f.guide().sync())
        assertFalse(f.checks.running)
    }

    @Test
    fun `항상 허용이 없거나 근처 알림을 끄면 출발 알림만 남긴다`() = runBlocking {
        f.trip()
        f.card("시장")
        f.access.background = false
        assertEquals(GuideState.DepartureOnly, f.guide().sync())
        assertTrue(f.checks.running)

        f.access.background = true
        assertEquals(GuideState.Registered, f.guide().sync())
        f.settings("""{"nearby":false}""")
        assertEquals(GuideState.DepartureOnly, f.guide().sync())
        assertTrue(ids().isEmpty())
    }

    @Test
    fun `50곳을 넘을 때만 현재 위치를 찾아 가까운 곳을 등록한다`() = runBlocking {
        f.trip()
        repeat(60) { f.card("곳$it", lat = 35.0 + it * 0.01) }
        f.here = GeoPoint(35.59, 135.0)
        assertEquals(GuideState.Registered, f.guide().sync())
        assertEquals(1, f.located)
        assertEquals((10 until 60).map { "곳$it" }.toSet(), ids())
    }

    @Test
    fun `로그아웃하면 등록과 알림 기록을 지운다`() = runBlocking {
        f.trip()
        f.card("시장")
        f.guide().sync()
        val departures = f.context.getSharedPreferences("journey_departure", Context.MODE_PRIVATE)
        departures.edit().putBoolean("a@b", true).commit()
        f.guide().clear()
        assertTrue(ids().isEmpty())
        assertFalse(f.checks.running)
        assertTrue(departures.all.isEmpty())
    }
}
