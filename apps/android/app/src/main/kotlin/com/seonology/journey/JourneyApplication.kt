package com.seonology.journey

import android.app.Application
import android.content.Context
import androidx.hilt.work.HiltWorkerFactory
import androidx.work.Configuration
import coil3.ImageLoader
import coil3.PlatformContext
import coil3.SingletonImageLoader
import coil3.disk.DiskCache
import coil3.disk.directory
import coil3.network.okhttp.OkHttpNetworkFetcherFactory
import com.seonology.journey.core.network.PlainClient
import com.seonology.journey.core.sync.SyncWorker
import com.seonology.journey.feature.settings.AppLanguage
import dagger.hilt.android.HiltAndroidApp
import okhttp3.OkHttpClient
import javax.inject.Inject

@HiltAndroidApp
class JourneyApplication : Application(), Configuration.Provider, SingletonImageLoader.Factory {
    @Inject
    lateinit var workers: HiltWorkerFactory

    @Inject
    lateinit var runtime: AppRuntime

    @Inject
    @PlainClient
    lateinit var images: OkHttpClient

    /** 작업 번호 범위를 나눠 `UploadNow`의 번호와 겹치지 않게 한다. */
    override val workManagerConfiguration: Configuration
        get() = Configuration.Builder().setWorkerFactory(workers).setJobSchedulerJobIdRange(100_000, Int.MAX_VALUE).build()

    override fun attachBaseContext(base: Context) = super.attachBaseContext(AppLanguage.wrap(base))

    override fun onCreate() {
        super.onCreate()
        SyncWorker.schedule(this)
        runtime.start()
    }

    /** 사진은 서명 주소로 받으므로 로그인 토큰을 붙이지 않는다. 캐시 키는 화면이 `사진 번호:종류`로 정한다. */
    override fun newImageLoader(context: PlatformContext): ImageLoader = ImageLoader.Builder(context)
        .components { add(OkHttpNetworkFetcherFactory(callFactory = { images })) }
        .diskCache { DiskCache.Builder().directory(cacheDir.resolve("images")).maxSizeBytes(IMAGE_CACHE_BYTES).build() }
        .build()

    private companion object {
        const val IMAGE_CACHE_BYTES = 512L * 1024 * 1024
    }
}
