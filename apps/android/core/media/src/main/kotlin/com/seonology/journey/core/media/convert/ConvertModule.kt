package com.seonology.journey.core.media.convert

import com.seonology.journey.core.media.PosterMaker
import com.seonology.journey.core.media.VideoPoster
import com.seonology.journey.core.media.auto.MediaPreparer
import com.seonology.journey.core.media.face.FaceFinder
import com.seonology.journey.core.media.face.MlKitFaceFinder
import dagger.Binds
import dagger.Module
import dagger.hilt.InstallIn
import dagger.hilt.components.SingletonComponent

/** 포스터, 재생본, 미리보기, 얼굴 점수를 만드는 부품의 연결. 전송의 연결은 `MediaModule`에 있다. */
@Module
@InstallIn(SingletonComponent::class)
abstract class ConvertModule {
    @Binds
    abstract fun posters(maker: VideoPoster): PosterMaker

    @Binds
    abstract fun preparer(preparer: ConvertPreparer): MediaPreparer

    @Binds
    abstract fun clips(maker: DeviceClipMaker): ClipMaker

    @Binds
    abstract fun location(check: Mp4LocationCheck): LocationCheck

    @Binds
    abstract fun faces(finder: MlKitFaceFinder): FaceFinder
}
