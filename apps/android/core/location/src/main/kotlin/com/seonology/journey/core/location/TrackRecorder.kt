package com.seonology.journey.core.location

import android.content.Context
import androidx.core.content.edit
import com.seonology.journey.api.model.TrackBatchRequest
import com.seonology.journey.api.model.TrackInput
import com.seonology.journey.core.database.PrivateZoneDao
import com.seonology.journey.core.database.SyncDao
import com.seonology.journey.core.database.TrackBatchDao
import com.seonology.journey.core.database.TrackBatchRow
import com.seonology.journey.core.database.TrackPointDao
import com.seonology.journey.core.database.TrackPointRow
import com.seonology.journey.core.database.TripDao
import com.seonology.journey.core.model.EncodedPolyline
import com.seonology.journey.core.model.PresencePolicy
import com.seonology.journey.core.model.TrackPace
import com.seonology.journey.core.model.TrackPoint
import com.seonology.journey.core.model.TrackRules
import com.seonology.journey.core.model.Uuid7
import com.seonology.journey.core.network.ApiJson
import com.seonology.journey.core.sync.Entities
import dagger.hilt.android.qualifiers.ApplicationContext
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import java.time.Instant
import javax.inject.Inject
import javax.inject.Singleton
import kotlin.math.roundToInt

/** 휴대폰이 알려 준 위치 하나. 정확도를 모르면 [accuracyM]이 null이고 기록하지 않는다. */
data class TrackFix(val atMs: Long, val lat: Double, val lng: Double, val accuracyM: Float?) {
    override fun toString() = "TrackFix($atMs)"
}

/** 이동 경로를 기록할 때 읽고 쓰는 테이블 */
class TrackRooms @Inject constructor(
    val points: TrackPointDao,
    val batches: TrackBatchDao,
    val zones: PrivateZoneDao,
    val trips: TripDao,
    val sync: SyncDao,
)

/**
 * 받은 위치를 `track_point`에 구간별로 저장하고, 끝난 구간을 선으로 바꿔 `track_batch`에 넣는다.
 * 기록 제외 구역 안의 위치는 저장하지 않으며, 구역에 들렀다 나오면 앞의 선과 잇지 않는다.
 */
@Singleton
class TrackRecorder @Inject constructor(@ApplicationContext context: Context, private val rooms: TrackRooms) {
    private val prefs = context.getSharedPreferences("journey_track", Context.MODE_PRIVATE)
    private val lock = Mutex()

    /** 로그아웃한 뒤에 늦게 온 위치를 저장하지 않는다. */
    @Volatile
    private var open = false

    val isOpen: Boolean get() = open

    suspend fun open() = lock.withLock { open = true }

    /** [fixes]를 저장한다. 여행이 끝난 뒤의 위치, 정확도가 낮은 위치, 이미 저장한 시각보다 앞선 위치는 버린다. */
    suspend fun record(tripId: String, fixes: List<TrackFix>): Unit = lock.withLock {
        if (!open) return@withLock
        adopt()
        val trip = rooms.trips.find(tripId) ?: rooms.trips.find(aliases()[tripId] ?: return@withLock) ?: return@withLock
        val zones = rooms.zones.all()
        val saved = rooms.points.ofTrip(trip.id)
        var last = saved.lastOrNull()
        var startedAt = saved.find { it.segment == last?.segment }?.recordedAtMs
        var cut = prefs.getBoolean(KEY_CUT, false)
        val added = mutableListOf<TrackPointRow>()
        for (fix in fixes.sortedBy { it.atMs }) {
            val before = last
            if (before != null && fix.atMs <= before.recordedAtMs || !TrackRules.recordable(trip, trip.today(Instant.ofEpochMilli(fix.atMs)))) continue
            if (TrackRules.excluded(zones, fix.lat, fix.lng)) {
                cut = true
                continue
            }
            if (!PresencePolicy.shouldSend(fix.accuracyM)) continue
            val row = TrackPointRow(
                tripId = trip.id, recordedAtMs = fix.atMs, lat = fix.lat, lng = fix.lng, accuracyM = fix.accuracyM?.toDouble() ?: 0.0, segment = before?.segment ?: 0,
            )
            val next = when {
                before == null -> row.also { startedAt = fix.atMs }
                cut || !TrackRules.joins(before.point(), row.point(), zones) -> row.copy(segment = before.segment + 1).also { startedAt = fix.atMs }
                fix.atMs - (startedAt ?: fix.atMs) >= TrackRules.LONG_MS -> {
                    // 마지막 위치를 다음 구간의 처음에도 넣어 두 선이 이어지게 한다.
                    added += before.copy(id = 0, segment = before.segment + 1)
                    startedAt = before.recordedAtMs
                    row.copy(segment = before.segment + 1)
                }
                else -> row
            }
            added += next
            last = next
            cut = false
        }
        if (added.isNotEmpty()) rooms.points.add(added)
        prefs.edit(commit = true) { putBoolean(KEY_CUT, cut) }
    }

    /** 보낼 것이 있는지. [openTrip]은 지금 기록하는 여행이며, 그 여행의 마지막 구간은 아직 끝나지 않은 것으로 본다. */
    suspend fun pending(openTrip: String?, nowMs: Long): Boolean = lock.withLock {
        rooms.batches.observeCounts().first().waiting > 0 || rooms.points.trips().any { closed(rooms.points.ofTrip(it), it == openTrip, nowMs) != null }
    }

    /**
     * 끝난 구간을 선으로 바꿔 보낼 묶음에 넣고 그 위치를 지운다.
     * 기록한 뒤에 추가한 기록 제외 구역도 여기에서 적용한다. 위치가 하나뿐인 구간은 선이 되지 않으므로 지우기만 한다.
     */
    suspend fun pack(openTrip: String?, nowMs: Long): Unit = lock.withLock {
        if (!open) return@withLock
        adopt()
        val zones = rooms.zones.all()
        for (trip in rooms.points.trips()) {
            val rows = rooms.points.ofTrip(trip)
            val until = closed(rows, trip == openTrip, nowMs) ?: continue
            for (part in rows.filter { it.segment <= until }.groupBy { it.segment }.toList().chunked(MAX_SEGMENTS)) {
                val tracks = part.flatMap { (_, points) -> TrackRules.split(points.map { it.point() }, zones) }.mapNotNull(::track)
                val batch = tracks.takeIf { it.isNotEmpty() }?.let {
                    TrackBatchRow(id = Uuid7.next(), tripId = trip, body = ApiJson.encodeToString(TrackBatchRequest(it)), createdAt = nowMs)
                }
                rooms.batches.pack(trip, part.last().first, batch)
            }
        }
    }

    /** 지운 여행의 위치와 보내지 않은 선을 지운다. */
    suspend fun dropDeletedTrips(): Unit = lock.withLock {
        if (!open) return@withLock
        adopt()
        for (trip in rooms.points.trips()) {
            if (rooms.trips.find(trip) != null) continue
            rooms.points.delete(trip)
            rooms.batches.deleteTrip(trip)
        }
    }

    /** 로그아웃할 때 부른다. 저장된 위치는 부른 쪽이 DB와 함께 지운다. */
    suspend fun close() = lock.withLock {
        open = false
        prefs.edit(commit = true) { clear() }
    }

    /** 기록하는 사이에 여행의 번호가 서버의 번호로 바뀌었으면 따라 바꾼다. */
    private suspend fun adopt() {
        val waiting = rooms.points.trips()
        for ((temporary, id) in aliases()) {
            if (temporary !in waiting) continue
            rooms.points.moveTrip(temporary, id)
            rooms.batches.moveTrip(temporary, id)
        }
    }

    private suspend fun aliases(): Map<String, String> =
        rooms.sync.observeAliases().first().filter { it.entity == Entities.TRIP }.associate { it.temporary to it.id }

    /** 끝난 마지막 구간의 번호. 끝난 구간이 없으면 null이다. 늦게 오는 위치를 기다리도록 묶어 받는 시간만큼 더 둔다. */
    private fun closed(rows: List<TrackPointRow>, recording: Boolean, nowMs: Long): Int? {
        val last = rows.lastOrNull() ?: return null
        if (!recording || nowMs - last.recordedAtMs >= TrackRules.GAP_MS + TrackPace.BATCH_MS) return last.segment
        return (last.segment - 1).takeIf { it >= rows.first().segment }
    }

    private fun track(points: List<TrackPoint>): TrackInput? {
        if (points.size < 2) return null
        val line = TrackRules.simplify(points)
        return TrackInput(
            id = Uuid7.next(),
            mode = TrackInput.Mode.UNKNOWN,
            startedAt = Instant.ofEpochMilli(line.first().atMs).toString(),
            endedAt = Instant.ofEpochMilli(line.last().atMs).toString(),
            polyline = EncodedPolyline.encode(line.map { it.lat to it.lng }),
            distanceM = TrackRules.lengthM(line).roundToInt(),
        )
    }

    private fun TrackPointRow.point() = TrackPoint(recordedAtMs, lat, lng)

    private companion object {
        /** 마지막으로 저장한 위치 뒤에 기록 제외 구역에 들렀는지. 앱이 다시 시작돼도 선을 끊는다. */
        const val KEY_CUT = "cut"

        /** 한 묶음에 넣는 구간의 수 */
        const val MAX_SEGMENTS = 50
    }
}
