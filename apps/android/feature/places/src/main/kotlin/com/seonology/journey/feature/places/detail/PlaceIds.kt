package com.seonology.journey.feature.places.detail

import com.seonology.journey.core.database.SyncDao
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.map
import javax.inject.Inject

/**
 * 화면 주소의 번호가 지금 가리키는 항목. 인터넷 없이 만든 장소나 방문이 서버에 이미 있던 항목과 합쳐지면 번호가 바뀐다.
 * 옛 번호로 열어 둔 화면도 새 항목을 계속 보여 준다.
 */
class PlaceIds @Inject constructor(private val sync: SyncDao) {
    fun current(id: String): Flow<String> = sync.observeAliases().map { rows -> rows.find { it.temporary == id }?.id ?: id }.distinctUntilChanged()
}
