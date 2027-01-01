package com.seonology.journey.feature.places.record

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import com.seonology.journey.api.model.VisitRating
import com.seonology.journey.core.designsystem.AmountText
import com.seonology.journey.core.designsystem.JourneyCard
import com.seonology.journey.core.designsystem.JourneyTheme
import com.seonology.journey.core.designsystem.JourneyType
import com.seonology.journey.feature.places.R

/** 지난 방문 카드. 최근에 먹은 메뉴와 쓴 돈, 두 사람의 평가. 금액은 [AmountText]가 금액 숨김 설정을 따른다. 장소 상세와 지금 주변에서도 쓴다. */
@Composable
internal fun LastVisitCard(last: LastVisit, modifier: Modifier = Modifier, onClick: (() -> Unit)? = null) {
    JourneyCard(modifier.fillMaxWidth().testTag("last-visit"), onClick = onClick) { LastVisitContent(last) }
}

@Composable
private fun ColumnScope.LastVisitContent(last: LastVisit) {
    val c = JourneyTheme.colors
    Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
        Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
            Text(stringResource(R.string.record_last_title), Modifier.semantics { heading() }, color = c.text, style = JourneyType.title)
            Text(stringResource(R.string.record_last_when, last.visitedOn.replace('-', '.'), last.count), color = c.textSub, style = JourneyType.sub)
        }
        last.spent?.let { spent -> Line(stringResource(R.string.record_last_spent)) { AmountText(spent) } }
        if (last.dishes.isNotEmpty()) {
            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                Text(stringResource(R.string.record_last_dishes), color = c.textSub, style = JourneyType.sub)
                last.dishes.forEach { DishLine(it) }
            }
        }
        if (last.mine != null || last.partner != null) {
            Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
                last.mine?.let { Text(stringResource(R.string.record_by_me, rating(it)), color = c.text, style = JourneyType.sub) }
                last.partner?.let { Text(stringResource(R.string.record_by_partner, rating(it)), color = c.text, style = JourneyType.sub) }
            }
        }
    }
}

/** 글자가 크면 오른쪽 내용이 다음 줄로 내려간다. */
@Composable
private fun Line(label: String, trailing: @Composable () -> Unit) {
    FlowRow(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween, verticalArrangement = Arrangement.spacedBy(4.dp), itemVerticalAlignment = Alignment.CenterVertically) {
        Text(label, color = JourneyTheme.colors.text, style = JourneyType.body)
        trailing()
    }
}

@Composable
private fun DishLine(dish: LastDish) {
    Column {
        Line(localized(dish.name, dish.nameKo, null)) { dish.price?.let { AmountText(it, style = JourneyType.sub) } }
        val verdicts = listOfNotNull(
            dish.mine?.let { stringResource(R.string.record_by_me, verdict(it)) },
            dish.partner?.let { stringResource(R.string.record_by_partner, verdict(it)) },
        )
        if (verdicts.isNotEmpty()) Text(verdicts.joinToString(" · "), color = JourneyTheme.colors.textSub, style = JourneyType.sub)
    }
}

@Composable
private fun verdict(liked: Boolean) = stringResource(if (liked) R.string.record_dish_good else R.string.record_dish_bad)

@Composable
private fun rating(rating: VisitRating): String = listOfNotNull(
    rating.stars?.let { stringResource(R.string.record_stars, it) },
    when (rating.again) {
        1 -> stringResource(R.string.record_again_yes)
        0 -> stringResource(R.string.record_again_maybe)
        -1 -> stringResource(R.string.record_again_no)
        else -> null
    },
).joinToString(" · ")
