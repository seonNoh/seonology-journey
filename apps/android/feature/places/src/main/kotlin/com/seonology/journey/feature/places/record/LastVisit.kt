package com.seonology.journey.feature.places.record

import com.seonology.journey.api.model.Visit
import com.seonology.journey.api.model.VisitDish
import com.seonology.journey.api.model.VisitRating
import com.seonology.journey.core.database.VisitDishRow
import com.seonology.journey.core.database.VisitRow
import com.seonology.journey.core.database.VisitSpent
import com.seonology.journey.core.model.Money
import com.seonology.journey.core.network.ApiJson
import com.seonology.journey.feature.places.PlacesRepository
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.combine

/** 지난번에 먹은 메뉴. 평가는 좋음 true, 아쉬움 false, 없음 null이다. */
internal data class LastDish(val name: String, val nameKo: String?, val price: Money?, val mine: Boolean?, val partner: Boolean?)

/** 지난 방문 카드의 내용. 인터넷이 없어도 휴대폰의 자료만으로 만든다. */
internal data class LastVisit(
    val visitedOn: String,
    val count: Int,
    val dishes: List<LastDish>,
    /** 내가 볼 수 있는 거래만 더한 금액 */
    val spent: Money?,
    val mine: VisitRating?,
    val partner: VisitRating?,
) {
    companion object {
        const val DISHES = 3

        /**
         * 가장 최근의 확정한 방문. [visits]는 최근 것부터 들어 있고 [dishes]에는 다른 방문의 메뉴도 섞여 있다.
         * 내 식별자([me])를 모르면 누구의 평가인지 나눌 수 없으므로 평가를 비운다.
         */
        fun of(visits: List<VisitRow>, dishes: List<VisitDishRow>, spent: List<VisitSpent>, me: String?): LastVisit? {
            val last = visits.firstOrNull() ?: return null
            val ratings = runCatching { ApiJson.decodeFromString<Visit>(last.payload).ratings }.getOrDefault(emptyList()).filter { it.stars != null || it.again != null }
            return LastVisit(
                visitedOn = last.visitedOn,
                count = visits.size,
                dishes = dishes.filter { it.visitId == last.id }.take(DISHES).map { dish(it, me) },
                spent = spent.find { it.visitId == last.id }?.takeIf { it.spentMinorJpy > 0 }?.let { Money(it.spentMinorJpy, Money.JPY) },
                mine = ratings.find { me != null && it.userSub == me },
                partner = ratings.find { me != null && it.userSub != me },
            )
        }

        private fun dish(row: VisitDishRow, me: String?): LastDish {
            val dish = runCatching { ApiJson.decodeFromString<VisitDish>(row.payload) }.getOrNull()
            fun verdict(of: (String) -> Boolean): Boolean? = when {
                me == null || dish == null -> null
                dish.likedBy.any(of) -> true
                dish.dislikedBy.any(of) -> false
                else -> null
            }
            val price = row.priceMinor?.let { minor -> row.currency?.let { Money(minor, it) } }
            return LastDish(row.name, row.nameKo, price, mine = verdict { it == me }, partner = verdict { it != me })
        }
    }
}

/** 장소 한 곳의 지난 방문. 다녀온 적이 없으면 null이다. 장소 상세와 지금 주변에서도 쓴다. */
internal fun PlacesRepository.lastVisit(placeId: String): Flow<LastVisit?> =
    combine(visits(placeId), placeDishes(placeId), spent(placeId), me) { visits, dishes, spent, me -> LastVisit.of(visits, dishes, spent, me) }
