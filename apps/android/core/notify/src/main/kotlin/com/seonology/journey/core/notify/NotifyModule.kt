package com.seonology.journey.core.notify

import com.seonology.journey.core.sync.PushDevice
import dagger.Binds
import dagger.Module
import dagger.Provides
import dagger.hilt.InstallIn
import dagger.hilt.components.SingletonComponent

@Module
@InstallIn(SingletonComponent::class)
abstract class NotifyModule {
    @Binds
    abstract fun tokens(tokens: FirebasePushTokens): PushTokens

    companion object {
        /** 두 WebSocket이 접속할 때마다 읽어 `deviceId`로 보낸다. */
        @Provides
        fun device(registrar: PushRegistrar): PushDevice = PushDevice { registrar.deviceId() }
    }
}
