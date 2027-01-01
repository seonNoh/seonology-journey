package com.seonology.journey.feature.places.record

import androidx.lifecycle.SavedStateHandle
import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.seonology.journey.api.model.Coordinates
import com.seonology.journey.api.model.LocalizedName
import com.seonology.journey.api.model.PlaceCandidate
import com.seonology.journey.api.model.PlaceResolveRequest
import com.seonology.journey.api.model.WishPlace
import com.seonology.journey.core.database.PlaceSummary
import com.seonology.journey.core.network.ApiJson
import com.seonology.journey.core.network.coarse
import com.seonology.journey.core.sync.LocalChange
import com.seonology.journey.core.sync.PlaceEdits
import com.seonology.journey.feature.places.PlacesRepository
import dagger.hilt.android.lifecycle.HiltViewModel
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.Job
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.flatMapLatest
import kotlinx.coroutines.flow.flowOf
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.flow.stateIn
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import java.time.OffsetDateTime
import java.time.ZoneId
import javax.inject.Inject

/** 장소 기록과 공유받은 장소의 저장. 저장은 모두 전송 대기열을 거치므로 후보를 찾은 뒤에는 인터넷이 없어도 된다. */
@OptIn(ExperimentalCoroutinesApi::class)
@HiltViewModel
internal class PlaceRecordViewModel @Inject constructor(private val places: PlacesRepository, private val handle: SavedStateHandle) : ViewModel() {
    private val typed = MutableStateFlow(RecordState())
    private var opened = false
    private var search: Job? = null
    private var request: PlaceResolveRequest? = null

    /** 시험에서 바꾸는 시각 */
    var now: () -> OffsetDateTime = OffsetDateTime::now

    val state: StateFlow<RecordState> = combine(
        typed,
        typed.map { it.query.trim() }.distinctUntilChanged().flatMapLatest { if (it.isEmpty()) flowOf(emptyList()) else places.search(it) },
        typed.map { (it.target as? RecordTarget.Known)?.placeId }.distinctUntilChanged().flatMapLatest { if (it == null) flowOf(null) else places.lastVisit(it) },
    ) { input, saved, last -> input.copy(saved = saved, last = last) }.stateIn(viewModelScope, SharingStarted.WhileSubscribed(5_000), RecordState())

    /** 장소 기록. [placeId]를 주면 그 장소를 고른 채로 시작한다. */
    fun open(placeId: String?) {
        if (opened) return
        opened = true
        if (placeId != null) viewModelScope.launch { places.place(placeId).first()?.let(::pick) }
    }

    /** 공유받은 글. 한 곳으로 정해지면 바로 찜한다. 화면이 다시 만들어져도 한 번만 찾고, 저장한 뒤에는 다시 저장하지 않는다. */
    fun openShared(text: String) {
        if (opened) return
        opened = true
        typed.update { it.copy(shared = text, kind = RecordAs.WISH) }
        if (text.isNotBlank()) find(PlaceLinks.request(text), decide = handle.get<Boolean>(SAVED) != true)
    }

    fun type(query: String) {
        search?.cancel()
        typed.update { it.copy(query = query, found = null, finding = false, problem = null) }
    }

    /** 검색어나 붙여 넣은 지도 주소로 찾는다. Google 검색의 하루 한도를 아끼려고 글자를 칠 때마다 보내지 않는다. */
    fun find(near: Coordinates? = null) {
        val query = typed.value.query.trim()
        if (query.isNotEmpty()) find(PlaceLinks.request(query, near?.let { coarse(it.lat, it.lng) }), decide = false)
    }

    fun retry() {
        request?.let { find(it, decide = typed.value.shared != null && typed.value.query.isBlank() && handle.get<Boolean>(SAVED) != true) }
    }

    /** [decide]이면 후보가 하나일 때 고르게 하지 않고 다음 단계로 넘어간다. */
    private fun find(body: PlaceResolveRequest, decide: Boolean) {
        request = body
        search?.cancel()
        typed.update { it.copy(finding = true, found = null, problem = null) }
        search = viewModelScope.launch {
            places.resolve(body).fold(
                onSuccess = { all ->
                    typed.update { it.copy(finding = false, found = all.take(RecordModel.CANDIDATES)) }
                    if (decide) all.singleOrNull()?.let(::pick)
                },
                onFailure = { error -> typed.update { it.copy(finding = false, problem = RecordProblem.of(error)) } },
            )
        }
    }

    fun pick(row: PlaceSummary) = pick(RecordModel.known(row))
    fun pick(candidate: PlaceCandidate) = pick(RecordModel.target(candidate))

    /** 공유받은 장소는 고르면 바로 저장한다. 직접 등록하는 곳은 이름과 핀을 확인한 뒤에 저장한다. */
    private fun pick(target: RecordTarget) {
        if (typed.value.saving || typed.value.done != null) return
        typed.update { it.copy(target = target) }
        if (typed.value.shared != null && target is RecordTarget.Known) save()
    }

    /** 찾는 곳이 없을 때 직접 등록한다. */
    fun draft() = pick(RecordTarget.Draft(name = typed.value.query.trim().take(RecordModel.NAME_LIMIT)))

    fun edit(draft: RecordTarget.Draft) = typed.update { if (it.target is RecordTarget.Draft && !it.saving) it.copy(target = draft) else it }
    fun choose(kind: RecordAs) = typed.update { if (it.saving) it else it.copy(kind = kind) }
    fun unpick() = typed.update { if (it.saving) it else it.copy(target = null) }

    fun save() {
        val input = typed.value
        val target = input.target ?: return
        if (!input.savable) return
        typed.update { it.copy(saving = true) }
        viewModelScope.launch {
            val done = when (target) {
                is RecordTarget.Known -> saveKnown(target, input)
                is RecordTarget.Draft -> saveDraft(target, input)
            }
            handle[SAVED] = true
            typed.update { it.copy(saving = false, done = done) }
        }
    }

    private suspend fun saveKnown(target: RecordTarget.Known, input: RecordState): RecordDone {
        // 처음 저장하는 장소는 휴대폰에 행이 없다. 먼저 넣지 않으면 서버의 변경이 올 때까지 목록에 이름이 나오지 않는다.
        if (target.candidate != null && places.place(target.placeId).first() == null) RecordModel.provisional(target.candidate)?.let { places.remember(it) }
        if (input.kind == RecordAs.VISIT) return saveVisit(target.placeId, target.name)
        val existing = places.wish(target.placeId).first()
        if (existing == null) return saveWish(target.placeId, target.name, input.shared)
        // 상대가 먼저 찜했으면 내 이름을 더한다. 새로 만들었다가 되돌리면 상대의 찜까지 지워진다.
        val people = runCatching { ApiJson.decodeFromString<WishPlace>(existing.payload).likedBy }.getOrDefault(emptyList())
        if (places.me.first() in people) return RecordDone(RecordAs.WISH, target.name)
        places.save(PlaceEdits.likeWish(existing.id, true))
        return RecordDone(RecordAs.WISH, target.name, undo = PlaceEdits.likeWish(existing.id, false))
    }

    private suspend fun saveDraft(draft: RecordTarget.Draft, input: RecordState): RecordDone {
        val place = PlaceEdits.createPlace(RecordModel.place(draft))
        val name = LocalizedName(draft.name.trim())
        return if (input.kind == RecordAs.VISIT) saveVisit(place.id, name, place) else saveWish(place.id, name, input.shared, place)
    }

    /** [place]는 함께 만드는 장소. 대기열이 장소를 먼저 보낸다. */
    private suspend fun saveVisit(placeId: String, name: LocalizedName, place: LocalChange? = null): RecordDone {
        val visit = PlaceEdits.createVisit(RecordModel.visit(placeId, now(), ZoneId.systemDefault()))
        places.save(*listOfNotNull(place, visit).toTypedArray())
        return RecordDone(RecordAs.VISIT, name, visitId = visit.id, undo = PlaceEdits.deleteVisit(visit.id))
    }

    private suspend fun saveWish(placeId: String, name: LocalizedName, shared: String?, place: LocalChange? = null): RecordDone {
        val wish = PlaceEdits.createWish(placeId, places.me.first(), RecordModel.wish(shared?.let(PlaceLinks::source)))
        places.save(*listOfNotNull(place, wish).toTypedArray())
        return RecordDone(RecordAs.WISH, name, undo = PlaceEdits.deleteWish(wish.id))
    }

    /** 방금 저장한 것을 지우고 결과로 돌아간다. */
    fun undo() {
        val change = typed.value.done?.undo ?: return
        typed.update { it.copy(done = null, target = null) }
        viewModelScope.launch { places.save(change) }
    }

    private companion object {
        /** 저장을 마쳤는지. 앱이 꺼졌다 켜져도 되돌린 장소를 다시 찜하지 않는다. */
        const val SAVED = "saved"
    }
}
