package com.seonology.journey.core.sync

import javax.inject.Inject

/** 동기화를 시작하게 한다. 시험에서는 횟수를 세는 것으로 바꾼다. */
fun interface SyncTrigger {
    fun request()
}

/** 이 휴대폰의 푸시 등록 번호. 실시간 연결에 붙이면 연결된 동안 서버가 같은 내용을 푸시로 보내지 않는다. */
fun interface PushDevice {
    fun id(): String?
}

/** FCM 메시지의 진입점. 변경 신호에는 내용이 없으므로 받을 때마다 동기화만 시작한다. */
class SyncSignalHandler @Inject constructor(private val trigger: SyncTrigger) {
    /** 변경 신호였으면 동기화를 시작하고 true를 돌려준다. false이면 화면에 표시할 알림이다. */
    fun onMessage(data: Map<String, String>): Boolean {
        if (data["type"] != SYNC_CHANGED) return false
        trigger.request()
        return true
    }

    companion object {
        /** FCM 데이터와 WebSocket 메시지의 `type` */
        const val SYNC_CHANGED = "sync.changed"
    }
}
