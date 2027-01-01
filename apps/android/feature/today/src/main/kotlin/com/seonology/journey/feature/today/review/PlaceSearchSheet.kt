package com.seonology.journey.feature.today.review

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.unit.dp
import com.seonology.journey.core.designsystem.JourneyButton
import com.seonology.journey.core.designsystem.JourneyButtonStyle
import com.seonology.journey.core.designsystem.JourneyIcons
import com.seonology.journey.core.designsystem.JourneyShape
import com.seonology.journey.core.designsystem.JourneyTheme
import com.seonology.journey.core.designsystem.JourneyType
import com.seonology.journey.core.designsystem.ListRow
import com.seonology.journey.feature.today.R

/** 방문의 「다른 장소」. 저장한 장소는 입력하는 대로, 나머지는 「검색」을 눌러 찾는다. */
@Composable
internal fun PlaceSearchContent(search: PlaceSearch, online: Boolean, handlers: ReviewHandlers, modifier: Modifier = Modifier) {
    val savedIds = search.saved.map { it.id }.toSet()
    val places = search.saved + search.found.orEmpty().filter { it.id !in savedIds }
    val status = when {
        search.finding -> R.string.review_place_finding
        search.problem == ReviewProblem.OFFLINE -> R.string.review_problem_offline
        search.problem != null -> R.string.review_problem_failed
        search.found != null && places.isEmpty() -> R.string.review_place_none
        else -> null
    }
    Column(modifier.fillMaxWidth(), verticalArrangement = Arrangement.spacedBy(12.dp)) {
        OutlinedTextField(
            search.query, handlers.typePlace, Modifier.fillMaxWidth().testTag("place-query"),
            textStyle = JourneyType.body, label = { Text(stringResource(R.string.review_place_query), style = JourneyType.sub) },
            keyboardOptions = KeyboardOptions(imeAction = ImeAction.Search), keyboardActions = KeyboardActions(onSearch = { handlers.findPlace() }),
            singleLine = true, shape = JourneyShape.input,
        )
        JourneyButton(
            stringResource(R.string.review_place_find), handlers.findPlace, Modifier.fillMaxWidth().testTag("place-find"), JourneyButtonStyle.Secondary, JourneyIcons.Search,
            enabled = online && search.query.isNotBlank() && !search.finding,
        )
        if (status != null) {
            Text(stringResource(status), Modifier.semantics { liveRegion = LiveRegionMode.Polite }, color = JourneyTheme.colors.textSub, style = JourneyType.sub)
        }
        LazyColumn(Modifier.fillMaxWidth().heightIn(max = 360.dp)) {
            items(places, key = { it.id }) { place ->
                ListRow(
                    placeName(place), Modifier.testTag("place-${place.id}"), subtitle = place.address, icon = JourneyIcons.Places, subtitleLines = 2,
                    onClick = { handlers.pickPlace(place) },
                )
            }
        }
    }
}
