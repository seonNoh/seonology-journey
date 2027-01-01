package com.seonology.journey.feature.places.revisit

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.seonology.journey.api.model.PlaceRecommendation
import com.seonology.journey.api.model.RevisitPage
import com.seonology.journey.api.model.Visit
import com.seonology.journey.api.model.VisitRating
import com.seonology.journey.core.database.VisitDishRow
import com.seonology.journey.core.database.VisitRow
import com.seonology.journey.core.database.VisitSpent
import com.seonology.journey.core.network.ApiJson
import com.seonology.journey.core.sync.Snapshot
import com.seonology.journey.feature.places.PlacesRepository
import com.seonology.journey.feature.places.nearby.DiscoverDevice
import com.seonology.journey.feature.places.nearby.Dismissals
import dagger.hilt.android.lifecycle.HiltViewModel
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.collectLatest
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.stateIn
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import java.time.Instant
import javax.inject.Inject

data class RevisitState(
    val snapshot: Snapshot<RevisitPage>? = null,
    val online: Boolean = true,
    val loading: Boolean = false,
    /** 인터넷은 되지만 새 추천을 받지 못했음 */
    val failed: Boolean = false,
    val hidden: Set<String> = emptySet(),
) {
    val items: List<PlaceRecommendation> get() = snapshot?.value?.items.orEmpty().filter { it.place.id !in hidden }

    /** 추천을 받은 시각. 저장된 것을 보여 줄 때만 쓴다. */
    val basis: Instant? get() = snapshot?.takeIf { !online || failed }?.let { Instant.ofEpochMilli(it.fetchedAt) }
}

/** 지난번 방문. 휴대폰에 저장된 자료로 만들어 인터넷이 없어도 보인다. */
data class LastVisit(
    val visitedOn: String,
    val dishes: List<VisitDishRow>,
    /** 쓴 돈(엔). 연결된 거래가 없으면 null이다. */
    val spentMinorJpy: Long?,
    val mine: VisitRating?,
    val partner: VisitRating?,
) {
    companion object {
        /** [visits]는 최근 것부터이다. [me]를 아직 모르면 누구의 평가인지 구분할 수 없어 평가를 비운다. */
        fun of(visits: List<VisitRow>, dishes: List<VisitDishRow>, spent: List<VisitSpent>, me: String?): LastVisit? {
            val last = visits.firstOrNull() ?: return null
            val ratings = runCatching { ApiJson.decodeFromString<Visit>(last.payload).ratings }.getOrDefault(emptyList()).filter { it.stars != null || it.again != null }
            return LastVisit(
                last.visitedOn, dishes.filter { it.visitId == last.id }, spent.find { it.visitId == last.id }?.spentMinorJpy,
                mine = ratings.find { me != null && it.userSub == me }, partner = ratings.find { me != null && it.userSub != me },
            )
        }
    }
}

@HiltViewModel
class RevisitViewModel @Inject constructor(
    private val repository: PlacesRepository,
    device: DiscoverDevice,
    val dismissals: Dismissals,
) : ViewModel() {
    private data class Request(val loading: Boolean = false, val failed: Boolean = false)

    private val retry = MutableStateFlow(0)
    private val request = MutableStateFlow(Request())
    private val online = device.online.stateIn(viewModelScope, SharingStarted.Eagerly, null)

    val state: StateFlow<RevisitState> = combine(repository.savedRevisit(), online, request, dismissals.hidden) { snapshot, online, request, hidden ->
        RevisitState(snapshot, online ?: true, request.loading, request.failed, hidden)
    }.stateIn(viewModelScope, SharingStarted.WhileSubscribed(5_000), RevisitState(loading = true))

    init {
        viewModelScope.launch {
            combine(online, retry) { online, _ -> online }.collectLatest { online ->
                request.value = Request(loading = online != false)
                if (online == true) request.value = Request(failed = repository.refreshRevisit().isFailure)
            }
        }
    }

    /** 화면에 보이는 줄만 조회한다. */
    fun last(placeId: String): Flow<LastVisit?> =
        combine(repository.visits(placeId), repository.placeDishes(placeId), repository.spent(placeId), repository.me, LastVisit::of)

    fun retry() = retry.update { it + 1 }

    fun dismiss(placeId: String, name: String) = dismissals.dismiss(placeId, name)
}
