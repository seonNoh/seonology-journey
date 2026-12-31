package com.seonology.journey.feature.trips

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.toggleable
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Checkbox
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.style.TextDecoration
import androidx.compose.ui.unit.dp
import androidx.hilt.lifecycle.viewmodel.compose.hiltViewModel
import androidx.lifecycle.ViewModel
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.viewModelScope
import com.seonology.journey.api.model.ChecklistGroup
import com.seonology.journey.core.database.ChecklistDao
import com.seonology.journey.core.database.ChecklistRow
import com.seonology.journey.core.database.OutboxDao
import com.seonology.journey.core.database.TripDao
import com.seonology.journey.core.designsystem.EmptyState
import com.seonology.journey.core.designsystem.JourneyButton
import com.seonology.journey.core.designsystem.JourneyCard
import com.seonology.journey.core.designsystem.JourneyChip
import com.seonology.journey.core.designsystem.JourneyIconButton
import com.seonology.journey.core.designsystem.JourneyIcons
import com.seonology.journey.core.designsystem.JourneySpace
import com.seonology.journey.core.designsystem.JourneyTheme
import com.seonology.journey.core.designsystem.JourneyType
import com.seonology.journey.core.designsystem.LocalFloatingSpace
import com.seonology.journey.core.designsystem.OfflineBanner
import com.seonology.journey.core.designsystem.ProgressBar
import com.seonology.journey.core.designsystem.SectionHeader
import com.seonology.journey.core.sync.Edits
import com.seonology.journey.core.sync.LocalChange
import com.seonology.journey.core.sync.SyncEngine
import com.seonology.journey.core.sync.SyncTrigger
import dagger.assisted.Assisted
import dagger.assisted.AssistedFactory
import dagger.assisted.AssistedInject
import dagger.hilt.android.lifecycle.HiltViewModel
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.flatMapLatest
import kotlinx.coroutines.flow.stateIn
import kotlinx.coroutines.launch
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import com.seonology.journey.core.designsystem.R as Design

data class ChecklistState(
    val tripTitle: String = "",
    val items: List<ChecklistRow> = emptyList(),
    val online: Boolean = true,
    val waiting: Int = 0,
) {
    /** 서버가 정한 묶음 순서. 모르는 묶음은 준비물에 넣는다. */
    val groups: List<Pair<ChecklistGroup, List<ChecklistRow>>>
        get() = ChecklistGroup.entries.map { group -> group to items.filter { (ChecklistGroup.decode(it.groupName) ?: ChecklistGroup.PACKING) == group } }
            .filter { it.second.isNotEmpty() }
}

@OptIn(ExperimentalCoroutinesApi::class)
@HiltViewModel(assistedFactory = ChecklistViewModel.Factory::class)
class ChecklistViewModel @AssistedInject constructor(
    @Assisted private val openedId: String,
    trips: TripDao,
    checklists: ChecklistDao,
    outbox: OutboxDao,
    val undo: UndoQueue,
    private val engine: SyncEngine,
    private val trigger: SyncTrigger,
    connection: Connection,
) : ViewModel() {
    @AssistedFactory
    interface Factory {
        fun create(tripId: String): ChecklistViewModel
    }

    private val tripId = engine.current(openedId)

    val state: StateFlow<ChecklistState?> = combine(
        tripId.flatMapLatest { trips.observe(it) },
        tripId.flatMapLatest { checklists.observe(it) },
        undo.hidden,
        connection.online,
        outbox.observeWaiting(),
    ) { trip, items, hidden, online, waiting -> ChecklistState(trip?.title.orEmpty(), items.filter { it.id !in hidden }, online, waiting) }
        .stateIn(viewModelScope, SharingStarted.WhileSubscribed(5_000), null)

    fun add(title: String, group: ChecklistGroup) = save(
        // 여행의 임시 ID는 엔진이 서버의 ID로 바꾼다.
        Edits.createChecklist(openedId, JsonObject(mapOf("group_name" to JsonPrimitive(group.value), "title" to JsonPrimitive(title.trim())))),
    )

    fun check(item: ChecklistRow, checked: Boolean) = save(Edits.updateChecklist(item.id, JsonObject(mapOf("is_checked" to JsonPrimitive(checked)))))

    fun delete(item: ChecklistRow) = undo.defer(RemovedKind.CHECKLIST, item.id, item.title) {
        engine.save(Edits.deleteChecklist(item.id))
        trigger.request()
    }

    private fun save(change: LocalChange) = viewModelScope.launch {
        engine.save(change)
        trigger.request()
    }
}

@Composable
fun ChecklistRoute(
    tripId: String,
    onBack: () -> Unit,
    onTab: (TripTab) -> Unit,
    viewModel: ChecklistViewModel = hiltViewModel<ChecklistViewModel, ChecklistViewModel.Factory>(creationCallback = { it.create(tripId) }),
) {
    val state by viewModel.state.collectAsStateWithLifecycle()
    val snackbar = remember { SnackbarHostState() }
    UndoEffect(viewModel.undo, snackbar)
    ChecklistScreen(
        state ?: return, snackbar = snackbar, onBack = onBack, onTab = onTab,
        onAdd = { title, group -> viewModel.add(title, group) },
        onCheck = { item, checked -> viewModel.check(item, checked) },
        onDelete = { viewModel.delete(it) },
    )
}

/** 준비물. 넓은 화면에서는 입력을 왼쪽에, 목록을 오른쪽에 둔다. */
@Composable
fun ChecklistScreen(
    state: ChecklistState,
    modifier: Modifier = Modifier,
    snackbar: SnackbarHostState = remember { SnackbarHostState() },
    onBack: () -> Unit = {},
    onTab: (TripTab) -> Unit = {},
    onAdd: (title: String, group: ChecklistGroup) -> Unit = { _, _ -> },
    onCheck: (ChecklistRow, Boolean) -> Unit = { _, _ -> },
    onDelete: (ChecklistRow) -> Unit = {},
) {
    ScreenFrame(state.tripTitle, snackbar, modifier, onBack = onBack) {
        TripTabs(TripTab.CHECKLIST, onTab)
        if (isWide()) {
            Row(Modifier.fillMaxSize().padding(JourneySpace.page), horizontalArrangement = Arrangement.spacedBy(JourneySpace.section)) {
                Column(Modifier.weight(0.45f).verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(16.dp)) {
                    ChecklistTop(state, onAdd)
                }
                Column(Modifier.weight(0.55f).verticalScroll(rememberScrollState())) { ChecklistItems(state, onCheck, onDelete) }
            }
        } else {
            Column(
                Modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(JourneySpace.page).padding(bottom = LocalFloatingSpace.current),
                verticalArrangement = Arrangement.spacedBy(16.dp),
            ) {
                ChecklistTop(state, onAdd)
                ChecklistItems(state, onCheck, onDelete)
            }
        }
    }
}

@Composable
private fun ChecklistTop(state: ChecklistState, onAdd: (String, ChecklistGroup) -> Unit) {
    if (!state.online) OfflineBanner(waiting = state.waiting)
    val done = state.items.count { it.isChecked }
    if (state.items.isNotEmpty()) {
        ProgressBar(
            done.toFloat() / state.items.size,
            stringResource(R.string.tab_checklist),
            stringResource(R.string.checklist_progress, done, state.items.size),
        )
    }
    var title by rememberSaveable { mutableStateOf("") }
    var group by rememberSaveable { mutableStateOf(ChecklistGroup.PACKING) }
    JourneyCard(Modifier.fillMaxWidth()) {
        Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
            JourneyField(stringResource(R.string.checklist_new), title, { title = it }, Modifier.testTag("checklist-title"))
            FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                ChecklistGroup.entries.forEach { JourneyChip(stringResource(it.label()), it == group, onClick = { group = it }) }
            }
            JourneyButton(
                stringResource(Design.string.action_add),
                onClick = {
                    onAdd(title, group)
                    title = ""
                },
                modifier = Modifier.fillMaxWidth(),
                icon = JourneyIcons.Plus,
                enabled = title.isNotBlank(),
            )
        }
    }
}

@Composable
private fun ChecklistItems(state: ChecklistState, onCheck: (ChecklistRow, Boolean) -> Unit, onDelete: (ChecklistRow) -> Unit) {
    if (state.items.isEmpty()) {
        EmptyState(stringResource(R.string.checklist_empty), description = stringResource(R.string.checklist_empty_message), icon = JourneyIcons.Checklist)
        return
    }
    val c = JourneyTheme.colors
    state.groups.forEach { (group, items) ->
        SectionHeader(stringResource(group.label()))
        JourneyCard(Modifier.fillMaxWidth(), padded = false) {
            items.forEach { item ->
                Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                    Row(
                        Modifier.weight(1f).heightIn(min = JourneySpace.touch)
                            .toggleable(item.isChecked, role = Role.Checkbox, onValueChange = { onCheck(item, it) })
                            .padding(start = JourneySpace.page, top = 4.dp, bottom = 4.dp),
                        horizontalArrangement = Arrangement.spacedBy(12.dp),
                        verticalAlignment = Alignment.CenterVertically,
                    ) {
                        Checkbox(item.isChecked, onCheckedChange = null)
                        Text(
                            item.title,
                            color = if (item.isChecked) c.textSub else c.text,
                            style = JourneyType.body,
                            textDecoration = if (item.isChecked) TextDecoration.LineThrough else null,
                        )
                    }
                    JourneyIconButton(JourneyIcons.Trash, stringResource(R.string.checklist_delete, item.title), onClick = { onDelete(item) })
                }
            }
        }
    }
}
