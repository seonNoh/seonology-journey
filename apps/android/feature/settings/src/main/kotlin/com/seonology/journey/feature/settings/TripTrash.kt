package com.seonology.journey.feature.settings

import android.content.Context
import androidx.core.content.edit
import com.seonology.journey.core.database.OutboxDao
import com.seonology.journey.core.database.OutboxEntry
import com.seonology.journey.core.database.Transactor
import com.seonology.journey.core.database.TripDao
import com.seonology.journey.core.database.TripRow
import com.seonology.journey.core.network.ApiFailure
import com.seonology.journey.core.network.ApiJson
import com.seonology.journey.core.network.JourneyApi
import com.seonology.journey.core.sync.SyncEngine
import com.seonology.journey.core.sync.SyncTrigger
import com.seonology.journey.core.sync.TripStore
import dagger.hilt.android.qualifiers.ApplicationContext
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.first
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.jsonObject
import java.util.concurrent.TimeUnit
import javax.inject.Inject
import javax.inject.Singleton

@Serializable
data class DeletedTrip(val id: String, val title: String, val startDate: String, val endDate: String, val deletedAt: Long, val payload: String)

enum class RestoreResult { Restored, Gone, Offline, Failed }

/** 서버에서 여행을 되살린다. 휴지통에 없으면 404를 던진다. */
internal typealias RestoreTrip = suspend (tripId: String) -> Unit

/**
 * 이 휴대폰에서 지운 여행의 목록. 서버에 휴지통 목록이 없어, 앱이 켜져 있는 동안 목록에서 사라진 여행을 기록한다.
 * 서버와 같이 30일 동안 둔다.
 */
@Singleton
class TripTrash internal constructor(
    context: Context,
    private val trips: TripDao,
    private val outbox: OutboxDao,
    private val transactor: Transactor,
    private val engine: SyncEngine,
    private val trigger: SyncTrigger,
    private val restoreTrip: RestoreTrip,
    private val now: () -> Long,
) {
    @Inject
    constructor(
        @ApplicationContext context: Context,
        trips: TripDao,
        outbox: OutboxDao,
        transactor: Transactor,
        engine: SyncEngine,
        trigger: SyncTrigger,
        api: JourneyApi,
    ) : this(context, trips, outbox, transactor, engine, trigger, { api.restoreTrip(it) }, System::currentTimeMillis)

    private val prefs = context.getSharedPreferences("journey_trash", Context.MODE_PRIVATE)
    private val _items = MutableStateFlow(load())
    val items: StateFlow<List<DeletedTrip>> = _items.asStateFlow()

    /** 바로 앞에 본 목록. null이면 다음 목록을 기준으로 삼기만 한다. */
    @Volatile
    private var known: List<TripRow>? = null

    /** `:app`이 앱의 범위에서 한 번 실행한다. */
    suspend fun watch() = trips.observeAll().collect { rows ->
        val before = known
        known = rows
        if (before == null) return@collect
        val ids = rows.map { it.id }.toSet()
        // 인터넷 없이 만든 여행은 전송한 뒤에 번호가 바뀐다. 사라진 것이 아니다.
        val renamed = engine.idAliases.first().keys
        val gone = before.filter { it.id !in ids && it.id !in renamed }
        val kept = _items.value.filter { it.id !in ids } // 되돌리기나 다른 기기에서 되살린 여행
        if (known == null) return@collect // 그사이 로그아웃해 자료를 지웠다
        if (gone.isNotEmpty() || kept.size != _items.value.size) {
            save(gone.map { DeletedTrip(it.id, it.title, it.startDate, it.endDate, now(), it.payload) } + kept)
        }
    }

    suspend fun restore(id: String): RestoreResult {
        val item = _items.value.find { it.id == id } ?: return RestoreResult.Gone
        if (undoUnsent(item)) return RestoreResult.Restored.also { forget(id) }
        // 보냈지만 답을 받지 못한 삭제가 남아 있으면, 되살린 뒤에 다시 지워지지 않도록 먼저 끝낸다.
        if (deletes(id).isNotEmpty()) engine.run()
        if (deletes(id).isNotEmpty()) return RestoreResult.Offline
        return try {
            restoreTrip(id)
            forget(id)
            trigger.request()
            RestoreResult.Restored
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            when (val failure = ApiFailure.from(e)) {
                ApiFailure.Offline -> RestoreResult.Offline
                is ApiFailure.Http if failure.code == 404 -> RestoreResult.Gone.also { forget(id) }
                else -> RestoreResult.Failed
            }
        }
    }

    /** 로그아웃한 뒤에 부른다. 자료를 비우는 것을 삭제로 기록하지 않는다. */
    fun clear() {
        known = null
        save(emptyList())
    }

    private suspend fun deletes(id: String) = outbox.forEntity(id).filter { it.method == "DELETE" }

    /** 아직 보내지 않은 삭제는 서버에 묻지 않고 취소한다. */
    private suspend fun undoUnsent(item: DeletedTrip): Boolean {
        var undone = false
        transactor.run {
            val waiting = deletes(item.id)
            if (waiting.isNotEmpty() && waiting.all { it.state == OutboxEntry.PENDING && it.attempts == 0 }) {
                waiting.forEach { outbox.delete(it.opId) }
                TripStore(trips).put(item.id, ApiJson.parseToJsonElement(item.payload).jsonObject)
                undone = true
            }
        }
        return undone
    }

    private fun forget(id: String) = save(_items.value.filterNot { it.id == id })

    private fun save(items: List<DeletedTrip>) {
        _items.value = items
        prefs.edit { putString(KEY, ApiJson.encodeToString(items)) }
    }

    private fun load(): List<DeletedTrip> {
        val saved = prefs.getString(KEY, null) ?: return emptyList()
        val oldest = now() - KEPT_MS
        return runCatching { ApiJson.decodeFromString<List<DeletedTrip>>(saved) }.getOrDefault(emptyList()).filter { it.deletedAt >= oldest }
    }

    private companion object {
        const val KEY = "trips"
        val KEPT_MS = TimeUnit.DAYS.toMillis(30)
    }
}
