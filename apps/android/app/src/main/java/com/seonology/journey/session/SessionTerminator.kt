package com.seonology.journey.session

import kotlinx.coroutines.sync.Mutex

/** 로그아웃 원인. 기록과 시험에서 구분한다. */
enum class SignOutReason { USER, UNAUTHORIZED, TOKEN_REVOKED }

/**
 * 로그아웃 때 거두는 항목. 업로드 대기열은 여기에 없다(다음 로그인 때 이어서 올린다).
 * 각 단계는 다른 단계가 실패해도 실행된다.
 */
interface SessionSteps {
    /** LocationShareService 를 멈추고 기기 공유 설정을 끈다. */
    fun stopLocationShare()

    /** 실시간 연결의 모든 보유자를 놓고 상대 위치를 지운다. */
    fun releaseRealtime()

    /** 지오펜스를 지우고 출발 확인 작업과 알림 기록을 지운다. */
    suspend fun clearLocationGuide()

    /** 서버의 FCM 기기 등록을 지우고(토큰이 아직 유효할 때) 기기의 FCM 토큰을 폐기한다. */
    suspend fun unregisterPush()

    /** 암호화 저장소의 토큰을 지운다. */
    fun clearAuth()

    /** Room 미러와 내려받은 바우처·지도 이미지를 지운다. 업로드 대기열은 남긴다. */
    suspend fun clearMirror()
}

/**
 * 모든 로그아웃(사용자 로그아웃, API 401, Refresh Token 거부)이 거치는 단일 종료 처리.
 * 서버 기기 등록 삭제는 토큰이 필요하므로 토큰을 지우기 전에 실행한다.
 * 같은 시점에 여러 401 이 겹쳐도 한 번만 실행한다.
 */
class SessionTerminator(private val steps: SessionSteps) {
    private val running = Mutex()

    /** 실행했으면 true, 이미 다른 종료 처리가 진행 중이라 건너뛰었으면 false. */
    suspend fun terminate(reason: SignOutReason): Boolean {
        if (!running.tryLock()) return false
        try {
            lastReason = reason
            runStep { steps.stopLocationShare() }
            runStep { steps.releaseRealtime() }
            runStep { steps.clearLocationGuide() }
            runStep { steps.unregisterPush() }
            runStep { steps.clearAuth() }
            runStep { steps.clearMirror() }
        } finally {
            running.unlock()
        }
        return true
    }

    @Volatile
    var lastReason: SignOutReason? = null
        private set

    private inline fun runStep(block: () -> Unit) {
        try {
            block()
        } catch (e: kotlinx.coroutines.CancellationException) {
            throw e
        } catch (_: Exception) {
            // 한 단계가 실패해도 나머지 정리는 계속한다.
        }
    }
}
