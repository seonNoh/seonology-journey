package com.seonology.journey.feature.places.detail

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.seonology.journey.api.model.MediaItem
import com.seonology.journey.api.model.PlaceDetail
import com.seonology.journey.api.model.SavedPlace
import com.seonology.journey.api.model.Transaction
import com.seonology.journey.api.model.Visit
import com.seonology.journey.api.model.VisitDish
import com.seonology.journey.api.model.WishPlace
import com.seonology.journey.core.database.PlaceSummary
import com.seonology.journey.core.database.VisitDishRow
import com.seonology.journey.core.database.VisitRow
import com.seonology.journey.core.database.VisitSpent
import com.seonology.journey.core.database.WishPlaceRow
import com.seonology.journey.core.model.Money
import com.seonology.journey.core.model.PlaceText
import com.seonology.journey.core.network.ApiFailure
import com.seonology.journey.core.network.patchBody
import com.seonology.journey.core.sync.PlaceEdits
import com.seonology.journey.feature.places.PlacesRepository
import com.seonology.journey.feature.places.list.decode
import com.seonology.journey.feature.places.list.saved
import dagger.assisted.Assisted
import dagger.assisted.AssistedFactory
import dagger.assisted.AssistedInject
import dagger.hilt.android.lifecycle.HiltViewModel
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.channels.BufferOverflow
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.SharedFlow
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asSharedFlow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.flatMapLatest
import kotlinx.coroutines.flow.stateIn
import kotlinx.coroutines.launch
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlin.math.roundToLong

/** 한 사람의 별점 평균과 마지막 재방문 의사 */
data class PersonRating(val mine: Boolean, val average: Double?, val again: Int?)

/** 여러 번 먹은 같은 메뉴. 이름은 공백과 기호, 대소문자를 빼고 비교한다. */
data class DishTotal(val name: String, val nameKo: String?, val times: Int, val price: Money?, val liked: Int, val disliked: Int)

data class VisitEntry(val id: String, val visitedOn: String, val visit: Visit?, val dishes: List<VisitDish>, val spentMinorJpy: Long?) {
    fun stars(me: String?, mine: Boolean): Int? = visit?.ratings?.find { (it.userSub == me) == mine }?.stars
}

/** 방문에서 구한 값. 모두 휴대폰의 자료로 계산하므로 인터넷이 없어도 같다. */
data class PlaceFigures(
    val visits: List<VisitEntry> = emptyList(),
    val dishes: List<DishTotal> = emptyList(),
    val people: List<PersonRating> = emptyList(),
    val spentMinorJpy: Long? = null,
    val perPersonMinorJpy: Long? = null,
) {
    companion object {
        fun of(rows: List<VisitRow>, dishes: List<VisitDishRow>, spent: List<VisitSpent>, me: String?): PlaceFigures {
            val amounts = spent.associate { it.visitId to it.spentMinorJpy }
            val decoded = dishes.mapNotNull { decode<VisitDish>(it.payload) }
            val byVisit = decoded.groupBy { it.visitId }
            val visits = rows.map { VisitEntry(it.id, it.visitedOn, decode<Visit>(it.payload), byVisit[it.id].orEmpty(), amounts[it.id]) }
            // 거래가 연결되지 않은 방문은 쓴 돈을 모르므로 1인 금액의 사람 수에도 넣지 않는다.
            val paid = visits.filter { it.spentMinorJpy != null }
            val total = paid.sumOf { it.spentMinorJpy ?: 0 }
            val heads = paid.sumOf { (it.visit?.visitors?.size ?: 0).coerceAtLeast(1) }
            return PlaceFigures(
                visits, totals(decoded), people(visits, me), total.takeIf { paid.isNotEmpty() },
                if (paid.isEmpty()) null else (total.toDouble() / heads).roundToLong(),
            )
        }

        /** 좋았던 메뉴, 자주 먹은 메뉴 순서. [dishes]는 최근 방문부터 들어 있어 첫 값의 이름과 가격이 가장 새롭다. */
        private fun totals(dishes: List<VisitDish>): List<DishTotal> = dishes.groupBy { PlaceText.searchable(it.name).ifEmpty { it.name } }.values.map { same ->
            DishTotal(
                name = same.first().name, nameKo = same.firstNotNullOfOrNull { it.nameKo }, times = same.size,
                price = same.firstNotNullOfOrNull { it.price }?.let { Money(it.minor, it.currency) },
                liked = same.flatMap { it.likedBy }.distinct().size, disliked = same.flatMap { it.dislikedBy }.distinct().size,
            )
        }.sortedWith(compareByDescending<DishTotal> { it.liked - it.disliked }.thenByDescending { it.times })

        private fun people(visits: List<VisitEntry>, me: String?): List<PersonRating> = listOf(true, false).mapNotNull { mine ->
            val ratings = visits.mapNotNull { entry -> entry.visit?.ratings?.find { (it.userSub == me) == mine } }
            val stars = ratings.mapNotNull { it.stars }
            val again = ratings.firstNotNullOfOrNull { it.again } // 최근 방문의 값
            if (stars.isEmpty() && again == null) null else PersonRating(mine, if (stars.isEmpty()) null else stars.average(), again)
        }
    }
}

/** 온라인에서만 받는 값. 화면을 닫으면 사라진다. */
data class OnlineInfo(
    val media: List<MediaItem> = emptyList(),
    val transactions: List<Transaction> = emptyList(),
    val outside: OutsideInfo = OutsideInfo(),
) {
    /** 거래와 외부 값이 로그에 남지 않게 한다. */
    override fun toString() = "OnlineInfo"
}

data class PlaceDetailState(
    /** 휴대폰에도 서버에도 없으면 null이다. */
    val place: SavedPlace? = null,
    val alias: String? = null,
    val memo: String? = null,
    val me: String? = null,
    val wish: WishPlace? = null,
    val figures: PlaceFigures = PlaceFigures(),
    val online: OnlineInfo? = null,
    val loading: Boolean = false,
    val failure: ApiFailure? = null,
    val problems: List<PlaceProblem> = emptyList(),
) {
    val liked: Boolean get() = wish != null && (me == null || me in wish.likedBy)
    val likedByPartner: Boolean get() = wish?.likedBy.orEmpty().any { it != me }
}

enum class PlaceNotice { WISHED, UNWISHED, DISMISSED, DISMISS_FAILED }

@OptIn(ExperimentalCoroutinesApi::class)
@HiltViewModel(assistedFactory = PlaceDetailViewModel.Factory::class)
class PlaceDetailViewModel @AssistedInject constructor(
    @Assisted private val opened: String,
    private val repository: PlacesRepository,
    private val problems: PlaceProblems,
    ids: PlaceIds,
) : ViewModel() {
    @AssistedFactory
    interface Factory {
        fun create(id: String): PlaceDetailViewModel
    }

    private data class Loaded(val detail: PlaceDetail? = null, val loading: Boolean = true, val failure: ApiFailure? = null) {
        override fun toString() = "Loaded($loading)"
    }

    private data class Local(val summary: PlaceSummary?, val wish: WishPlaceRow?, val figures: PlaceFigures, val me: String?, val dishIds: Set<String>)

    private val id = ids.current(opened)
    private val loaded = MutableStateFlow(Loaded())
    private val _notices = MutableSharedFlow<PlaceNotice>(extraBufferCapacity = 1, onBufferOverflow = BufferOverflow.DROP_OLDEST)
    val notices: SharedFlow<PlaceNotice> = _notices.asSharedFlow()

    val state: StateFlow<PlaceDetailState?> = id.flatMapLatest { id ->
        combine(local(id), loaded, problems.all) { local, loaded, problems -> shown(id, local, loaded, problems) }
    }.stateIn(viewModelScope, SharingStarted.WhileSubscribed(5_000), null)

    init {
        refresh()
    }

    private fun local(id: String): Flow<Local> {
        val figures = combine(repository.visits(id), repository.placeDishes(id), repository.spent(id), repository.me) { visits, dishes, spent, me ->
            Triple(PlaceFigures.of(visits, dishes, spent, me), me, dishes.mapTo(mutableSetOf()) { it.id })
        }
        return combine(repository.place(id), repository.wish(id), figures) { summary, wish, (figures, me, dishIds) -> Local(summary, wish, figures, me, dishIds) }
    }

    /** 휴대폰의 값을 먼저 쓴다. 추천에서 연 장소처럼 휴대폰에 없는 장소만 응답의 값으로 보여 준다. */
    private fun shown(id: String, local: Local, loaded: Loaded, problems: List<PlaceProblem>): PlaceDetailState {
        val place = local.summary?.saved() ?: loaded.detail?.place
        val related = buildSet {
            add(id)
            local.wish?.let { add(it.id) }
            local.figures.visits.forEach { add(it.id) }
            addAll(local.dishIds)
        }
        return PlaceDetailState(
            place = place,
            alias = if (local.summary != null) local.summary.alias else place?.alias,
            memo = if (local.summary != null) local.summary.memo else place?.memo,
            me = local.me,
            wish = local.wish?.let { decode<WishPlace>(it.payload) },
            figures = local.figures,
            online = loaded.detail?.let { OnlineInfo(it.media, it.transactions, it.outside()) },
            loading = loaded.loading,
            failure = loaded.failure,
            problems = problems.filter { it.id in related },
        )
    }

    /** 사진, 거래, 외부 값을 받는다. 실패해도 휴대폰에 있는 내용은 그대로 보인다. */
    fun refresh() = act {
        loaded.value = loaded.value.copy(loading = true, failure = null)
        repository.detail(id.first()).fold(
            { loaded.value = Loaded(it, loading = false) },
            { loaded.value = loaded.value.copy(loading = false, failure = ApiFailure.from(it)) },
        )
    }

    /**
     * 내 찜을 켜거나 끈다. 상대도 찜한 곳이면 내 찜만 빼고, 나만 찜한 곳이면 찜을 지운다.
     * 여행과 이유가 적힌 찜은 지웠다가 되돌릴 수 있도록 [restoreWish]가 같은 내용으로 다시 만든다.
     */
    fun toggleWish() = act {
        val now = state.value ?: return@act
        val place = now.place ?: return@act
        val wish = now.wish
        when {
            wish == null -> repository.addWish(place)
            !now.liked -> repository.save(PlaceEdits.likeWish(wish.id, true))
            now.likedByPartner -> repository.save(PlaceEdits.likeWish(wish.id, false))
            else -> {
                removed = wish
                repository.save(PlaceEdits.deleteWish(wish.id))
            }
        }
        _notices.emit(if (now.liked) PlaceNotice.UNWISHED else PlaceNotice.WISHED)
    }

    private var removed: WishPlace? = null

    /** 방금 뺀 내 찜을 되돌린다. */
    fun restoreWish() = act {
        val before = removed
        removed = null
        val wish = state.value?.wish
        if (before == null) {
            if (wish != null) repository.save(PlaceEdits.likeWish(wish.id, true))
            return@act
        }
        val fields = listOfNotNull(
            before.tripId?.let { "trip_id" to JsonPrimitive(it) }, before.reason?.let { "reason" to JsonPrimitive(it) },
            before.sourceUrl?.let { "source_url" to JsonPrimitive(it) },
        )
        repository.save(PlaceEdits.createWish(before.placeId, state.value?.me, patchBody(*fields.toTypedArray())))
    }

    /** 달라진 칸만 보낸다. 상대가 다른 칸을 고쳤으면 두 변경이 모두 남는다. */
    fun saveProfile(alias: String, memo: String) = act {
        val now = state.value ?: return@act
        val place = now.place ?: return@act
        val fields = profileChanges(now.alias, now.memo, alias, memo) ?: return@act
        val id = id.first()
        if (repository.place(id).first() == null) repository.remember(place)
        repository.save(PlaceEdits.updateProfile(id, fields))
    }

    fun dismiss() = act {
        val done = repository.dismiss(id.first()).isSuccess
        _notices.emit(if (done) PlaceNotice.DISMISSED else PlaceNotice.DISMISS_FAILED)
    }

    fun choose(problem: PlaceProblem, keepMine: Boolean) = act { problems.choose(problem, keepMine) }
    fun discard(problem: PlaceProblem) = act { problems.discard(problem) }
    fun resend(problem: PlaceProblem) = act { problems.resend(problem) }

    private fun act(block: suspend () -> Unit) {
        viewModelScope.launch { block() }
    }
}

/** 별칭과 메모에서 바뀐 칸. 비운 칸은 null로 보낸다. 바뀐 것이 없으면 null이다. */
internal fun profileChanges(aliasBefore: String?, memoBefore: String?, alias: String, memo: String): JsonObject? {
    val changed = mutableListOf<Pair<String, JsonElement?>>()
    fun compare(key: String, before: String?, after: String) {
        val value = after.trim().ifEmpty { null }
        if (value != before?.trim()?.ifEmpty { null }) changed += key to value?.let { JsonPrimitive(it) }
    }
    compare("alias", aliasBefore, alias)
    compare("memo", memoBefore, memo)
    return if (changed.isEmpty()) null else patchBody(*changed.toTypedArray())
}
