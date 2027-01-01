package com.seonology.journey.feature.ledger

import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.hilt.lifecycle.viewmodel.compose.hiltViewModel
import androidx.lifecycle.ViewModel
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.viewModelScope
import com.seonology.journey.core.database.CategoryRuleDao
import com.seonology.journey.core.database.CategoryRuleRow
import com.seonology.journey.core.designsystem.ConfirmDialog
import com.seonology.journey.core.designsystem.EmptyState
import com.seonology.journey.core.designsystem.JourneyButton
import com.seonology.journey.core.designsystem.JourneyButtonStyle
import com.seonology.journey.core.designsystem.JourneyIconButton
import com.seonology.journey.core.designsystem.JourneyIcons
import com.seonology.journey.core.designsystem.JourneySpace
import com.seonology.journey.core.designsystem.JourneyTheme
import com.seonology.journey.core.designsystem.JourneyType
import com.seonology.journey.core.designsystem.ListRow
import com.seonology.journey.core.designsystem.LocalFloatingSpace
import com.seonology.journey.core.sync.LedgerEdits
import dagger.hilt.android.lifecycle.HiltViewModel
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.stateIn
import kotlinx.coroutines.launch
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import javax.inject.Inject
import com.seonology.journey.core.designsystem.R as Design

data class RulesState(val book: LedgerBook = LedgerBook(), val rules: List<CategoryRuleRow> = emptyList())

/** 가게나 품목의 이름으로 분류를 정하는 규칙 */
@HiltViewModel
class RulesViewModel @Inject constructor(private val data: LedgerData, rules: CategoryRuleDao) : ViewModel() {
    val state: StateFlow<RulesState?> = combine(data.book, rules.observeAll(), ::RulesState).stateIn(viewModelScope, SharingStarted.WhileSubscribed(5_000), null)

    fun save(form: RuleForm, rule: CategoryRuleRow?) {
        val fields = form.changes(rule) ?: return
        viewModelScope.launch { data.save(if (rule == null) LedgerEdits.createRule(fields) else LedgerEdits.updateRule(rule.id, fields)) }
    }

    fun remove(rule: CategoryRuleRow) {
        viewModelScope.launch { data.save(LedgerEdits.deleteRule(rule.id)) }
    }
}

data class RuleForm(
    val field: String = "merchant",
    val operator: String = "contains",
    val value: String = "",
    val categoryId: String? = null,
    /** null이면 분담을 바꾸지 않는다. */
    val scope: String? = null,
    val enabled: Boolean = true,
    /** 새로 만들 때 지난 거래의 분류도 바꾼다. */
    val past: Boolean = false,
) {
    val ready: Boolean get() = value.isNotBlank() && categoryId != null

    /** 저장할 칸. 고칠 때는 달라진 칸만 넣는다. 대상([field])은 만든 뒤에 바꿀 수 없다. */
    fun changes(rule: CategoryRuleRow?): JsonObject? {
        if (!ready) return null
        val fields = mapOf<String, JsonElement>(
            "operator" to JsonPrimitive(operator), "value" to JsonPrimitive(value.trim()), "category_id" to JsonPrimitive(categoryId), "scope" to text(scope),
        )
        if (rule == null) return JsonObject(fields + mapOf("field" to JsonPrimitive(field), "apply_to_past" to JsonPrimitive(past)))
        val before = mapOf<String, JsonElement>(
            "operator" to JsonPrimitive(rule.operator), "value" to JsonPrimitive(rule.value), "category_id" to JsonPrimitive(rule.categoryId),
            "scope" to text(rule.scope), "enabled" to JsonPrimitive(rule.enabled),
        )
        return JsonObject((fields + ("enabled" to JsonPrimitive(enabled))).filter { (key, value) -> before[key] != value }).takeIf { it.isNotEmpty() }
    }

    companion object {
        fun of(rule: CategoryRuleRow) = RuleForm(rule.field, rule.operator, rule.value, rule.categoryId, rule.scope, rule.enabled)
    }
}

@Composable
internal fun RulesRoute(onBack: () -> Unit, viewModel: RulesViewModel = hiltViewModel()) {
    val state by viewModel.state.collectAsStateWithLifecycle()
    RulesScreen(state ?: return, onBack = onBack, onSave = viewModel::save, onRemove = viewModel::remove)
}

@Composable
internal fun RulesScreen(
    state: RulesState,
    modifier: Modifier = Modifier,
    onBack: () -> Unit = {},
    onSave: (RuleForm, CategoryRuleRow?) -> Unit = { _, _ -> },
    onRemove: (CategoryRuleRow) -> Unit = {},
) {
    val c = JourneyTheme.colors
    var editingId by rememberSaveable { mutableStateOf<String?>(null) }
    var adding by rememberSaveable { mutableStateOf(false) }
    ScreenFrame(
        stringResource(R.string.ledger_rules), remember { SnackbarHostState() }, modifier, onBack = onBack,
        actions = { JourneyIconButton(JourneyIcons.Plus, stringResource(R.string.ledger_rule_add), { adding = true }, Modifier.testTag("rule-add")) },
    ) {
        Text(stringResource(R.string.ledger_rule_hint), Modifier.padding(horizontal = JourneySpace.page), color = c.textSub, style = JourneyType.sub)
        if (state.rules.isEmpty()) {
            EmptyState(
                stringResource(R.string.ledger_rule_empty), icon = JourneyIcons.Filter, actionLabel = stringResource(R.string.ledger_rule_add),
                onAction = { adding = true },
            )
        } else {
            LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(bottom = JourneySpace.page + LocalFloatingSpace.current)) {
                items(state.rules, key = { it.id }) { rule ->
                    val hits = remember(rule.payload) { json(rule.payload).string("hits")?.toIntOrNull() ?: 0 }
                    ListRow(
                        rule.value, Modifier.testTag("rule-${rule.id}"), icon = state.book.categoryIcon(rule.categoryId), subtitleLines = 2,
                        subtitle = listOfNotNull(
                            "${stringResource(ruleField(rule.field))} ${stringResource(ruleOperator(rule.operator))}", state.book.categoryName(rule.categoryId),
                            stringResource(R.string.ledger_rule_learned).takeIf { rule.source == "learned" },
                            stringResource(R.string.ledger_rule_off).takeIf { !rule.enabled },
                        ).joinToString(" · "),
                        trailing = { Text(stringResource(R.string.ledger_rule_hits, hits), color = c.textSub, style = JourneyType.sub) },
                        onClick = { editingId = rule.id },
                    )
                }
            }
        }
    }
    val editing = state.rules.find { it.id == editingId }
    if (editing != null || adding) {
        val close = {
            editingId = null
            adding = false
        }
        RuleSheet(
            state.book, editing, close,
            {
                onSave(it, editing)
                close()
            },
            onRemove = {
                editing?.let(onRemove)
                close()
            },
        )
    }
}

private fun ruleField(field: String): Int = when (field) {
    "item" -> R.string.ledger_rule_field_item
    "reg_no" -> R.string.ledger_rule_field_reg_no
    else -> R.string.ledger_merchant
}

private fun ruleOperator(operator: String): Int = when (operator) {
    "equals" -> R.string.ledger_rule_equals
    "prefix" -> R.string.ledger_rule_prefix
    else -> R.string.ledger_rule_contains
}

@Composable
private fun RuleSheet(book: LedgerBook, rule: CategoryRuleRow?, onDismiss: () -> Unit, onSave: (RuleForm) -> Unit, onRemove: () -> Unit) {
    val start = remember(rule?.id) { rule?.let { RuleForm.of(it) } ?: RuleForm() }
    var form by remember(rule?.id) { mutableStateOf(start) }
    var choosing by rememberSaveable { mutableStateOf(false) }
    var asking by rememberSaveable { mutableStateOf(false) }
    val sub: @Composable (Int) -> Unit = { Text(stringResource(it), color = JourneyTheme.colors.textSub, style = JourneyType.sub) }
    EditSheet(
        stringResource(if (rule == null) R.string.ledger_rule_add else R.string.ledger_rule_edit), form != start, form != start && form.ready, onDismiss, { onSave(form) },
    ) {
        if (rule == null) {
            sub(R.string.ledger_rule_field)
            Choices(listOf("merchant", "item", "reg_no").map { it to stringResource(ruleField(it)) }, form.field, { form = form.copy(field = it) })
        }
        sub(R.string.ledger_rule_operator)
        Choices(listOf("contains", "prefix", "equals").map { it to stringResource(ruleOperator(it)) }, form.operator, { form = form.copy(operator = it) })
        LedgerField(stringResource(R.string.ledger_rule_value), form.value, { form = form.copy(value = it) }, Modifier.testTag("rule-value"))
        ListRow(
            stringResource(R.string.ledger_category), Modifier.testTag("rule-category"),
            subtitle = if (form.categoryId == null) stringResource(R.string.ledger_choose) else book.categoryName(form.categoryId),
            icon = book.categoryIcon(form.categoryId), onClick = { choosing = true },
        )
        sub(R.string.ledger_share)
        Choices(
            listOf(
                null to stringResource(R.string.ledger_rule_any_scope), "shared" to stringResource(R.string.ledger_scope_ours),
                "personal" to stringResource(R.string.ledger_rule_personal),
            ),
            form.scope, { form = form.copy(scope = it) },
        )
        if (rule == null) {
            SwitchRow(stringResource(R.string.ledger_rule_past), form.past, { form = form.copy(past = it) }, Modifier.testTag("rule-past"))
        } else {
            SwitchRow(stringResource(R.string.ledger_rule_enabled), form.enabled, { form = form.copy(enabled = it) }, Modifier.testTag("rule-enabled"))
            JourneyButton(stringResource(Design.string.action_delete), { asking = true }, Modifier.testTag("rule-delete"), JourneyButtonStyle.Danger)
        }
    }
    if (choosing) {
        CategorySheet(
            book, SPENDING_FLOWS, form.categoryId,
            {
                form = form.copy(categoryId = it)
                choosing = false
            },
            { choosing = false },
        )
    }
    if (asking) {
        ConfirmDialog(
            stringResource(R.string.ledger_rule_delete_ask), stringResource(Design.string.action_delete), onRemove, { asking = false },
            message = stringResource(R.string.ledger_rule_delete_body), destructive = true,
        )
    }
}
