package com.seonology.journey.feature.places.nearby

import kotlinx.coroutines.flow.MutableStateFlow

/** 위치와 연결 상태를 정해 둔 휴대폰. 좌표는 바다 위이다. */
internal class FakeDevice(online: Boolean = true, var at: Pair<Double, Double>? = 30.000_44 to 150.000_44, var allowed: Boolean = true) : DiscoverDevice {
    override val online = MutableStateFlow(online)
    override fun locationAllowed() = allowed
    override suspend fun locate() = at.takeIf { allowed }
}
