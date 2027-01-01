package com.seonology.journey.feature.trips

import android.content.ClipData
import android.content.Intent
import androidx.annotation.DrawableRes
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.ClipEntry
import androidx.compose.ui.platform.LocalClipboard
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import com.seonology.journey.api.model.PlanCard
import com.seonology.journey.api.poly.CardDetails
import com.seonology.journey.core.designsystem.AmountText
import com.seonology.journey.core.designsystem.JourneyButton
import com.seonology.journey.core.designsystem.JourneyButtonStyle
import com.seonology.journey.core.designsystem.JourneyIcon
import com.seonology.journey.core.designsystem.JourneyIconButton
import com.seonology.journey.core.designsystem.JourneyIcons
import com.seonology.journey.core.designsystem.JourneySheet
import com.seonology.journey.core.designsystem.JourneyTheme
import com.seonology.journey.core.designsystem.JourneyType
import com.seonology.journey.core.designsystem.ListRow
import com.seonology.journey.core.model.GoogleMapsLinks
import com.seonology.journey.core.model.Money
import kotlinx.coroutines.launch
import java.math.BigDecimal
import java.math.RoundingMode
import java.net.URLEncoder
import com.seonology.journey.core.designsystem.R as Design

/** 일정 카드의 비용(API의 소수)을 최소 단위 정수로 바꾼다. 지출은 이 변환을 쓰지 않는다. */
private fun cardCost(amount: Number, currency: String): Money =
    Money(BigDecimal(amount.toString()).movePointRight(Money.exponent(currency)).setScale(0, RoundingMode.HALF_UP).longValueExact(), currency)

object CardLinks {
    /**
     * Google 지도 길찾기 주소. 교통 카드는 출발역에서 도착역까지, 그 밖의 카드는 현재 위치에서 장소까지이다.
     * 항공편과 장소를 모르는 카드는 null이다.
     */
    fun directions(card: PlanCard): String? {
        val transit = (card.details as? CardDetails.Transit)?.value
        if (transit != null) {
            val mode = GoogleMapsLinks.travelMode(transit.mode) ?: return null
            return GoogleMapsLinks.forTransit(transit.mode, transit.depStation, transit.arrStation) ?: to(card, mode)
        }
        return to(card, null)
    }

    private fun to(card: PlanCard, mode: String?): String? {
        val destination = card.geom?.let { "${it.lat},${it.lng}" }
            ?: listOf(card.address, card.placeNameLocal, card.placeName).firstOrNull { !it.isNullOrBlank() }
            ?: return null
        val travel = mode?.let { "&travelmode=$it" }.orEmpty()
        return "https://www.google.com/maps/dir/?api=1&destination=${URLEncoder.encode(destination, "UTF-8")}$travel"
    }

    /** 카드에 적힌 주소는 웹 주소일 때만 연다. */
    fun web(url: String): String? = url.trim().takeIf { it.startsWith("https://", ignoreCase = true) || it.startsWith("http://", ignoreCase = true) }
}

/** 카드 보기. 현장에서 쓰는 순서로 시각, 예약 번호, 예약표, 장소를 먼저 둔다. */
@Composable
internal fun CardView(
    item: PlanItem,
    state: PlanState,
    openVoucher: suspend (Voucher) -> Int?,
    showTitle: Boolean,
    onEdit: () -> Unit,
    onDelete: () -> Unit,
    modifier: Modifier = Modifier,
) {
    val card = item.card
    val c = JourneyTheme.colors
    val context = LocalContext.current
    val clipboard = LocalClipboard.current
    val scope = rememberCoroutineScope()
    var message by remember(card.id) { mutableStateOf<Int?>(null) }
    var largeAddress by rememberSaveable(card.id) { mutableStateOf(false) }
    fun open(url: String, action: String = Intent.ACTION_VIEW) {
        message = if (context.open(url, action)) null else R.string.card_no_app
    }

    Column(modifier.fillMaxWidth().testTag("card-view"), verticalArrangement = Arrangement.spacedBy(12.dp)) {
        if (showTitle) Text(card.title, color = c.text, style = JourneyType.title)
        val day = state.days.find { it.id == card.dayId }
        Text(
            listOfNotNull(day?.let { dayTitle(it) }, cardTime(card), stringResource(card.category.label())).joinToString(" · "),
            color = c.textSub, style = JourneyType.sub,
        )
        CardPills(card)
        card.subtitle?.takeIf { it.isNotBlank() }?.let { Text(it, color = c.text, style = JourneyType.body) }
        message?.let {
            Text(
                stringResource(it), Modifier.semantics { liveRegion = LiveRegionMode.Polite },
                color = if (it == R.string.card_booking_copied) c.textSub else c.error, style = JourneyType.sub,
            )
        }

        Column {
            card.bookingRef?.takeIf { it.isNotBlank() }?.let { number ->
                Info(R.string.field_booking_ref, number, JourneyIcons.Ticket) {
                    JourneyIconButton(JourneyIcons.Copy, stringResource(R.string.card_booking_copy), onClick = {
                        scope.launch {
                            clipboard.setClipEntry(ClipEntry(ClipData.newPlainText(number, number)))
                            message = R.string.card_booking_copied
                        }
                    })
                }
            }
            val vouchers = state.vouchers[card.id].orEmpty()
            vouchers.forEachIndexed { index, voucher ->
                val name = stringResource(R.string.card_voucher)
                ListRow(
                    title = if (vouchers.size == 1) name else "$name ${index + 1}",
                    subtitle = stringResource(
                        when {
                            voucher.loading -> R.string.card_voucher_loading
                            voucher.saved -> R.string.card_voucher_saved
                            else -> R.string.card_voucher_remote
                        },
                    ),
                    icon = JourneyIcons.Document,
                    onClickLabel = stringResource(R.string.card_voucher_open),
                    onClick = { scope.launch { message = openVoucher(voucher) } },
                )
            }
            val place = listOfNotNull(card.placeName, card.placeNameLocal).filter { it.isNotBlank() }.distinct()
            if (place.isNotEmpty() || !card.address.isNullOrBlank()) {
                ListRow(
                    title = place.firstOrNull() ?: card.address.orEmpty(),
                    subtitle = (place.drop(1) + listOfNotNull(card.address?.takeIf { it.isNotBlank() && place.isNotEmpty() })).joinToString("\n").ifEmpty { null },
                    icon = JourneyIcons.Places,
                )
            }
            val form = remember(item) { CardForm.of(item) }
            DETAIL_FIELDS.getValue(card.category).forEach { field ->
                val value = form.details[field.key]?.takeIf { it.isNotBlank() } ?: return@forEach
                val url = if (field.kind == DetailKind.URL) CardLinks.web(value) else null
                if (url != null) {
                    ListRow(
                        stringResource(fieldLabel(field.key)), subtitle = value, icon = JourneyIcons.ExternalLink,
                        onClickLabel = stringResource(R.string.card_open_link), onClick = { open(url) },
                    )
                } else {
                    Info(fieldLabel(field.key), optionName(field.key, value))
                }
            }
            val amount = card.costAmount
            if (amount != null) {
                ListRow(stringResource(R.string.card_cost), trailing = { AmountText(cardCost(amount, card.costCurrency ?: "JPY")) })
            }
            card.notes?.takeIf { it.isNotBlank() }?.let { Info(R.string.field_notes, it) }
        }

        val local = card.placeNameLocal?.takeIf { it.isNotBlank() } ?: card.address?.takeIf { it.isNotBlank() }
        if (local != null) {
            JourneyButton(
                stringResource(R.string.card_local_address_show), { largeAddress = true }, Modifier.fillMaxWidth(), JourneyButtonStyle.Secondary, JourneyIcons.Language,
            )
        }
        CardLinks.directions(card)?.let { url ->
            JourneyButton(stringResource(R.string.card_directions), { open(url) }, Modifier.fillMaxWidth().testTag("directions"), icon = JourneyIcons.Navigation)
        }
        val phone = card.phone?.takeIf { it.isNotBlank() } ?: (card.details as? CardDetails.Lodging)?.value?.phone?.takeIf { it.isNotBlank() }
        if (phone != null) {
            JourneyButton(
                stringResource(R.string.card_call), { open("tel:${phone.filter { it.isDigit() || it == '+' }}", Intent.ACTION_DIAL) },
                Modifier.fillMaxWidth(), JourneyButtonStyle.Secondary, JourneyIcons.Phone,
            )
        }
        SideBySide(
            { JourneyButton(stringResource(Design.string.action_edit), onEdit, it.testTag("card-edit"), JourneyButtonStyle.Secondary, JourneyIcons.Edit) },
            { JourneyButton(stringResource(Design.string.action_delete), onDelete, it.testTag("card-delete"), JourneyButtonStyle.Danger, JourneyIcons.Trash) },
        )
    }
    if (largeAddress) LargeAddressSheet(card) { largeAddress = false }
}

@Composable
private fun Info(label: Int, value: String, @DrawableRes icon: Int? = null, trailing: (@Composable () -> Unit)? = null) = ListRow(
    title = stringResource(label),
    subtitle = value,
    leading = icon?.let { { JourneyIcon(it, contentDescription = null, tint = JourneyTheme.colors.iconSoft) } },
    trailing = trailing,
)

/** 택시 기사나 직원에게 보여 주는 화면. 현지어 이름과 주소만 크게 쓴다. */
@Composable
internal fun LargeAddressSheet(card: PlanCard, onDismiss: () -> Unit) {
    val c = JourneyTheme.colors
    JourneySheet(onDismiss, title = stringResource(R.string.card_local_address)) {
        SelectionContainer(Modifier.weight(1f, fill = false)) {
            Column(Modifier.verticalScroll(rememberScrollState()).padding(vertical = 8.dp), verticalArrangement = Arrangement.spacedBy(16.dp)) {
                listOf(card.placeNameLocal ?: card.placeName, card.address, card.phone).filterNot { it.isNullOrBlank() }.forEach {
                    Text(it.orEmpty(), color = c.text, style = JourneyType.titleLg)
                }
            }
        }
    }
}
