package com.seonology.journey.core.media

import android.content.Context
import com.seonology.journey.api.model.MediaItem
import com.seonology.journey.core.network.ApiJson
import com.seonology.journey.core.sync.Entities
import com.seonology.journey.core.sync.SyncEngine
import dagger.Binds
import dagger.Module
import dagger.Provides
import dagger.hilt.InstallIn
import dagger.hilt.android.qualifiers.ApplicationContext
import dagger.hilt.components.SingletonComponent
import kotlinx.serialization.json.jsonObject

@Module
@InstallIn(SingletonComponent::class)
abstract class MediaModule {
    @Binds
    abstract fun transport(presign: PresignTransport): UploadTransport

    @Binds
    abstract fun posters(maker: VideoPoster): PosterMaker

    companion object {
        /** 이보다 크면 WorkManager의 10분 제한에 걸릴 수 있어 사용자가 시작한 전송으로 올린다. */
        private const val LARGE_BYTES = 50L * 1024 * 1024

        @Provides
        fun starter(@ApplicationContext context: Context) = UploadStarter { bytes ->
            if (bytes >= LARGE_BYTES) UploadNow.start(context, bytes) else MediaUploadWorker.request(context)
        }

        @Provides
        fun fresh(engine: SyncEngine) = FreshMedia { items ->
            engine.refresh(Entities.MEDIA, items.map { ApiJson.encodeToJsonElement(MediaItem.serializer(), it).jsonObject })
        }

        /** 자동 올리기는 5단계에서 켠다. 그전에는 `MediaScanWorker.watch`를 부르지 않으므로 실행되지 않는다. */
        @Provides
        fun newMedia() = NewMediaHandler { }
    }
}
