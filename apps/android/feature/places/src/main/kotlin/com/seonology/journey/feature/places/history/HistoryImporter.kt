package com.seonology.journey.feature.places.history

import com.seonology.journey.core.database.TripDao
import com.seonology.journey.core.database.VisitBatchCounts
import com.seonology.journey.core.database.VisitBatchDao
import com.seonology.journey.core.database.VisitBatchRow
import com.seonology.journey.core.database.VisitDao
import com.seonology.journey.core.media.history.PhotoHistorySource
import com.seonology.journey.core.model.PlaceZones
import com.seonology.journey.core.model.VisitSource
import com.seonology.journey.feature.places.PlacesRepository
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.withContext
import java.time.ZoneId
import javax.inject.Inject

/** [photos]는 읽은 사진의 수, [withoutLocation]은 그 가운데 위치가 없는 사진의 수이다. */
data class HistoryFound(val visits: List<HistoryVisit>, val photos: Int = 0, val withoutLocation: Int = 0)

/** 지난 사진에서 방문을 찾고, 사람이 고른 방문만 전송 대기열에 넣는다. */
class HistoryImporter @Inject constructor(
    private val source: PhotoHistorySource,
    private val repository: PlacesRepository,
    private val trips: TripDao,
    private val visits: VisitDao,
    private val batches: VisitBatchDao,
    private val starter: VisitBatchStarter,
    private val runner: VisitBatchRunner,
) {
    val counts: Flow<VisitBatchCounts> = batches.observeCounts()
    val sent: Flow<SentVisits> = runner.sent

    fun access() = source.access()
    fun permissions() = source.permissions()

    suspend fun find(onProgress: (done: Int, total: Int) -> Unit): HistoryFound {
        val history = source.read(repository.zones().first(), onProgress)
        return withContext(Dispatchers.Default) {
            val places = (repository.visited().first() + repository.wished().first()).distinctBy { it.place.id }
            val known = visits.observe(FIRST_DAY, LAST_DAY).first().filter { it.source == VisitSource.PHOTO.value }.map { it.arrivedAtMs }.toSet()
            // 사진을 읽는 사이에 구역을 추가했을 수 있으므로 다시 읽는다.
            val found = HistoryVisits.build(history.photos, repository.zones().first(), places, trips.observeAll().first(), known, ZoneId.systemDefault())
            HistoryFound(found, history.total, history.withoutLocation)
        }
    }

    /** 고른 방문을 저장하고 전송을 시작한다. 내 식별자를 아직 받지 못했으면 아무것도 저장하지 않고 false를 돌려준다. */
    suspend fun confirm(chosen: List<HistoryVisit>): Boolean {
        val me = repository.me.first() ?: return false
        val zones = repository.zones().first()
        val rows = VisitBatches.of(chosen.filterNot { PlaceZones.isPrivate(zones, it.lat, it.lng) }, me, System.currentTimeMillis())
        if (rows.isEmpty()) return true
        runner.forget()
        batches.add(rows)
        starter.start()
        return true
    }

    /** 서버가 거절한 묶음을 지운다. 중복 키가 같으므로 사진에서 다시 찾아 보내도 된다. */
    suspend fun discardFailed() = batches.delete(VisitBatchRow.FAILED)

    private companion object {
        const val FIRST_DAY = "0000-01-01"
        const val LAST_DAY = "9999-12-31"
    }
}
