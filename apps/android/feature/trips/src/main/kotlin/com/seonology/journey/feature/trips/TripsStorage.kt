package com.seonology.journey.feature.trips

import android.content.Context
import android.content.SharedPreferences
import android.graphics.Bitmap
import androidx.core.content.edit
import com.seonology.journey.api.model.MediaItem
import com.seonology.journey.api.model.Trip
import com.seonology.journey.core.database.OutboxDao
import com.seonology.journey.core.database.TripDao
import com.seonology.journey.core.database.TripRow
import com.seonology.journey.core.model.ActiveTrip
import com.seonology.journey.core.network.ApiJson
import com.seonology.journey.core.network.JourneyApi
import com.seonology.journey.core.network.PlainClient
import com.seonology.journey.core.network.pages
import com.seonology.journey.core.sync.Edits
import com.seonology.journey.core.sync.SyncEngine
import com.seonology.journey.core.sync.SyncTrigger
import dagger.hilt.android.qualifiers.ApplicationContext
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.firstOrNull
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.flow.mapNotNull
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.JsonObject
import okhttp3.OkHttpClient
import okhttp3.Request
import retrofit2.HttpException
import java.io.File
import java.io.IOException
import java.time.LocalDate
import java.util.concurrent.TimeUnit
import javax.inject.Inject
import javax.inject.Singleton

private fun preferences(context: Context): SharedPreferences = context.getSharedPreferences("journey_trips", Context.MODE_PRIVATE)

/** 「보는 중」인 여행. 촬영한 사진을 넣을 여행처럼 다른 화면도 이 값을 쓴다. */
@Singleton
class TripSelection @Inject constructor(@ApplicationContext context: Context, trips: TripDao, engine: SyncEngine) {
    private val preferences = preferences(context)
    private val _selected = MutableStateFlow(preferences.getString(KEY, null))

    /** 사용자가 마지막으로 연 여행. 고른 적이 없으면 null이다. */
    val selected: StateFlow<String?> = _selected.asStateFlow()

    /** 고른 여행이 없거나 지워졌으면 진행 중이거나 가장 가까운 여행을 쓴다. */
    val active: Flow<TripRow?> = combine(trips.observeAll(), selected) { rows, id ->
        val dated = rows.filter { TripForm.date(it.startDate) != null && TripForm.date(it.endDate) != null }
        rows.find { it.id == id } ?: ActiveTrip.select(dated, LocalDate.now())
    }

    init {
        // 인터넷 없이 만든 여행이 전송되면 서버의 ID로 바꾼다.
        CoroutineScope(SupervisorJob() + Dispatchers.Default).launch {
            engine.idAliases.collect { aliases -> aliases[_selected.value]?.let(::select) }
        }
    }

    fun select(tripId: String) {
        _selected.value = tripId
        preferences.edit { putString(KEY, tripId) }
    }

    internal fun clear() {
        _selected.value = null
        preferences.edit { remove(KEY) }
    }

    private companion object {
        const val KEY = "selected"
    }
}

/** 임시 ID로 연 화면이 읽을 ID. 여행이나 카드가 전송되면 서버의 ID로 바뀐다. */
internal fun SyncEngine.current(id: String): Flow<String> = idAliases.map { it[id] ?: id }.distinctUntilChanged()

@Serializable
data class DeletedTrip(val id: String, val title: String, val startDate: String, val endDate: String, val deletedAt: Long)

/**
 * 여행 삭제와 복원. 서버에는 휴지통 목록이 없으므로 이 휴대폰에서 지운 여행만 기억한다.
 * 서버는 지운 여행을 30일 동안 보관한다.
 */
@Singleton
class TripTrash @Inject constructor(
    @ApplicationContext context: Context,
    private val engine: SyncEngine,
    private val api: JourneyApi,
    private val outbox: OutboxDao,
    private val undo: UndoQueue,
    private val trigger: SyncTrigger,
    private val connection: Connection,
) {
    private val preferences = preferences(context)
    private val _deleted = MutableStateFlow(load())

    /** 최근에 지운 것부터 */
    val deleted: StateFlow<List<DeletedTrip>> = _deleted.asStateFlow()

    /**
     * 휴지통으로 옮기고 되돌리기 알림을 띄운다.
     * 인터넷이 없거나 서버가 아직 모르는 여행은 복원을 요청할 수 없으므로, 되돌리기 시간이 지난 뒤에 지운다.
     */
    suspend fun delete(trip: Trip) {
        if (trip.onServer && connection.now()) {
            remove(trip)
            undo.done(RemovedKind.TRIP, trip.id, trip.title) { restore(trip.id) }
        } else {
            undo.defer(RemovedKind.TRIP, trip.id, trip.title) { remove(trip) }
        }
    }

    private suspend fun remove(trip: Trip) {
        engine.save(Edits.deleteTrip(trip.id))
        if (trip.onServer) save(listOf(DeletedTrip(trip.id, trip.title, trip.startDate, trip.endDate, System.currentTimeMillis())) + _deleted.value)
        trigger.request()
    }

    /** 복원했으면 true. 삭제 요청이 서버에 닿기 전이면 닿을 때까지 기다린다. */
    suspend fun restore(tripId: String): Boolean {
        repeat(WAIT_SECONDS) {
            if (outbox.forEntity(tripId).none { it.method == "DELETE" }) return request(tripId)
            delay(1_000)
        }
        return false
    }

    private suspend fun request(tripId: String): Boolean {
        val restored = runCatching { api.restoreTrip(tripId) }.isSuccess
        if (restored) {
            save(_deleted.value.filter { it.id != tripId })
            trigger.request() // 여행과 일정은 동기화로 돌아온다
        }
        return restored
    }

    private fun save(trips: List<DeletedTrip>) {
        val kept = recent(trips).distinctBy { it.id }
        _deleted.value = kept
        preferences.edit { putString(KEY, ApiJson.encodeToString(kept)) }
    }

    private fun load(): List<DeletedTrip> = recent(preferences.getString(KEY, null)?.let { decode<List<DeletedTrip>>(it) }.orEmpty())

    private fun recent(trips: List<DeletedTrip>) = trips.filter { it.deletedAt > System.currentTimeMillis() - TimeUnit.DAYS.toMillis(KEPT_DAYS) }

    internal fun clear() {
        _deleted.value = emptyList()
        preferences.edit { remove(KEY) }
    }

    companion object {
        const val KEPT_DAYS = 30L
        private const val WAIT_SECONDS = 10
        private const val KEY = "deleted"
    }
}

/** 예약표 원본. 인터넷이 없어도 열 수 있게 `files/vouchers/{사진 번호}.{확장자}`에 받아 둔다. */
class VoucherFiles @Inject constructor(
    @ApplicationContext private val context: Context,
    @PlainClient private val client: OkHttpClient,
    private val api: JourneyApi,
) {
    private val folder get() = File(context.filesDir, FOLDER)

    fun saved(mediaId: String): File? = folder.listFiles { file -> file.nameWithoutExtension == mediaId && file.extension != PART }?.firstOrNull()

    /** 저장된 파일이 없으면 받는다. 서명 주소가 만료됐으면 목록에서 새 주소를 찾는다. 받지 못하면 null이다. */
    suspend fun fetch(item: MediaItem): File? = withContext(Dispatchers.IO) {
        saved(item.id)?.let { return@withContext it }
        item.originalUrl?.let { url -> download(url, item) } ?: fresh(item)?.originalUrl?.let { url -> download(url, item) }
    }

    private suspend fun fresh(item: MediaItem): MediaItem? = try {
        pages({ it.nextCursor }) { cursor -> api.listMedia(tripId = item.tripId, mediaType = "voucher", cursor = cursor) }
            .mapNotNull { page -> page.items.find { it.id == item.id } }
            .firstOrNull()
    } catch (_: IOException) {
        null
    } catch (_: HttpException) {
        null
    }

    /** 받다가 끊긴 파일을 완성된 파일로 보지 않도록 다 받은 뒤에 이름을 바꾼다. */
    private fun download(url: String, item: MediaItem): File? {
        folder.mkdirs()
        val part = File(folder, "${item.id}.$PART")
        val target = File(folder, "${item.id}.${extension(item.mimeType)}")
        return try {
            client.newCall(Request.Builder().url(url).build()).execute().use { response ->
                if (!response.isSuccessful) return null
                part.outputStream().use { out -> response.body.byteStream().use { it.copyTo(out) } }
            }
            target.takeIf { part.renameTo(it) }
        } catch (_: IOException) {
            part.delete()
            null
        }
    }

    companion object {
        internal const val FOLDER = "vouchers"
        private const val PART = "part"

        internal fun extension(mime: String): String = when {
            mime == "application/pdf" -> "pdf"
            mime.startsWith("image/") -> mime.substringAfter('/').substringBefore(';').filter { it.isLetterOrDigit() }.ifEmpty { "bin" }
            else -> "bin"
        }
    }
}

/**
 * 예약표에서 만든 카드에 원본을 붙이는 일. 원본은 서버에 먼저 저장되고 휴대폰에는 동기화로 들어오므로,
 * 들어올 때까지 짝을 기억해 둔다. 앱이 꺼져도 남는다.
 */
class VoucherLinks @Inject constructor(@ApplicationContext context: Context, private val engine: SyncEngine, private val trigger: SyncTrigger) {
    private val preferences = context.getSharedPreferences(FILE, Context.MODE_PRIVATE)

    fun add(mediaId: String, cardId: String) = preferences.edit { putString(mediaId, cardId) }

    /** 휴대폰에 들어온 예약표 가운데 기다리던 것을 카드에 붙인다. */
    suspend fun apply(media: List<MediaItem>) {
        for (item in media) {
            val cardId = preferences.getString(item.id, null) ?: continue
            if (item.cardId != cardId) engine.save(Edits.updateMedia(item.id, JsonObject(mapOf("card_id" to text(cardId)))))
            preferences.edit { remove(item.id) }
            trigger.request()
        }
    }

    internal fun clear() = preferences.edit { clear() }

    private companion object {
        const val FILE = "journey_voucher_links"
    }
}

/** 인터넷이 없을 때 보여 줄 지도 그림. 여행마다 마지막으로 그린 지도 한 장 */
class MapSnapshots @Inject constructor(@ApplicationContext private val context: Context) {
    fun find(tripId: String): File? = file(tripId).takeIf { it.exists() }

    suspend fun save(tripId: String, bitmap: Bitmap): Unit = withContext(Dispatchers.IO) {
        val target = file(tripId)
        target.parentFile?.mkdirs()
        val _ = runCatching { target.outputStream().use { bitmap.compress(Bitmap.CompressFormat.PNG, 100, it) } }
    }

    private fun file(tripId: String) = File(File(context.filesDir, FOLDER), "$tripId.png")

    internal companion object {
        const val FOLDER = "trip-maps"
    }
}

/** 로그아웃할 때 `:app`의 `SessionSteps.clearData`가 부른다. DB 밖에 둔 여행 자료를 지운다. */
class TripsLocalData @Inject constructor(
    @ApplicationContext private val context: Context,
    private val selection: TripSelection,
    private val trash: TripTrash,
    private val links: VoucherLinks,
) {
    suspend fun clear() = withContext(Dispatchers.IO) {
        selection.clear()
        trash.clear()
        links.clear()
        listOf(VoucherFiles.FOLDER, MapSnapshots.FOLDER).forEach { File(context.filesDir, it).deleteRecursively() }
    }
}
