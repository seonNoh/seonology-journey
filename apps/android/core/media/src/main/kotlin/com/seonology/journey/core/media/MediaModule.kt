package com.seonology.journey.core.media

import com.seonology.journey.api.model.MediaItem
import com.seonology.journey.core.media.auto.DeviceMediaInspector
import com.seonology.journey.core.media.auto.DeviceUploadSettings
import com.seonology.journey.core.media.auto.MediaInspector
import com.seonology.journey.core.media.auto.MediaPreparer
import com.seonology.journey.core.network.ApiJson
import com.seonology.journey.core.sync.Entities
import com.seonology.journey.core.sync.SyncEngine
import dagger.Binds
import dagger.BindsOptionalOf
import dagger.Module
import dagger.Provides
import dagger.hilt.InstallIn
import dagger.hilt.components.SingletonComponent
import kotlinx.serialization.json.jsonObject

@Module
@InstallIn(SingletonComponent::class)
abstract class MediaModule {
    @Binds
    abstract fun transport(transport: MediaTransport): UploadTransport

    @Binds
    abstract fun starter(starter: UploadWorkStarter): UploadStarter

    @Binds
    abstract fun settings(settings: DeviceUploadSettings): UploadSettings

    @Binds
    abstract fun inspector(inspector: DeviceMediaInspector): MediaInspector

    /** 구현은 `convert/ConvertModule.kt`에서 연결한다. */
    @BindsOptionalOf
    abstract fun preparer(): MediaPreparer

    companion object {
        @Provides
        fun canceller(uploader: Uploader) = UploadCanceller(uploader::abort)

        @Provides
        fun fresh(engine: SyncEngine) = FreshMedia { items ->
            engine.refresh(Entities.MEDIA, items.map { ApiJson.encodeToJsonElement(MediaItem.serializer(), it).jsonObject })
        }
    }
}
