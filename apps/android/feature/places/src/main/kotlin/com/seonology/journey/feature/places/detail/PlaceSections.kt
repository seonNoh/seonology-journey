package com.seonology.journey.feature.places.detail

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.pluralStringResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.unit.dp
import coil3.compose.AsyncImage
import coil3.request.CachePolicy
import coil3.request.ImageRequest
import com.seonology.journey.api.model.MediaItem
import com.seonology.journey.api.model.SavedPlace
import com.seonology.journey.core.designsystem.AmountText
import com.seonology.journey.core.designsystem.JourneyButton
import com.seonology.journey.core.designsystem.JourneyButtonStyle
import com.seonology.journey.core.designsystem.JourneyCard
import com.seonology.journey.core.designsystem.JourneyIcon
import com.seonology.journey.core.designsystem.JourneyIcons
import com.seonology.journey.core.designsystem.JourneyShape
import com.seonology.journey.core.designsystem.JourneySpace
import com.seonology.journey.core.designsystem.JourneyTheme
import com.seonology.journey.core.designsystem.JourneyType
import com.seonology.journey.core.designsystem.ListRow
import com.seonology.journey.core.designsystem.SectionHeader
import com.seonology.journey.core.designsystem.StatusPill
import com.seonology.journey.core.designsystem.StatusTone
import com.seonology.journey.core.model.Money
import com.seonology.journey.core.network.ApiFailure
import com.seonology.journey.feature.places.R
import com.seonology.journey.feature.places.list.ChipRow
import com.seonology.journey.feature.places.list.Fact
import com.seonology.journey.feature.places.list.SideBySide
import com.seonology.journey.feature.places.list.categoryLabel
import com.seonology.journey.feature.places.list.dateText
import com.seonology.journey.feature.places.list.isJapanese
import com.seonology.journey.feature.places.list.shown
import java.net.URLEncoder
import java.util.Locale
import com.seonology.journey.core.designsystem.R as Design

/** 사진, 원래 이름과 주소, 자주 하는 일 */
@Composable
internal fun PlaceHeader(state: PlaceDetailState, place: SavedPlace, actions: PlaceActions) {
    val c = JourneyTheme.colors
    val name = place.name.shown(isJapanese())
    Column(Modifier.fillMaxWidth(), Arrangement.spacedBy(8.dp)) {
        state.online?.media?.takeIf { it.isNotEmpty() }?.let { PhotoStrip(it) }
        // 별칭은 화면 제목에 있으므로 원래 이름을 여기에 적는다
        if (!state.alias.isNullOrBlank() && state.alias != name) Text(name, color = c.text, style = JourneyType.bodyStrong)
        Text(
            listOfNotNull(stringResource(categoryLabel(place.category)), place.cuisine?.ifBlank { null }).joinToString(" · "), color = c.textSub, style = JourneyType.sub,
        )
        place.address?.ifBlank { null }?.let { Text(it, color = c.textSub, style = JourneyType.sub) }
        if (state.liked || state.likedByPartner) {
            ChipRow {
                if (state.liked) StatusPill(stringResource(R.string.places_wished_me), tone = StatusTone.Brand, icon = JourneyIcons.Heart)
                if (state.likedByPartner) StatusPill(stringResource(R.string.places_wished_partner), icon = JourneyIcons.Heart)
            }
        }
        state.wish?.reason?.ifBlank { null }?.let { Text(it, color = c.text, style = JourneyType.sub) }
        SideBySide(
            first = {
                JourneyButton(
                    stringResource(R.string.places_directions), { actions.onLink(directionsUrl(place)) }, it.testTag("directions"), icon = JourneyIcons.Navigation,
                )
            },
            second = {
                val latest = state.figures.visits.firstOrNull()
                JourneyButton(
                    stringResource(if (latest == null) R.string.places_record else R.string.places_rate),
                    { if (latest == null) actions.onRecord() else actions.onRate(latest.id) }, it.testTag("rate"), JourneyButtonStyle.Secondary,
                    icon = if (latest == null) JourneyIcons.Plus else JourneyIcons.Star,
                )
            },
        )
        JourneyButton(
            stringResource(R.string.places_dismiss), actions.onDismissPlace, Modifier.fillMaxWidth().testTag("dismiss"), JourneyButtonStyle.Ghost, icon = JourneyIcons.EyeOff,
        )
    }
}

/** Google 지도의 길찾기. 출발지를 넣지 않으면 지도 앱이 현재 위치를 쓴다. */
internal fun directionsUrl(place: SavedPlace): String {
    // 일부 언어는 소수점을 쉼표로 쓴다
    val point = String.format(Locale.ROOT, "%.6f,%.6f", place.geom.lat, place.geom.lng)
    val id = place.googlePlaceId?.let { "&destination_place_id=${URLEncoder.encode(it, "UTF-8")}" }.orEmpty()
    return "https://www.google.com/maps/dir/?api=1&destination=${URLEncoder.encode(point, "UTF-8")}$id"
}

/** 두 사람이 찍은 사진. 주소가 15분마다 바뀌므로 캐시 키는 사진 번호로 고정한다. */
@Composable
private fun PhotoStrip(items: List<MediaItem>) {
    val context = LocalContext.current
    Row(Modifier.fillMaxWidth().horizontalScroll(rememberScrollState()).testTag("photos"), Arrangement.spacedBy(8.dp)) {
        items.take(PHOTO_LIMIT).forEachIndexed { index, item ->
            val url = item.thumbSmUrl ?: item.thumbLgUrl ?: return@forEachIndexed
            val kind = if (item.thumbSmUrl != null) "sm" else "lg"
            val request = remember(item.id, url) {
                ImageRequest.Builder(context).data(url).memoryCacheKey("${item.id}:$kind").diskCacheKey("${item.id}:$kind").build()
            }
            Photo(request, stringResource(R.string.places_photo, index + 1))
        }
    }
}

@Composable
private fun Photo(request: ImageRequest, description: String) {
    val c = JourneyTheme.colors
    Box(Modifier.size(PHOTO_SIZE).clip(JourneyShape.input).background(c.bgSoft), contentAlignment = Alignment.Center) {
        JourneyIcon(JourneyIcons.Image, contentDescription = null, tint = c.iconSoft)
        AsyncImage(request, description, Modifier.fillMaxSize(), contentScale = ContentScale.Crop)
    }
}

/** 방문 횟수, 쓴 돈, 두 사람의 평점 */
@Composable
internal fun StatSection(state: PlaceDetailState) {
    val figures = state.figures
    val last = figures.visits.firstOrNull() ?: return
    JourneyCard(Modifier.fillMaxWidth().testTag("stats")) {
        Fact(stringResource(R.string.places_stat_visits)) { FactText(pluralStringResource(R.plurals.places_visits, figures.visits.size, figures.visits.size)) }
        Fact(stringResource(R.string.places_stat_last)) { FactText(dateText(last.visitedOn)) }
        figures.spentMinorJpy?.let { spent ->
            Fact(stringResource(R.string.places_stat_spent), Modifier.testTag("spent")) { AmountText(Money(spent, Money.JPY), style = JourneyType.subStrong) }
        }
        figures.perPersonMinorJpy?.let { each ->
            Fact(stringResource(R.string.places_stat_per_person)) { AmountText(Money(each, Money.JPY), style = JourneyType.subStrong) }
        }
        figures.people.forEach { person ->
            Fact(stringResource(if (person.mine) R.string.places_me else R.string.places_partner)) {
                FactText(
                    listOfNotNull(
                        person.average?.let { stringResource(R.string.places_stars, starText(it)) }, againLabel(person.again)?.let { stringResource(it) },
                    ).joinToString(" · "),
                )
            }
        }
    }
}

@Composable
private fun FactText(text: String) = Text(text, color = JourneyTheme.colors.text, style = JourneyType.subStrong)

/** 4.0은 4로, 4.25는 4.3으로 쓴다. */
internal fun starText(value: Double): String = String.format(Locale.ROOT, "%.1f", value).removeSuffix(".0")

internal fun againLabel(again: Int?): Int? = when (again) {
    1 -> R.string.places_again_yes
    0 -> R.string.places_again_maybe
    -1 -> R.string.places_again_no
    else -> null
}

/** 다시 시킬 메뉴. 좋았던 메뉴부터 보여 준다. */
@Composable
internal fun DishSection(dishes: List<DishTotal>) {
    if (dishes.isEmpty()) return
    val japanese = isJapanese()
    Column(Modifier.testTag("dishes")) {
        SectionHeader(stringResource(R.string.places_dishes))
        JourneyCard(Modifier.fillMaxWidth(), padded = false) {
            dishes.take(DISH_LIMIT).forEach { dish ->
                val price = dish.price
                ListRow(
                    dish.nameKo?.takeIf { !japanese && it.isNotBlank() } ?: dish.name, icon = JourneyIcons.Food, subtitleLines = 2,
                    subtitle = listOfNotNull(
                        pluralStringResource(R.plurals.places_times, dish.times, dish.times),
                        if (dish.liked > 0) stringResource(R.string.places_dish_liked, dish.liked) else null,
                        if (dish.disliked > 0) stringResource(R.string.places_dish_disliked, dish.disliked) else null,
                    ).joinToString(" · "),
                    trailing = if (price != null) ({ AmountText(price, style = JourneyType.subStrong) }) else null,
                )
            }
        }
    }
}

@Composable
internal fun MemoSection(state: PlaceDetailState, onEdit: () -> Unit) {
    val c = JourneyTheme.colors
    Column {
        SectionHeader(stringResource(R.string.places_memo), actionLabel = stringResource(Design.string.action_edit), onAction = onEdit)
        JourneyCard(Modifier.fillMaxWidth().testTag("memo-card"), onClick = onEdit) {
            val memo = state.memo?.ifBlank { null }
            Text(memo ?: stringResource(R.string.places_memo_empty), color = if (memo == null) c.textSub else c.text, style = JourneyType.body)
        }
    }
}

/** 방문별 기록. 누르면 평가와 메뉴를 고친다. */
@Composable
internal fun VisitSection(state: PlaceDetailState, actions: PlaceActions) {
    val visits = state.figures.visits
    Column {
        SectionHeader(stringResource(R.string.places_visit_history), actionLabel = stringResource(R.string.places_record), onAction = actions.onRecord)
        JourneyCard(Modifier.fillMaxWidth(), padded = visits.isEmpty()) {
            if (visits.isEmpty()) Text(stringResource(R.string.places_visit_none), color = JourneyTheme.colors.textSub, style = JourneyType.body)
            visits.forEach { entry ->
                val spent = entry.spentMinorJpy
                val mine = entry.stars(state.me, mine = true)
                val theirs = entry.stars(state.me, mine = false)
                ListRow(
                    dateText(entry.visitedOn), Modifier.testTag("visit-${entry.id}"), icon = JourneyIcons.Calendar, subtitleLines = VISIT_LINES,
                    subtitle = listOfNotNull(
                        mine?.let { "${stringResource(R.string.places_me)} ${stringResource(R.string.places_stars, "$it")}" },
                        theirs?.let { "${stringResource(R.string.places_partner)} ${stringResource(R.string.places_stars, "$it")}" },
                        entry.dishes.joinToString(", ") { it.name }.ifEmpty { null },
                        entry.visit?.note?.ifBlank { null },
                    ).joinToString(" · ").ifEmpty { stringResource(R.string.places_not_rated) },
                    trailing = if (spent != null) ({ AmountText(Money(spent, Money.JPY), style = JourneyType.subStrong) }) else null,
                    onClickLabel = stringResource(R.string.places_rate), onClick = { actions.onRate(entry.id) },
                )
            }
        }
    }
}

/** 이 장소의 거래. 온라인에서만 받으므로 받지 못했을 때는 이유를 적는다. */
@Composable
internal fun TransactionSection(state: PlaceDetailState, actions: PlaceActions) {
    val rows = state.online?.transactions
    if (rows == null) {
        if (state.loading || state.failure == null) return
        Column(Modifier.testTag("online-missing"), Arrangement.spacedBy(8.dp)) {
            Text(
                stringResource(if (state.failure == ApiFailure.Offline) R.string.places_online_missing else R.string.places_online_failed),
                color = JourneyTheme.colors.textSub, style = JourneyType.sub,
            )
            JourneyButton(stringResource(R.string.places_retry), actions.onRetry, style = JourneyButtonStyle.Secondary)
        }
        return
    }
    if (rows.isEmpty()) return
    val japanese = isJapanese()
    Column {
        SectionHeader(stringResource(R.string.places_transactions))
        JourneyCard(Modifier.fillMaxWidth(), padded = false) {
            rows.forEach { row ->
                ListRow(
                    row.merchantNameKo?.takeIf { !japanese && it.isNotBlank() } ?: row.merchantName?.ifBlank { null } ?: stringResource(R.string.places_transaction_unnamed),
                    Modifier.testTag("transaction-${row.id}"), subtitle = dateText(row.bookedOn), icon = JourneyIcons.Receipt,
                    trailing = { AmountText(Money(row.total.minor, row.total.currency), style = JourneyType.subStrong) },
                    onClick = { actions.onTransaction(row.id) },
                )
            }
        }
    }
}

/** 영업시간, 전화, 홈페이지. Journey가 가진 자료만 보여 준다. */
@Composable
internal fun ContactSection(place: SavedPlace, actions: PlaceActions) {
    val hours = place.openingHours?.ifBlank { null }
    val phone = place.phone?.ifBlank { null }
    val website = place.website?.ifBlank { null }
    if (hours == null && phone == null && website == null) return
    Column {
        SectionHeader(stringResource(R.string.places_info))
        JourneyCard(Modifier.fillMaxWidth(), padded = false) {
            hours?.let { ListRow(stringResource(R.string.places_hours), subtitle = it, icon = JourneyIcons.Clock, subtitleLines = HOURS_LINES) }
            phone?.let { ListRow(stringResource(R.string.places_phone), subtitle = it, icon = JourneyIcons.Phone, onClick = { actions.onLink("tel:$it") }) }
            website?.let { ListRow(stringResource(R.string.places_website), subtitle = it, icon = JourneyIcons.ExternalLink, onClick = { actions.onLink(it) }) }
        }
    }
}

/** Hot Pepper의 예산과 쉬는 날. 글은 일본어 원문이며 출처를 함께 표시한다. */
@Composable
internal fun HotPepperSection(shop: HotPepperInfo, actions: PlaceActions) {
    val c = JourneyTheme.colors
    Column(Modifier.testTag("hotpepper")) {
        SectionHeader("Hot Pepper")
        JourneyCard(Modifier.fillMaxWidth()) {
            (shop.budgetAverage?.ifBlank { null } ?: shop.budget?.ifBlank { null })?.let { LongFact(stringResource(R.string.places_budget), it) }
            shop.closedDays?.ifBlank { null }?.let { LongFact(stringResource(R.string.places_closed_days), it) }
            shop.openingHours?.ifBlank { null }?.let { LongFact(stringResource(R.string.places_hours), it) }
            LinkText(stringResource(R.string.places_open_hotpepper), { actions.onLink(shop.url) })
            Text(stringResource(R.string.places_source_hotpepper), color = c.textSub, style = JourneyType.caption)
        }
    }
}

/** Google의 평점, 영업시간, 사진. 저장하지 않으며 사진에는 작성자의 이름을 붙인다. */
@Composable
internal fun GoogleSection(google: GoogleInfo, actions: PlaceActions) {
    val c = JourneyTheme.colors
    Column(Modifier.testTag("google")) {
        SectionHeader(stringResource(R.string.places_source_google))
        JourneyCard(Modifier.fillMaxWidth()) {
            google.rating?.let { rating ->
                val count = google.userRatingCount
                val stars = stringResource(R.string.places_stars, starText(rating))
                Fact(stringResource(R.string.places_google_rating)) {
                    FactText(if (count == null) stars else "$stars · ${pluralStringResource(R.plurals.places_google_reviews, count, count)}")
                }
            }
            google.openNow?.let { open -> Fact(stringResource(R.string.places_now)) { FactText(stringResource(if (open) R.string.places_open else R.string.places_closed)) } }
            if (google.openingHours.isNotEmpty()) LongFact(stringResource(R.string.places_hours), google.openingHours.joinToString("\n"))
            if (google.photos.isNotEmpty()) {
                Row(Modifier.fillMaxWidth().padding(vertical = 8.dp).horizontalScroll(rememberScrollState()), Arrangement.spacedBy(8.dp)) {
                    google.photos.forEachIndexed { index, photo -> GooglePhotoView(photo, index, actions) }
                }
            }
            google.phone?.ifBlank { null }?.let { phone -> LinkText(phone, { actions.onLink("tel:$phone") }) }
            google.websiteUri?.ifBlank { null }?.let { url -> LinkText(stringResource(R.string.places_website), { actions.onLink(url) }) }
            LinkText(stringResource(R.string.places_open_google), { actions.onLink(google.googleMapsUri) }, Modifier.testTag("open-google"))
            Text(stringResource(R.string.places_source_google), color = c.textSub, style = JourneyType.caption)
        }
    }
}

/** 사진은 파일로 저장하지 않는다. 화면에 보이는 동안만 메모리에 둔다. */
@Composable
private fun GooglePhotoView(photo: GooglePhoto, index: Int, actions: PlaceActions) {
    val context = LocalContext.current
    val request = remember(photo.url) { ImageRequest.Builder(context).data(photo.url).diskCachePolicy(CachePolicy.DISABLED).build() }
    Column(Modifier.width(PHOTO_SIZE)) {
        Photo(request, stringResource(R.string.places_photo, index + 1))
        photo.authors.forEach { author ->
            val uri = author.uri
            if (uri == null) Text(author.name, color = JourneyTheme.colors.textSub, style = JourneyType.caption) else LinkText(author.name, { actions.onLink(uri) })
        }
    }
}

/** 여러 줄이 될 수 있는 값은 이름 아래에 적는다. */
@Composable
private fun LongFact(label: String, value: String) {
    val c = JourneyTheme.colors
    Column(Modifier.fillMaxWidth().padding(vertical = 8.dp)) {
        Text(label, color = c.textSub, style = JourneyType.sub)
        Text(value, color = c.text, style = JourneyType.sub)
    }
}

@Composable
private fun LinkText(text: String, onClick: () -> Unit, modifier: Modifier = Modifier) = Box(
    modifier.heightIn(min = JourneySpace.touch).clip(JourneyShape.input).clickable(role = Role.Button, onClick = onClick), contentAlignment = Alignment.CenterStart,
) { Text(text, color = JourneyTheme.colors.brandText, style = JourneyType.subStrong) }

private val PHOTO_SIZE = 144.dp
private const val PHOTO_LIMIT = 12
private const val DISH_LIMIT = 8
private const val VISIT_LINES = 3
private const val HOURS_LINES = 4
