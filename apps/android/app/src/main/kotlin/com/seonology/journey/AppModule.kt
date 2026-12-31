package com.seonology.journey

import com.seonology.journey.core.auth.AuthConfig
import com.seonology.journey.core.auth.SessionSteps
import com.seonology.journey.core.media.UploadQueue
import com.seonology.journey.core.network.ApiBase
import com.seonology.journey.feature.settings.PendingUploads
import com.seonology.journey.feature.settings.SettingsConfig
import com.seonology.journey.feature.settings.UploadCounts
import dagger.Binds
import dagger.Module
import dagger.Provides
import dagger.hilt.InstallIn
import dagger.hilt.components.SingletonComponent
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.launch
import javax.inject.Inject
import javax.inject.Singleton

@Module
@InstallIn(SingletonComponent::class)
abstract class AppModule {
    @Binds
    abstract fun steps(steps: SessionStepsImpl): SessionSteps

    @Binds
    abstract fun uploads(uploads: QueuedUploads): PendingUploads

    companion object {
        @Provides
        fun base() = ApiBase(BuildConfig.API_BASE)

        @Provides
        fun auth() = AuthConfig(
            issuer = BuildConfig.OIDC_ISSUER,
            clientId = BuildConfig.OIDC_CLIENT_ID,
            redirectUri = BuildConfig.OIDC_REDIRECT_URI,
            certificateIdpHint = BuildConfig.CERT_IDP_HINT,
            allowHttp = BuildConfig.DEBUG,
        )

        @Provides
        fun settings() = SettingsConfig(BuildConfig.WEB_BASE)
    }
}

/** 화면을 닫아도 이어지는 일을 실행하는 범위. 앱의 프로세스와 수명이 같다. */
@Singleton
class AppScope @Inject constructor() : CoroutineScope by CoroutineScope(SupervisorJob() + Dispatchers.Default)

/** 로그아웃 화면이 묻는 올리기 대기열의 건수와 전송 */
class QueuedUploads @Inject constructor(private val queue: UploadQueue, private val scope: AppScope) : PendingUploads {
    override fun counts(): Flow<UploadCounts> = queue.summary.map { UploadCounts(it.waiting, it.failed) }

    override fun send() {
        scope.launch { queue.resume() }
    }
}
