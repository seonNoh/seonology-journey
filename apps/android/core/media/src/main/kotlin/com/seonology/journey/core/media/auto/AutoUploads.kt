package com.seonology.journey.core.media.auto

import androidx.core.net.toUri
import com.seonology.journey.core.database.PlanCardDao
import com.seonology.journey.core.database.ScanItemDao
import com.seonology.journey.core.database.ScanItemRow
import com.seonology.journey.core.database.TripDao
import com.seonology.journey.core.database.TripRow
import com.seonology.journey.core.database.UploadDao
import com.seonology.journey.core.media.AutoUploadRule
import com.seonology.journey.core.media.FoundMedia
import com.seonology.journey.core.media.GeoPoint
import com.seonology.journey.core.media.MediaScanner
import com.seonology.journey.core.media.PlacedMedia
import com.seonology.journey.core.media.ScannedMedia
import com.seonology.journey.core.media.TripWindow
import com.seonology.journey.core.media.UploadDecision
import com.seonology.journey.core.media.UploadLimits
import com.seonology.journey.core.media.UploadRegistrar
import com.seonology.journey.core.media.UploadRejectedException
import com.seonology.journey.core.media.UploadSettings
import com.seonology.journey.core.media.UploadStarter
import com.seonology.journey.core.media.history.PhotoAccess
import com.seonology.journey.core.media.history.PhotoHistorySource
import com.seonology.journey.core.model.TripStatus
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext
import java.io.FileNotFoundException
import java.io.IOException
import java.time.DateTimeException
import java.time.Instant
import java.time.LocalDate
import java.time.ZoneId
import javax.inject.Inject

/** 새로 찍은 사진 가운데 여행 사진을 골라 대기열에 넣는다. 판단은 휴대폰 안에서만 한다. */
class AutoUploads @Inject constructor(
    private val scanner: MediaScanner,
    private val inspector: MediaInspector,
    private val registrar: UploadRegistrar,
    private val settings: UploadSettings,
    private val photos: PhotoHistorySource,
    private val trips: TripDao,
    private val cards: PlanCardDao,
    private val uploads: UploadDao,
    private val scans: ScanItemDao,
    private val starter: UploadStarter,
) {
    /** 꺼져 있거나 권한이 없으면 아무것도 하지 않으며, 다시 허용하면 그동안 찍은 사진부터 찾는다. */
    suspend fun scan() = scanner.lock.withLock {
        withContext(Dispatchers.IO) {
            var rounds = 0
            while (settings.state.value.auto && photos.access() == PhotoAccess.ALL && rounds++ < MAX_ROUNDS) {
                val windows = windows()
                val now = Instant.now()
                val ongoing = windows.filter { (trip, window) -> trip.status != TripStatus.COMPLETED.value && now in AutoUploadRule.window(window) }
                val batch = scanner.next(ongoing.map { AutoUploadRule.window(it.second) })
                register(batch.found, windows.map { it.second })
                scanner.finish(batch) // 모두 등록한 뒤에 저장한다
                if (!scanner.movedSince(batch)) break
            }
        }
    }

    /** 「확인할 사진」에서 고른 사진을 [tripId]에 올린다. 읽지 못해 넣지 못한 수를 돌려준다. */
    suspend fun upload(uris: List<String>, tripId: String): Int = scanner.lock.withLock {
        val rows = uris.distinct().chunked(QUERY_SIZE).flatMap { scans.findAll(it) }.filter { it.state != ScanItemRow.UPLOAD }
        val failed = rows.chunked(BATCH_SIZE).sumOf { part ->
            val prepared = part.mapNotNull { row ->
                try {
                    prepare(Candidate(row), tripId)
                } catch (_: IOException) {
                    null
                }
            }
            registrar.save(prepared, prepared.map { it.scanned() })
            part.size - prepared.size
        }
        if (rows.size > failed) starter.start()
        failed
    }

    /** 「확인할 사진」에서 뺀다. 다음에 찾을 때도 다시 나오지 않는다. */
    suspend fun exclude(uris: List<String>) = uris.chunked(QUERY_SIZE).forEach { scans.setState(it, ScanItemRow.SKIP) }

    private class Candidate(
        val uri: String, val path: String, val takenAt: Instant, val mimeType: String, val byteSize: Long, val name: String?,
        val owned: Boolean, val facts: MediaFacts?,
    ) {
        /** 앞서 「확인할 사진」에 넣은 파일. 카메라 폴더에 있는지는 그때 확인했다. */
        constructor(row: ScanItemRow) : this(
            row.uri, "", Instant.ofEpochMilli(row.takenAtMs), row.mimeType, row.byteSize, null, owned = true, facts = null,
        )

        fun scanned() = ScannedMedia(uri, path, takenAt, facts?.location, owned)
        fun asking(tripId: String) =
            ScanItemRow(uri, takenAt.toEpochMilli(), mimeType, byteSize, facts?.location?.lat, facts?.location?.lng, tripId, ScanItemRow.ASK)
    }

    private suspend fun register(found: List<FoundMedia>, windows: List<TripWindow>) {
        val spans = windows.map(AutoUploadRule::window)
        val fresh = unknown(found.filter { UploadLimits.problem(it.mimeType, it.byteSize) == null && spans.any { span -> it.takenAt in span } })
            .map { file ->
                // 여행 기간의 사진만 열어 본다. 나머지는 읽지도 기록하지도 않는다.
                val facts = inspector.read(file.uri.toUri(), file.mimeType)
                Candidate(file.uri, file.path, facts.takenAt ?: file.takenAt, file.mimeType, file.byteSize, file.name, file.ownedByApp, facts)
            }
        if (fresh.isEmpty()) return

        val from = fresh.minOf { it.takenAt }.minus(AutoUploadRule.neighbour).toEpochMilli()
        val to = fresh.maxOf { it.takenAt }.plus(AutoUploadRule.neighbour).toEpochMilli()
        val earlier = scans.uploadedBetween(from, to).filter { it.lat != null }
            .mapNotNull { row -> row.tripId?.let { PlacedMedia(Instant.ofEpochMilli(row.takenAtMs), it) } }
        // 새로 찾은 사진 덕분에 여행이 정해지는, 먼저 찾은 사진
        val asking = scans.askingBetween(from, to).filter { it.lat == null }.map(::Candidate)
        val all = (fresh + asking).associateBy { it.uri }
        val decisions = AutoUploadRule.decide(all.values.map { it.scanned() }, windows, earlier)

        val chosen = mutableListOf<Pair<Candidate, String>>()
        val questions = mutableListOf<ScanItemRow>()
        decisions.forEach { (uri, decision) ->
            val file = all.getValue(uri)
            when (decision) {
                is UploadDecision.Upload -> chosen += file to decision.tripId
                is UploadDecision.Ask -> if (file.facts != null) questions += file.asking(decision.tripId)
                UploadDecision.Skip -> Unit
            }
        }
        scans.addNew(questions)
        // 조금씩 저장해, 중간에 멈춰도 이미 계산한 파일은 다시 읽지 않는다.
        chosen.chunked(BATCH_SIZE).forEach { part ->
            val unreadable = mutableListOf<ScanItemRow>()
            val prepared = part.mapNotNull { (file, tripId) ->
                try {
                    prepare(file, tripId)
                } catch (_: IOException) {
                    null.also { unreadable += file.asking(tripId) } // 한 파일의 오류가 나머지를 막지 않게 사람에게 맡긴다
                }
            }
            registrar.save(prepared, prepared.map { it.scanned() } + unreadable)
            if (prepared.isNotEmpty()) starter.start()
        }
    }

    /** 그사이 지웠거나 올릴 수 없는 파일이면 null이다. */
    private suspend fun prepare(file: Candidate, tripId: String): UploadRegistrar.Prepared? = try {
        registrar.prepare(file.uri.toUri(), file.mimeType, tripId, file.takenAt, System.currentTimeMillis(), file.name, file.facts)
    } catch (_: FileNotFoundException) {
        null
    } catch (_: SecurityException) {
        null
    } catch (_: UnsupportedOperationException) {
        null
    } catch (_: UploadRejectedException) {
        null
    }

    private suspend fun unknown(found: List<FoundMedia>): List<FoundMedia> = found.chunked(QUERY_SIZE).flatMap { part ->
        val uris = part.map { it.uri }
        val known = uploads.knownUris(uris).toSet() + scans.findAll(uris).map { it.uri }
        part.filter { it.uri !in known }
    }

    private suspend fun windows(): List<Pair<TripRow, TripWindow>> = trips.observeAll().first().mapNotNull { trip ->
        try {
            val stops = cards.observe(trip.id).first().mapNotNull { card -> card.lat?.let { lat -> card.lng?.let { GeoPoint(lat, it) } } }
            trip to TripWindow(trip.id, LocalDate.parse(trip.startDate), LocalDate.parse(trip.endDate), ZoneId.of(trip.timezone), stops)
        } catch (_: DateTimeException) {
            null
        }
    }

    private companion object {
        /** SQLite가 한 문장에서 받는 값의 수에 한도가 있다. */
        const val QUERY_SIZE = 500
        const val BATCH_SIZE = 20

        /** 찾는 동안 사진이 더 추가되면 이어서 찾는다. */
        const val MAX_ROUNDS = 3
    }
}
