package com.seonology.journey.core.media.auto

import android.net.Uri
import com.seonology.journey.core.database.UploadItem

/** 등록하기 전에 사진에서 계산하는 값. 계산하지 못하면 기본값이다. */
data class PhotoTraits(val faceScore: Double? = null, val isMotionPhoto: Boolean = false)

/**
 * 얼굴 점수, 모션 포토, 동영상 변환을 맡는 쪽과의 연결. 구현은 `convert/ConvertModule.kt`에서 `@Binds`로 연결한다.
 * 연결하지 않아도 앱은 실행되며, 그때는 원본만 올린다.
 */
interface MediaPreparer {
    suspend fun traits(uri: Uri, mimeType: String): PhotoTraits

    /**
     * 원본을 대기열에 넣은 뒤에 부른다. 포스터, 재생본, 미리보기, 모션 포토의 동영상을 만드는 작업을 등록하고 바로 돌아온다.
     * 앱을 시작할 때 변환이 끝나지 않은 동영상에 대해 다시 부르므로 여러 번 불러도 한 번만 만들어야 한다.
     * 만든 파일은 `UploadQueue.addDerived`로 넣고, 모두 만들었거나 만들 수 없으면 `UploadQueue.releaseOriginal`을 부른다.
     * 원본을 보관하지 않는 동영상(`original_skipped`)을 변환하지 못하면 `UploadQueue.sendOriginals`로 원본을 올린다.
     */
    suspend fun registered(original: UploadItem)
}
