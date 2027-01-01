package com.seonology.journey.feature.today.review

import com.seonology.journey.api.model.PlaceResolveRequest
import com.seonology.journey.core.database.PlaceDao
import com.seonology.journey.core.model.PlaceText
import com.seonology.journey.core.network.PlacesApi
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.flowOf
import kotlinx.coroutines.flow.map
import javax.inject.Inject

/** 방문의 「다른 장소」를 찾는다. 다녀왔거나 찜한 곳은 인터넷이 없어도 나오고, 나머지는 서버에서 찾는다. */
class PlaceFinder @Inject constructor(private val places: PlaceDao, private val api: PlacesApi) {
    fun saved(query: String): Flow<List<ReviewPlace>> {
        val text = query.trim()
        if (text.isEmpty()) return flowOf(emptyList())
        return places.search(PlaceText.searchable(text), text, LIMIT).map { rows ->
            rows.map { row ->
                val alias = row.alias?.takeIf { it.isNotBlank() }
                ReviewPlace(row.place.id, alias ?: row.place.name, alias ?: row.place.nameKo, alias ?: row.place.nameJa)
            }
        }
    }

    /** 장소 자료에 있는 곳만 돌려준다. Google에만 있는 곳은 이름과 핀을 확인해야 하므로 장소 기록에서 등록한다. */
    suspend fun find(query: String): List<ReviewPlace> = api.resolvePlaces(PlaceResolveRequest(text = query.trim().take(QUERY_LIMIT))).items.mapNotNull { ReviewModel.place(it) }

    private companion object {
        const val LIMIT = 20
        const val QUERY_LIMIT = 200
    }
}
