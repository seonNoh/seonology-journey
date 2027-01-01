package com.seonology.journey.feature.places

import androidx.navigation3.runtime.NavKey
import kotlinx.serialization.Serializable

/*
 * 장소의 화면 주소. 좌표와 공유받은 글은 주소에 넣지 않는다. 이동 기록은 휴대폰에 저장되고 오류 보고에 섞일 수 있다.
 * 번호는 인터넷 없이 만든 항목의 임시 ID여도 된다.
 */

/** 장소의 첫 화면. 다녀온 곳과 찜한 곳의 목록, 검색 */
@Serializable
data object PlacesKey : NavKey

/** 지금 주변 */
@Serializable
data object NearbyPlacesKey : NavKey

/** 이번 주말 */
@Serializable
data object WeekendKey : NavKey

/** 다시 갈 곳 */
@Serializable
data object RevisitKey : NavKey

/** 장소 상세와 지난 방문 */
@Serializable
data class PlaceKey(val id: String) : NavKey

/** 방문 평가. 별점, 재방문 의사, 메뉴 */
@Serializable
data class VisitRatingKey(val visitId: String) : NavKey

/** 내 지도. 다녀온 시·군·구 */
@Serializable
data object VisitedAreasKey : NavKey

/** 기록 제외 구역 */
@Serializable
data object PrivateZonesKey : NavKey

/** 장소 기록. [placeId]를 주면 그 장소를 고른 채로 시작한다. */
@Serializable
data class PlaceRecordKey(val placeId: String? = null) : NavKey

/** 지난 기록 가져오기 */
@Serializable
data object PlaceHistoryKey : NavKey
