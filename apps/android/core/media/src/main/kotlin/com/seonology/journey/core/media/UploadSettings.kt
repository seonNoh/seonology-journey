package com.seonology.journey.core.media

import kotlinx.coroutines.flow.StateFlow

/** 동영상의 원본을 서버에 보관하는 방식. 사진의 원본은 항상 보관한다. [value]는 휴대폰에 저장하는 값이다. */
enum class OriginalPolicy(val value: String) {
    /** 모두 보관 */
    ALL("all"),

    /** 즐겨찾기만. 나중에 즐겨찾기하면 그때 원본을 올린다. */
    FAVORITES("favorites"),

    /** 재생본만 */
    PLAYBACK("playback"),
    ;

    companion object {
        fun of(value: String?): OriginalPolicy = entries.find { it.value == value } ?: ALL
    }
}

/** 이 휴대폰의 올리기 설정. 기본값은 아무것도 고르지 않은 상태이다. */
data class UploadPreferences(
    /** 여행 사진 자동 올리기 */
    val auto: Boolean = false,
    /** 사진 원본도 와이파이에서만 올린다. 동영상은 이 값과 상관없이 와이파이를 기다린다. */
    val photosWifiOnly: Boolean = false,
    val originals: OriginalPolicy = OriginalPolicy.ALL,
)

/**
 * 올리기 설정. 권한과 데이터 요금제가 휴대폰마다 다르므로 계정이 아니라 휴대폰(`journey_upload`)에 저장한다.
 * 구현은 `:core:media`에, 화면은 `:feature:settings`에 둔다.
 */
interface UploadSettings {
    val state: StateFlow<UploadPreferences>

    /**
     * 자동 올리기를 켜거나 끈다. 모든 사진과 위치를 읽을 수 있을 때(`PhotoAccess.ALL`)만 켜지며, 켜지 못하면 false를 돌려준다.
     * 권한은 부르는 화면이 먼저 요청한다.
     */
    suspend fun setAuto(on: Boolean): Boolean

    /** 이미 기다리는 사진의 조건도 함께 바꾼다. */
    suspend fun setPhotosWifiOnly(on: Boolean)

    /** 새로 올리는 파일부터 적용한다. */
    suspend fun setOriginals(policy: OriginalPolicy)

    /** 로그아웃할 때 기본값으로 되돌린다. */
    suspend fun clear()
}
