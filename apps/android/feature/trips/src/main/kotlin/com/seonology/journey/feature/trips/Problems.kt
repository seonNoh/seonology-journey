package com.seonology.journey.feature.trips

import com.seonology.journey.core.database.ChecklistDao
import com.seonology.journey.core.database.OutboxDao
import com.seonology.journey.core.database.OutboxEntry
import com.seonology.journey.core.database.PlanCardDao
import com.seonology.journey.core.database.TripDao
import com.seonology.journey.core.database.TripDayDao
import com.seonology.journey.core.sync.Entities
import com.seonology.journey.core.sync.LocalChange
import com.seonology.journey.core.sync.SyncEngine
import com.seonology.journey.core.sync.SyncTrigger
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.map
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.jsonPrimitive
import javax.inject.Inject

/** 두 사람이 다르게 고친 칸. 상세는 `details.dep_station`처럼 안쪽 칸까지 나눈다. */
data class FieldDiff(val key: String, val mine: JsonElement, val theirs: JsonElement)

/** 사람이 골라야 하는 변경. [conflict]이면 두 값 가운데 하나를, 아니면 다시 보내기나 버리기를 고른다. */
data class Problem(
    val opId: String,
    val entity: String,
    val entityId: String,
    val tripId: String?,
    val title: String,
    val conflict: Boolean,
    val diffs: List<FieldDiff> = emptyList(),
    val reason: String? = null,
    val canResend: Boolean = false,
)

object ProblemDiff {
    /** 내 요청에 있는 칸 가운데 최신 값과 다른 것 */
    fun of(mine: JsonObject, theirs: JsonObject): List<FieldDiff> = mine.flatMap { (key, value) ->
        val now = theirs[key] ?: JsonNull
        when {
            key == "version" || same(value, now) -> emptyList()
            value is JsonObject && now is JsonObject && key != "geom" -> (value.keys + now.keys).mapNotNull { inner ->
                val a = value[inner] ?: JsonNull
                val b = now[inner] ?: JsonNull
                if (same(a, b)) null else FieldDiff("$key.$inner", a, b)
            }
            else -> listOf(FieldDiff(key, value, now))
        }
    }

    /** 서버가 같은 시각을 다른 표기로 돌려줘도 같은 값으로 본다. */
    private fun same(a: JsonElement, b: JsonElement): Boolean {
        if (a == b) return true
        val left = runCatching { a.jsonPrimitive.contentOrNull }.getOrNull() ?: return false
        val right = runCatching { b.jsonPrimitive.contentOrNull }.getOrNull() ?: return false
        return left == right || instantMs(left)?.let { it == instantMs(right) } == true
    }
}

/** 여행, 일차, 카드, 준비물의 충돌과 거절. 사진과 설정은 각 화면이 다룬다. */
class Problems @Inject constructor(
    private val outbox: OutboxDao,
    private val trips: TripDao,
    private val days: TripDayDao,
    private val cards: PlanCardDao,
    private val checklists: ChecklistDao,
    private val engine: SyncEngine,
    private val trigger: SyncTrigger,
) {
    val all: Flow<List<Problem>> = outbox.observeProblems().map { entries -> entries.mapNotNull { describe(it) } }

    private suspend fun describe(entry: OutboxEntry): Problem? {
        val theirs = json(entry.theirs.orEmpty())
        val (title, tripId) = when (entry.entity) {
            Entities.TRIP -> trips.find(entry.entityId)?.title to entry.entityId
            Entities.TRIP_DAY -> days.find(entry.entityId).let { it?.travelDate to it?.tripId }
            Entities.PLAN_CARD -> cards.find(entry.entityId).let { it?.title to it?.tripId }
            Entities.CHECKLIST -> checklists.find(entry.entityId).let { it?.title to it?.tripId }
            else -> return null
        }
        val conflict = entry.state == OutboxEntry.CONFLICT
        return Problem(
            opId = entry.opId,
            entity = entry.entity,
            entityId = entry.entityId,
            tripId = tripId,
            title = title ?: (theirs["title"] as? JsonPrimitive)?.contentOrNull.orEmpty(),
            conflict = conflict,
            diffs = if (conflict) ProblemDiff.of(json(entry.body.orEmpty()), theirs) else emptyList(),
            reason = entry.lastError,
            canResend = !conflict && entry.method != "DELETE",
        )
    }

    suspend fun choose(problem: Problem, keepMine: Boolean) {
        engine.choose(problem.opId, problem.entityId, keepMine)
        trigger.request()
    }

    suspend fun discard(problem: Problem) {
        engine.discard(problem.opId, problem.entityId)
        trigger.request()
    }

    /** 같은 내용을 새 요청으로 바꿔 다시 보낸다. */
    suspend fun resend(problem: Problem) {
        val entry = outbox.forEntity(problem.entityId).find { it.opId == problem.opId } ?: return
        engine.save(LocalChange.Update(entry.entity, entry.entityId, entry.path, json(entry.body.orEmpty())))
        trigger.request()
    }
}
