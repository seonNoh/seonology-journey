package com.seonology.journey.data

import android.content.Context
import androidx.room.withTransaction
import com.seonology.journey.api.model.CalendarConnection
import com.seonology.journey.api.model.MediaItem
import com.seonology.journey.api.model.Me
import com.seonology.journey.api.model.PlanCard
import com.seonology.journey.api.model.Trip
import com.seonology.journey.api.model.TripCreateRequest
import com.seonology.journey.api.model.TripDay
import com.seonology.journey.data.local.JourneyDatabase
import com.seonology.journey.data.local.KeyValueEntity
import com.seonology.journey.data.local.MediaEntity
import com.seonology.journey.data.local.PlanCardEntity
import com.seonology.journey.data.local.TripDayEntity
import com.seonology.journey.data.local.TripEntity
import com.seonology.journey.data.remote.ApiJson
import com.seonology.journey.data.remote.JourneyApi
import com.seonology.journey.data.remote.Network
import com.seonology.journey.domain.ActiveTrip
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.flatMapLatest
import kotlinx.coroutines.flow.flowOf
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.withContext
import okhttp3.Request
import java.io.File
import java.time.LocalDate

/**
 * 서버 → Room 미러링과 Room 기반 조회.
 * 화면은 Room 만 구독하므로 비행기 모드에서도 마지막으로 받은 여정·일차·카드·바우처를 연다.
 */
class JourneyRepository(
    private val context: Context,
    private val db: JourneyDatabase,
    private val api: JourneyApi,
) {
    private val trips = db.trips()
    private val media = db.media()
    private val kv = db.kv()

    /**
     * 로그인 상태인지. 로그아웃 처리 중에 이미 나가 있던 요청의 응답이 지운 미러를 다시 채우지 않도록
     * 응답을 Room 에 쓰기 직전에 확인한다. AppContainer 가 연결한다.
     */
    var signedIn: () -> Boolean = { true }

    private fun ensureSignedIn() {
        if (!signedIn()) throw com.seonology.journey.auth.AuthRequiredException()
    }

    val tripList: Flow<List<Trip>> = trips.observeTrips().map { list -> list.map { it.decodeTrip() } }

    val selectedTripId: Flow<String?> = kv.observe(KEY_SELECTED_TRIP)
    val lastSyncedAt: Flow<Long?> = kv.observe(KEY_LAST_SYNC).map { it?.toLongOrNull() }
    val me: Flow<Me?> = kv.observe(KEY_ME).map { raw -> raw?.let { ApiJson.decodeFromString(Me.serializer(), it) } }

    fun days(tripId: String): Flow<List<TripDay>> =
        trips.observeDays(tripId).map { list -> list.map { ApiJson.decodeFromString(TripDay.serializer(), it.json) } }

    fun cards(tripId: String): Flow<List<PlanCard>> =
        trips.observeCards(tripId).map { list -> list.map { it.decodeCard() } }

    fun vouchers(tripId: String): Flow<List<LocalMedia>> =
        media.observe(tripId, "voucher").map { list -> list.map { it.toLocal() } }

    val gallery: Flow<List<LocalMedia>> = media.observeGallery().map { list -> list.map { it.toLocal() } }

    fun mapThumbnails(tripId: String) = media.observeThumbnails(tripId)

    fun selectedTrip(): Flow<Trip?> = selectedTripId.flatMapLatest { id ->
        if (id == null) flowOf(null) else tripList.map { list -> list.firstOrNull { it.id == id } }
    }

    suspend fun selectTrip(tripId: String) {
        kv.put(KeyValueEntity(KEY_SELECTED_TRIP, tripId))
        runCatching { mirrorTrip(tripId) }
    }

    suspend fun selectedTripIdNow(): String? = kv.get(KEY_SELECTED_TRIP)

    suspend fun cachedTrip(tripId: String): Trip? = trips.trip(tripId)?.decodeTrip()

    suspend fun cachedDays(tripId: String): List<TripDay> =
        trips.days(tripId).map { ApiJson.decodeFromString(TripDay.serializer(), it.json) }

    suspend fun cachedCards(tripId: String): List<PlanCard> = trips.cards(tripId).map { it.decodeCard() }

    /**
     * 내 정보·여정 목록을 받고, 활성 여정(또는 사용자가 고른 여정)의 일차·카드·바우처를 미러링한다.
     * 실패하면 예외를 그대로 던지고 Room 내용은 건드리지 않는다.
     */
    suspend fun refresh(today: LocalDate = LocalDate.now()) = withContext(Dispatchers.IO) {
        val profile = api.getMe()
        ensureSignedIn()
        kv.put(KeyValueEntity(KEY_ME, ApiJson.encodeToString(Me.serializer(), profile)))

        val all = mutableListOf<Trip>()
        var cursor: String? = null
        do {
            val page = api.listTrips(cursor = cursor)
            all += page.items
            cursor = page.nextCursor
        } while (cursor != null)
        ensureSignedIn()
        val existing = trips.trips().associateBy { it.id }
        trips.upsertTrips(all.map { it.toEntity(existing[it.id]?.mirroredAt) })

        val selected = kv.get(KEY_SELECTED_TRIP)?.takeIf { id -> all.any { it.id == id } }
        val active = ActiveTrip.select(all, today)
        val target = selected ?: active?.id
        if (target != null) {
            if (selected == null) kv.put(KeyValueEntity(KEY_SELECTED_TRIP, target))
            mirrorTrip(target)
        }
        if (active != null && active.id != target) mirrorTrip(active.id)
        kv.put(KeyValueEntity(KEY_ACTIVE_TRIP, active?.id ?: ""))
        kv.put(KeyValueEntity(KEY_LAST_SYNC, System.currentTimeMillis().toString()))
    }

    suspend fun activeTripId(): String? = kv.get(KEY_ACTIVE_TRIP)?.takeIf { it.isNotEmpty() }

    /** 한 여정의 일차·카드·바우처(원본 파일 포함)를 Room 과 앱 저장소에 둔다. */
    suspend fun mirrorTrip(tripId: String) = withContext(Dispatchers.IO) {
        val detail = api.getTrip(tripId)
        val cards = mutableListOf<PlanCard>()
        var cursor: String? = null
        do {
            val page = api.listPlanCards(tripId, cursor = cursor)
            cards += page.items
            cursor = page.nextCursor
        } while (cursor != null)
        ensureSignedIn()
        trips.upsertTrips(listOf(detail.trip.toEntity(System.currentTimeMillis())))
        trips.replaceTripContents(
            tripId,
            detail.days.map { it.toEntity() },
            cards.map { it.toEntity() },
            System.currentTimeMillis(),
        )
        mirrorVouchers(tripId)
    }

    private suspend fun mirrorVouchers(tripId: String) {
        val items = mutableListOf<MediaItem>()
        var cursor: String? = null
        do {
            val page = api.listMedia(tripId = tripId, mediaType = "voucher", cursor = cursor)
            items += page.items
            cursor = page.nextCursor
        } while (cursor != null)
        val dir = File(context.filesDir, "vouchers").apply { mkdirs() }
        val entities = items.map { item ->
            val previous = media.get(item.id)?.localPath?.takeIf { File(it).exists() }
            val local = previous ?: download(item, dir)
            item.toEntity(local)
        }
        ensureSignedIn()
        media.deleteByTrip(tripId, "voucher")
        media.upsert(entities)
    }

    /** 새 여정을 만들고 일차까지 미러링한 뒤 그 여정을 고른다. */
    suspend fun createTrip(request: TripCreateRequest): Trip = withContext(Dispatchers.IO) {
        val detail = api.createTrip(request)
        ensureSignedIn()
        trips.upsertTrips(listOf(detail.trip.toEntity(System.currentTimeMillis())))
        trips.replaceTripContents(detail.trip.id, detail.days.map { it.toEntity() }, emptyList(), System.currentTimeMillis())
        kv.put(KeyValueEntity(KEY_SELECTED_TRIP, detail.trip.id))
        detail.trip
    }

    /** 캘린더 설정 변경 응답을 저장한 내 정보에 반영한다. */
    suspend fun saveCalendarConnection(connection: CalendarConnection) = withContext(Dispatchers.IO) {
        ensureSignedIn()
        val raw = kv.get(KEY_ME) ?: return@withContext
        val me = ApiJson.decodeFromString(Me.serializer(), raw).copy(calendarConnection = connection)
        kv.put(KeyValueEntity(KEY_ME, ApiJson.encodeToString(Me.serializer(), me)))
    }

    /** 여정의 하이라이트 사진. 서버가 정한 선별 순서를 그대로 둔다. */
    suspend fun highlights(tripId: String): List<LocalMedia> = withContext(Dispatchers.IO) {
        api.listTripHighlights(tripId).map { LocalMedia(it, null) }
    }

    /** 바우처 원본을 내려받는다. 서명 URL 이므로 인증 헤더를 붙이지 않는다. */
    private fun download(item: MediaItem, dir: File): String? {
        val url = item.originalUrl ?: item.thumbLgUrl ?: return null
        val ext = when {
            item.mimeType == "application/pdf" -> "pdf"
            item.mimeType.startsWith("image/") -> item.mimeType.substringAfter('/').substringBefore(';')
            else -> "bin"
        }
        val file = File(dir, "${item.id}.$ext")
        return runCatching {
            Network.plainClient.newCall(Request.Builder().url(url).build()).execute().use { res ->
                if (!res.isSuccessful) return null
                file.outputStream().use { out -> res.body!!.byteStream().copyTo(out) }
            }
            file.absolutePath
        }.getOrNull()
    }

    /** 갤러리 목록을 받아 메타데이터만 캐시한다(사진 파일은 Coil 디스크 캐시가 맡는다). */
    suspend fun refreshGallery(
        tripId: String?,
        scene: String? = null,
        q: String? = null,
        favorite: Boolean? = null,
        collapseBursts: Boolean? = null,
    ): List<LocalMedia> = withContext(Dispatchers.IO) {
        val page = api.listMedia(
            tripId = tripId,
            scene = scene,
            q = q,
            favorite = favorite,
            collapseBursts = collapseBursts,
            limit = 200,
        )
        val photos = page.items.filter { it.mediaType.value != "voucher" }
        ensureSignedIn()
        if (scene == null && q == null && favorite == null && collapseBursts == null) {
            media.clearGallery()
            media.upsert(photos.map { it.toEntity(null) })
        }
        photos.map { LocalMedia(it, null) }
    }

    private val videoSource = VideoSource({ item, cursor ->
        api.listMedia(tripId = item.tripId, dayId = item.dayId, mediaType = "video", cursor = cursor, limit = 200)
    })

    /** 외부 플레이어로 열 동영상 원본 주소. 서명 URL 이 만료됐거나 곧 만료되면 목록을 다시 불러 새 주소를 받는다. */
    suspend fun playableVideoUrl(item: MediaItem): String? = withContext(Dispatchers.IO) {
        ensureSignedIn()
        videoSource.playableUrl(item)
    }

    /**
     * 로그아웃 때 기기에 미러링한 여정·카드·사진 목록·바우처·지도 썸네일을 지운다.
     * 아직 올라가지 않은 사진이 사라지지 않도록 업로드 대기열과 그 파일은 남긴다.
     */
    suspend fun clearLocal() = withContext(Dispatchers.IO) {
        db.withTransaction {
            trips.clearCards()
            trips.clearDays()
            trips.clearTrips()
            media.clearAll()
            media.clearThumbnails()
            kv.clear()
        }
        File(context.filesDir, "vouchers").deleteRecursively()
        File(context.filesDir, "maps").deleteRecursively()
    }

    suspend fun applyCardChange(card: PlanCard, deleted: Boolean) {
        if (deleted) trips.deleteCard(card.id) else trips.upsertCards(listOf(card.toEntity()))
    }

    companion object {
        const val KEY_SELECTED_TRIP = "selected_trip"
        const val KEY_ACTIVE_TRIP = "active_trip"
        const val KEY_LAST_SYNC = "last_sync"
        const val KEY_ME = "me"
    }
}

/** 미디어와 기기에 내려받은 원본 파일 경로. */
data class LocalMedia(val item: MediaItem, val localPath: String?)

private fun TripEntity.decodeTrip(): Trip = ApiJson.decodeFromString(Trip.serializer(), json)
private fun PlanCardEntity.decodeCard(): PlanCard = ApiJson.decodeFromString(PlanCard.serializer(), json)
private fun MediaEntity.toLocal(): LocalMedia =
    LocalMedia(ApiJson.decodeFromString(MediaItem.serializer(), json), localPath)

private fun Trip.toEntity(mirroredAt: Long?) = TripEntity(
    id = id,
    status = status.value,
    startDate = startDate,
    endDate = endDate,
    json = ApiJson.encodeToString(Trip.serializer(), this),
    mirroredAt = mirroredAt,
)

private fun TripDay.toEntity() = TripDayEntity(
    id = id,
    tripId = tripId,
    dayNumber = dayNumber,
    travelDate = travelDate,
    json = ApiJson.encodeToString(TripDay.serializer(), this),
)

private fun PlanCard.toEntity() = PlanCardEntity(
    id = id,
    tripId = tripId,
    dayId = dayId,
    category = category.value,
    sortOrder = sortOrder,
    startAt = startAt,
    json = ApiJson.encodeToString(PlanCard.serializer(), this),
)

private fun MediaItem.toEntity(localPath: String?) = MediaEntity(
    id = id,
    tripId = tripId,
    cardId = cardId,
    mediaType = mediaType.value,
    takenAt = takenAt ?: createdAt,
    json = ApiJson.encodeToString(MediaItem.serializer(), this),
    localPath = localPath,
)
