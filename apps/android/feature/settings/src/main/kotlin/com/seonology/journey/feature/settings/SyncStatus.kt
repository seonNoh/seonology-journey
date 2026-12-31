package com.seonology.journey.feature.settings

import android.content.Context
import androidx.core.content.edit
import androidx.work.WorkInfo
import androidx.work.WorkManager
import com.seonology.journey.core.auth.AuthManager
import com.seonology.journey.core.auth.AuthStatus
import com.seonology.journey.core.sync.SyncEngine
import com.seonology.journey.core.sync.SyncOutcome
import dagger.hilt.android.qualifiers.ApplicationContext
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.first
import java.util.UUID
import javax.inject.Inject
import javax.inject.Singleton

/** 동기화 작업이 끝나는 순간을 찾는다. 이미 끝난 채로 남아 있는 작업은 언제 끝났는지 알 수 없어 세지 않는다. */
internal class FinishedRuns {
    private var running = emptySet<UUID>()

    /** 앞서 실행 중이던 작업이 성공으로 끝났거나, 반복 작업이 다음 차례를 기다리는 상태로 돌아갔으면 true */
    fun next(states: Map<UUID, WorkInfo.State>): Boolean {
        val finished = running.any { states[it] == WorkInfo.State.SUCCEEDED || states[it] == WorkInfo.State.ENQUEUED }
        running = states.filterValues { it == WorkInfo.State.RUNNING }.keys
        return finished
    }
}

/** 마지막으로 서버와 맞춘 시각. 휴대폰에만 저장한다. */
@Singleton
class SyncStatus internal constructor(context: Context, private val run: suspend () -> SyncOutcome, private val signedIn: () -> Boolean, private val now: () -> Long) {
    @Inject
    constructor(@ApplicationContext context: Context, engine: SyncEngine, auth: AuthManager) :
        this(context, engine::run, { auth.status.value == AuthStatus.SignedIn }, System::currentTimeMillis)

    private val app = context.applicationContext
    private val prefs = context.getSharedPreferences("journey_sync", Context.MODE_PRIVATE)
    private val _lastAt = MutableStateFlow(prefs.getLong(KEY, 0).takeIf { it > 0 })
    val lastAt: StateFlow<Long?> = _lastAt.asStateFlow()

    /** 「지금 동기화」. 실행 중인 동기화가 있으면 끝나기를 기다린 뒤에 실행한다. */
    suspend fun syncNow(): SyncOutcome = run().also { if (it == SyncOutcome.Done) record() }

    /**
     * `SyncWorker`가 끝나는 것을 지켜본다. `:app`이 앱의 범위에서 한 번 실행한다.
     * `SyncWorker`는 실패해도 성공으로 끝나므로, 다시 보낼 작업이 잡혀 있거나 로그인이 풀렸으면 맞춘 것으로 세지 않는다.
     */
    suspend fun watch() {
        val work = WorkManager.getInstance(app)
        val runs = FinishedRuns()
        combine(work.getWorkInfosForUniqueWorkFlow("sync"), work.getWorkInfosForUniqueWorkFlow("sync-periodic")) { once, periodic -> once + periodic }
            .collect { infos ->
                if (!runs.next(infos.associate { it.id to it.state }) || !signedIn()) return@collect
                if (work.getWorkInfosForUniqueWorkFlow("sync-retry").first().none { it.state == WorkInfo.State.ENQUEUED }) record()
            }
    }

    fun clear() {
        prefs.edit { clear() }
        _lastAt.value = null
    }

    private fun record() {
        val at = now()
        prefs.edit { putLong(KEY, at) }
        _lastAt.value = at
    }

    private companion object {
        const val KEY = "last_at"
    }
}
