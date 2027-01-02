package com.seonology.journey.core.location

import com.seonology.journey.api.model.UserSettings
import kotlinx.coroutines.flow.StateFlow

/**
 * 이동 경로 설정. 기록 방식은 계정의 설정(`track_mode`)이라 오프라인에서 바꿔도 `Edits.updateSettings`로 저장된다.
 * 구현은 `:core:location`에, 화면은 `:feature:settings`에 둔다.
 */
interface TrackSettings {
    /** 기록 방식. 계정의 설정을 아직 받지 못했으면 null이고, 그동안은 바꿀 수 없다. */
    val mode: StateFlow<UserSettings.TrackMode?>

    /** 이 휴대폰이 지금 기록하는 여행. 기록하지 않으면 null이다. */
    val recordingTrip: StateFlow<String?>

    /** 위치 권한은 부르는 화면이 먼저 요청한다. 끄면 기록을 바로 멈추고, 이미 모은 위치는 선으로 바꿔 보낸다. */
    suspend fun setMode(mode: UserSettings.TrackMode)
}
