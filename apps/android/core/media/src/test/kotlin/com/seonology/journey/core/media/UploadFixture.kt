package com.seonology.journey.core.media

import android.content.Context
import android.net.Uri
import androidx.room3.Room
import androidx.room3.withWriteTransaction
import androidx.sqlite.driver.AndroidSQLiteDriver
import com.seonology.journey.core.database.JourneyDatabase
import com.seonology.journey.core.database.PlanCardRow
import com.seonology.journey.core.database.Transactor
import com.seonology.journey.core.database.TripRow
import com.seonology.journey.core.database.UploadItem
import com.seonology.journey.core.media.auto.AutoUploads
import com.seonology.journey.core.media.auto.CaptureStore
import com.seonology.journey.core.media.auto.MediaFacts
import com.seonology.journey.core.media.auto.MediaInspector
import com.seonology.journey.core.media.auto.MediaPreparer
import com.seonology.journey.core.media.history.PhotoAccess
import com.seonology.journey.core.media.history.PhotoHistory
import com.seonology.journey.core.media.history.PhotoHistorySource
import com.seonology.journey.core.model.ZoneInfo
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.first
import org.robolectric.RuntimeEnvironment
import java.io.File
import java.time.LocalDate
import java.util.Optional
import java.util.concurrent.CopyOnWriteArrayList

/** 메모리 DB와 가짜 전송으로 만든 업로드 부품. 좌표와 여행은 지어낸 값이다. */
internal class UploadFixture(preparer: MediaPreparer? = null) : AutoCloseable {
    val context: Context = RuntimeEnvironment.getApplication()
    val db = Room.inMemoryDatabaseBuilder<JourneyDatabase>(context).setDriver(AndroidSQLiteDriver()).build()
    val dao = db.uploads()
    val sent = CopyOnWriteArrayList<String>()
    var send: suspend (UploadJob) -> Unit = { }
    var synced = 0
    var started = 0
    val cancelled = mutableListOf<String>()
    val facts = mutableMapOf<String, MediaFacts>()
    val inspected = mutableListOf<String>()
    var access = PhotoAccess.ALL

    /** 저장을 일부러 실패하게 한다. */
    var failSaves = false
    val settings = FakeSettings()
    private val optional = Optional.ofNullable(preparer)
    private val transactor = Transactor { block ->
        if (failSaves) error("저장 실패")
        db.withWriteTransaction { block() }
    }
    private val starter = UploadStarter { started++ }
    val photos = object : PhotoHistorySource {
        override fun access() = access
        override fun permissions() = emptyList<String>()
        override suspend fun read(zones: List<ZoneInfo>, onProgress: (Int, Int) -> Unit) = PhotoHistory(emptyList(), 0, 0)
    }
    private val inspector = MediaInspector { uri, _ ->
        inspected += uri.toString()
        facts[uri.toString()] ?: MediaFacts()
    }
    val runner = UploadRunner(
        context, dao,
        transport = { job, onSent ->
            send(job)
            sent += job.source.open(0).use { it.readBytes().decodeToString() }
            onSent(job.request.byteSize)
        },
        posters = { _, _ -> false }, sync = { synced++ }, preparer = optional,
    )
    val registrar = UploadRegistrar(context, transactor, dao, db.sync(), db.scanItems(), inspector, settings, optional)
    val queue = UploadQueue(
        context, dao, db.scanItems(), db.sync(), db.media(), runner, starter, registrar, settings, CaptureStore(context), { cancelled += it }, optional,
    )
    val scanner = MediaScanner(context)
    val auto = AutoUploads(scanner, inspector, registrar, settings, photos, db.trips(), db.planCards(), dao, db.scanItems(), starter)

    fun file(name: String, extension: String = "jpg") =
        File(context.filesDir, "uploads/$name.$extension").apply { parentFile!!.mkdirs(); writeText(name) }

    suspend fun add(name: String, at: Long, trip: String = "t1", mime: String = "image/jpeg", preferences: UploadPreferences = settings.state.value): UploadItem {
        val file = file(name, if (mime.startsWith("video/")) "mp4" else "jpg")
        return uploadItem(trip, file, mime, sha256Hex(file), at, preferences).also { dao.save(it) }
    }

    suspend fun active() = dao.observeActive().first()

    suspend fun trip(id: String, start: LocalDate, end: LocalDate, at: GeoPoint, status: String = "ongoing") {
        db.trips().save(TripRow(id, id, status, start.toString(), end.toString(), "Asia/Tokyo", "{}"))
        db.planCards().save(
            PlanCardRow("$id-card", id, null, "sight", "planned", "card", null, null, "Asia/Tokyo", 1.0, at.lat, at.lng, 100, null, "{}"),
        )
    }

    suspend fun scanned(uri: Uri) = db.scanItems().find(uri.toString())

    override fun close() = db.close()
}

internal class FakeSettings : UploadSettings {
    override val state = MutableStateFlow(UploadPreferences())
    override suspend fun setAuto(on: Boolean) = true.also { state.value = state.value.copy(auto = on) }
    override suspend fun setPhotosWifiOnly(on: Boolean) {
        state.value = state.value.copy(photosWifiOnly = on)
    }

    override suspend fun setOriginals(policy: OriginalPolicy) {
        state.value = state.value.copy(originals = policy)
    }

    override suspend fun clear() {
        state.value = UploadPreferences()
    }
}
