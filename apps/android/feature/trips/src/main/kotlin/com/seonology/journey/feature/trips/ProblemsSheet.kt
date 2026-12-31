package com.seonology.journey.feature.trips

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import com.seonology.journey.api.model.TripDay
import com.seonology.journey.core.designsystem.JourneyButton
import com.seonology.journey.core.designsystem.JourneyButtonStyle
import com.seonology.journey.core.designsystem.JourneyCard
import com.seonology.journey.core.designsystem.JourneyIcons
import com.seonology.journey.core.designsystem.JourneyShape
import com.seonology.journey.core.designsystem.JourneySheet
import com.seonology.journey.core.designsystem.JourneyTheme
import com.seonology.journey.core.designsystem.JourneyType
import com.seonology.journey.core.designsystem.ListRow
import com.seonology.journey.core.sync.SyncEngine
import kotlinx.serialization.json.JsonElement
import com.seonology.journey.core.designsystem.R as Design

class ProblemActions(
    val onChoose: (problem: Problem, keepMine: Boolean) -> Unit = { _, _ -> },
    val onDiscard: (Problem) -> Unit = {},
    val onResend: (Problem) -> Unit = {},
)

/** 충돌이나 거절이 있을 때 목록 위에 두는 한 줄 */
@Composable
internal fun ProblemsRow(count: Int, modifier: Modifier = Modifier, onClick: () -> Unit) {
    JourneyCard(modifier.fillMaxWidth(), padded = false) {
        ListRow(stringResource(R.string.problems_open, count), Modifier.testTag("problems-open"), icon = JourneyIcons.Warning, onClick = onClick)
    }
}

/** 두 사람이 같은 칸을 고친 변경은 두 값을 나란히 보여 주고, 거절된 변경은 이유와 함께 다시 보내거나 버리게 한다. */
@Composable
internal fun ProblemsSheet(problems: List<Problem>, days: List<TripDay>, zone: String, actions: ProblemActions, onDismiss: () -> Unit) {
    JourneySheet(onDismiss, title = stringResource(R.string.problems_title)) {
        Column(Modifier.verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(12.dp)) {
            problems.forEach { problem -> JourneyCard(Modifier.fillMaxWidth()) { ProblemBody(problem, days, zone, actions) } }
        }
    }
}

@Composable
private fun ProblemBody(problem: Problem, days: List<TripDay>, zone: String, actions: ProblemActions) {
    val c = JourneyTheme.colors
    Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
        Text(problem.title, color = c.text, style = JourneyType.title)
        if (problem.conflict) {
            Text(stringResource(R.string.problems_conflict), color = c.textSub, style = JourneyType.sub)
            problem.diffs.forEach { diff ->
                Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
                    Text(stringResource(fieldLabel(diff.key)), color = c.text, style = JourneyType.subStrong)
                    SideBySide(
                        { Value(R.string.problems_mine, diff.key, diff.mine, days, zone, it) },
                        { Value(R.string.problems_theirs, diff.key, diff.theirs, days, zone, it) },
                    )
                }
            }
            SideBySide(
                { JourneyButton(stringResource(R.string.problems_keep_mine), { actions.onChoose(problem, true) }, it.testTag("keep-mine")) },
                {
                    JourneyButton(
                        stringResource(R.string.problems_use_latest), { actions.onChoose(problem, false) },
                        it.testTag("use-latest"), JourneyButtonStyle.Secondary,
                    )
                },
            )
        } else {
            val reason = when (problem.reason) {
                "missing" -> R.string.problems_missing
                "conflict", SyncEngine.CHANGED -> R.string.problems_conflict
                else -> R.string.problems_rejected
            }
            Text(stringResource(reason), color = c.textSub, style = JourneyType.sub)
            SideBySide(
                {
                    JourneyButton(
                        stringResource(Design.string.action_resend), { actions.onResend(problem) }, it.testTag("resend"),
                        enabled = problem.canResend && problem.reason != "missing",
                    )
                },
                { JourneyButton(stringResource(R.string.problems_discard), { actions.onDiscard(problem) }, it.testTag("discard"), JourneyButtonStyle.Danger) },
            )
        }
    }
}

/** 두 개를 나란히 둔다. 글자를 크게 쓰는 기기에서는 위아래로 놓는다. */
@Composable
internal fun SideBySide(first: @Composable (Modifier) -> Unit, second: @Composable (Modifier) -> Unit) {
    if (isLargeText()) {
        Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
            first(Modifier.fillMaxWidth())
            second(Modifier.fillMaxWidth())
        }
    } else {
        Row(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            first(Modifier.weight(1f))
            second(Modifier.weight(1f))
        }
    }
}

@Composable
private fun Value(label: Int, key: String, value: JsonElement, days: List<TripDay>, zone: String, modifier: Modifier) {
    val c = JourneyTheme.colors
    Column(modifier.background(c.bgWeak, JourneyShape.input).padding(12.dp)) {
        Text(stringResource(label), color = c.textSub, style = JourneyType.caption)
        Text(valueName(key, value, days, zone), color = c.text, style = JourneyType.body)
    }
}
