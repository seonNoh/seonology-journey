package com.seonology.journey.core.auth

import android.util.Log
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.sync.Mutex
import javax.inject.Inject
import javax.inject.Singleton

/** 로그아웃할 때 거두는 항목. 위치, 알림, 자료를 모두 아는 `:app`이 구현한다. */
interface SessionSteps {
    /** 위치 공유를 멈추고 설정을 끈다. */
    suspend fun stopLocationShare()

    /** 실시간 연결을 끊고 상대 위치를 지운다. */
    suspend fun releaseRealtime()

    /** 지오펜스, 출발 확인 작업, 알림 기록을 지운다. */
    suspend fun clearLocationGuide()

    /** 서버의 푸시 기기 등록을 지우고 휴대폰의 FCM 토큰을 폐기한다. */
    suspend fun unregisterPush()

    /** Room의 자료와 내려받은 파일을 지운다. */
    suspend fun clearData()
}

/**
 * 사용자가 「로그아웃」을 눌렀을 때만 부른다. 401이나 갱신 실패에서는 부르지 않는다. 그때는 [AuthStatus.ReauthRequired]로 자료를 남긴다.
 *
 * 기기 등록을 지우는 데 토큰이 필요하므로 토큰보다 먼저 처리한다. 한 단계가 실패해도 나머지는 계속한다.
 */
@Singleton
class SessionTerminator internal constructor(private val steps: SessionSteps, private val clearAuth: suspend () -> Unit) {
    @Inject
    constructor(steps: SessionSteps, auth: AuthManager) : this(steps, auth::signOut)

    private val running = Mutex()

    /** 실행했으면 true, 이미 진행 중이라 건너뛰었으면 false */
    suspend fun signOut(): Boolean {
        if (!running.tryLock()) return false
        try {
            step("location") { steps.stopLocationShare() }
            step("realtime") { steps.releaseRealtime() }
            step("guide") { steps.clearLocationGuide() }
            step("push") { steps.unregisterPush() }
            step("auth") { clearAuth() }
            step("data") { steps.clearData() }
        } finally {
            running.unlock()
        }
        return true
    }

    private suspend fun step(name: String, block: suspend () -> Unit) {
        try {
            block()
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            Log.w("JourneyAuth", "로그아웃 단계 실패: $name, ${e.javaClass.simpleName}")
        }
    }
}
