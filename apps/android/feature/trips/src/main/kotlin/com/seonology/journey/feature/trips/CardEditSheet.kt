package com.seonology.journey.feature.trips

import android.net.Uri
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.toggleable
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.Saver
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import com.seonology.journey.api.model.CountryCode
import com.seonology.journey.api.model.PlanCard
import com.seonology.journey.api.model.Trip
import com.seonology.journey.api.model.TripDay
import com.seonology.journey.api.model.VoucherDraft
import com.seonology.journey.core.designsystem.JourneyButton
import com.seonology.journey.core.designsystem.JourneyButtonStyle
import com.seonology.journey.core.designsystem.JourneyChip
import com.seonology.journey.core.designsystem.JourneyIconButton
import com.seonology.journey.core.designsystem.JourneyIcons
import com.seonology.journey.core.designsystem.JourneySheet
import com.seonology.journey.core.designsystem.JourneySpace
import com.seonology.journey.core.designsystem.JourneyTheme
import com.seonology.journey.core.designsystem.JourneyType
import com.seonology.journey.core.designsystem.ListRow
import com.seonology.journey.core.model.CardCategory
import com.seonology.journey.core.model.CardStatus
import com.seonology.journey.core.model.TimeText
import com.seonology.journey.core.network.ApiJson
import kotlinx.coroutines.launch
import com.seonology.journey.core.designsystem.R as Design

/** 화면을 돌리거나 접어도 입력이 남도록 JSON으로 보관한다. */
private val CardFormSaver = Saver<CardForm, String>(save = { ApiJson.encodeToString(it) }, restore = { decode<CardForm>(it) })

/**
 * 카드 만들기와 수정. 장소 검색이 맨 위이고 제목, 날짜, 시각이 그다음이다. 나머지는 접어 둔다.
 * 고친 뒤에 닫으면 버릴지 묻는다.
 */
@Composable
internal fun CardEditSheet(
    initial: CardForm,
    card: PlanCard?,
    trip: Trip,
    days: List<TripDay>,
    online: Boolean,
    actions: PlanActions,
    onDismiss: () -> Unit,
    onSave: (before: CardForm, form: CardForm, mediaId: String?) -> Unit,
) {
    // 고치는 사이에 상대의 변경이 들어와도 처음 값과 비교해 내가 고친 칸만 보낸다.
    val before by rememberSaveable(stateSaver = CardFormSaver) { mutableStateOf(initial) }
    var form by rememberSaveable(stateSaver = CardFormSaver) { mutableStateOf(initial) }
    var error by rememberSaveable { mutableStateOf<CardFormError?>(null) }
    var more by rememberSaveable { mutableStateOf(false) }
    var mediaId by rememberSaveable { mutableStateOf<String?>(null) }
    val zone = card?.timezone ?: trip.timezone

    JourneySheet(onDismiss, title = stringResource(if (card == null) R.string.card_new else R.string.card_edit), dirty = form != before) {
        Column(Modifier.weight(1f, fill = false).verticalScroll(rememberScrollState()).testTag("card-form"), verticalArrangement = Arrangement.spacedBy(12.dp)) {
            if (form.category == CardCategory.TRANSIT) {
                PlaceSearchField(SearchKind.DEPARTURE, online, actions.search) { form = form.withStation(it, departure = true) }
                PlaceSearchField(SearchKind.ARRIVAL, online, actions.search) { form = form.withStation(it, departure = false) }
            } else {
                val kind = if (form.category == CardCategory.LODGING) SearchKind.LODGING else SearchKind.PLACE
                PlaceSearchField(kind, online, actions.search) { form = form.withPlace(it) }
            }
            if (trip.onServer) {
                VoucherPicker(online, actions.readVoucher) { draft ->
                    form = form.withDraft(draft, days, zone)
                    mediaId = draft.mediaId
                }
            }
            error?.let { ErrorText(stringResource(it.message())) }
            Label(R.string.field_category)
            Choices(CardCategory.entries, form.category, { stringResource(it.label()) }) { form = form.withCategory(it) }
            JourneyField(
                stringResource(R.string.field_title), form.title, { form = form.copy(title = it) }, Modifier.testTag("card-title"),
                error = error == CardFormError.TITLE,
            )
            Label(R.string.field_day)
            FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                JourneyChip(stringResource(R.string.card_no_day), form.dayId == null, onClick = { form = form.withDay(null) })
                days.sortedBy { it.dayNumber }.forEach { day ->
                    JourneyChip(
                        "${stringResource(R.string.plan_day, day.dayNumber)} ${TimeText.monthDay(day.travelDate)}",
                        form.dayId == day.id, onClick = { form = form.withDay(day) },
                    )
                }
            }
            val wrongTime = error == CardFormError.TIME || error == CardFormError.RANGE
            TimeField(stringResource(R.string.field_start_time), form.startTime, { form = form.copy(startTime = it) }, error = wrongTime)
            TimeField(stringResource(R.string.field_end_time), form.endTime, { form = form.copy(endTime = it) }, error = wrongTime)
            JourneyButton(
                stringResource(if (more) R.string.card_less else R.string.card_more), { more = !more }, Modifier.fillMaxWidth().testTag("card-more"),
                JourneyButtonStyle.Secondary, if (more) JourneyIcons.ChevronUp else JourneyIcons.ChevronDown,
            )
            if (more) MoreFields(form, error, wrongTime) { form = it }
        }
        JourneyButton(
            stringResource(Design.string.action_save),
            onClick = {
                val found = form.error()
                error = found
                if (found == null) {
                    onSave(before, form, mediaId)
                } else if (found == CardFormError.NUMBER || found == CardFormError.ALARM || found == CardFormError.TIME) {
                    more = true // 접어 둔 칸에 오류가 있을 수 있다
                }
            },
            modifier = Modifier.fillMaxWidth().padding(top = 12.dp).testTag("card-save"),
        )
    }
}

private fun CardFormError.message(): Int = when (this) {
    CardFormError.TITLE -> R.string.card_error_title
    CardFormError.DAY -> R.string.card_error_day
    CardFormError.TIME -> R.string.card_error_time
    CardFormError.RANGE -> R.string.card_error_range
    CardFormError.NUMBER -> R.string.card_error_number
    CardFormError.ALARM -> R.string.card_error_alarm
}

@Composable
private fun Label(text: Int) = Text(stringResource(text), color = JourneyTheme.colors.text, style = JourneyType.subStrong)

@Composable
private fun <T> Choices(options: List<T>, selected: T?, name: @Composable (T) -> String, onSelect: (T) -> Unit) {
    FlowRow(horizontalArrangement = Arrangement.spacedBy(8.dp)) {
        options.forEach { JourneyChip(name(it), it == selected, onClick = { onSelect(it) }) }
    }
}

@Composable
private fun ColumnScope.MoreFields(form: CardForm, error: CardFormError?, wrongTime: Boolean, onChange: (CardForm) -> Unit) {
    Label(R.string.field_status)
    Choices(CardStatus.entries, form.status, { stringResource(it.label()) }) { onChange(form.copy(status = it)) }
    // 일차를 정하지 않은 카드도 시각을 적을 수 있도록 날짜를 직접 받는다.
    DateField(stringResource(R.string.field_start_date), form.startDate, { onChange(form.copy(startDate = it)) }, error = wrongTime)
    DateField(stringResource(R.string.field_end_date), form.endDate, { onChange(form.copy(endDate = it)) }, error = wrongTime)
    Toggle(R.string.field_all_day, form.allDay) { onChange(form.copy(allDay = it)) }

    DETAIL_FIELDS.getValue(form.category).forEach { field ->
        val value = form.details[field.key].orEmpty()
        fun put(next: String) = onChange(form.copy(details = form.details + (field.key to next)))
        val label = stringResource(fieldLabel(field.key))
        when (field.kind) {
            DetailKind.SELECT -> {
                Label(fieldLabel(field.key))
                // 다시 누르면 고르지 않은 상태로 돌아간다.
                Choices(field.options, value, { optionName(field.key, it) }) { put(if (it == value) "" else it) }
            }
            DetailKind.TIME -> TimeField(label, value, { put(it) })
            DetailKind.NUMBER -> JourneyField(label, value, { put(it) }, error = error == CardFormError.NUMBER, keyboard = KeyboardType.Decimal)
            DetailKind.COUNT -> JourneyField(label, value, { put(it) }, error = error == CardFormError.NUMBER, keyboard = KeyboardType.Number)
            DetailKind.URL -> JourneyField(label, value, { put(it) }, keyboard = KeyboardType.Uri)
            DetailKind.TEXT -> JourneyField(label, value, { put(it) })
        }
    }

    JourneyField(stringResource(R.string.field_subtitle), form.subtitle, { onChange(form.copy(subtitle = it)) })
    JourneyField(stringResource(R.string.field_place_name), form.placeName, { onChange(form.copy(placeName = it)) })
    JourneyField(stringResource(R.string.field_place_name_local), form.placeNameLocal, { onChange(form.copy(placeNameLocal = it)) })
    JourneyField(stringResource(R.string.field_address), form.address, { onChange(form.copy(address = it)) })
    JourneyField(stringResource(R.string.field_phone), form.phone, { onChange(form.copy(phone = it)) }, keyboard = KeyboardType.Phone)
    Label(R.string.field_country)
    Choices(CountryCode.entries.map { it.value }, form.country, { countryName(it) }) { onChange(form.copy(country = if (it == form.country) "" else it)) }
    JourneyField(stringResource(R.string.field_booking_ref), form.bookingRef, { onChange(form.copy(bookingRef = it)) })
    JourneyField(
        stringResource(R.string.field_cost_amount), form.cost, { onChange(form.copy(cost = it)) },
        error = error == CardFormError.NUMBER, keyboard = KeyboardType.Decimal,
    )
    Label(R.string.field_cost_currency)
    Choices((listOf("JPY", "KRW") + form.currency).distinct(), form.currency, { it }) { onChange(form.copy(currency = it)) }
    JourneyField(stringResource(R.string.field_notes), form.notes, { onChange(form.copy(notes = it)) }, lines = 3)
    Toggle(R.string.field_calendar_sync, form.calendarSync) { onChange(form.copy(calendarSync = it)) }
    JourneyField(stringResource(R.string.field_alarms), form.alarms, { onChange(form.copy(alarms = it)) }, hint = "60, 10", error = error == CardFormError.ALARM)
}

@Composable
private fun Toggle(label: Int, checked: Boolean, onChange: (Boolean) -> Unit) {
    Row(
        Modifier.fillMaxWidth().heightIn(min = JourneySpace.touch).toggleable(checked, role = Role.Switch, onValueChange = onChange),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Text(stringResource(label), Modifier.weight(1f), color = JourneyTheme.colors.text, style = JourneyType.body)
        Switch(checked, onCheckedChange = null)
    }
}

/** 이름으로 찾아 고르면 장소 칸을 채운다. 찾지 못해도 직접 입력할 수 있다. */
@Composable
private fun PlaceSearchField(kind: SearchKind, online: Boolean, search: suspend (SearchKind, String) -> SearchResult, onPick: (FoundPlace) -> Unit) {
    var query by rememberSaveable(kind) { mutableStateOf("") }
    var running by remember(kind) { mutableStateOf(false) }
    var result by remember(kind) { mutableStateOf<SearchResult?>(null) }
    val scope = rememberCoroutineScope()
    val label = when (kind) {
        SearchKind.PLACE -> R.string.search_place
        SearchKind.LODGING -> R.string.search_lodging
        SearchKind.DEPARTURE -> R.string.search_departure
        SearchKind.ARRIVAL -> R.string.search_arrival
    }
    Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
        JourneyField(
            stringResource(label), query, { query = it }, Modifier.testTag("search-${kind.name.lowercase()}"),
            trailing = {
                JourneyIconButton(
                    JourneyIcons.Search, stringResource(R.string.search_run), enabled = query.isNotBlank() && !running,
                    onClick = {
                        running = true
                        scope.launch {
                            result = search(kind, query)
                            running = false
                        }
                    },
                )
            },
        )
        val found = result
        val note = when {
            running -> R.string.search_running
            found is SearchResult.Failed -> R.string.search_failed
            found is SearchResult.Offline || !online -> R.string.search_offline
            found is SearchResult.Found && found.places.isEmpty() -> R.string.search_none
            else -> null
        }
        if (note != null) Note(note)
        if (!running && found is SearchResult.Found) {
            found.places.forEach { place ->
                ListRow(
                    place.name,
                    subtitle = listOfNotNull(place.nameLocal?.takeIf { it != place.name }, place.address).joinToString("\n").ifEmpty { null },
                    icon = JourneyIcons.Places,
                    onClick = {
                        onPick(place)
                        query = place.name
                        result = null
                    },
                )
            }
        }
    }
}

@Composable
private fun Note(text: Int) = Text(
    stringResource(text), Modifier.semantics { liveRegion = LiveRegionMode.Polite }, color = JourneyTheme.colors.textSub, style = JourneyType.sub,
)

/** PDF나 사진을 골라 읽은 값으로 칸을 채운다. 저장은 확인한 뒤에 한다. */
@Composable
private fun VoucherPicker(
    online: Boolean,
    read: suspend (Uri) -> VoucherRead,
    onDraft: (VoucherDraft) -> Unit,
) {
    var reading by remember { mutableStateOf(false) }
    var note by remember { mutableStateOf<Int?>(null) }
    val scope = rememberCoroutineScope()
    val picker = rememberLauncherForActivityResult(ActivityResultContracts.OpenDocument()) { uri ->
        if (uri == null) return@rememberLauncherForActivityResult
        reading = true
        note = null
        scope.launch {
            note = when (val result = read(uri)) {
                is VoucherRead.Draft -> {
                    onDraft(result.draft)
                    R.string.card_voucher_filled
                }
                VoucherRead.Offline -> R.string.card_voucher_offline
                VoucherRead.Unreadable -> R.string.card_voucher_unreadable
            }
            reading = false
        }
    }
    JourneyButton(
        stringResource(if (reading) R.string.card_voucher_reading else R.string.card_voucher_pick),
        onClick = { picker.launch(arrayOf("application/pdf", "image/*")) },
        modifier = Modifier.fillMaxWidth(),
        style = JourneyButtonStyle.Secondary,
        icon = JourneyIcons.Document,
        enabled = online && !reading,
    )
    (note ?: R.string.card_voucher_offline.takeIf { !online })?.let { Note(it) }
}
