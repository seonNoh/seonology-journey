package com.seonology.journey.feature.ledger

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import com.seonology.journey.core.database.OutboxDao
import com.seonology.journey.core.database.OutboxEntry
import com.seonology.journey.core.designsystem.AmountText
import com.seonology.journey.core.designsystem.JourneyButton
import com.seonology.journey.core.designsystem.JourneyButtonStyle
import com.seonology.journey.core.designsystem.JourneyShape
import com.seonology.journey.core.designsystem.JourneyTheme
import com.seonology.journey.core.designsystem.JourneyType
import com.seonology.journey.core.model.Money
import com.seonology.journey.core.model.TimeText
import com.seonology.journey.core.sync.Entities
import com.seonology.journey.core.sync.LocalChange
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.map
import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonNull
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.longOrNull
import java.time.OffsetDateTime
import java.time.ZoneId
import javax.inject.Inject
import kotlin.math.abs
import com.seonology.journey.core.designsystem.R as Design

/** 두 사람이 다르게 고친 칸 */
data class LedgerDiff(val key: String, val mine: JsonElement, val theirs: JsonElement)

/** 사람이 골라야 하는 변경. [conflict]이면 두 값 가운데 하나를, 아니면 다시 보내기나 버리기를 고른다. */
data class LedgerProblem(
    val opId: String,
    val entity: String,
    val id: String,
    val conflict: Boolean,
    val diffs: List<LedgerDiff> = emptyList(),
    val reason: String? = null,
    val canResend: Boolean = false,
)

/** 거래, 계정, 규칙, 가구 설정의 충돌과 거절. 영수증은 영수증 화면이 다룬다. */
class LedgerProblems @Inject constructor(private val outbox: OutboxDao, private val data: LedgerData) {
    val all: Flow<List<LedgerProblem>> = outbox.observeProblems().map { entries -> entries.filter { it.entity in KINDS }.map(::describe) }

    suspend fun choose(problem: LedgerProblem, keepMine: Boolean) = data.choose(problem.opId, problem.id, keepMine)
    suspend fun discard(problem: LedgerProblem) = data.discard(problem.opId, problem.id)

    /** 같은 내용을 새 요청으로 바꿔 다시 보낸다. */
    suspend fun resend(problem: LedgerProblem) {
        val entry = outbox.forEntity(problem.id).find { it.opId == problem.opId } ?: return
        data.save(LocalChange.Update(entry.entity, entry.entityId, entry.path, json(entry.body)))
    }

    companion object {
        private val KINDS = setOf(Entities.TRANSACTION, Entities.ACCOUNT, Entities.CATEGORY_RULE, Entities.HOUSEHOLD_SETTINGS)

        fun describe(entry: OutboxEntry): LedgerProblem {
            val conflict = entry.state == OutboxEntry.CONFLICT
            return LedgerProblem(
                opId = entry.opId, entity = entry.entity, id = entry.entityId, conflict = conflict,
                diffs = if (conflict) diffs(json(entry.body), json(entry.theirs)) else emptyList(),
                reason = entry.lastError, canResend = !conflict && entry.method != "DELETE" && entry.lastError != "missing",
            )
        }

        /** 내 요청에 있는 칸 가운데 최신 값과 다른 것 */
        fun diffs(mine: JsonObject, theirs: JsonObject): List<LedgerDiff> = mine.filterKeys { it != "version" && it != "learn" }.mapNotNull { (key, value) ->
            val now = theirs[key] ?: JsonNull
            if (same(key, value, now)) null else LedgerDiff(key, value, now)
        }

        private fun same(key: String, a: JsonElement, b: JsonElement): Boolean = when (key) {
            // 요청의 나눈 금액에는 서버가 채우는 번호와 엔 금액이 없다.
            "splits" -> parts(a) == parts(b)
            "shares" -> shares(a) == shares(b)
            "occurred_at" -> a == b || instant(a)?.let { it == instant(b) } == true
            else -> a == b
        }

        fun parts(value: JsonElement): List<Pair<String?, Long>> = (value as? JsonArray).orEmpty().filterIsInstance<JsonObject>()
            .map { it.string("category_id") to ((it["amount_minor"] as? JsonPrimitive)?.longOrNull ?: 0) }

        fun shares(value: JsonElement): Map<String?, Long> = (value as? JsonArray).orEmpty().filterIsInstance<JsonObject>()
            .associate { it.string("user_sub") to ((it["share_bps"] as? JsonPrimitive)?.longOrNull ?: 0) }

        private fun instant(value: JsonElement) =
            (value as? JsonPrimitive)?.contentOrNull?.let { runCatching { OffsetDateTime.parse(it).toInstant() }.getOrNull() }
    }
}

internal class LedgerProblemActions(
    val onChoose: (LedgerProblem, Boolean) -> Unit = { _, _ -> },
    val onDiscard: (LedgerProblem) -> Unit = {},
    val onResend: (LedgerProblem) -> Unit = {},
)

/** 충돌은 두 값을 나란히 보여 주고, 거절은 다시 보내거나 버리게 한다. [currency]는 나눈 금액의 통화이다. */
@Composable
internal fun ProblemCard(
    problem: LedgerProblem,
    book: LedgerBook,
    actions: LedgerProblemActions,
    modifier: Modifier = Modifier,
    currency: String = Money.JPY,
    zone: String = "Asia/Tokyo",
) {
    val c = JourneyTheme.colors
    Card(modifier.testTag("problem")) {
        Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
            if (problem.conflict) {
                Text(stringResource(R.string.ledger_conflict), color = c.text, style = JourneyType.bodyStrong)
                problem.diffs.forEach { diff ->
                    Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
                        Text(stringResource(fieldName(diff.key)), color = c.text, style = JourneyType.subStrong)
                        SideBySide(
                            { ProblemValue(R.string.ledger_conflict_mine, diff.key, diff.mine, book, currency, zone, it) },
                            { ProblemValue(R.string.ledger_conflict_theirs, diff.key, diff.theirs, book, currency, zone, it) },
                        )
                    }
                }
                SideBySide(
                    { JourneyButton(stringResource(R.string.ledger_conflict_keep_mine), { actions.onChoose(problem, true) }, it.testTag("keep-mine")) },
                    {
                        JourneyButton(
                            stringResource(R.string.ledger_conflict_use_theirs), { actions.onChoose(problem, false) },
                            it.testTag("use-theirs"), JourneyButtonStyle.Secondary,
                        )
                    },
                )
            } else {
                Text(
                    stringResource(if (problem.reason == "missing") R.string.ledger_rejected_missing else R.string.ledger_rejected),
                    color = c.text, style = JourneyType.body,
                )
                SideBySide(
                    { JourneyButton(stringResource(Design.string.action_resend), { actions.onResend(problem) }, it.testTag("resend"), enabled = problem.canResend) },
                    { JourneyButton(stringResource(R.string.ledger_rejected_discard), { actions.onDiscard(problem) }, it.testTag("discard"), JourneyButtonStyle.Danger) },
                )
            }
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
private fun ProblemValue(label: Int, key: String, value: JsonElement, book: LedgerBook, currency: String, zone: String, modifier: Modifier) {
    val c = JourneyTheme.colors
    Column(modifier.background(c.bgWeak, JourneyShape.input).padding(12.dp)) {
        Text(stringResource(label), color = c.textSub, style = JourneyType.caption)
        when (key) {
            "total" -> money(value)?.let { AmountText(it) } ?: ValueText(null)
            "splits" -> LedgerProblems.parts(value).forEach { (category, minor) ->
                Text(book.categoryName(category), color = c.text, style = JourneyType.sub)
                AmountText(Money(abs(minor), currency), style = JourneyType.subStrong)
            }
            "shares" -> LedgerProblems.shares(value).forEach { (sub, bps) -> ValueText("${book.personName(sub)} ${MoneyPad.percent(bps.toInt())}%") }
            else -> ValueText(valueName(key, (value as? JsonPrimitive)?.contentOrNull, book, zone))
        }
    }
}

@Composable
private fun ValueText(text: String?) =
    Text(text ?: stringResource(R.string.ledger_unset), color = JourneyTheme.colors.text, style = JourneyType.body)

private fun money(value: JsonElement): Money? {
    val json = value as? JsonObject ?: return null
    val minor = (json["minor"] as? JsonPrimitive)?.longOrNull ?: return null
    val currency = json.string("currency") ?: return null
    return Money(minor, currency)
}

@Composable
private fun valueName(key: String, value: String?, book: LedgerBook, zone: String): String? = when (key) {
    "category_id" -> book.categoryName(value)
    "account_id" -> book.accountName(value)
    "beneficiary_sub" -> value?.let { book.personName(it) }
    "trip_id" -> if (value == null) stringResource(R.string.ledger_no_trip) else book.trip(value)?.title
    "scope" -> stringResource(if (value == "personal") R.string.ledger_scope_me else R.string.ledger_scope_ours)
    "visibility" -> stringResource(if (value == "private") R.string.ledger_private else R.string.ledger_visible_both)
    "occurred_at" -> value?.let { at ->
        runCatching { OffsetDateTime.parse(at).atZoneSameInstant(ZoneId.of(zone)).toLocalDate() }.getOrNull()
            ?.let { "${dateText(it)} ${TimeText.hourMinute(at, zone).orEmpty()}" } ?: at
    }
    "enabled", "income_gross", "in_net_worth" -> stringResource(if (value == "true") R.string.ledger_on else R.string.ledger_off)
    else -> value
}

internal fun fieldName(key: String): Int = when (key) {
    "total" -> R.string.ledger_amount
    "merchant_name", "merchant_id" -> R.string.ledger_merchant
    "category_id", "splits" -> R.string.ledger_category
    "account_id", "entries" -> R.string.ledger_account
    "scope", "shares", "beneficiary_sub", "share_mode", "share_bps" -> R.string.ledger_share
    "occurred_at", "occurred_tz" -> R.string.ledger_occurred
    "trip_id" -> R.string.ledger_trip
    "note" -> R.string.ledger_note
    "visibility" -> R.string.ledger_visibility
    "name" -> R.string.ledger_name
    "month_start_day" -> R.string.ledger_household_start_day
    "base_currency" -> R.string.ledger_household_currency
    "income_gross" -> R.string.ledger_household_gross
    "value", "operator" -> R.string.ledger_rule_value
    "enabled" -> R.string.ledger_rule_enabled
    "fx_fee_bps" -> R.string.ledger_account_fee
    "in_net_worth" -> R.string.ledger_account_net_worth
    "closed_at" -> R.string.ledger_account_closed
    else -> R.string.ledger_field_other
}
