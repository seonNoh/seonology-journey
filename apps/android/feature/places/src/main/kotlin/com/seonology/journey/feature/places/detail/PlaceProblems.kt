package com.seonology.journey.feature.places.detail

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import com.seonology.journey.core.database.OutboxDao
import com.seonology.journey.core.database.OutboxEntry
import com.seonology.journey.core.designsystem.JourneyButton
import com.seonology.journey.core.designsystem.JourneyButtonStyle
import com.seonology.journey.core.designsystem.JourneyCard
import com.seonology.journey.core.designsystem.JourneyTheme
import com.seonology.journey.core.designsystem.JourneyType
import com.seonology.journey.core.network.ApiJson
import com.seonology.journey.core.sync.Entities
import com.seonology.journey.core.sync.LocalChange
import com.seonology.journey.core.sync.PlaceEdits
import com.seonology.journey.core.sync.SyncEngine
import com.seonology.journey.core.sync.SyncTrigger
import com.seonology.journey.feature.places.R
import com.seonology.journey.feature.places.list.SideBySide
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.map
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.intOrNull
import kotlinx.serialization.json.jsonObject
import javax.inject.Inject
import com.seonology.journey.core.designsystem.R as Design

/** 두 사람이 다르게 고친 글. null은 비어 있는 값이다. */
data class PlaceDiff(val key: String, val mine: String?, val theirs: String?)

/** 사람이 골라야 하는 변경. [conflict]이면 두 값 가운데 하나를, 아니면 다시 보내기나 버리기를 고른다. */
data class PlaceProblem(
    val opId: String,
    val entity: String,
    val id: String,
    val conflict: Boolean,
    val diffs: List<PlaceDiff> = emptyList(),
    val canResend: Boolean = false,
)

/** 장소, 메모, 방문, 메뉴, 찜, 기록 제외 구역의 충돌과 거절 */
class PlaceProblems @Inject constructor(private val outbox: OutboxDao, private val engine: SyncEngine, private val trigger: SyncTrigger) {
    val all: Flow<List<PlaceProblem>> = outbox.observeProblems().map { entries -> entries.filter { it.entity in KINDS }.map(::describe) }

    suspend fun choose(problem: PlaceProblem, keepMine: Boolean) {
        engine.choose(problem.opId, problem.id, keepMine)
        trigger.request()
    }

    suspend fun discard(problem: PlaceProblem) {
        engine.discard(problem.opId, problem.id)
        trigger.request()
    }

    /** 같은 내용을 새 요청으로 바꿔 다시 보낸다. 별점은 통째로 바꾸는 동작이라 고치기 요청으로 바꾸지 않는다. */
    suspend fun resend(problem: PlaceProblem) {
        val entry = outbox.forEntity(problem.id).find { it.opId == problem.opId } ?: return
        val body = json(entry.body)
        engine.save(
            if (entry.method == "PUT") {
                PlaceEdits.rateVisit(entry.entityId, body.primitive("stars")?.intOrNull, body.primitive("again")?.intOrNull, body.primitive("comment")?.contentOrNull)
            } else {
                LocalChange.Update(entry.entity, entry.entityId, entry.path, body)
            },
        )
        trigger.request()
    }

    companion object {
        private val KINDS = setOf(Entities.PLACE, Entities.PLACE_PROFILE, Entities.VISIT, Entities.VISIT_DISH, Entities.WISH_PLACE, Entities.PRIVATE_ZONE)

        /** 화면에서 나란히 보여 줄 수 있는 칸. 좌표처럼 글이 아닌 칸은 이름도 값도 보여 주지 않는다. */
        private val SHOWN = setOf("alias", "memo", "note", "name", "comment")

        fun describe(entry: OutboxEntry): PlaceProblem {
            val conflict = entry.state == OutboxEntry.CONFLICT
            return PlaceProblem(
                opId = entry.opId, entity = entry.entity, id = entry.entityId, conflict = conflict,
                diffs = if (conflict) diffs(json(entry.body), json(entry.theirs)) else emptyList(),
                canResend = !conflict && entry.method != "DELETE" && entry.lastError != "missing",
            )
        }

        private fun diffs(mine: JsonObject, theirs: JsonObject) = mine.keys.filter { it in SHOWN }
            .map { PlaceDiff(it, mine.primitive(it)?.contentOrNull, theirs.primitive(it)?.contentOrNull) }.filter { it.mine != it.theirs }

        private fun json(text: String?): JsonObject =
            text?.let { runCatching { ApiJson.parseToJsonElement(it).jsonObject }.getOrNull() } ?: JsonObject(emptyMap())

        private fun JsonObject.primitive(key: String) = this[key] as? JsonPrimitive
    }
}

internal class PlaceProblemActions(
    val onChoose: (PlaceProblem, Boolean) -> Unit = { _, _ -> },
    val onDiscard: (PlaceProblem) -> Unit = {},
    val onResend: (PlaceProblem) -> Unit = {},
)

/** 충돌은 두 값을 나란히 보여 주고, 거절은 다시 보내거나 버리게 한다. */
@Composable
internal fun PlaceProblemCard(problem: PlaceProblem, actions: PlaceProblemActions, modifier: Modifier = Modifier) {
    val c = JourneyTheme.colors
    JourneyCard(modifier.fillMaxWidth().testTag("problem")) {
        Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
            if (problem.conflict) {
                Text(stringResource(R.string.places_conflict), color = c.text, style = JourneyType.bodyStrong)
                problem.diffs.forEach { diff ->
                    Text(stringResource(diffLabel(diff.key)), color = c.text, style = JourneyType.subStrong)
                    SideBySide(
                        first = { DiffValue(R.string.places_conflict_mine, diff.mine, it) },
                        second = { DiffValue(R.string.places_conflict_theirs, diff.theirs, it) },
                    )
                }
                SideBySide(
                    first = { JourneyButton(stringResource(R.string.places_conflict_keep_mine), { actions.onChoose(problem, true) }, it.testTag("keep-mine")) },
                    second = {
                        JourneyButton(
                            stringResource(R.string.places_conflict_use_theirs), { actions.onChoose(problem, false) }, it.testTag("use-theirs"),
                            JourneyButtonStyle.Secondary,
                        )
                    },
                )
            } else {
                Text(stringResource(R.string.places_rejected), color = c.text, style = JourneyType.body)
                SideBySide(
                    first = { JourneyButton(stringResource(Design.string.action_resend), { actions.onResend(problem) }, it.testTag("resend"), enabled = problem.canResend) },
                    second = { JourneyButton(stringResource(R.string.places_rejected_discard), { actions.onDiscard(problem) }, it.testTag("discard"), JourneyButtonStyle.Danger) },
                )
            }
        }
    }
}

@Composable
private fun DiffValue(label: Int, value: String?, modifier: Modifier) {
    val c = JourneyTheme.colors
    Column(modifier) {
        Text(stringResource(label), color = c.textSub, style = JourneyType.caption)
        Text(value?.ifBlank { null } ?: stringResource(R.string.places_blank), color = c.text, style = JourneyType.sub)
    }
}

private fun diffLabel(key: String): Int = when (key) {
    "alias" -> R.string.places_alias
    "name" -> R.string.places_dish_name
    "comment" -> R.string.places_comment
    else -> R.string.places_memo
}
