package com.seonology.journey.feature.places.list

import android.content.ActivityNotFoundException
import android.content.Context
import android.content.Intent
import androidx.annotation.DrawableRes
import androidx.annotation.StringRes
import androidx.compose.foundation.background
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.SnackbarHostState
import androidx.compose.material3.Text
import androidx.compose.material3.adaptive.currentWindowAdaptiveInfoV2
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import androidx.core.net.toUri
import com.seonology.journey.api.model.LocalizedName
import com.seonology.journey.api.model.SavedPlace
import com.seonology.journey.core.database.PlaceSummary
import com.seonology.journey.core.designsystem.HIDDEN_AMOUNT
import com.seonology.journey.core.designsystem.JourneyIconButton
import com.seonology.journey.core.designsystem.JourneyIcons
import com.seonology.journey.core.designsystem.JourneyShape
import com.seonology.journey.core.designsystem.JourneySnackbarHost
import com.seonology.journey.core.designsystem.JourneySpace
import com.seonology.journey.core.designsystem.JourneyTheme
import com.seonology.journey.core.designsystem.JourneyType
import com.seonology.journey.core.designsystem.LocalAmountsHidden
import com.seonology.journey.core.designsystem.LocalFloatingSpace
import com.seonology.journey.core.designsystem.format
import com.seonology.journey.core.model.Money
import com.seonology.journey.core.model.PlaceCategory
import com.seonology.journey.core.network.ApiJson
import com.seonology.journey.feature.places.PlacePin
import com.seonology.journey.feature.places.R
import java.time.Instant
import java.time.LocalDate
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import com.seonology.journey.core.designsystem.R as Design

/* 목록, 상세, 평가, 내 지도, 기록 제외 구역이 함께 쓰는 부품 */

/** 두 칸으로 나누는 폭. 접는 폰을 펼친 화면부터이다. */
@Composable
internal fun isWide(): Boolean = currentWindowAdaptiveInfoV2().windowSizeClass.isWidthAtLeastBreakpoint(600)

/** 글자를 크게 쓰는 기기. 나란히 두던 것을 위아래로 놓는다. */
@Composable
internal fun isLargeText(): Boolean = LocalDensity.current.fontScale >= 1.5f

@Composable
internal fun isJapanese(): Boolean = LocalConfiguration.current.locales[0].language == "ja"

/** 제목, 뒤로 가기, 오른쪽 버튼, 아래의 알림을 갖춘 화면 틀 */
@Composable
internal fun ScreenFrame(
    title: String,
    snackbar: SnackbarHostState,
    modifier: Modifier = Modifier,
    onBack: (() -> Unit)? = null,
    actions: @Composable RowScope.() -> Unit = {},
    content: @Composable ColumnScope.() -> Unit,
) {
    val c = JourneyTheme.colors
    Box(modifier.fillMaxSize().background(c.bg)) {
        Column(Modifier.fillMaxSize()) {
            Row(
                Modifier.fillMaxWidth().heightIn(min = 64.dp).padding(start = if (onBack == null) JourneySpace.page else 4.dp, end = 4.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                if (onBack != null) JourneyIconButton(JourneyIcons.ArrowBack, stringResource(Design.string.action_back), onBack, tint = c.text)
                Text(title, Modifier.weight(1f).padding(vertical = 8.dp).semantics { heading() }, color = c.text, style = JourneyType.title)
                actions()
            }
            content()
        }
        JourneySnackbarHost(snackbar, Modifier.align(Alignment.BottomCenter).padding(bottom = LocalFloatingSpace.current))
    }
}

/** 옆으로 넘기는 칩 한 줄 */
@Composable
internal fun ChipRow(modifier: Modifier = Modifier, content: @Composable RowScope.() -> Unit) {
    Row(modifier.fillMaxWidth().horizontalScroll(rememberScrollState()), Arrangement.spacedBy(8.dp), Alignment.CenterVertically, content)
}

/** 두 개를 나란히 둔다. 글자를 크게 쓰는 기기에서는 위아래로 놓는다. */
@Composable
internal fun SideBySide(modifier: Modifier = Modifier, first: @Composable (Modifier) -> Unit, second: @Composable (Modifier) -> Unit) {
    if (isLargeText()) {
        Column(modifier.fillMaxWidth(), Arrangement.spacedBy(8.dp)) {
            first(Modifier.fillMaxWidth())
            second(Modifier.fillMaxWidth())
        }
    } else {
        Row(modifier.fillMaxWidth(), Arrangement.spacedBy(8.dp)) {
            first(Modifier.weight(1f))
            second(Modifier.weight(1f))
        }
    }
}

/** 이름은 왼쪽, 값은 오른쪽 */
@Composable
internal fun Fact(label: String, modifier: Modifier = Modifier, value: @Composable () -> Unit) {
    val c = JourneyTheme.colors
    if (isLargeText()) {
        Column(modifier.fillMaxWidth().padding(vertical = 8.dp)) {
            Text(label, color = c.textSub, style = JourneyType.sub)
            value()
        }
    } else {
        Row(modifier.fillMaxWidth().heightIn(min = 40.dp), Arrangement.spacedBy(12.dp), Alignment.CenterVertically) {
            Text(label, Modifier.weight(1f), color = c.textSub, style = JourneyType.sub)
            value()
        }
    }
}

/** 한 줄 또는 여러 줄 입력 칸 */
@Composable
internal fun PlaceField(
    label: String,
    value: String,
    onChange: (String) -> Unit,
    modifier: Modifier = Modifier,
    keyboard: KeyboardType = KeyboardType.Text,
    lines: Int = 1,
    trailing: (@Composable () -> Unit)? = null,
) {
    OutlinedTextField(
        value = value,
        onValueChange = onChange,
        modifier = modifier.fillMaxWidth(),
        textStyle = JourneyType.body,
        label = { Text(label, style = JourneyType.sub) },
        trailingIcon = trailing,
        keyboardOptions = KeyboardOptions(keyboardType = keyboard),
        singleLine = lines == 1,
        minLines = lines,
        shape = JourneyShape.input,
    )
}

/** 문장 안에 넣는 금액. 금액만 따로 둘 수 있는 곳에는 `AmountText`를 쓴다. 금액 숨김이 똑같이 적용된다. */
@Composable
internal fun moneyText(money: Money): String =
    if (LocalAmountsHidden.current) HIDDEN_AMOUNT else money.format(LocalConfiguration.current.locales[0])

/** `12월 29일 화요일`, `12月29日(火)`. 올해가 아니면 연도를 붙인다. */
@Composable
internal fun dateText(date: String, today: LocalDate = LocalDate.now()): String {
    val day = runCatching { LocalDate.parse(date) }.getOrNull() ?: return date
    val pattern = stringResource(if (day.year == today.year) R.string.places_date_pattern else R.string.places_date_pattern_year)
    return day.format(DateTimeFormatter.ofPattern(pattern, LocalConfiguration.current.locales[0]))
}

/** 저장된 값을 받은 시각 */
@Composable
internal fun asOfText(fetchedAt: Long): String {
    val pattern = DateTimeFormatter.ofPattern(stringResource(R.string.places_time_pattern), LocalConfiguration.current.locales[0])
    return stringResource(R.string.places_as_of, Instant.ofEpochMilli(fetchedAt).atZone(ZoneId.systemDefault()).format(pattern))
}

internal fun LocalizedName.shown(japanese: Boolean): String = (if (japanese) ja else ko)?.ifBlank { null } ?: original

/** 장소의 이름. 별칭은 들어 있지 않다. */
internal fun PlaceSummary.name(japanese: Boolean): String = (if (japanese) place.nameJa else place.nameKo)?.ifBlank { null } ?: place.name

/** 화면의 제목. 별칭이 있으면 별칭을 쓴다. */
internal fun PlaceSummary.title(japanese: Boolean): String = alias?.ifBlank { null } ?: name(japanese)

/** Room에 저장된 장소의 JSON. 앱이 바뀌어 읽을 수 없으면 null이다. */
internal fun PlaceSummary.saved(): SavedPlace? = decode(place.payload)

internal inline fun <reified T> decode(payload: String): T? = runCatching { ApiJson.decodeFromString<T>(payload) }.getOrNull()

/** 지도에 놓을 핀. 좌표를 아직 받지 못한 장소는 뺀다. */
internal fun PlaceSummary.pin(japanese: Boolean): PlacePin? = place.takeIf { it.lat != 0.0 || it.lng != 0.0 }?.let {
    PlacePin(it.id, title(japanese), it.lat, it.lng, if (visitCount > 0) PlacePin.Kind.VISITED else PlacePin.Kind.WISHED)
}

@StringRes
internal fun categoryLabel(category: PlaceCategory?): Int = when (category) {
    PlaceCategory.RESTAURANT -> R.string.places_category_restaurant
    PlaceCategory.CAFE -> R.string.places_category_cafe
    PlaceCategory.BAKERY -> R.string.places_category_bakery
    PlaceCategory.BAR -> R.string.places_category_bar
    PlaceCategory.GROCERY -> R.string.places_category_grocery
    PlaceCategory.SHOPPING -> R.string.places_category_shopping
    PlaceCategory.ONSEN -> R.string.places_category_onsen
    PlaceCategory.PARK -> R.string.places_category_park
    PlaceCategory.VIEWPOINT -> R.string.places_category_viewpoint
    PlaceCategory.MUSEUM -> R.string.places_category_museum
    PlaceCategory.ATTRACTION -> R.string.places_category_attraction
    PlaceCategory.SHRINE_TEMPLE -> R.string.places_category_shrine_temple
    PlaceCategory.AQUARIUM_ZOO -> R.string.places_category_aquarium_zoo
    PlaceCategory.SKI -> R.string.places_category_ski
    PlaceCategory.CAMP -> R.string.places_category_camp
    PlaceCategory.WATERSIDE -> R.string.places_category_waterside
    PlaceCategory.ACTIVITY -> R.string.places_category_activity
    PlaceCategory.LODGING -> R.string.places_category_lodging
    PlaceCategory.STATION -> R.string.places_category_station
    PlaceCategory.ROAD_STATION -> R.string.places_category_road_station
    PlaceCategory.CLINIC -> R.string.places_category_clinic
    PlaceCategory.OTHER, null -> R.string.places_category_other
}

@DrawableRes
internal fun categoryIcon(category: PlaceCategory?): Int = when (category) {
    PlaceCategory.RESTAURANT, PlaceCategory.CAFE, PlaceCategory.BAKERY, PlaceCategory.BAR -> JourneyIcons.Food
    PlaceCategory.MUSEUM, PlaceCategory.ATTRACTION, PlaceCategory.AQUARIUM_ZOO, PlaceCategory.ACTIVITY -> JourneyIcons.Ticket
    PlaceCategory.LODGING -> JourneyIcons.Bed
    PlaceCategory.STATION -> JourneyIcons.Train
    PlaceCategory.ROAD_STATION -> JourneyIcons.Car
    else -> JourneyIcons.Places
}

/** 지도 앱이나 브라우저로 연다. 열 수 있는 앱이 없으면 false이다. */
internal fun Context.openLink(url: String): Boolean {
    val address = url.toUri()
    if (address.scheme !in setOf("https", "http", "tel")) return false
    return try {
        startActivity(Intent(if (address.scheme == "tel") Intent.ACTION_DIAL else Intent.ACTION_VIEW, address).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK))
        true
    } catch (_: ActivityNotFoundException) {
        false
    }
}
