package com.seonology.journey.feature.today.review

import androidx.annotation.StringRes
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import coil3.compose.AsyncImage
import coil3.request.ImageRequest
import com.seonology.journey.core.designsystem.AmountText
import com.seonology.journey.core.designsystem.JourneyButton
import com.seonology.journey.core.designsystem.JourneyButtonStyle
import com.seonology.journey.core.designsystem.JourneyCard
import com.seonology.journey.core.designsystem.JourneyChip
import com.seonology.journey.core.designsystem.JourneyIcon
import com.seonology.journey.core.designsystem.JourneyIcons
import com.seonology.journey.core.designsystem.JourneyShape
import com.seonology.journey.core.designsystem.JourneyTheme
import com.seonology.journey.core.designsystem.JourneyType
import com.seonology.journey.core.designsystem.LocalAmountsHidden
import com.seonology.journey.core.designsystem.StatusPill
import com.seonology.journey.core.designsystem.StatusTone
import com.seonology.journey.core.model.TimeText
import com.seonology.journey.core.model.VisitSource
import com.seonology.journey.feature.today.R

/** 카드의 버튼과 밀기가 부르는 일 */
class ReviewHandlers(
    val confirm: (ReviewEntry) -> Unit = {},
    val totalOnly: (ReviewEntry) -> Unit = {},
    val edit: (ReviewEntry) -> Unit = {},
    val reject: (ReviewEntry) -> Unit = {},
    val later: (ReviewEntry) -> Unit = {},
    val ask: (ReviewEntry) -> Unit = {},
    val retry: (ReviewEntry) -> Unit = {},
    val retake: (ReviewEntry) -> Unit = {},
    val enter: (ReviewEntry) -> Unit = {},
    val choose: (ReviewEntry, ReviewChoice) -> Unit = { _, _ -> },
    val select: (ReviewEntry) -> Unit = {},
    val undo: (ReviewStep) -> Unit = {},
    val showLater: () -> Unit = {},
    val imageFailed: (ReviewEntry) -> Unit = {},
    /** 방문의 「다른 장소」 */
    val searchPlace: (ReviewEntry) -> Unit = {},
    val typePlace: (String) -> Unit = {},
    val findPlace: () -> Unit = {},
    val pickPlace: (ReviewPlace) -> Unit = {},
    val closeSearch: () -> Unit = {},
)

/** 확인할 것 하나. 밀어서 하는 일은 모두 아래의 버튼에도 있다. */
@Composable
internal fun ReviewCard(
    entry: ReviewEntry,
    state: ReviewState,
    handlers: ReviewHandlers,
    atEnd: () -> Boolean,
    showImage: Boolean,
    modifier: Modifier = Modifier,
) {
    var aim by remember(entry.key) { mutableStateOf<SwipeTo?>(null) }
    val confirmable = canConfirm(entry, state)
    val allowed = buildSet {
        add(SwipeTo.LEFT)
        if (confirmable) add(SwipeTo.RIGHT)
        if (entry.partner != null) add(SwipeTo.UP)
    }
    SwipeBox(
        entry.key, allowed, atEnd,
        onAim = { aim = it },
        onSwipe = {
            when (it) {
                SwipeTo.RIGHT -> handlers.confirm(entry)
                SwipeTo.LEFT -> handlers.later(entry)
                SwipeTo.UP -> handlers.ask(entry)
            }
        },
        modifier = modifier.fillMaxWidth().testTag("review-card"),
    ) {
        JourneyCard(Modifier.fillMaxWidth()) {
            Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
                if (showImage && entry.hasOriginal) {
                    ReceiptImage(entry, handlers.imageFailed, Modifier.fillMaxWidth().height(160.dp), ContentScale.Crop)
                }
                Summary(entry)
                Doubts(entry)
                if (entry.match != null) MatchChoice(entry, entry.match, state.choice(entry), handlers.choose)
                if (entry.visit != null) PlaceChoice(entry, state.choice(entry), handlers)
                if (entry.type == ReviewType.RECEIPT || entry.type == ReviewType.TRANSACTION) CategoryChoice(entry, state, handlers.choose)
                Buttons(entry, state, confirmable, handlers)
            }
        }
        aim?.let { StatusPill(aimLabel(it), Modifier.align(Alignment.TopCenter).padding(top = 8.dp), StatusTone.Brand) }
    }
}

/** 영수증 원본이 있는 종류 */
internal val ReviewEntry.hasOriginal: Boolean get() = type == ReviewType.RECEIPT || type == ReviewType.FAILED

/** 거래의 확정은 인터넷이 있어야 보낼 수 있다. 방문은 장소를 골라야 확정할 수 있다. */
private fun canConfirm(entry: ReviewEntry, state: ReviewState) = entry.canConfirm && when (entry.type) {
    ReviewType.TRANSACTION -> state.online
    ReviewType.VISIT -> entry.place(state.choice(entry)) != null
    else -> true
}

@Composable
private fun aimLabel(to: SwipeTo): String = stringResource(
    when (to) {
        SwipeTo.RIGHT -> R.string.review_confirm
        SwipeTo.LEFT -> R.string.review_later
        SwipeTo.UP -> R.string.review_ask
    },
)

/** 영수증 원본. 불러오지 못하면 같은 자리에 아이콘을 둔다. 합계가 인쇄되어 있으므로 금액을 숨기는 동안에는 사진도 가린다. */
@Composable
internal fun ReceiptImage(entry: ReviewEntry, onFailed: (ReviewEntry) -> Unit, modifier: Modifier = Modifier, scale: ContentScale = ContentScale.Fit) {
    val c = JourneyTheme.colors
    val image = entry.image
    var missing by remember(image) { mutableStateOf(image == null) }
    Box(modifier.clip(JourneyShape.input).background(c.bgWeak), contentAlignment = Alignment.Center) {
        if (LocalAmountsHidden.current) {
            JourneyIcon(JourneyIcons.EyeOff, stringResource(R.string.review_image_hidden), tint = c.iconSoft)
        } else if (missing || image == null) {
            JourneyIcon(JourneyIcons.Receipt, stringResource(R.string.review_image_missing), tint = c.iconSoft)
        } else {
            AsyncImage(
                model = ImageRequest.Builder(LocalContext.current).data(image.data).memoryCacheKey(image.cacheKey).diskCacheKey(image.cacheKey).build(),
                contentDescription = stringResource(R.string.review_image),
                modifier = Modifier.fillMaxSize(),
                alignment = Alignment.TopCenter,
                contentScale = scale,
                onError = {
                    missing = true
                    onFailed(entry)
                },
            )
        }
    }
}

@Composable
internal fun entryTitle(entry: ReviewEntry): String {
    val korean = LocalConfiguration.current.locales[0].language != "ja"
    if (entry.type == ReviewType.FAILED) return stringResource(R.string.review_failed_title)
    return listOfNotNull(if (korean) entry.titleKo else entry.titleJa, entry.title).firstOrNull { it.isNotBlank() }
        ?: stringResource(if (entry.visit != null) R.string.review_visit_unknown else R.string.review_no_merchant)
}

@Composable
internal fun entryDescription(entry: ReviewEntry): String = listOfNotNull(
    when (entry.type) {
        ReviewType.RECEIPT -> stringResource(R.string.review_kind_receipt)
        ReviewType.TRANSACTION -> stringResource(R.string.review_kind_transaction)
        ReviewType.FAILED -> failureText(entry.failureCode)
        ReviewType.VISIT -> stringResource(R.string.review_kind_visit)
        ReviewType.CARD_PLACE -> stringResource(R.string.review_kind_card)
    },
    listOfNotNull(entry.date?.let { TimeText.monthDay(it) }, entry.visit?.time).joinToString(" ").ifEmpty { null },
    entry.visit?.source?.let { stringResource(sourceLabel(it)) },
    if (entry.itemCount > 0) stringResource(R.string.review_items, entry.itemCount) else null,
).joinToString(" · ")

/** 방문을 찾은 신호 */
@StringRes
private fun sourceLabel(source: VisitSource): Int = when (source) {
    VisitSource.MANUAL -> R.string.review_source_manual
    VisitSource.PHOTO -> R.string.review_source_photo
    VisitSource.GEOFENCE -> R.string.review_source_arrival
    VisitSource.TIMELINE -> R.string.review_source_timeline
    VisitSource.RECEIPT -> R.string.review_kind_receipt
    VisitSource.CARD -> R.string.review_source_card
}

@Composable
private fun failureText(code: String?): String = stringResource(
    when (code) {
        "MODEL_UNAVAILABLE" -> R.string.review_failure_model
        "IMAGE_UNREADABLE" -> R.string.review_failure_image
        else -> R.string.review_failure_other
    },
)

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun Summary(entry: ReviewEntry) {
    val c = JourneyTheme.colors
    Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
        Text(entryTitle(entry), Modifier.semantics { heading() }, color = c.text, style = JourneyType.title)
        Text(entryDescription(entry), color = c.textSub, style = JourneyType.sub)
        entry.amount?.let {
            val doubtful = if (Suspect.TOTAL in entry.suspects) Modifier.border(2.dp, c.warning, JourneyShape.input).padding(horizontal = 12.dp, vertical = 4.dp) else Modifier
            AmountText(it, doubtful, JourneyType.titleLg, income = entry.income)
        }
        entry.jpy?.let { AmountText(it, style = JourneyType.sub, color = c.textSub, approximate = entry.jpyEstimated) }
        if (entry.refund || entry.totalOnly || entry.askedMe) {
            FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                if (entry.refund) StatusPill(stringResource(R.string.review_refund))
                if (entry.totalOnly) StatusPill(stringResource(R.string.review_total_saved))
                if (entry.askedMe) StatusPill(stringResource(R.string.review_asked), tone = StatusTone.Brand, icon = JourneyIcons.User)
            }
        }
    }
}

/** 의심되는 칸, 계산 차이, 중복 */
@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun Doubts(entry: ReviewEntry) {
    if (entry.suspects.isEmpty() && entry.gap == null && !entry.duplicate) return
    val c = JourneyTheme.colors
    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
        if (entry.suspects.isNotEmpty()) {
            Text(stringResource(R.string.review_suspects), color = c.textSub, style = JourneyType.sub)
            FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                entry.suspects.forEach { StatusPill(suspectLabel(it), tone = StatusTone.Warning) }
            }
        }
        entry.gap?.let {
            FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                Text(stringResource(R.string.review_gap), color = c.textSub, style = JourneyType.sub)
                AmountText(it, style = JourneyType.subStrong)
            }
        }
        if (entry.duplicate) StatusPill(stringResource(R.string.review_duplicate), tone = StatusTone.Warning)
    }
}

@Composable
private fun suspectLabel(suspect: Suspect): String = stringResource(
    when (suspect) {
        Suspect.MERCHANT -> R.string.review_field_merchant
        Suspect.DATE -> R.string.review_field_date
        Suspect.CURRENCY -> R.string.review_field_currency
        Suspect.TOTAL -> R.string.review_field_total
        Suspect.ITEMS -> R.string.review_field_items
        Suspect.TAX -> R.string.review_field_tax
        Suspect.PAYMENT -> R.string.review_field_payment
    },
)

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun MatchChoice(entry: ReviewEntry, match: ReviewMatch, choice: ReviewChoice, onChoose: (ReviewEntry, ReviewChoice) -> Unit) {
    val name = match.merchant?.takeIf { it.isNotBlank() } ?: stringResource(R.string.review_no_merchant)
    Column {
        Text(stringResource(R.string.review_match), color = JourneyTheme.colors.textSub, style = JourneyType.sub)
        FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            JourneyChip(
                stringResource(R.string.review_link, name, TimeText.monthDay(match.date)), choice.link,
                onClick = { onChoose(entry, choice.copy(link = true)) },
            )
            JourneyChip(stringResource(R.string.review_link_none), !choice.link, onClick = { onChoose(entry, choice.copy(link = false)) })
        }
    }
}

/** 방문의 장소 후보 3곳과 「다른 장소」. 검색에서 고른 곳은 후보 뒤에 붙는다. */
@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun PlaceChoice(entry: ReviewEntry, choice: ReviewChoice, handlers: ReviewHandlers) {
    val c = JourneyTheme.colors
    val selected = entry.place(choice)
    val places = entry.visit?.places.orEmpty().let { all -> if (selected == null || all.any { it.id == selected.id }) all else all + selected }
    Column {
        Text(stringResource(R.string.review_visit_places), color = c.textSub, style = JourneyType.sub)
        FlowRow(Modifier.testTag("review-places"), horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            places.forEach { place ->
                JourneyChip(placeName(place), place.id == selected?.id, onClick = { handlers.choose(entry, choice.copy(place = place)) })
            }
            JourneyChip(stringResource(R.string.review_visit_other), selected = false, onClick = { handlers.searchPlace(entry) }, icon = JourneyIcons.Search)
        }
        selected?.address?.let { Text(it, Modifier.padding(top = 4.dp), color = c.textSub, style = JourneyType.sub) }
    }
}

@Composable
internal fun placeName(place: ReviewPlace): String {
    val translated = if (LocalConfiguration.current.locales[0].language == "ja") place.nameJa else place.nameKo
    return translated?.takeIf { it.isNotBlank() } ?: place.name
}

/** 분류 후보 3개. 고른 것을 다시 누르면 제안한 분류로 돌아간다. */
@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun CategoryChoice(entry: ReviewEntry, state: ReviewState, onChoose: (ReviewEntry, ReviewChoice) -> Unit) {
    val candidates = entry.categories.filter { it in state.names }
    if (candidates.isEmpty()) return
    val choice = state.choice(entry)
    val japanese = LocalConfiguration.current.locales[0].language == "ja"
    val label = if (entry.splitByItem && choice.categoryId == null) R.string.review_category_split else R.string.review_category
    Column {
        Text(stringResource(label), color = JourneyTheme.colors.textSub, style = JourneyType.sub)
        FlowRow(Modifier.testTag("review-categories"), horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            candidates.forEach { id ->
                val name = state.names.getValue(id)
                JourneyChip(
                    if (japanese) name.ja else name.ko,
                    selected = (choice.categoryId ?: entry.defaultCategory) == id,
                    onClick = { onChoose(entry, choice.copy(categoryId = id.takeIf { it != choice.categoryId })) },
                )
            }
        }
    }
}

@OptIn(ExperimentalLayoutApi::class)
@Composable
private fun Buttons(entry: ReviewEntry, state: ReviewState, confirmable: Boolean, handlers: ReviewHandlers) {
    val note = when {
        entry.type == ReviewType.RECEIPT && !entry.canConfirm -> R.string.review_need_total
        entry.type == ReviewType.TRANSACTION && !state.online -> R.string.review_need_online_confirm
        entry.type == ReviewType.FAILED && !state.online -> R.string.review_need_online_retry
        entry.type == ReviewType.VISIT && !confirmable -> R.string.review_need_place
        entry.type == ReviewType.CARD_PLACE -> R.string.review_card_notice
        else -> null
    }
    val secondary = JourneyButtonStyle.Secondary
    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
        if (note != null) Text(stringResource(note), color = JourneyTheme.colors.textSub, style = JourneyType.sub)
        if (entry.type == ReviewType.FAILED) {
            JourneyButton(
                stringResource(R.string.review_retry), { handlers.retry(entry) }, Modifier.fillMaxWidth(),
                icon = JourneyIcons.Refresh, enabled = state.online && entry.key !in state.retrying,
            )
        } else if (entry.type == ReviewType.CARD_PLACE) {
            JourneyButton(stringResource(R.string.review_card_open), { handlers.edit(entry) }, Modifier.fillMaxWidth(), icon = JourneyIcons.Calendar)
        } else {
            JourneyButton(stringResource(R.string.review_confirm), { handlers.confirm(entry) }, Modifier.fillMaxWidth(), icon = JourneyIcons.Check, enabled = confirmable)
        }
        FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
            when (entry.type) {
                ReviewType.RECEIPT -> {
                    JourneyButton(stringResource(R.string.review_edit), { handlers.edit(entry) }, style = secondary)
                    JourneyButton(stringResource(R.string.review_total_only), { handlers.totalOnly(entry) }, style = secondary, enabled = confirmable)
                }

                ReviewType.TRANSACTION -> JourneyButton(stringResource(R.string.review_edit), { handlers.edit(entry) }, style = secondary)
                ReviewType.FAILED -> {
                    JourneyButton(stringResource(R.string.review_retake), { handlers.retake(entry) }, style = secondary)
                    JourneyButton(stringResource(R.string.review_enter), { handlers.enter(entry) }, style = secondary)
                }

                ReviewType.VISIT, ReviewType.CARD_PLACE -> Unit
            }
            JourneyButton(stringResource(R.string.review_later), { handlers.later(entry) }, style = secondary)
            if (entry.partner != null) JourneyButton(stringResource(R.string.review_ask), { handlers.ask(entry) }, style = secondary)
            // 일정 카드는 여행에서 고치거나 지운다. 확인함에서 뺄 주소가 서버에 없다.
            if (entry.type != ReviewType.CARD_PLACE) {
                val label = if (entry.type == ReviewType.VISIT) R.string.review_visit_reject else R.string.review_reject
                JourneyButton(stringResource(label), { handlers.reject(entry) }, style = JourneyButtonStyle.Danger)
            }
        }
    }
}
