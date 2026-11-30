package com.seonology.journey.ui.screens

import android.content.Intent
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Event
import androidx.compose.material.icons.outlined.Hotel
import androidx.compose.material.icons.outlined.MoreHoriz
import androidx.compose.material.icons.outlined.Place
import androidx.compose.material.icons.outlined.Restaurant
import androidx.compose.material.icons.outlined.Train
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.ReadOnlyComposable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.core.content.FileProvider
import com.seonology.journey.api.model.CardCategory
import com.seonology.journey.api.model.CardStatus
import com.seonology.journey.api.model.CountryCode
import com.seonology.journey.api.model.PlanCard
import com.seonology.journey.api.model.Trip
import com.seonology.journey.api.model.TripDay
import com.seonology.journey.api.model.TripStatus
import com.seonology.journey.api.poly.CardDetails
import com.seonology.journey.data.LocalMedia
import com.seonology.journey.domain.GoogleMapsLinks
import com.seonology.journey.domain.TimeText
import com.seonology.journey.domain.label
import com.seonology.journey.ui.NewTrip
import com.seonology.journey.ui.components.Badge
import com.seonology.journey.ui.components.BoxedField
import com.seonology.journey.ui.components.InsetSheet
import com.seonology.journey.ui.components.ListRow
import com.seonology.journey.ui.components.ListTitle
import com.seonology.journey.ui.components.OutlineButton
import com.seonology.journey.ui.components.Pill
import com.seonology.journey.ui.components.PillRow
import com.seonology.journey.ui.components.PrimaryButton
import com.seonology.journey.ui.components.TextAction
import com.seonology.journey.ui.components.Tone
import com.seonology.journey.ui.theme.JourneyColors
import com.seonology.journey.ui.theme.JourneyDimens
import com.seonology.journey.ui.theme.MonoBody
import com.seonology.journey.ui.theme.MonoCaption
import kotlinx.coroutines.launch
import java.io.File

/** 일자 선택: 전체, 일차, 미배정 후보. */
sealed interface DayFilter {
    data object All : DayFilter
    data class Day(val id: String) : DayFilter
    data object Unassigned : DayFilter
}

enum class PlanView(val label: String) { TIMELINE("시간축"), BOARD("카테고리 보드") }

fun CardCategory.icon(): ImageVector = when (this) {
    CardCategory.SCHEDULE -> Icons.Outlined.Event
    CardCategory.TRANSIT -> Icons.Outlined.Train
    CardCategory.LODGING -> Icons.Outlined.Hotel
    CardCategory.DINING -> Icons.Outlined.Restaurant
    CardCategory.VISIT_CANDIDATE -> Icons.Outlined.Place
    CardCategory.ETC -> Icons.Outlined.MoreHoriz
}

/** 시간축 점 색. 카테고리마다 다른 색을 주는 배치는 Mobilekit 시간축 화면을 따르고, 값은 Hopper 토큰에서 고른다. */
@Composable
@ReadOnlyComposable
fun CardCategory.dotColor(): Color = when (this) {
    CardCategory.SCHEDULE -> JourneyColors.Primary
    CardCategory.TRANSIT -> JourneyColors.Text
    CardCategory.LODGING -> JourneyColors.Success
    CardCategory.DINING -> JourneyColors.Warning
    CardCategory.VISIT_CANDIDATE -> JourneyColors.Caption
    CardCategory.ETC -> JourneyColors.TextBody
}

fun CardStatus.tone(): Tone = when (this) {
    CardStatus.CONFIRMED, CardStatus.COMPLETED -> Tone.SUCCESS
    CardStatus.SKIPPED -> Tone.NEUTRAL
    CardStatus.CANDIDATE -> Tone.NEUTRAL
    CardStatus.PLANNED -> Tone.ACTIVE
}

@Composable
fun ScheduleScreen(
    trip: Trip?,
    days: List<TripDay>,
    cards: List<PlanCard>,
    vouchers: List<LocalMedia>,
    modifier: Modifier = Modifier,
) {
    var dayFilter by remember { mutableStateOf<DayFilter>(DayFilter.All) }
    var category by rememberSaveable { mutableStateOf<CardCategory?>(null) }
    var view by rememberSaveable { mutableStateOf(PlanView.TIMELINE) }
    var openCard by remember { mutableStateOf<PlanCard?>(null) }

    if (trip == null) {
        EmptyState("받은 여정이 없습니다", modifier)
        return
    }

    val visible = cards
        .filter { card ->
            when (val f = dayFilter) {
                DayFilter.All -> true
                is DayFilter.Day -> card.dayId == f.id
                DayFilter.Unassigned -> card.dayId == null
            }
        }
        .filter { category == null || it.category == category }

    Column(modifier.fillMaxSize().background(JourneyColors.White)) {
        DayStrip(days, dayFilter) { dayFilter = it }
        PillRow {
            Pill("전체", category == null, { category = null })
            CardCategory.entries.forEach { c ->
                Pill(c.label(), category == c, { category = c }, icon = c.icon())
            }
        }
        Row(Modifier.fillMaxWidth().padding(horizontal = JourneyDimens.Gutter), horizontalArrangement = Arrangement.spacedBy(JourneyDimens.Space8)) {
            PlanView.entries.forEach { v -> Pill(v.label, view == v, { view = v }) }
        }
        HorizontalDivider(Modifier.padding(top = JourneyDimens.Space8), thickness = JourneyDimens.Hairline, color = JourneyColors.Line)
        if (visible.isEmpty()) {
            EmptyState("이 조건의 카드가 없습니다")
        } else {
            when (view) {
                PlanView.TIMELINE -> TimelineList(visible, days, dayFilter == DayFilter.All) { openCard = it }
                PlanView.BOARD -> CategoryBoard(visible) { openCard = it }
            }
        }
    }

    openCard?.let { card ->
        CardSheet(card, days, vouchers.filter { it.item.cardId == card.id }) {
            openCard = null
        }
    }
}

@Composable
fun EmptyState(text: String, modifier: Modifier = Modifier) {
    Box(modifier.fillMaxSize().padding(JourneyDimens.Space48), contentAlignment = Alignment.Center) {
        Text(text, style = MaterialTheme.typography.bodyLarge, color = JourneyColors.Caption, textAlign = TextAlign.Center)
    }
}

/** 일자 스트립(Dribbble da78d3c7ae 의 요일 스트립): 요일 위·날짜 아래의 세로 알약. */
@Composable
private fun DayStrip(days: List<TripDay>, selected: DayFilter, onSelect: (DayFilter) -> Unit) {
    Row(
        Modifier
            .fillMaxWidth()
            .horizontalScroll(rememberScrollState())
            .padding(horizontal = JourneyDimens.Gutter, vertical = JourneyDimens.Space8),
        horizontalArrangement = Arrangement.spacedBy(JourneyDimens.Space8),
    ) {
        DayPill("전체", "", selected == DayFilter.All) { onSelect(DayFilter.All) }
        days.forEach { day ->
            DayPill(
                top = TimeText.weekday(day.travelDate),
                bottom = TimeText.monthDay(day.travelDate),
                active = selected == DayFilter.Day(day.id),
                caption = "Day ${day.dayNumber}",
            ) { onSelect(DayFilter.Day(day.id)) }
        }
        DayPill("미배정", "후보", selected == DayFilter.Unassigned) { onSelect(DayFilter.Unassigned) }
    }
}

@Composable
private fun DayPill(top: String, bottom: String, active: Boolean, caption: String? = null, onClick: () -> Unit) {
    val shape = RoundedCornerShape(JourneyDimens.RadiusPill)
    Column(
        Modifier
            .width(JourneyDimens.Space48 + 8.dp)
            .height(68.dp)
            .background(if (active) JourneyColors.White else JourneyColors.Gray05, shape)
            .then(if (active) Modifier.border(BorderStroke(1.dp, JourneyColors.Primary), shape) else Modifier)
            .clickable(role = Role.Tab, onClick = onClick),
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.Center,
    ) {
        val color = if (active) JourneyColors.Primary else JourneyColors.Text
        Text(caption ?: top, style = MaterialTheme.typography.labelSmall, color = if (active) color else JourneyColors.TextBody)
        if (caption != null) Text(top, style = MaterialTheme.typography.labelSmall, color = JourneyColors.Caption)
        if (bottom.isNotEmpty()) Text(bottom, style = MaterialTheme.typography.labelLarge, color = color)
    }
}

/**
 * 시간축(Mobilekit .timeline.timed): 왼쪽 80dp 안쪽 여백, 70dp 오른쪽 정렬 시각 열(11sp 고정폭),
 * 2dp 세로선, 12dp 카테고리 점과 3dp 흰 테두리, 본문 20dp 안쪽 여백, 항목 사이 40dp.
 */
@Composable
private fun TimelineList(cards: List<PlanCard>, days: List<TripDay>, groupByDay: Boolean, onOpen: (PlanCard) -> Unit) {
    val dayById = days.associateBy { it.id }
    val groups: List<Pair<String?, List<PlanCard>>> = if (groupByDay) {
        cards.groupBy { it.dayId }
            .toList()
            .sortedBy { (dayId, _) -> dayById[dayId]?.dayNumber ?: Int.MAX_VALUE }
            .map { (dayId, list) -> dayId to list.sortedWith(cardOrder) }
    } else {
        listOf(null to cards.sortedWith(cardOrder))
    }
    LazyColumn(Modifier.fillMaxSize()) {
        groups.forEach { (dayId, list) ->
            if (groupByDay) {
                item(key = "h-$dayId") {
                    val day = dayById[dayId]
                    ListTitle(
                        if (day == null) {
                            "미배정 후보"
                        } else {
                            listOfNotNull(
                                "Day ${day.dayNumber}",
                                "${TimeText.monthDay(day.travelDate)} (${TimeText.weekday(day.travelDate)})",
                                day.regionLabel,
                            ).joinToString(" · ")
                        },
                    )
                }
            }
            item(key = "t-$dayId") {
                Column(Modifier.padding(vertical = JourneyDimens.Space24)) {
                    list.forEachIndexed { index, card ->
                        TimelineItem(card, last = index == list.lastIndex, onClick = { onOpen(card) })
                    }
                }
            }
        }
    }
}

private val cardOrder = compareBy<PlanCard>({ it.startAt ?: "~" }, { it.sortOrder })

@Composable
private fun TimelineItem(card: PlanCard, last: Boolean, onClick: () -> Unit) {
    val line = JourneyColors.Line
    val dotColor = card.category.dotColor()
    Box(Modifier.fillMaxWidth().clickable(onClick = onClick)) {
        // 세로선: 왼쪽 80dp 지점의 2dp 선(.timeline.timed:before).
        Canvas(Modifier.matchParentSize()) {
            val x = JourneyDimens.TimelineInset.toPx() + JourneyDimens.TimelineLine.toPx() / 2
            drawLine(line, Offset(x, 0f), Offset(x, size.height), strokeWidth = JourneyDimens.TimelineLine.toPx())
        }
        Row(
            Modifier.fillMaxWidth().padding(bottom = if (last) 0.dp else JourneyDimens.TimelineItemGap),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Text(
                TimeText.hourMinute(card.startAt, card.timezone) ?: if (card.allDay) "종일" else "",
                style = MonoCaption,
                color = JourneyColors.TextBody,
                textAlign = TextAlign.End,
                modifier = Modifier.width(JourneyDimens.TimelineTimeWidth),
            )
            // 점: 80dp 선에서 왼쪽 5dp(.dot left: -5px), 지름 12dp, 흰 3dp 테두리.
            Spacer(Modifier.width(JourneyDimens.TimelineInset - JourneyDimens.TimelineTimeWidth - 5.dp))
            val ring = JourneyColors.White
            Box(
                Modifier.size(JourneyDimens.TimelineDot).drawBehind {
                    val r = size.minDimension / 2
                    drawCircle(ring, radius = r + JourneyDimens.TimelineDotRing.toPx())
                    drawCircle(dotColor, radius = r)
                },
            )
            // 본문: 선에서 20dp(.content padding-left).
            Spacer(Modifier.width(JourneyDimens.TimelineContentStart - JourneyDimens.TimelineDot + 5.dp))
            Column(Modifier.weight(1f).padding(end = 30.dp)) {
                Text(card.title, style = MaterialTheme.typography.titleSmall, color = JourneyColors.Text)
                cardLine(card)?.let {
                    Spacer(Modifier.height(5.dp))
                    Text(it, style = MaterialTheme.typography.bodyMedium, color = JourneyColors.TextBody)
                }
                CardBadges(card)
            }
        }
    }
}

@Composable
private fun CardBadges(card: PlanCard) {
    val delay = (card.details as? CardDetails.Transit)?.value?.delayStatus
    if (card.status == CardStatus.PLANNED && delay == null && card.bookingRef == null) return
    Row(Modifier.padding(top = 6.dp), horizontalArrangement = Arrangement.spacedBy(6.dp)) {
        Badge(card.status.label(), card.status.tone())
        delay?.let { Badge(it, Tone.WARNING) }
        card.bookingRef?.let { Badge("예약 $it", Tone.NEUTRAL) }
    }
}

/** 카드 한 줄 요약: 카테고리 상세에서 현장에 필요한 값만 뽑는다. */
fun cardLine(card: PlanCard): String? = when (val d = card.details) {
    is CardDetails.Transit -> listOfNotNull(
        d.value.lineName,
        d.value.trainOrFlightNo,
        listOfNotNull(d.value.depStation, d.value.arrStation).takeIf { it.isNotEmpty() }?.joinToString(" → "),
        d.value.depPlatform?.let { "승강장 $it" },
    ).joinToString(" · ").ifEmpty { null }
    is CardDetails.Lodging -> listOfNotNull(
        d.value.checkInTime?.let { "체크인 $it" },
        d.value.checkOutTime?.let { "체크아웃 $it" },
        card.placeName,
    ).joinToString(" · ").ifEmpty { null }
    is CardDetails.Dining -> listOfNotNull(d.value.cuisine, d.value.businessHours, card.placeName).joinToString(" · ").ifEmpty { null }
    else -> listOfNotNull(card.subtitle, card.placeName).joinToString(" · ").ifEmpty { null }
}

/** 카테고리 보드: 카테고리별 구역 아래 카드 목록. */
@Composable
private fun CategoryBoard(cards: List<PlanCard>, onOpen: (PlanCard) -> Unit) {
    LazyColumn(Modifier.fillMaxSize()) {
        CardCategory.entries.forEach { c ->
            val list = cards.filter { it.category == c }.sortedWith(cardOrder)
            if (list.isEmpty()) return@forEach
            item(key = "b-${c.value}") { ListTitle("${c.label()} ${list.size}") }
            items(list, key = { it.id }) { card ->
                ListRow(
                    title = card.title,
                    subtitle = listOfNotNull(TimeText.hourMinute(card.startAt, card.timezone), cardLine(card)).joinToString(" · ").ifEmpty { null },
                    onClick = { onOpen(card) },
                    trailing = { Badge(card.status.label(), card.status.tone()) },
                )
            }
        }
    }
}

/** 카드 상세 인셋 시트: 예약 번호와 원본 바우처를 한 번에 보여 준다(설계서 6.4). */
@Composable
private fun CardSheet(card: PlanCard, days: List<TripDay>, vouchers: List<LocalMedia>, onDismiss: () -> Unit) {
    var bigAddress by remember { mutableStateOf(false) }
    val context = LocalContext.current
    InsetSheet(card.title, onDismiss) {
        Column(Modifier.verticalScroll(rememberScrollState()).padding(vertical = 4.dp)) {
            val day = days.firstOrNull { it.id == card.dayId }
            ListRow(
                title = listOfNotNull(
                    day?.let { "Day ${it.dayNumber}" },
                    TimeText.hourMinute(card.startAt, card.timezone),
                    TimeText.hourMinute(card.endAt, card.timezone)?.let { "– $it" },
                ).joinToString(" ").ifEmpty { "시각 미정" },
                subtitle = "${card.category.label()} · ${card.status.label()}",
            )
            card.bookingRef?.let {
                ListRow(title = "예약 번호", trailing = { Text(it, style = MonoBody, color = JourneyColors.Text) })
            }
            if (card.placeName != null || card.placeNameLocal != null || card.address != null) {
                ListRow(
                    title = card.placeName ?: card.placeNameLocal.orEmpty(),
                    subtitle = listOfNotNull(card.placeNameLocal, card.address).joinToString("\n"),
                    onClick = { bigAddress = true },
                    trailing = { Text("크게 보기", style = MaterialTheme.typography.labelLarge, color = JourneyColors.Primary) },
                )
            }
            detailRows(card).forEach { (k, v) -> ListRow(title = v, subtitle = k) }
            (card.details as? CardDetails.Transit)?.value?.let { GoogleMapsLinks.forTransit(it) }?.let { url ->
                ListRow(
                    title = "Google 지도에서 경로 열기",
                    subtitle = "Google 지도 앱이 없으면 브라우저로 엽니다",
                    onClick = { openExternalUrl(context, url) },
                )
            }
            card.notes?.let { ListRow(title = it, subtitle = "메모") }
            vouchers.forEach { voucher ->
                ListRow(
                    title = "바우처 열기",
                    subtitle = if (voucher.localPath != null) "기기에 저장됨" else "저장되지 않음",
                    onClick = { voucher.localPath?.let { openLocalFile(context, it, voucher.item.mimeType) } },
                    showDivider = false,
                )
            }
        }
    }
    if (bigAddress) {
        BigAddressSheet(card) { bigAddress = false }
    }
}

private fun detailRows(card: PlanCard): List<Pair<String, String>> = when (val d = card.details) {
    is CardDetails.Transit -> listOfNotNull(
        d.value.operator?.let { "운영사" to it },
        d.value.lineName?.let { "노선" to it },
        d.value.trainOrFlightNo?.let { "편명" to it },
        d.value.depStation?.let { "출발" to (it + (d.value.depPlatform?.let { p -> " · 승강장 $p" } ?: "")) },
        d.value.arrStation?.let { "도착" to (it + (d.value.arrPlatform?.let { p -> " · 승강장 $p" } ?: "")) },
        d.value.seatInfo?.let { "좌석" to it },
        d.value.delayStatus?.let { "운행 상태" to it },
    )
    is CardDetails.Lodging -> listOfNotNull(
        d.value.checkInTime?.let { "체크인" to it },
        d.value.checkOutTime?.let { "체크아웃" to it },
        d.value.roomType?.let { "객실" to it },
        d.value.onsenHours?.let { "온천" to it },
        d.value.phone?.let { "전화" to it },
        d.value.pinOrAccessCode?.let { "출입 번호" to it },
    )
    is CardDetails.Dining -> listOfNotNull(
        d.value.cuisine?.let { "요리" to it },
        d.value.signatureMenu?.let { "대표 메뉴" to it },
        d.value.businessHours?.let { "영업시간" to it },
    )
    is CardDetails.Schedule -> listOfNotNull(
        d.value.openingHours?.let { "운영 시간" to it },
        d.value.dressOrPrepNote?.let { "준비" to it },
    )
    is CardDetails.VisitCandidate -> listOfNotNull(
        d.value.recommendedTimeOfDay?.let { "추천 시간" to it },
        d.value.reasonMemo?.let { "이유" to it },
    )
    is CardDetails.Etc -> d.value.kvItems.orEmpty().map { it.key to it.value }
}

/** 현지어 주소 큰 글씨(택시 기사 제시용, 설계서 6.5). 34sp 대제목. */
@Composable
fun BigAddressSheet(card: PlanCard, onDismiss: () -> Unit) {
    InsetSheet("현지어 주소", onDismiss) {
        Column(Modifier.fillMaxWidth().padding(horizontal = JourneyDimens.Gutter, vertical = JourneyDimens.Space20)) {
            Text(card.placeNameLocal ?: card.placeName.orEmpty(), style = MaterialTheme.typography.displaySmall, color = JourneyColors.Text)
            card.address?.let {
                Spacer(Modifier.height(JourneyDimens.Gutter))
                Text(it, style = MaterialTheme.typography.headlineSmall, fontWeight = FontWeight.Normal, color = JourneyColors.Text)
            }
            card.bookingRef?.let {
                Spacer(Modifier.height(JourneyDimens.Gutter))
                Text("예약 $it", style = MonoBody, color = JourneyColors.TextBody)
            }
        }
    }
}

fun openLocalFile(context: android.content.Context, path: String, mime: String) {
    val uri = FileProvider.getUriForFile(context, "${context.packageName}.files", File(path))
    val intent = Intent(Intent.ACTION_VIEW).setDataAndType(uri, mime).addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
    runCatching { context.startActivity(intent) }
}

/** 외부 주소를 기기의 기본 앱(Google 지도 주소면 Google 지도 앱)으로 연다. */
fun openExternalUrl(context: android.content.Context, url: String) {
    runCatching { context.startActivity(Intent(Intent.ACTION_VIEW, android.net.Uri.parse(url))) }
}

/** 국가 코드 표시 이름(웹 locales country.* 와 같은 말). */
fun countryLabel(code: String) = when (code) {
    "KR" -> "한국"
    "JP" -> "일본"
    "OTHER" -> "기타"
    else -> code
}

/** 여정 전환 시트: 진행·예정 / 아카이브 전환, 여정 카드 목록, 새 여정 만들기. */
@Composable
fun TripSheet(trips: List<Trip>, selectedId: String?, onSelect: (Trip) -> Unit, onNewTrip: () -> Unit, onDismiss: () -> Unit) {
    var archive by rememberSaveable { mutableStateOf(false) }
    InsetSheet("여정", onDismiss) {
        Column {
            ScopeSwitcher(archive) { archive = it }
            val list = trips.filter { (it.status == TripStatus.COMPLETED) == archive }
            LazyColumn {
                items(list, key = { it.id }) { trip ->
                    ListRow(
                        title = trip.title,
                        subtitle = "${TimeText.range(trip.startDate, trip.endDate)} · ${trip.countries.joinToString(", ") { countryLabel(it) }} · ${trip.status.label()}",
                        onClick = { onSelect(trip) },
                        trailing = { if (trip.id == selectedId) Badge("보는 중", Tone.ACTIVE) },
                    )
                }
                if (list.isEmpty()) item { ListRow(title = "여정이 없습니다") }
                item {
                    ListRow(
                        title = "새 여정",
                        onClick = onNewTrip,
                        showDivider = false,
                        trailing = { TextAction("만들기", onNewTrip) },
                    )
                }
            }
        }
    }
}

/**
 * 새 여정 시트: 제목, 시작·종료일(YYYY-MM-DD), 국가(KR·JP·OTHER 여러 개 선택).
 * 일차는 서버가 시작~종료일로 만든다. 입력 칸은 Mobilekit .form-group.boxed, 국가는 알약 칩.
 */
@Composable
fun NewTripSheet(error: String?, onSubmit: suspend (NewTrip) -> Boolean, onDismiss: () -> Unit) {
    val scope = rememberCoroutineScope()
    var title by rememberSaveable { mutableStateOf("") }
    var start by rememberSaveable { mutableStateOf("") }
    var end by rememberSaveable { mutableStateOf("") }
    var countries by rememberSaveable { mutableStateOf(listOf(CountryCode.JP.value)) }
    var busy by remember { mutableStateOf(false) }
    InsetSheet("새 여정", onDismiss) {
        Column(Modifier.verticalScroll(rememberScrollState()).padding(horizontal = JourneyDimens.Gutter, vertical = JourneyDimens.Space8)) {
            if (error != null) {
                Text(error, style = MaterialTheme.typography.bodyMedium, color = JourneyColors.Danger, modifier = Modifier.padding(vertical = JourneyDimens.Space8))
            }
            BoxedField("제목", title, { title = it }, placeholder = "예: 도쿄 겨울 여행")
            Row(horizontalArrangement = Arrangement.spacedBy(JourneyDimens.Space8)) {
                BoxedField("시작일", start, { start = it }, Modifier.weight(1f), placeholder = "2026-12-01", keyboardType = KeyboardType.Number)
                BoxedField("종료일", end, { end = it }, Modifier.weight(1f), placeholder = "2026-12-05", keyboardType = KeyboardType.Number)
            }
            Text("국가", style = MaterialTheme.typography.labelMedium, color = JourneyColors.Text, modifier = Modifier.padding(top = JourneyDimens.Space8))
            Row(Modifier.padding(vertical = JourneyDimens.Space8), horizontalArrangement = Arrangement.spacedBy(JourneyDimens.Space8)) {
                CountryCode.entries.forEach { code ->
                    val on = code.value in countries
                    Pill(countryLabel(code.value), on, {
                        countries = if (on) countries - code.value else countries + code.value
                    })
                }
            }
            Spacer(Modifier.height(JourneyDimens.Space8))
            PrimaryButton(if (busy) "만드는 중" else "만들기", {
                busy = true
                scope.launch {
                    val ok = onSubmit(
                        NewTrip(title, start, end, CountryCode.entries.filter { it.value in countries }),
                    )
                    busy = false
                    if (ok) onDismiss()
                }
            }, enabled = !busy)
            Spacer(Modifier.height(JourneyDimens.Space8))
        }
    }
}

/** Pace Gallery 의 `On View & Upcoming / Archive` 전환기: 글자 링크 두 개와 사선 구분, 아래 1px 선. */
@Composable
fun ScopeSwitcher(archive: Boolean, onChange: (Boolean) -> Unit) {
    Column(Modifier.fillMaxWidth()) {
        Row(
            Modifier.padding(horizontal = JourneyDimens.Gutter, vertical = 12.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            Text(
                "진행·예정",
                style = MaterialTheme.typography.bodyLarge,
                color = if (!archive) JourneyColors.Text else JourneyColors.Caption,
                modifier = Modifier.clickable(role = Role.Tab) { onChange(false) },
            )
            Text(" / ", style = MaterialTheme.typography.bodyLarge, color = JourneyColors.Gray20)
            Text(
                "아카이브",
                style = MaterialTheme.typography.bodyLarge,
                color = if (archive) JourneyColors.Text else JourneyColors.Caption,
                modifier = Modifier.clickable(role = Role.Tab) { onChange(true) },
            )
        }
        HorizontalDivider(thickness = JourneyDimens.Hairline, color = JourneyColors.Line)
    }
}
