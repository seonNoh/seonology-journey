package com.seonology.journey.feature.places.rating

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.selection.selectableGroup
import androidx.compose.foundation.verticalScroll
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
import androidx.compose.ui.draw.clip
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import androidx.hilt.lifecycle.viewmodel.compose.hiltViewModel
import androidx.lifecycle.ViewModel
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.viewModelScope
import androidx.navigation3.runtime.EntryProviderScope
import androidx.navigation3.runtime.NavKey
import com.seonology.journey.api.model.Visit
import com.seonology.journey.api.model.VisitDish
import com.seonology.journey.api.model.VisitRating
import com.seonology.journey.core.database.PlaceSummary
import com.seonology.journey.core.designsystem.ConfirmDialog
import com.seonology.journey.core.designsystem.EmptyState
import com.seonology.journey.core.designsystem.JourneyButton
import com.seonology.journey.core.designsystem.JourneyCard
import com.seonology.journey.core.designsystem.JourneyChip
import com.seonology.journey.core.designsystem.JourneyIcon
import com.seonology.journey.core.designsystem.JourneyIconButton
import com.seonology.journey.core.designsystem.JourneyIcons
import com.seonology.journey.core.designsystem.JourneyShape
import com.seonology.journey.core.designsystem.JourneySheet
import com.seonology.journey.core.designsystem.JourneySpace
import com.seonology.journey.core.designsystem.JourneyTheme
import com.seonology.journey.core.designsystem.JourneyType
import com.seonology.journey.core.designsystem.LocalFloatingSpace
import com.seonology.journey.core.designsystem.SectionHeader
import com.seonology.journey.core.model.Money
import com.seonology.journey.core.network.patchBody
import com.seonology.journey.core.sync.LocalChange
import com.seonology.journey.core.sync.PlaceEdits
import com.seonology.journey.feature.places.PlacesNavigation
import com.seonology.journey.feature.places.PlacesRepository
import com.seonology.journey.feature.places.R
import com.seonology.journey.feature.places.VisitRatingKey
import com.seonology.journey.feature.places.detail.PlaceIds
import com.seonology.journey.feature.places.detail.againLabel
import com.seonology.journey.feature.places.list.ChipRow
import com.seonology.journey.feature.places.list.PlaceField
import com.seonology.journey.feature.places.list.ScreenFrame
import com.seonology.journey.feature.places.list.dateText
import com.seonology.journey.feature.places.list.decode
import com.seonology.journey.feature.places.list.isJapanese
import com.seonology.journey.feature.places.list.moneyText
import com.seonology.journey.feature.places.list.title
import dagger.assisted.Assisted
import dagger.assisted.AssistedFactory
import dagger.assisted.AssistedInject
import dagger.hilt.android.lifecycle.HiltViewModel
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.SharingStarted
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.flatMapLatest
import kotlinx.coroutines.flow.flowOf
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.flow.stateIn
import kotlinx.coroutines.launch
import kotlinx.serialization.json.JsonElement
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import com.seonology.journey.core.designsystem.R as Design

fun EntryProviderScope<NavKey>.visitRatingEntries(nav: PlacesNavigation) {
    entry<VisitRatingKey> { key -> VisitRatingRoute(key.visitId, nav) }
}

data class VisitRatingState(
    /** 지워진 방문이면 null이다. */
    val visit: Visit? = null,
    val place: PlaceSummary? = null,
    val dishes: List<VisitDish> = emptyList(),
    val me: String? = null,
) {
    val mine: VisitRating? get() = visit?.ratings?.find { it.userSub == me }
    val partner: VisitRating? get() = visit?.ratings?.find { it.userSub != me }

    /** 메뉴 가격의 통화. 두 나라 밖의 장소는 통화를 알 수 없으므로 null이다. */
    val currency: String? get() = when (place?.place?.countryCode) {
        "KR" -> "KRW"
        "JP", null -> Money.JPY
        else -> null
    }

    /** 내 평가가 있으면 좋음 1, 아쉬움 -1, 없으면 0 */
    fun verdict(dish: VisitDish): Int = when (me) {
        null -> 0
        in dish.likedBy -> 1
        in dish.dislikedBy -> -1
        else -> 0
    }
}

/** 저장하기 전의 내 평가. [verdicts]에는 바꾼 메뉴만 넣는다. */
data class RatingDraft(val stars: Int?, val again: Int?, val comment: String, val verdicts: Map<String, Int> = emptyMap()) {
    /** 달라진 것만 저장한다. 별점, 재방문 의사, 한마디는 서버가 통째로 바꾸므로 함께 보낸다. */
    fun changes(visitId: String, state: VisitRatingState): List<LocalChange> = buildList {
        val text = comment.trim().ifEmpty { null }
        val mine = state.mine
        if (stars != mine?.stars || again != mine?.again || text != mine?.comment?.trim()?.ifEmpty { null }) add(PlaceEdits.rateVisit(visitId, stars, again, text))
        state.dishes.forEach { dish ->
            val verdict = verdicts[dish.id] ?: return@forEach
            if (verdict != state.verdict(dish)) add(PlaceEdits.rateDish(dish.id, if (verdict == 0) null else verdict > 0))
        }
    }

    companion object {
        fun of(rating: VisitRating?) = RatingDraft(rating?.stars, rating?.again, rating?.comment.orEmpty())
    }
}

/** 평가와 메뉴. 모두 전송 대기열에 넣으므로 인터넷이 없어도 저장된다. */
@OptIn(ExperimentalCoroutinesApi::class)
@HiltViewModel(assistedFactory = VisitRatingViewModel.Factory::class)
class VisitRatingViewModel @AssistedInject constructor(
    @Assisted opened: String,
    private val repository: PlacesRepository,
    ids: PlaceIds,
) : ViewModel() {
    @AssistedFactory
    interface Factory {
        fun create(visitId: String): VisitRatingViewModel
    }

    private val id = ids.current(opened)

    val state: StateFlow<VisitRatingState?> = id.flatMapLatest { id ->
        val visit = repository.visit(id)
        val place = visit.map { it?.placeId }.distinctUntilChanged().flatMapLatest { placeId -> placeId?.let(repository::place) ?: flowOf(null) }
        combine(visit, place, repository.dishes(id), repository.me) { row, place, dishes, me ->
            VisitRatingState(row?.let { decode<Visit>(it.payload) }, place, dishes.mapNotNull { decode<VisitDish>(it.payload) }, me)
        }
    }.stateIn(viewModelScope, SharingStarted.WhileSubscribed(5_000), null)

    /** 저장을 마친 뒤에 [onSaved]를 부른다. 먼저 화면을 닫으면 저장하던 작업이 취소된다. */
    fun save(draft: RatingDraft, onSaved: () -> Unit) = act { id ->
        val changes = draft.changes(id, state.value ?: return@act)
        if (changes.isNotEmpty()) repository.save(*changes.toTypedArray())
        onSaved()
    }

    fun addDish(name: String, minor: Long?) = act { id ->
        val currency = state.value?.currency
        val price: JsonElement? = if (minor == null || currency == null) null else buildJsonObject {
            put("minor", minor)
            put("currency", currency)
        }
        repository.save(PlaceEdits.addDish(id, patchBody(*listOfNotNull("name" to JsonPrimitive(name.trim()), price?.let { "price" to it }).toTypedArray())))
    }

    fun deleteDish(dishId: String) = act { repository.save(PlaceEdits.deleteDish(dishId)) }

    private fun act(block: suspend (id: String) -> Unit) {
        viewModelScope.launch { block(id.first()) }
    }
}

@Composable
internal fun VisitRatingRoute(
    visitId: String,
    nav: PlacesNavigation,
    viewModel: VisitRatingViewModel =
        hiltViewModel<VisitRatingViewModel, VisitRatingViewModel.Factory>(key = "rating-$visitId", creationCallback = { it.create(visitId) }),
) {
    val state by viewModel.state.collectAsStateWithLifecycle()
    VisitRatingScreen(
        state ?: return, onBack = nav.back, onAddDish = viewModel::addDish, onDeleteDish = viewModel::deleteDish,
        onSave = { viewModel.save(it, onSaved = nav.back) },
    )
}

@Composable
internal fun VisitRatingScreen(
    state: VisitRatingState,
    modifier: Modifier = Modifier,
    onBack: () -> Unit = {},
    onSave: (RatingDraft) -> Unit = {},
    onAddDish: (name: String, minor: Long?) -> Unit = { _, _ -> },
    onDeleteDish: (id: String) -> Unit = {},
) {
    val visit = state.visit
    val before = RatingDraft.of(state.mine)
    // 고치지 않은 동안에는 상대 휴대폰이나 다른 기기에서 받은 값을 따라간다
    var edited by remember(visit?.id) { mutableStateOf<RatingDraft?>(null) }
    val draft = edited ?: before
    val dirty = visit != null && draft.changes(visit.id, state).isNotEmpty()
    var asking by rememberSaveable { mutableStateOf(false) }
    var adding by rememberSaveable { mutableStateOf(false) }
    var removing by rememberSaveable { mutableStateOf<String?>(null) }
    val leave = { if (dirty) asking = true else onBack() }
    BackHandler(dirty) { asking = true }
    ScreenFrame(stringResource(R.string.places_rating_title), remember { SnackbarHostState() }, modifier, onBack = leave) {
        if (visit == null) {
            EmptyState(stringResource(R.string.places_visit_missing), icon = JourneyIcons.Calendar)
            return@ScreenFrame
        }
        Column(
            Modifier.weight(1f).fillMaxSize().verticalScroll(rememberScrollState()).padding(horizontal = JourneySpace.page).padding(bottom = JourneySpace.page),
            Arrangement.spacedBy(JourneySpace.section),
        ) {
            VisitTitle(visit, state.place)
            MyRating(draft) { edited = it }
            state.partner?.let { PartnerRating(it) }
            Dishes(state, draft, { edited = it }, onAdd = { adding = true }, onDelete = { removing = it })
        }
        JourneyButton(
            stringResource(Design.string.action_save), { onSave(draft) },
            Modifier.fillMaxWidth().padding(JourneySpace.page).padding(bottom = LocalFloatingSpace.current).testTag("rating-save"), enabled = dirty,
        )
    }
    if (adding) {
        DishSheet(state.currency, { adding = false }) { name, minor ->
            onAddDish(name, minor)
            adding = false
        }
    }
    removing?.let { id ->
        ConfirmDialog(
            stringResource(R.string.places_dish_delete_ask, state.dishes.find { it.id == id }?.name.orEmpty()), stringResource(Design.string.action_delete),
            {
                onDeleteDish(id)
                removing = null
            },
            { removing = null }, destructive = true,
        )
    }
    if (asking) {
        ConfirmDialog(
            stringResource(Design.string.discard_title), stringResource(Design.string.discard_confirm),
            {
                asking = false
                edited = null
                onBack()
            },
            { asking = false }, message = stringResource(Design.string.discard_message), dismissLabel = stringResource(Design.string.discard_cancel), destructive = true,
        )
    }
}

@Composable
private fun VisitTitle(visit: Visit, place: PlaceSummary?) {
    val c = JourneyTheme.colors
    Column {
        Text(
            place?.title(isJapanese()) ?: visit.placeName.ifBlank { stringResource(R.string.places_visit_unplaced) }, color = c.text, style = JourneyType.title,
        )
        Text(dateText(visit.visitedOn), color = c.textSub, style = JourneyType.sub)
    }
}

@Composable
private fun MyRating(draft: RatingDraft, onChange: (RatingDraft) -> Unit) {
    val c = JourneyTheme.colors
    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
        SectionHeader(stringResource(R.string.places_rating_mine))
        Row(Modifier.selectableGroup(), verticalAlignment = Alignment.CenterVertically) {
            for (star in 1..5) {
                // 같은 별을 다시 누르면 별점을 비운다
                Star(star, filled = star <= (draft.stars ?: 0), selected = star == draft.stars) { onChange(draft.copy(stars = star.takeIf { it != draft.stars })) }
            }
        }
        Text(
            draft.stars?.let { stringResource(R.string.places_stars, "$it") } ?: stringResource(R.string.places_not_rated), Modifier.testTag("stars-text"),
            color = c.textSub, style = JourneyType.sub,
        )
        ChipRow {
            for (again in listOf(1, 0, -1)) {
                JourneyChip(
                    stringResource(againLabel(again) ?: R.string.places_again_maybe), draft.again == again,
                    { onChange(draft.copy(again = again.takeIf { it != draft.again })) }, Modifier.testTag("again-$again"),
                )
            }
        }
        PlaceField(stringResource(R.string.places_comment), draft.comment, { onChange(draft.copy(comment = it)) }, Modifier.testTag("comment"), lines = 2)
    }
}

/** 채운 별은 색이 다르고, 고른 점수는 아래에 숫자로도 적는다. */
@Composable
private fun Star(star: Int, filled: Boolean, selected: Boolean, onClick: () -> Unit) {
    val c = JourneyTheme.colors
    Box(
        Modifier.testTag("star-$star").size(JourneySpace.touch).clip(JourneyShape.pill).selectable(selected, role = Role.RadioButton, onClick = onClick),
        contentAlignment = Alignment.Center,
    ) { JourneyIcon(JourneyIcons.Star, stringResource(R.string.places_stars, "$star"), tint = if (filled) c.brandText else c.iconSoft) }
}

@Composable
private fun PartnerRating(rating: VisitRating) {
    val c = JourneyTheme.colors
    val parts = listOfNotNull(rating.stars?.let { stringResource(R.string.places_stars, "$it") }, againLabel(rating.again)?.let { stringResource(it) })
    val comment = rating.comment?.ifBlank { null }
    if (parts.isEmpty() && comment == null) return
    Column(Modifier.testTag("partner-rating")) {
        SectionHeader(stringResource(R.string.places_rating_partner))
        JourneyCard(Modifier.fillMaxWidth()) {
            if (parts.isNotEmpty()) Text(parts.joinToString(" · "), color = c.text, style = JourneyType.bodyStrong)
            if (comment != null) Text(comment, color = c.text, style = JourneyType.body)
        }
    }
}

@Composable
private fun Dishes(state: VisitRatingState, draft: RatingDraft, onChange: (RatingDraft) -> Unit, onAdd: () -> Unit, onDelete: (String) -> Unit) {
    val c = JourneyTheme.colors
    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
        SectionHeader(stringResource(R.string.places_rating_dishes), actionLabel = stringResource(R.string.places_dish_add), onAction = onAdd)
        if (state.dishes.isEmpty()) Text(stringResource(R.string.places_dish_none), color = c.textSub, style = JourneyType.body)
        state.dishes.forEach { dish ->
            val verdict = draft.verdicts[dish.id] ?: state.verdict(dish)
            fun choose(value: Int) = onChange(draft.copy(verdicts = draft.verdicts + (dish.id to if (verdict == value) 0 else value)))
            JourneyCard(Modifier.fillMaxWidth().testTag("dish-${dish.id}")) {
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Column(Modifier.weight(1f)) {
                        Text(dish.name, color = c.text, style = JourneyType.bodyStrong)
                        dish.nameKo?.takeIf { !isJapanese() && it.isNotBlank() && it != dish.name }?.let { Text(it, color = c.textSub, style = JourneyType.sub) }
                        dish.price?.let { Text(moneyText(Money(it.minor, it.currency)), color = c.textSub, style = JourneyType.sub) }
                    }
                    JourneyIconButton(
                        JourneyIcons.Trash, stringResource(R.string.places_dish_delete, dish.name), { onDelete(dish.id) }, Modifier.testTag("dish-delete-${dish.id}"),
                    )
                }
                ChipRow {
                    JourneyChip(stringResource(R.string.places_dish_good), verdict > 0, { choose(1) }, Modifier.testTag("dish-good-${dish.id}"))
                    JourneyChip(stringResource(R.string.places_dish_bad), verdict < 0, { choose(-1) }, Modifier.testTag("dish-bad-${dish.id}"))
                }
            }
        }
    }
}

@Composable
private fun DishSheet(currency: String?, onDismiss: () -> Unit, onAdd: (String, Long?) -> Unit) {
    var name by rememberSaveable { mutableStateOf("") }
    var price by rememberSaveable { mutableStateOf("") }
    JourneySheet(onDismiss, title = stringResource(R.string.places_dish_add), dirty = name.isNotBlank() || price.isNotEmpty()) {
        Column(Modifier.verticalScroll(rememberScrollState()), Arrangement.spacedBy(JourneySpace.card)) {
            PlaceField(stringResource(R.string.places_dish_name), name, { name = it }, Modifier.testTag("dish-name"))
            if (currency != null) {
                // 엔과 원은 소수점 아래가 없다
                PlaceField(
                    "${stringResource(R.string.places_dish_price)} ($currency)", price, { typed -> price = typed.filter { it in '0'..'9' }.take(PRICE_DIGITS) },
                    Modifier.testTag("dish-price"), keyboard = KeyboardType.Number,
                )
            }
            JourneyButton(
                stringResource(Design.string.action_add), { onAdd(name, price.toLongOrNull()) }, Modifier.fillMaxWidth().testTag("dish-save"), enabled = name.isNotBlank(),
            )
        }
    }
}

private const val PRICE_DIGITS = 9
