package com.seonology.journey.core.location

import android.content.Context
import android.content.Intent
import android.net.Uri
import androidx.work.Configuration
import androidx.work.ListenableWorker
import androidx.work.WorkInfo
import androidx.work.WorkManager
import androidx.work.WorkerFactory
import androidx.work.WorkerParameters
import androidx.work.testing.SynchronousExecutor
import androidx.work.testing.WorkManagerTestInitHelper
import com.seonology.journey.api.model.GeofenceItem
import com.seonology.journey.core.location.Fixtures.Companion.item
import com.seonology.journey.core.model.GeofenceKind
import com.seonology.journey.core.network.coarse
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

    /** 이동 감지를 뺀 구역 */
    private fun fences() = f.geofences.active.filter { it.kind != GeofenceKind.MOVE }
    private fun ids() = fences().map { it.refId }.toSet()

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
    fun `Play 서비스의 자료를 지웠을 때만 다시 등록하고 다른 앱의 것은 무시한다`() = runBlocking {
        f.trip()
        f.card("시장")
        val work = workManager(f.guide())
        fun cleared(name: String) = Intent(Intent.ACTION_PACKAGE_DATA_CLEARED, Uri.fromParts("package", name, null))
        GeofenceBootReceiver().onReceive(f.context, cleared("com.example.other"))
        assertTrue(work.getWorkInfosForUniqueWorkFlow(GeofenceRefreshWorker.WORK).first().isEmpty())
        GeofenceBootReceiver().onReceive(f.context, cleared("com.google.android.gms"))
        work.finished()
        assertEquals(setOf("시장"), ids())

        val found = f.context.packageManager.queryBroadcastReceivers(cleared("com.google.android.gms").setPackage(f.context.packageName), 0)
        assertEquals(listOf(GeofenceBootReceiver::class.java.name), found.map { it.activityInfo.name }.filter { it.contains("journey") })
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
    fun `로그아웃한 상태나 위치 권한이 없을 때는 위치를 찾지 않고 모두 끈다`() = runBlocking {
        assertEquals(GuideState.Off, f.guide().sync())
        assertEquals(0, f.located)

        f.trip()
        f.card("시장")
        f.guide().sync()
        f.access.fine = false
        assertEquals(GuideState.Off, f.guide().sync())
        assertTrue(f.geofences.active.isEmpty())
        assertFalse(f.checks.running)
        assertFalse(f.daily.running)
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
        assertTrue(f.geofences.active.isEmpty())
        assertFalse(f.daily.running)
    }

    @Test
    fun `여행이 없어도 찜한 곳, 다시 갈 곳, 도로 휴게소를 등록한다`() = runBlocking {
        f.trip(status = "completed")
        f.card("시장")
        f.place("카페", "cafe")
        f.wish("카페")
        f.served = listOf(
            item(GeofenceItem.Kind.WISH, "카페"), item(GeofenceItem.Kind.WISH, "뺀 찜"),
            item(GeofenceItem.Kind.REVISIT, "온천", dwell = 15), item(GeofenceItem.Kind.ROAD_STATION, "휴게소", dwell = 5),
        )
        assertEquals(GuideState.Registered, f.guide().sync())
        assertEquals(setOf("wish:카페", "revisit:온천", "road_station:휴게소"), fences().map { it.requestId }.toSet())
        assertEquals(mapOf("카페" to 10, "온천" to 15, "휴게소" to 5), fences().associate { it.refId to it.dwellMinutes })
        assertFalse(f.checks.running) // 출발 알림은 여행 중에만
        assertTrue(f.daily.running)

        val move = f.geofences.active.single { it.kind == GeofenceKind.MOVE }
        assertEquals(listOf(35.0, 135.0, 5_000), listOf(move.lat, move.lng, move.radiusM))
    }

    @Test
    fun `Google과 카카오의 좌표는 등록하지 않고, 서버가 다른 출처의 좌표를 주면 그 좌표로 등록한다`() = runBlocking {
        f.trip()
        f.card("직접 찍은 곳")
        f.card("구글", more = ""","external_provider":"google_places"""")
        f.card("카카오", more = ""","external_provider":"kakao"""")
        assertEquals(GuideState.Registered, f.guide().sync())
        assertEquals(setOf("직접 찍은 곳"), ids())

        f.served = listOf(item(GeofenceItem.Kind.TODAY, "구글", lat = 35.2), item(GeofenceItem.Kind.TODAY, "직접 찍은 곳", lat = 35.9), item(GeofenceItem.Kind.TODAY, "지운 일정"))
        assertEquals(GuideState.Registered, f.guide().sync(force = true))
        assertEquals(mapOf("직접 찍은 곳" to 35.0, "구글" to 35.2), fences().associate { it.refId to it.lat })
    }

    @Test
    fun `일정이 30곳을 넘으면 현재 위치에서 가까운 곳을 등록한다`() = runBlocking {
        f.trip()
        repeat(60) { f.card("곳$it", lat = 35.0 + it * 0.01) }
        f.here = GeoPoint(35.59, 135.0)
        assertEquals(GuideState.Registered, f.guide().sync())
        assertEquals((30 until 60).map { "곳$it" }.toSet(), ids())
        assertTrue(fences().all { it.radiusM == 150 })
    }

    @Test
    fun `기록 제외 구역 안의 곳은 등록하지 않고, 구역을 추가하면 다시 등록한다`() = runBlocking {
        f.trip()
        f.card("옆집")
        f.card("시장", lat = 35.1)
        f.guide().sync()
        assertEquals(setOf("옆집", "시장"), ids())
        f.zone()
        assertEquals(GuideState.Registered, f.guide().sync())
        assertEquals(setOf("시장"), ids())
    }

    @Test
    fun `인터넷이 없으면 저장된 목록과 일정으로 등록하고, 15분 뒤에 목록을 다시 받는다`() = runBlocking {
        f.trip()
        f.card("시장")
        f.served = listOf(item(GeofenceItem.Kind.REVISIT, "온천", dwell = 15))
        f.guide().sync()
        val before = f.geofences.active

        f.geofences.reboot()
        f.served = null
        f.here = null
        assertEquals(GuideState.Stored, f.guide().sync(force = true))
        assertEquals(before.toSet(), f.geofences.active.toSet())
        assertEquals(GuideState.Unchanged, f.guide().sync())

        f.now = f.now.plusSeconds(15 * 60)
        f.here = GeoPoint(35.0, 135.0)
        f.served = listOf(item(GeofenceItem.Kind.REVISIT, "새 온천", dwell = 15))
        assertEquals(GuideState.Registered, f.guide().sync())
        assertEquals(setOf("시장", "새 온천"), ids())
    }

    @Test
    fun `저장된 목록은 7일이 지나면 쓰지 않는다`() = runBlocking {
        f.signIn()
        f.served = listOf(item(GeofenceItem.Kind.REVISIT, "온천", dwell = 15))
        f.guide().sync()
        f.served = null
        f.now = f.now.plusSeconds(4 * 86_400)
        f.guide().sync(force = true)
        assertEquals(setOf("온천"), ids())
        f.now = f.now.plusSeconds(4 * 86_400)
        f.guide().sync(force = true)
        assertTrue(ids().isEmpty())
    }

    @Test
    fun `서버에는 100m 단위로 줄인 위치를 보낸다`() = runBlocking {
        val sent = coarse(35.123456, 135.987654)
        assertEquals(listOf(35.123, 135.988), listOf(sent.lat, sent.lng))
        f.signIn()
        f.guide().sync()
        assertEquals(listOf(f.here), f.requested)
    }

    @Test
    fun `로그아웃하면 등록과 알림 기록을 지운다`() = runBlocking {
        f.trip()
        f.card("시장")
        f.guide().sync()
        val departures = f.context.getSharedPreferences("journey_departure", Context.MODE_PRIVATE)
        departures.edit().putBoolean("a@b", true).commit()
        val recorded = f.context.getSharedPreferences("journey_stays", Context.MODE_PRIVATE)
        recorded.edit().putLong("p", 1).commit()
        f.guide().clear()
        assertTrue(ids().isEmpty())
        assertFalse(f.checks.running)
        assertTrue(departures.all.isEmpty())
        assertTrue(recorded.all.isEmpty())
        assertTrue(f.db.geofenceItems().active(0).isEmpty())
    }
}
