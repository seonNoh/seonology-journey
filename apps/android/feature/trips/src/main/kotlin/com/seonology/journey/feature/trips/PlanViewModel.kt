package com.seonology.journey.feature.trips

import android.content.Context
import android.graphics.Bitmap
import android.net.Uri
import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.seonology.journey.api.model.CountryCode
import com.seonology.journey.api.model.LodgingDetails
import com.seonology.journey.api.model.MediaItem
import com.seonology.journey.api.model.MediaType
import com.seonology.journey.api.model.PlanCard
import com.seonology.journey.api.model.Trip
import com.seonology.journey.api.model.TripDay
import com.seonology.journey.api.model.VoucherDraft
import com.seonology.journey.core.database.MediaDao
import com.seonology.journey.core.database.OutboxDao
import com.seonology.journey.core.database.PlanCardDao
import com.seonology.journey.core.database.PrivateZoneDao
import com.seonology.journey.core.database.TrackDao
import com.seonology.journey.core.database.TrackPointDao
import com.seonology.journey.core.database.TripDao
import com.seonology.journey.core.database.TripDayDao
import com.seonology.journey.core.database.UserSettingsDao
import com.seonology.journey.core.model.Uuid7
import com.seonology.journey.core.network.ApiFailure
import com.seonology.journey.core.network.ApiJson
import com.seonology.journey.core.network.JourneyApi
import com.seonology.journey.core.sync.Edits
import com.seonology.journey.core.sync.SyncEngine
import com.seonology.journey.core.sync.SyncTrigger
import dagger.assisted.Assisted
import dagger.assisted.AssistedFactory
import dagger.assisted.AssistedInject
import dagger.hilt.android.lifecycle.HiltViewModel
import dagger.hilt.android.qualifiers.ApplicationContext
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.collectLatest
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.flatMapLatest
import kotlinx.coroutines.flow.flowOn
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.flow.stateIn
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.jsonObject
import okhttp3.MediaType.Companion.toMediaTypeOrNull
import okhttp3.MultipartBody
import okhttp3.RequestBody.Companion.toRequestBody
import java.io.File
import java.io.FileNotFoundException
import java.io.IOException
import javax.inject.Inject

/** 카드에 붙은 예약표. [saved]이면 인터넷이 없어도 열린다. */
data class Voucher(val item: MediaItem, val saved: Boolean, val loading: Boolean = false)

data class PlanState(
    val trip: Trip?,
    val days: List<TripDay> = emptyList(),
    val items: List<PlanItem> = emptyList(),
    /** 카드의 ID로 찾는 예약표 */
    val vouchers: Map<String, List<Voucher>> = emptyMap(),
    val problems: List<Problem> = emptyList(),
    val online: Boolean = true,
    val waiting: Int = 0,
    /** 두 사람의 이동 경로 */
    val lines: List<MapLine> = emptyList(),
    /** 임시 ID로 고른 카드를 전송된 뒤에도 찾는다. */
    val aliases: Map<String, String> = emptyMap(),
) {
    fun find(cardId: String?): PlanItem? = cardId?.let { id -> items.find { it.card.id == (aliases[id] ?: id) } }
}

enum class SearchKind { PLACE, LODGING, DEPARTURE, ARRIVAL }

sealed interface SearchResult {
    data class Found(val places: List<FoundPlace>) : SearchResult
    data object Offline : SearchResult
    data object Failed : SearchResult
}

/** 장소, 숙소, 역 검색. 결과는 카드 입력의 칸으로 바꿔 돌려준다. */
class PlaceSearch @Inject constructor(private val api: JourneyApi) {
    suspend fun run(kind: SearchKind, query: String, countries: List<String>, language: String): SearchResult = try {
        // 여행의 국가가 하나일 때만 좁힌다. 두 나라를 오가는 여행은 모두 찾는다.
        val country = countries.singleOrNull()?.takeIf { it == CountryCode.KR.value || it == CountryCode.JP.value }
        SearchResult.Found(
            when (kind) {
                SearchKind.PLACE -> api.searchPlaces(language, query, country, limit = LIMIT).items.map {
                    FoundPlace(it.id, it.provider, it.name, it.nameLocal, it.address, it.geom?.lat, it.geom?.lng, it.phone, it.countryCode.value)
                }
                SearchKind.LODGING -> api.searchLodging(language, query, country, limit = LIMIT).items.map {
                    val details = it.details?.let { found -> ApiJson.encodeToJsonElement(LodgingDetails.serializer(), found).jsonObject } ?: JsonObject(emptyMap())
                    FoundPlace(it.id, it.provider, it.name, it.nameLocal, it.address, it.geom?.lat, it.geom?.lng, it.phone, it.countryCode.value, details)
                }
                SearchKind.DEPARTURE, SearchKind.ARRIVAL -> api.searchStations(query, country, limit = LIMIT).items.map {
                    FoundPlace(it.id, it.provider, it.name, it.nameLocal, lat = it.geom?.lat, lng = it.geom?.lng, country = it.countryCode.value)
                }
            },
        )
    } catch (e: CancellationException) {
        throw e
    } catch (e: Exception) {
        if (ApiFailure.from(e) == ApiFailure.Offline) SearchResult.Offline else SearchResult.Failed
    }

    private companion object {
        const val LIMIT = 20
    }
}

sealed interface VoucherRead {
    data class Draft(val draft: VoucherDraft) : VoucherRead
    data object Offline : VoucherRead
    data object Unreadable : VoucherRead
}

/** 고른 PDF나 사진을 서버에 보내 예약 내용을 읽는다. 원본은 서버가 여행의 예약표로 저장한다. */
class VoucherReader @Inject constructor(@ApplicationContext private val context: Context, private val api: JourneyApi) {
    suspend fun read(tripId: String, uri: Uri): VoucherRead = try {
        val mime = context.contentResolver.getType(uri) ?: "application/pdf"
        val bytes = withContext(Dispatchers.IO) {
            val size = context.contentResolver.openAssetFileDescriptor(uri, "r")?.use { it.length } ?: 0
            if (size > MAX_BYTES) null else context.contentResolver.openInputStream(uri)?.use { it.readBytes() }
        }
        if (bytes == null) {
            VoucherRead.Unreadable
        } else {
            // 휴대폰의 파일 이름은 보내지 않는다.
            val part = MultipartBody.Part.createFormData("file", "voucher.${VoucherFiles.extension(mime)}", bytes.toRequestBody(mime.toMediaTypeOrNull()))
            VoucherRead.Draft(api.parseVoucher(tripId, part))
        }
    } catch (e: CancellationException) {
        throw e
    } catch (_: FileNotFoundException) {
        VoucherRead.Unreadable
    } catch (_: SecurityException) {
        VoucherRead.Unreadable
    } catch (_: IOException) {
        VoucherRead.Offline
    } catch (e: Exception) {
        if (ApiFailure.from(e) == ApiFailure.Offline) VoucherRead.Offline else VoucherRead.Unreadable
    }

    private companion object {
        /** 서버가 받는 파일의 기본 상한(`JOURNEY_MAX_UPLOAD_BYTES`) */
        const val MAX_BYTES = 50L shl 20
    }
}

@OptIn(ExperimentalCoroutinesApi::class)
@HiltViewModel(assistedFactory = PlanViewModel.Factory::class)
class PlanViewModel @AssistedInject constructor(
    @Assisted private val openedId: String,
    trips: TripDao,
    days: TripDayDao,
    cards: PlanCardDao,
    media: MediaDao,
    outbox: OutboxDao,
    tracks: TrackDao,
    points: TrackPointDao,
    zones: PrivateZoneDao,
    settings: UserSettingsDao,
    selection: TripSelection,
    val undo: UndoQueue,
    private val problems: Problems,
    private val engine: SyncEngine,
    private val trigger: SyncTrigger,
    private val files: VoucherFiles,
    private val links: VoucherLinks,
    private val snapshots: MapSnapshots,
    private val places: PlaceSearch,
    private val reader: VoucherReader,
    private val locator: Locator,
    connection: Connection,
) : ViewModel() {
    @AssistedFactory
    interface Factory {
        fun create(tripId: String): PlanViewModel
    }

    private val tripId = engine.current(openedId)
    private val trip = tripId.flatMapLatest { trips.observe(it) }.map { row -> row?.let { decode<Trip>(it.payload) } }
    private val tripDays = tripId.flatMapLatest { days.observe(it) }.map { rows -> rows.mapNotNull { decode<TripDay>(it.payload) } }
    private val items = combine(tripId.flatMapLatest { cards.observe(it) }, undo.hidden) { rows, hidden ->
        rows.filter { it.id !in hidden }.mapNotNull { row -> decode<PlanCard>(row.payload)?.let { PlanItem(it, json(row.payload)) } }
    }
    private val voucherItems = tripId.flatMapLatest { media.observe(it) }
        .map { rows -> rows.filter { it.mediaType == MediaType.VOUCHER.value }.mapNotNull { decode<MediaItem>(it.payload) } }
        .distinctUntilChanged()

    /** 받는 중인 예약표. 끝나면 저장 여부를 다시 확인하도록 값이 바뀐다. */
    private val loading = MutableStateFlow<Set<String>>(emptySet())
    private val vouchers = combine(voucherItems, loading) { items, loading ->
        items.filter { it.cardId != null }.map { Voucher(it, files.saved(it.id) != null, it.id in loading) }.groupBy { it.item.cardId!! }
    }

    private val lines = combine(
        tripId.flatMapLatest { tracks.observe(it) }, tripId.flatMapLatest { points.observe(it) }, settings.observe().map { it?.id }.distinctUntilChanged(),
        zones.observeAll(), combine(trip.map { it?.timezone }.distinctUntilChanged(), tripDays) { timezone, days -> timezone to days },
    ) { tracks, points, me, zones, (timezone, days) -> TripTracks.lines(tracks, points, me, zones, days, timezone) }.distinctUntilChanged()

    val state: StateFlow<PlanState?> = combine(
        combine(trip, tripDays, items, vouchers, lines) { trip, days, items, vouchers, lines -> PlanState(trip, days, items, vouchers, lines = lines) },
        combine(problems.all, tripId) { all, id -> all.filter { it.tripId == id } },
        connection.online,
        outbox.observeWaiting(),
        engine.idAliases,
    ) { plan, problems, online, waiting, aliases -> plan.copy(problems = problems, online = online, waiting = waiting, aliases = aliases) }
        .flowOn(Dispatchers.Default)
        .stateIn(viewModelScope, SharingStarted.WhileSubscribed(5_000), null)

    private val _location = MutableStateFlow<Pair<Double, Double>?>(null)
    val location: StateFlow<Pair<Double, Double>?> = _location

    init {
        selection.select(openedId)
        viewModelScope.launch { voucherItems.collect { links.apply(it) } }
        // 연결되어 있을 때 이 여행의 예약표를 받아 두어 인터넷이 없어도 열게 한다.
        viewModelScope.launch {
            combine(connection.online, voucherItems) { online, items -> if (online) items.filter { it.cardId != null } else emptyList() }
                .distinctUntilChanged()
                .collectLatest { items -> items.filter { files.saved(it.id) == null }.forEach { fetch(it) } }
        }
    }

    private suspend fun fetch(item: MediaItem): File? {
        loading.update { it + item.id }
        return try {
            files.fetch(item)
        } finally {
            loading.update { it - item.id }
        }
    }

    suspend fun voucherFile(voucher: Voucher): File? = files.saved(voucher.item.id) ?: fetch(voucher.item)

    /** 일정에 위치가 하나도 없을 때 지도를 현재 위치에서 시작한다. 권한을 새로 묻지는 않는다. */
    fun locate() = viewModelScope.launch { locator.current()?.let { _location.value = it.latitude to it.longitude } }

    fun snapshot(): File? = state.value?.trip?.let { snapshots.find(it.id) }

    fun saveSnapshot(bitmap: Bitmap) {
        val id = state.value?.trip?.id ?: return
        viewModelScope.launch { snapshots.save(id, bitmap) }
    }

    suspend fun search(kind: SearchKind, query: String, language: String): SearchResult =
        places.run(kind, query.trim(), state.value?.trip?.countries.orEmpty(), language)

    suspend fun readVoucher(uri: Uri): VoucherRead {
        val current = state.value?.trip?.takeIf { it.onServer } ?: return VoucherRead.Offline
        return reader.read(current.id, uri)
    }

    /** 저장한 카드의 ID. 고칠 때는 [before]와 달라진 칸만 보낸다. [mediaId]는 방금 읽은 예약표이다. */
    fun save(cardId: String?, before: CardForm, form: CardForm, zone: String, mediaId: String?): String {
        val id = cardId ?: Uuid7.next()
        viewModelScope.launch {
            if (cardId == null) {
                engine.save(Edits.createCard(tripId.first(), form.created(zone), id))
            } else {
                val changes = form.changes(before, zone)
                if (changes.isNotEmpty()) engine.save(Edits.updateCard(id, changes))
            }
            if (mediaId != null) {
                links.add(mediaId, id)
                links.apply(voucherItems.first())
            }
            trigger.request()
        }
        return id
    }

    fun delete(card: PlanCard) = undo.defer(RemovedKind.CARD, card.id, card.title) {
        engine.save(Edits.deleteCard(card.id))
        trigger.request()
    }

    fun choose(problem: Problem, keepMine: Boolean) = viewModelScope.launch { problems.choose(problem, keepMine) }
    fun discard(problem: Problem) = viewModelScope.launch { problems.discard(problem) }
    fun resend(problem: Problem) = viewModelScope.launch { problems.resend(problem) }
}
