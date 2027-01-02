package com.seonology.journey.feature.media

import androidx.navigation3.runtime.NavKey
import kotlinx.serialization.Serializable

/*
 * 사진의 화면 주소. 공유 링크의 주소와 사진의 위치는 넣지 않는다. 이동 기록은 휴대폰에 저장되고 오류 보고에 섞일 수 있다.
 * 여행과 앨범의 번호는 인터넷 없이 만든 항목의 임시 ID여도 된다.
 */

/** [tripId]가 null이면 모든 여행의 사진. 사진 메뉴의 첫 화면이다. */
@Serializable
data class GalleryKey(val tripId: String? = null) : NavKey

/** [tripId]가 null이면 진행 중이거나 가장 가까운 여행에 넣는다. */
@Serializable
data class CaptureKey(val tripId: String? = null) : NavKey

/**
 * 크게 보기. 좌우로 넘길 목록은 [albumId]가 있으면 그 앨범, [tripId]가 있으면 그 여행, 둘 다 없으면 모든 사진이다.
 * [startMs]는 동영상을 재생하기 시작할 시각이며, 문장 검색에서 맞은 장면을 열 때 넣는다.
 */
@Serializable
data class MediaViewerKey(val mediaId: String, val tripId: String? = null, val albumId: String? = null, val startMs: Long? = null) : NavKey

/** 앨범 목록. [tripId]가 null이면 모든 앨범 */
@Serializable
data class AlbumsKey(val tripId: String? = null) : NavKey

@Serializable
data class AlbumKey(val id: String) : NavKey

/** 지도로 보기 */
@Serializable
data class MediaMapKey(val tripId: String? = null) : NavKey

/** 정리할 사진. 연속, 중복, 흔들린 사진, 큰 동영상 */
@Serializable
data class CleanupKey(val tripId: String? = null) : NavKey

/** 자동 올리기가 판단하지 못한 사진(「확인할 사진」) */
@Serializable
data object PendingPhotosKey : NavKey

/** 올리는 중인 파일 */
@Serializable
data object UploadsKey : NavKey

/** 만든 공유 링크의 목록 */
@Serializable
data object ShareLinksKey : NavKey
