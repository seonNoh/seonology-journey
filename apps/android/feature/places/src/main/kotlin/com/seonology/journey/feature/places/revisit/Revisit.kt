package com.seonology.journey.feature.places.revisit

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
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
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import androidx.hilt.lifecycle.viewmodel.compose.hiltViewModel
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.navigation3.runtime.EntryProviderScope
import androidx.navigation3.runtime.NavKey
import com.seonology.journey.api.model.PlaceRecommendation
import com.seonology.journey.api.model.VisitRating
import com.seonology.journey.core.database.VisitDishRow
import com.seonology.journey.core.designsystem.AmountText
import com.seonology.journey.core.designsystem.EmptyState
import com.seonology.journey.core.designsystem.JourneyCard
import com.seonology.journey.core.designsystem.JourneyIcons
import com.seonology.journey.core.designsystem.JourneySpace
import com.seonology.journey.core.designsystem.JourneyTheme
import com.seonology.journey.core.designsystem.JourneyType
import com.seonology.journey.core.designsystem.ListRow
import com.seonology.journey.core.designsystem.LocalFloatingSpace
import com.seonology.journey.core.designsystem.OfflineBanner
import com.seonology.journey.core.model.Money
import com.seonology.journey.feature.places.PlaceKey
import com.seonology.journey.feature.places.PlacePin
import com.seonology.journey.feature.places.PlacesMapContent
import com.seonology.journey.feature.places.PlacesMapState
import com.seonology.journey.feature.places.PlacesNavigation
import com.seonology.journey.feature.places.R
import com.seonology.journey.feature.places.RevisitKey
import com.seonology.journey.feature.places.nearby.AttributionLines
import com.seonology.journey.feature.places.nearby.DiscoverFrame
import com.seonology.journey.feature.places.nearby.DismissButton
import com.seonology.journey.feature.places.nearby.DismissEffect
import com.seonology.journey.feature.places.nearby.ListWithMap
import com.seonology.journey.feature.places.nearby.Notice
import com.seonology.journey.feature.places.nearby.basisText
import com.seonology.journey.feature.places.nearby.dayText
import com.seonology.journey.feature.places.nearby.icon
import com.seonology.journey.feature.places.nearby.isJapanese
import com.seonology.journey.feature.places.nearby.label
import com.seonology.journey.feature.places.nearby.reasonText
import com.seonology.journey.feature.places.nearby.shown
import com.seonology.journey.feature.places.nearby.text
import kotlinx.coroutines.flow.Flow

/** 다시 갈 곳의 화면 묶음. `:app`이 `placesEntries`에 넘긴다. */
fun EntryProviderScope<NavKey>.revisitEntries(nav: PlacesNavigation) {
    entry<RevisitKey> { RevisitRoute(nav) }
}

@Composable
private fun RevisitRoute(nav: PlacesNavigation, viewModel: RevisitViewModel = hiltViewModel()) {
    val state by viewModel.state.collectAsStateWithLifecycle()
    val snackbar = remember { SnackbarHostState() }
    DismissEffect(viewModel.dismissals, snackbar)
    RevisitScreen(
        state = state,
        map = nav.map,
        last = viewModel::last,
        snackbar = snackbar,
        onBack = nav.back,
        onRetry = viewModel::retry,
        onOpen = { nav.navigate(PlaceKey(it)) },
        onDismiss = viewModel::dismiss,
    )
}

/** 다시 갈 때가 된 곳. [last]는 장소마다 지난번에 먹은 메뉴, 쓴 돈, 두 사람의 평가를 돌려준다. */
@Composable
fun RevisitScreen(
    state: RevisitState,
    map: PlacesMapContent,
    last: (placeId: String) -> Flow<LastVisit?>,
    modifier: Modifier = Modifier,
    snackbar: SnackbarHostState = remember { SnackbarHostState() },
    onBack: () -> Unit = {},
    onRetry: () -> Unit = {},
    onOpen: (placeId: String) -> Unit = {},
    onDismiss: (placeId: String, name: String) -> Unit = { _, _ -> },
) {
    val japanese = isJapanese()
    var selected by rememberSaveable { mutableStateOf<String?>(null) }
    val items = state.items
    DiscoverFrame(stringResource(R.string.discover_revisit_title), snackbar, onBack, modifier) {
        ListWithMap(
            list = { listModifier ->
                LazyColumn(
                    listModifier.testTag("revisit-list"),
                    contentPadding = PaddingValues(top = 8.dp, bottom = 16.dp + LocalFloatingSpace.current),
                    verticalArrangement = Arrangement.spacedBy(12.dp),
                ) {
                    item(key = "status") { Status(state, items.isEmpty(), onRetry) }
                    items(items, key = { it.place.id }) { item ->
                        val visit by remember(item.place.id) { last(item.place.id) }.collectAsStateWithLifecycle(null)
                        RevisitCard(item, visit, japanese, item.place.id == selected, state.online, onOpen, onDismiss)
                    }
                    item(key = "sources") { AttributionLines(items.map { it.place.source.value }, weather = false) }
                }
            },
            map = { mapModifier ->
                val pins = items.map { PlacePin(it.place.id, it.place.shown(japanese), it.place.geom.lat, it.place.geom.lng, PlacePin.Kind.VISITED) }
                map.Content(PlacesMapState(pins = pins, selectedId = selected), { selected = it }, null, mapModifier)
            },
        )
    }
}

@Composable
private fun Status(state: RevisitState, empty: Boolean, onRetry: () -> Unit) {
    Column(Modifier.fillMaxWidth(), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        if (!state.online) OfflineBanner(Modifier.padding(horizontal = JourneySpace.page))
        state.basis?.let { Notice(basisText(it), Modifier.testTag("basis")) }
        if (state.failed) Notice(stringResource(R.string.discover_failed), actionLabel = stringResource(R.string.discover_retry), onAction = onRetry)
        when {
            !empty -> Unit
            state.loading -> Notice(stringResource(R.string.discover_loading))
            state.snapshot == null -> if (!state.failed) EmptyState(stringResource(R.string.discover_not_fetched), icon = JourneyIcons.CloudOff)
            else -> EmptyState(
                stringResource(R.string.discover_revisit_empty), description = stringResource(R.string.discover_revisit_empty_message), icon = JourneyIcons.Places,
            )
        }
    }
}

@Composable
private fun RevisitCard(
    item: PlaceRecommendation, last: LastVisit?, japanese: Boolean, selected: Boolean, online: Boolean,
    onOpen: (placeId: String) -> Unit, onDismiss: (placeId: String, name: String) -> Unit,
) {
    val place = item.place
    val name = place.shown(japanese)
    val reasons = item.reasons.mapNotNull { reasonText(it) }.map { it.text() }
    JourneyCard(Modifier.fillMaxWidth().padding(horizontal = JourneySpace.page), padded = false) {
        ListRow(
            name, Modifier.testTag("place-${place.id}"),
            subtitle = (listOf(listOfNotNull(stringResource(place.category.label()), place.areaName?.takeIf { it.isNotBlank() }).joinToString(" · ")) + reasons).joinToString("\n"),
            icon = place.category.icon(),
            trailing = if (online) ({ DismissButton(name) { onDismiss(place.id, name) } }) else null,
            selected = selected,
            subtitleLines = Int.MAX_VALUE,
            onClickLabel = stringResource(R.string.discover_open_place),
            onClick = { onOpen(place.id) },
        )
        if (last != null) LastVisitLines(last, japanese, Modifier.padding(start = JourneySpace.card, end = JourneySpace.card, bottom = JourneySpace.card))
    }
}

/** 지난번에 먹은 메뉴와 쓴 돈, 두 사람의 평가. 「금액 숨기기」를 켜면 메뉴의 값과 쓴 돈을 모두 가린다. */
@Composable
private fun LastVisitLines(last: LastVisit, japanese: Boolean, modifier: Modifier) {
    val c = JourneyTheme.colors
    Column(modifier.fillMaxWidth().testTag("last-visit"), verticalArrangement = Arrangement.spacedBy(4.dp)) {
        Text(stringResource(R.string.discover_last_visit, dayText(last.visitedOn)), color = c.text, style = JourneyType.subStrong)
        last.dishes.take(MAX_DISHES).forEach { dish -> AmountLine(dish.shown(japanese), dish.price()) }
        if (last.dishes.size > MAX_DISHES) Text(stringResource(R.string.discover_more_dishes, last.dishes.size - MAX_DISHES), color = c.textSub, style = JourneyType.sub)
        last.spentMinorJpy?.let { AmountLine(stringResource(R.string.discover_spent), Money(it, Money.JPY)) }
        Text(ratingText(stringResource(R.string.discover_me), last.mine), color = c.textSub, style = JourneyType.sub)
        Text(ratingText(stringResource(R.string.discover_partner), last.partner), color = c.textSub, style = JourneyType.sub)
    }
}

private const val MAX_DISHES = 3

private fun VisitDishRow.shown(japanese: Boolean): String = nameKo?.takeIf { !japanese && it.isNotBlank() } ?: name

/** 통화 코드가 잘못된 값은 쓰지 않는다. */
private fun VisitDishRow.price(): Money? = priceMinor?.let { minor -> currency?.takeIf { it.length == 3 }?.let { Money(minor, it) } }

@Composable
private fun AmountLine(label: String, money: Money?) {
    Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(12.dp), verticalAlignment = Alignment.CenterVertically) {
        Text(label, Modifier.weight(1f), color = JourneyTheme.colors.textSub, style = JourneyType.sub)
        if (money != null) AmountText(money, style = JourneyType.subStrong)
    }
}

/** `나: 별점 4 · 또 가고 싶음` */
@Composable
private fun ratingText(who: String, rating: VisitRating?): String {
    val values = listOfNotNull(
        rating?.stars?.let { stringResource(R.string.discover_stars, "$it") },
        when (rating?.again) {
            1 -> stringResource(R.string.discover_again_yes)
            0 -> stringResource(R.string.discover_again_maybe)
            -1 -> stringResource(R.string.discover_again_no)
            else -> null
        },
    ).joinToString(" · ")
    return stringResource(R.string.discover_rating, who, values.ifEmpty { stringResource(R.string.discover_not_rated) })
}
