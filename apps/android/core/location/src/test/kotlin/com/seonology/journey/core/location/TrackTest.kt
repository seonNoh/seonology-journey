package com.seonology.journey.core.location

import android.app.Application
import android.content.Intent
import androidx.work.NetworkType
import androidx.work.WorkInfo
import androidx.work.WorkManager
import androidx.work.testing.WorkManagerTestInitHelper
import com.google.android.gms.location.Priority
import com.seonology.journey.api.model.TrackBatchRequest
import com.seonology.journey.api.model.TrackInput
import com.seonology.journey.api.model.UserSettings
import com.seonology.journey.core.database.IdAlias
import com.seonology.journey.core.database.SyncState
import com.seonology.journey.core.database.TrackBatchRow
import com.seonology.journey.core.model.EncodedPolyline
import com.seonology.journey.core.model.PlaceZones
import com.seonology.journey.core.model.TrackPace
import com.seonology.journey.core.model.distanceM
import com.seonology.journey.core.network.ApiJson
import com.seonology.journey.core.network.MediaApi
import com.seonology.journey.core.sync.Entities
import com.seonology.journey.core.sync.LocalChange
import com.seonology.journey.core.sync.PrivateZoneStore
import com.seonology.journey.core.sync.TripStore
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.cancel
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.runBlocking
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.jsonObject
import okhttp3.ResponseBody.Companion.toResponseBody
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.Shadows.shadowOf
import org.robolectric.annotation.Config
import retrofit2.Response
import java.io.IOException
import java.lang.reflect.Proxy
import java.time.Instant
import kotlin.coroutines.Continuation
import kotlin.coroutines.intrinsics.COROUTINE_SUSPENDED
import kotlin.coroutines.resumeWithException

/** 이동 경로의 기록과 전송. 여행은 도쿄 시간으로 1월 10일부터 11일까지이고, 지금은 10일 10시이다. 좌표는 지어낸 값이다. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [36], qualifiers = "ko")
class TrackTest {
    private val f = Fixtures()
    private val scope = CoroutineScope(Dispatchers.Default + Job())
    private val rooms = TrackRooms(f.db.trackPoints(), f.db.trackBatches(), f.db.privateZones(), f.db.trips(), f.db.sync())
    private val launcher = Launcher()
    private val work = Work()
    private val saved = mutableListOf<LocalChange>()
    private var recorder = TrackRecorder(f.context, rooms)
    private var synced = 0

    /** 서버가 받은 요청: 여행, 키, 본문 */
    private val requests = mutableListOf<Triple<String, String, JsonObject>>()
    private var answer: () -> Int = { 204 }
    private val api = Proxy.newProxyInstance(MediaApi::class.java.classLoader, arrayOf(MediaApi::class.java)) { _, method, args ->
        check(method.name == "uploadTracks")
        requests += Triple(args[0] as String, args[2] as String, args[1] as JsonObject)
        try {
            val code = answer()
            if (code in 200..299) Response.success(code, Unit) else Response.error<Unit>(code, "".toResponseBody())
        } catch (e: IOException) {
            // 프록시에서 바로 던지면 다른 예외로 감싸진다.
            @Suppress("UNCHECKED_CAST")
            (args.last() as Continuation<Any?>).resumeWithException(e)
            COROUTINE_SUSPENDED
        }
    } as MediaApi
    private val sender = TrackSender(rooms.batches, rooms.trips, api) { synced++ }
    private var tracker = tracker()

    private fun tracker() = Tracker(f.db.userSettings(), rooms, f.access, recorder, sender, launcher, work, { saved += it }, scope) { f.now }

    private class Launcher : TrackLauncher {
        val starts = mutableListOf<Boolean>()
        var stops = 0
        var remembered = false
        override fun start(visible: Boolean): Boolean = starts.add(visible)
        override fun stop() {
            stops++
        }

        override fun remember(on: Boolean) {
            remembered = on
        }
    }

    private class Work : TrackWork {
        var sends = 0
        var checking = false
        var cancelled = false
        override suspend fun send() {
            sends++
        }

        override fun startChecks() {
            checking = true
        }

        override fun stopChecks() {
            checking = false
        }

        override fun cancel() {
            cancelled = true
            checking = false
        }
    }

    @After
    fun close() {
        scope.cancel()
        f.db.close()
    }

    /** 기록을 켠 여행 중의 휴대폰. 서비스가 위치를 받기 시작한 상태이다. */
    private suspend fun recording(mode: String = "balanced") {
        f.trip()
        f.settings(track = mode)
        tracker.refresh(visible = true)
        tracker.started(Fixtures.TRIP)
    }

    /** 시작한 뒤 [minute]분에 북쪽으로 [north]m, 동쪽으로 [east]m 떨어진 곳 */
    private fun fix(minute: Double, north: Double, east: Double = 0.0, accuracy: Float? = 10f) =
        TrackFix(START.toEpochMilli() + (minute * 60_000).toLong(), 10.0 + north / 111_195, 20.0 + east / 109_505, accuracy)

    private suspend fun points() = rooms.points.ofTrip(Fixtures.TRIP)
    private suspend fun zone(north: Double, radiusM: Int = 200) {
        val at = fix(0.0, north)
        PrivateZoneStore(f.db.privateZones())
            .put("z", json("""{"label":"집","geom":{"lat":${at.lat},"lng":${at.lng}},"radius_m":$radiusM,"version":1}"""))
    }

    private fun json(text: String) = Json.parseToJsonElement(text).jsonObject
    private suspend fun batch(): TrackBatchRow? = rooms.batches.next(Long.MAX_VALUE)
    private fun tracks(body: String): List<TrackInput> = ApiJson.decodeFromString<TrackBatchRequest>(body).tracks

    @Test
    fun `설정이 켜져 있고 진행 중인 여행이 있을 때만 시작한다`() = runBlocking {
        f.trip()
        f.settings(track = "off")
        tracker.refresh(visible = true)
        assertNull(tracker.plan.value)
        assertTrue(launcher.starts.isEmpty())

        f.settings(track = "precise")
        tracker.refresh(visible = true)
        assertEquals(TrackPlan(Fixtures.TRIP, TrackPace.PRECISE), tracker.plan.value)
        assertEquals(listOf(true), launcher.starts)
        assertTrue(work.checking && launcher.remembered)

        f.trip(status = "planning")
        tracker.refresh(visible = true)
        assertNull(tracker.plan.value)
        assertEquals(1, launcher.starts.size)
        assertFalse(work.checking || launcher.remembered)
    }

    @Test
    fun `화면 밖에서는 항상 허용일 때만 시작한다`() = runBlocking {
        f.trip()
        f.settings(track = "balanced")
        f.access.background = false
        tracker.refresh()
        assertTrue(launcher.starts.isEmpty())
        tracker.refresh(visible = true)
        assertEquals(listOf(true), launcher.starts)

        f.access.background = true
        tracker.refresh()
        assertEquals(listOf(true, false), launcher.starts)

        f.access.fine = false
        tracker.refresh(visible = true)
        assertEquals(2, launcher.starts.size)
    }

    @Test
    fun `첫 동기화가 끝나기 전에는 시작하지 않고, 기록하는 중에 목록을 다시 받으면 계속한다`() = runBlocking {
        f.trip()
        f.settings(track = "balanced")
        val partial = SyncState(cursor = "1", generation = 1, complete = false, entities = "")
        f.db.sync().saveState(partial)
        tracker.refresh(visible = true)
        assertNull(tracker.plan.value)

        f.signIn()
        tracker.refresh(visible = true)
        tracker.started(Fixtures.TRIP)
        f.db.sync().saveState(partial)
        tracker.refresh()
        assertNotNull(tracker.plan.value)
    }

    @Test
    fun `여행지의 종료일이 지나면 멈추고 그 뒤의 위치는 저장하지 않는다`() = runBlocking {
        recording()
        f.now = Instant.parse("2027-01-11T14:59:00Z") // 여행지는 11일 23시 59분
        tracker.refresh()
        assertNotNull(tracker.plan.value)

        // 자정 앞뒤의 위치를 한 번에 받는다.
        val midnight = Instant.parse("2027-01-11T15:00:00Z").toEpochMilli()
        f.now = Instant.ofEpochMilli(midnight + 180_000)
        tracker.received(Fixtures.TRIP, listOf(-120_000L, -60_000L, 0L, 60_000L).mapIndexed { i, ms -> fix(0.0, i * 60.0).copy(atMs = midnight + ms) })
        assertEquals(listOf(midnight - 120_000, midnight - 60_000), points().map { it.recordedAtMs })
        assertNull(tracker.plan.value)
        assertFalse(work.checking)

        // 서비스가 멈춘 뒤에 마지막 구간까지 보낸다.
        assertEquals(0, work.sends)
        tracker.stopped()
        assertNull(tracker.recordingTrip.value)
        assertEquals(1, work.sends)
        tracker.pack()
        assertTrue(points().isEmpty())
        assertEquals(1, tracks(batch()!!.body).size)
    }

    @Test
    fun `위치가 오지 않아도 15분 확인에서 여행의 끝을 알아챈다`() = runBlocking {
        recording()
        f.now = Instant.parse("2027-01-11T15:10:00Z")
        tracker.refresh() // TrackCheckWorker가 부르는 것과 같다
        assertNull(tracker.plan.value)
        assertFalse(work.checking)
    }

    @Test
    fun `여행 완료, 설정 끄기, 권한 회수에도 멈춘다`() = runBlocking {
        suspend fun stops(change: suspend () -> Unit) {
            recording()
            assertNotNull(tracker.plan.value)
            change()
            tracker.refresh()
            assertNull(tracker.plan.value)
            tracker.stopped()
        }
        stops { f.trip(status = "completed") }
        stops { f.settings(track = "off") }
        stops { f.access.fine = false }
    }

    @Test
    fun `여행을 지우면 멈추고 보내지 않은 위치와 선도 지운다`() = runBlocking {
        recording()
        tracker.received(Fixtures.TRIP, listOf(fix(0.0, 0.0), fix(1.0, 60.0), fix(12.0, 120.0)))
        tracker.pack()
        assertEquals(1, points().size)
        assertNotNull(batch())
        f.db.trips().delete(Fixtures.TRIP)
        tracker.refresh()
        assertNull(tracker.plan.value)
        assertTrue(points().isEmpty())
        assertNull(batch())
    }

    @Test
    fun `로그아웃하면 멈추고 늦게 온 위치를 저장하지 않는다`() = runBlocking {
        recording()
        tracker.clear()
        assertEquals(1, launcher.stops)
        assertTrue(work.cancelled)
        assertFalse(launcher.remembered)
        recorder.record(Fixtures.TRIP, listOf(fix(0.0, 0.0)))
        assertTrue(points().isEmpty())
        f.db.wipe()
        tracker.refresh(visible = true)
        assertNull(tracker.plan.value)
    }

    @Test
    fun `기록 제외 구역의 위치를 저장하지 않고 구역 앞뒤를 나눈다`() = runBlocking {
        recording()
        zone(north = 500.0)
        tracker.received(Fixtures.TRIP, (0..10).map { fix(it.toDouble(), it * 100.0) })
        val zones = f.db.privateZones().all()
        assertTrue(points().none { PlaceZones.isPrivate(zones, it.lat, it.lng) })
        assertEquals(listOf(3, 3), points().groupBy { it.segment }.map { it.value.size }) // 0~200m, 800~1,000m

        tracker.stopped()
        f.settings(track = "off")
        tracker.pack()
        val lines = tracks(batch()!!.body).map { EncodedPolyline.decode(it.polyline)!! }
        assertEquals(2, lines.size)
        assertTrue(lines.flatten().none { PlaceZones.isPrivate(zones, it.first, it.second) })
    }

    @Test
    fun `앱이 다시 시작되고 같은 쪽으로 나와도 구역 앞뒤를 잇지 않는다`() = runBlocking {
        recording()
        zone(north = 500.0)
        tracker.received(Fixtures.TRIP, listOf(fix(0.0, 100.0), fix(1.0, 200.0), fix(2.0, 400.0)))
        recorder = TrackRecorder(f.context, rooms)
        tracker = tracker()
        tracker.refresh()
        tracker.received(Fixtures.TRIP, listOf(fix(3.0, 200.0), fix(4.0, 100.0)))
        assertEquals(listOf(0, 0, 1, 1), points().map { it.segment })
    }

    @Test
    fun `기록한 뒤에 추가한 구역도 보내기 전에 뺀다`() = runBlocking {
        recording()
        tracker.received(Fixtures.TRIP, (0..10).map { fix(it.toDouble(), it * 100.0) })
        assertEquals(1, points().distinctBy { it.segment }.size)
        zone(north = 500.0)
        f.settings(track = "off")
        tracker.refresh()
        tracker.stopped()
        tracker.pack()
        val zones = f.db.privateZones().all()
        val lines = tracks(batch()!!.body).map { EncodedPolyline.decode(it.polyline)!! }
        assertEquals(2, lines.size)
        assertTrue(lines.flatten().none { PlaceZones.isPrivate(zones, it.first, it.second) })
    }

    @Test
    fun `10분 이상 끊기면 새 구간이고 끝난 구간만 보낸다`() = runBlocking {
        recording()
        tracker.received(Fixtures.TRIP, listOf(fix(0.0, 0.0), fix(1.0, 60.0)))
        assertEquals(0, work.sends)
        tracker.received(Fixtures.TRIP, listOf(fix(11.0, 120.0), fix(12.0, 180.0)))
        assertEquals(listOf(0, 0, 1, 1), points().map { it.segment })
        assertEquals(1, work.sends)
        f.now = START.plusSeconds(12 * 60)
        tracker.pack()
        assertEquals(listOf(1, 1), points().map { it.segment })
        val track = tracks(batch()!!.body).single()
        assertEquals(TrackInput.Mode.UNKNOWN, track.mode)
        assertEquals("2027-01-10T01:00:00Z" to "2027-01-10T01:01:00Z", track.startedAt to track.endedAt)

        // 움직이지 않아 위치가 오지 않으면 15분 확인이 마지막 구간도 보낸다.
        f.now = START.plusSeconds(28 * 60)
        tracker.refresh()
        assertEquals(2, work.sends)
        tracker.pack()
        assertTrue(points().isEmpty())
    }

    @Test
    fun `쉬지 않고 한 시간을 이동하면 선을 이어서 나눈다`() = runBlocking {
        recording()
        tracker.received(Fixtures.TRIP, (0..70).map { fix(it.toDouble(), it * 60.0) })
        val parts = points().groupBy { it.segment }.values.toList()
        assertEquals(2, parts.size)
        assertEquals(parts[0].last().let { Triple(it.recordedAtMs, it.lat, it.lng) }, parts[1].first().let { Triple(it.recordedAtMs, it.lat, it.lng) })
        assertEquals(1, work.sends)
    }

    @Test
    fun `정확도가 낮거나 이미 받은 위치는 저장하지 않는다`() = runBlocking {
        recording()
        val first = listOf(fix(0.0, 0.0), fix(1.0, 60.0, accuracy = 101f), fix(2.0, 120.0, accuracy = null), fix(3.0, 180.0, accuracy = 100f))
        tracker.received(Fixtures.TRIP, first)
        tracker.received(Fixtures.TRIP, first)
        assertEquals(listOf(fix(0.0, 0.0).atMs, fix(3.0, 180.0).atMs), points().map { it.recordedAtMs })
    }

    @Test
    fun `선은 원래 위치에서 10m 안에 있고 보낼 묶음에 넣으면 위치를 지운다`() = runBlocking {
        recording("precise")
        val fixes = (0..80).map { fix(it / 4.0, it * 15.0, if (it < 40) 0.0 + it % 2 * 6 else (it - 40) * 15.0) }
        tracker.received(Fixtures.TRIP, fixes)
        f.settings(track = "off")
        tracker.refresh()
        tracker.stopped()
        tracker.pack()
        assertTrue(points().isEmpty())
        val track = tracks(batch()!!.body).single()
        val line = EncodedPolyline.decode(track.polyline)!!
        assertTrue("${line.size}", line.size in 3..6)
        val dense = line.zipWithNext().flatMap { (a, b) -> (0..1_000).map { a.first + (b.first - a.first) * it / 1_000 to a.second + (b.second - a.second) * it / 1_000 } }
        assertTrue(fixes.all { fix -> dense.minOf { distanceM(fix.lat, fix.lng, it.first, it.second) } <= 12.0 }) // 반올림 1m, 나눈 간격 1m
        assertEquals(line.zipWithNext { a, b -> distanceM(a.first, a.second, b.first, b.second) }.sum(), track.distanceM.toDouble(), 5.0)
    }

    @Test
    fun `위치가 하나뿐인 구간은 보내지 않고 지운다`() = runBlocking {
        recording()
        tracker.received(Fixtures.TRIP, listOf(fix(0.0, 0.0)))
        f.now = START.plusSeconds(3_600)
        tracker.pack()
        assertTrue(points().isEmpty())
        assertNull(batch())
    }

    @Test
    fun `보내지 못하면 같은 키와 같은 본문으로 다시 보낸다`() = runBlocking {
        recording()
        tracker.received(Fixtures.TRIP, listOf(fix(0.0, 0.0), fix(1.0, 60.0), fix(20.0, 120.0), fix(21.0, 180.0)))
        f.now = START.plusSeconds(21 * 60)
        tracker.pack()
        for (failure in listOf<() -> Int>({ throw IOException("끊김") }, { 503 }, { 501 }, { 429 }, { 409 })) {
            answer = failure
            assertFalse(sender.run())
            tracker.pack() // 작업을 다시 실행해도 이미 만든 묶음은 바뀌지 않는다
        }
        assertEquals(5, batch()!!.attempts)
        assertEquals(0, synced)
        answer = { 204 }
        assertTrue(sender.run())
        assertEquals(6, requests.size)
        assertEquals(1, requests.distinct().size)
        assertEquals(Fixtures.TRIP, requests.first().first)
        assertEquals(1, tracks(requests.first().third.toString()).size)
        assertNull(batch())
        assertEquals(1, synced)
        assertEquals(2, points().size) // 기록 중인 구간은 그대로
    }

    @Test
    fun `서버가 거절한 묶음은 멈추고 로그인이 풀리면 그대로 둔다`() = runBlocking {
        recording()
        tracker.received(Fixtures.TRIP, listOf(fix(0.0, 0.0), fix(1.0, 60.0), fix(20.0, 120.0)))
        f.now = START.plusSeconds(20 * 60)
        tracker.pack()
        answer = { 401 }
        assertTrue(sender.run())
        assertEquals(0, batch()!!.attempts)
        answer = { 400 }
        assertTrue(sender.run())
        assertEquals(1, rooms.batches.observeCounts().first().failed)
    }

    @Test
    fun `여행이 서버의 번호를 받으면 기록하던 위치도 따라간다`() = runBlocking {
        recording()
        tracker.received(Fixtures.TRIP, listOf(fix(0.0, 0.0)))
        TripStore(f.db.trips()).put("server", json(Fixtures.tripJson().replace("\"id\":\"${Fixtures.TRIP}\"", "\"id\":\"server\"")))
        f.db.trips().delete(Fixtures.TRIP)
        f.db.sync().saveAlias(IdAlias(Fixtures.TRIP, "server", Entities.TRIP, 0))
        tracker.received(Fixtures.TRIP, listOf(fix(1.0, 60.0)))
        assertEquals("server", tracker.plan.value?.tripId)
        assertTrue(points().isEmpty())
        assertEquals(listOf(0, 0), rooms.points.ofTrip("server").map { it.segment })
    }

    @Test
    fun `기록 방식을 바꾸면 계정의 설정으로 저장한다`() = runBlocking {
        tracker.setMode(UserSettings.TrackMode.PRECISE)
        assertTrue(saved.isEmpty()) // 아직 설정을 받지 못했다
        f.trip()
        f.settings()
        tracker.setMode(UserSettings.TrackMode.PRECISE)
        val change = saved.single() as LocalChange.Update
        assertEquals("me/settings" to JsonPrimitive("precise"), change.path to change.fields["track_mode"])
        assertEquals(UserSettings.TrackMode.OFF, tracker.mode.first { it != null })
    }

    @Test
    fun `간격, 거리, 묶음 시간을 설정대로 요청하고 지난 위치는 받지 않는다`() {
        fun values(pace: TrackPace) = trackRequest(pace).let { listOf(it.intervalMillis, it.minUpdateIntervalMillis, it.maxUpdateDelayMillis, it.minUpdateDistanceMeters.toLong(), it.maxUpdateAgeMillis) }
        assertEquals(listOf(60_000L, 60_000L, 300_000L, 50L, 0L), values(TrackPace.BALANCED))
        assertEquals(listOf(15_000L, 15_000L, 300_000L, 10L, 0L), values(TrackPace.PRECISE))
        assertEquals(Priority.PRIORITY_HIGH_ACCURACY, trackRequest(TrackPace.BALANCED).priority)
        assertEquals(4101, TrackService.NOTIFICATION_ID)
    }

    @Test
    fun `기록하던 휴대폰만 재부팅한 뒤에 이어서 시작한다`() {
        val app = shadowOf(f.context as Application)
        val real = ServiceTrackLauncher(f.context)
        assertFalse(ServiceTrackLauncher.restore(f.context, f.access))
        real.remember(true)
        f.access.background = false
        assertFalse(ServiceTrackLauncher.restore(f.context, f.access))
        f.access.background = true
        assertNull(app.nextStartedService)
        assertTrue(ServiceTrackLauncher.restore(f.context, f.access))
        assertEquals(TrackService::class.java.name, app.nextStartedService.component?.className)

        // 권한이 없는 휴대폰에서 방송을 받아도 시작하지 않는다.
        WorkManagerTestInitHelper.initializeTestWorkManager(f.context)
        GeofenceBootReceiver().onReceive(f.context, Intent(Intent.ACTION_BOOT_COMPLETED))
        assertNull(app.nextStartedService)
    }

    @Test
    fun `전송은 연결을 기다리며 하나만 등록하고 확인은 15분마다 한다`() = runBlocking {
        WorkManagerTestInitHelper.initializeTestWorkManager(f.context)
        val manager = WorkManager.getInstance(f.context)
        val real = WorkManagerTrackWork(f.context)
        repeat(3) { real.send() }
        val send = manager.getWorkInfosForUniqueWorkFlow(WorkManagerTrackWork.SEND).first().single()
        assertEquals(WorkInfo.State.ENQUEUED to NetworkType.CONNECTED, send.state to send.constraints.requiredNetworkType)
        real.startChecks()
        val check = manager.getWorkInfosForUniqueWorkFlow(WorkManagerTrackWork.CHECK).first().single()
        assertEquals(15 * 60_000L, check.periodicityInfo?.repeatIntervalMillis)
        real.cancel()
        assertTrue(listOf(WorkManagerTrackWork.SEND, WorkManagerTrackWork.CHECK).all { name ->
            manager.getWorkInfosForUniqueWorkFlow(name).first().all { it.state == WorkInfo.State.CANCELLED }
        })
    }

    private companion object {
        val START: Instant = Instant.parse("2027-01-10T01:00:00Z")
    }
}
