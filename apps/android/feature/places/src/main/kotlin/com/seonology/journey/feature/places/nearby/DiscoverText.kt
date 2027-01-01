package com.seonology.journey.feature.places.nearby

import androidx.annotation.DrawableRes
import androidx.annotation.StringRes
import androidx.compose.runtime.Composable
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.res.stringResource
import com.seonology.journey.api.model.AreaWeather
import com.seonology.journey.api.model.LocalizedName
import com.seonology.journey.api.model.SavedPlace
import com.seonology.journey.api.poly.RecommendReason
import com.seonology.journey.core.database.PlaceSummary
import com.seonology.journey.core.designsystem.JourneyIcons
import com.seonology.journey.core.model.PlaceCategory
import com.seonology.journey.feature.places.R
import java.time.Instant
import java.time.LocalDate
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import java.util.Locale
import kotlin.math.roundToInt

/** 추천 이유 하나의 문구. [warning]은 강설처럼 주의 표시를 붙일 이유이다. */
data class ReasonText(@StringRes val text: Int, val args: List<Any> = emptyList(), val warning: Boolean = false)

private val CLOCK = Regex("([01]?\\d|2[0-4]):[0-5]\\d")

/** 서버가 보낸 코드와 값으로 문구를 고른다. 모르는 코드나 값이 빠진 이유는 null이고 화면에 표시하지 않는다. */
fun reasonText(reason: RecommendReason): ReasonText? {
    fun count(key: String) = reason.params[key]?.toDoubleOrNull()?.toInt()?.takeIf { it > 0 }
    return when (reason.code) {
        "near" -> count("min")?.let { minutes ->
            when (reason.params["mode"]) {
                "walk" -> ReasonText(R.string.discover_reason_near_walk, listOf(minutes))
                "car" -> ReasonText(R.string.discover_reason_near_car, listOf(minutes))
                else -> null
            }
        }
        "open_now" -> reason.params["time"]?.takeIf(CLOCK::matches)?.let { ReasonText(R.string.discover_reason_open_now, listOf(it)) }
        "rain_indoor" -> ReasonText(R.string.discover_reason_rain_indoor)
        "within_budget" -> ReasonText(R.string.discover_reason_within_budget)
        "wish" -> reason.params["name"]?.trim()?.takeIf { it.isNotEmpty() }?.let { ReasonText(R.string.discover_reason_wish, listOf(it)) }
        "both_again" -> ReasonText(R.string.discover_reason_both_again)
        "long_ago" -> count("months")?.let { ReasonText(R.string.discover_reason_long_ago, listOf(it)) }
        "season" -> when (reason.params["kind"]) {
            "sakura" -> ReasonText(R.string.discover_reason_season_sakura)
            "maple" -> ReasonText(R.string.discover_reason_season_maple)
            else -> null
        }
        "new_area" -> ReasonText(R.string.discover_reason_new_area)
        "road_station" -> ReasonText(R.string.discover_reason_road_station)
        "snow_warning" -> count("cm")?.let { ReasonText(R.string.discover_reason_snow_warning, listOf(it), warning = true) }
        "snow_excluded" -> count("cm")?.let { ReasonText(R.string.discover_reason_snow_excluded, listOf(it), warning = true) }
        else -> null
    }
}

@Composable
internal fun ReasonText.text(): String = stringResource(text, *args.toTypedArray())

/** 자료의 출처. 이름은 번역하지 않는 상표이며, 기관의 이름만 화면의 언어로 쓴다. */
enum class Attribution(val fixed: String?, @StringRes val translated: Int = 0) {
    OVERTURE("© Overture Maps Foundation"),
    OSM("© OpenStreetMap contributors"),
    ROAD_STATION(null, R.string.discover_source_road_station),
    TOURAPI(null, R.string.discover_source_tourapi),
    OPEN_METEO("Weather data by Open-Meteo.com"),

    /** 일본 음식점의 예산과 쉬는 날. 장소 상세의 `hotpepper` 구역에 쓴다. */
    HOT_PEPPER("Powered by ホットペッパーグルメ Webサービス"),
    ;

    companion object {
        /** `SavedPlace.attribution`은 서버의 언어로 고정되어 있어 `source`로 정한다. 직접 등록한 장소는 출처가 없다. */
        fun of(source: String): Attribution? = when (source) {
            "overture" -> OVERTURE
            "osm" -> OSM
            "road_station" -> ROAD_STATION
            "tourapi" -> TOURAPI
            else -> null
        }

        /** 화면에 나온 장소의 출처를 한 번씩만 쓴다. */
        fun of(sources: Iterable<String>, weather: Boolean): List<Attribution> =
            (sources.mapNotNull { of(it) } + listOfNotNull(OPEN_METEO.takeIf { weather })).distinct().sorted()
    }
}

@Composable
internal fun Attribution.text(): String = fixed ?: stringResource(translated)

/** Google 결과에 붙이는 표시. 약관에 따라 번역하지 않는다. */
const val GOOGLE_MAPS = "Google Maps"

@Composable
internal fun isJapanese(): Boolean = LocalConfiguration.current.locales[0].language == "ja"

internal fun LocalizedName.shown(japanese: Boolean): String = (if (japanese) ja else ko)?.takeIf { it.isNotBlank() } ?: original
internal fun SavedPlace.shown(japanese: Boolean): String = alias?.takeIf { it.isNotBlank() } ?: name.shown(japanese)
internal fun PlaceSummary.shown(japanese: Boolean): String =
    alias?.takeIf { it.isNotBlank() } ?: (if (japanese) place.nameJa else place.nameKo)?.takeIf { it.isNotBlank() } ?: place.name

@StringRes
internal fun PlaceCategory.label(): Int = when (this) {
    PlaceCategory.RESTAURANT -> R.string.discover_category_restaurant
    PlaceCategory.CAFE -> R.string.discover_category_cafe
    PlaceCategory.BAKERY -> R.string.discover_category_bakery
    PlaceCategory.BAR -> R.string.discover_category_bar
    PlaceCategory.GROCERY -> R.string.discover_category_grocery
    PlaceCategory.SHOPPING -> R.string.discover_category_shopping
    PlaceCategory.ONSEN -> R.string.discover_category_onsen
    PlaceCategory.PARK -> R.string.discover_category_park
    PlaceCategory.VIEWPOINT -> R.string.discover_category_viewpoint
    PlaceCategory.MUSEUM -> R.string.discover_category_museum
    PlaceCategory.ATTRACTION -> R.string.discover_category_attraction
    PlaceCategory.SHRINE_TEMPLE -> R.string.discover_category_shrine_temple
    PlaceCategory.AQUARIUM_ZOO -> R.string.discover_category_aquarium_zoo
    PlaceCategory.SKI -> R.string.discover_category_ski
    PlaceCategory.CAMP -> R.string.discover_category_camp
    PlaceCategory.WATERSIDE -> R.string.discover_category_waterside
    PlaceCategory.ACTIVITY -> R.string.discover_category_activity
    PlaceCategory.LODGING -> R.string.discover_category_lodging
    PlaceCategory.STATION -> R.string.discover_category_station
    PlaceCategory.ROAD_STATION -> R.string.discover_category_road_station
    PlaceCategory.CLINIC -> R.string.discover_category_clinic
    PlaceCategory.OTHER -> R.string.discover_category_other
}

@DrawableRes
internal fun PlaceCategory.icon(): Int = when (this) {
    PlaceCategory.RESTAURANT, PlaceCategory.CAFE, PlaceCategory.BAKERY, PlaceCategory.BAR -> JourneyIcons.Food
    PlaceCategory.LODGING -> JourneyIcons.Bed
    PlaceCategory.STATION -> JourneyIcons.Train
    PlaceCategory.ROAD_STATION -> JourneyIcons.Car
    PlaceCategory.MUSEUM, PlaceCategory.ATTRACTION, PlaceCategory.AQUARIUM_ZOO, PlaceCategory.ACTIVITY -> JourneyIcons.Ticket
    else -> JourneyIcons.Places
}

/** `450m`, `1.2km` */
internal fun distanceText(meters: Double): String = if (meters < 1_000) "${meters.roundToInt()}m" else "%.1fkm".format(Locale.ROOT, meters / 1_000)

/** 두 사람의 평균 별점. `4.5` */
internal fun starsText(stars: Double): String = "%.1f".format(Locale.ROOT, stars)

/** WMO 날씨 코드의 이름. https://open-meteo.com/en/docs 의 「Weather variable documentation」 표를 따른다. */
@StringRes
internal fun skyLabel(code: Int?): Int? = when (code) {
    0, 1 -> R.string.discover_sky_clear
    2 -> R.string.discover_sky_partly_cloudy
    3 -> R.string.discover_sky_cloudy
    45, 48 -> R.string.discover_sky_fog
    in 51..67, in 80..82 -> R.string.discover_sky_rain
    in 71..77, 85, 86 -> R.string.discover_sky_snow
    in 95..99 -> R.string.discover_sky_thunder
    else -> null
}

/** `맑음 · 3° / -4° · 비 올 확률 20% · 눈 2cm`. 없는 값은 쓰지 않는다. */
@Composable
internal fun weatherText(weather: AreaWeather, snow: Boolean): String = listOfNotNull(
    skyLabel(weather.code)?.let { stringResource(it) },
    weather.tempMax?.let { max -> weather.tempMin?.let { min -> "${max.roundToInt()}° / ${min.roundToInt()}°" } },
    weather.rainProb?.let { stringResource(R.string.discover_rain_prob, it) },
    weather.snowCm?.takeIf { snow && it >= 1 }?.let { stringResource(R.string.discover_snow_cm, it.toInt()) },
).joinToString(" · ")

/** `12월 19일 토요일`, `12月19日(土)` */
@Composable
internal fun dayText(date: String): String {
    val pattern = stringResource(R.string.discover_date_pattern)
    val locale = LocalConfiguration.current.locales[0]
    return runCatching { LocalDate.parse(date).format(DateTimeFormatter.ofPattern(pattern, locale)) }.getOrDefault(date)
}

/** 추천을 계산했거나 받은 시각. 휴대폰의 시간대로 쓴다. */
@Composable
internal fun basisText(at: Instant): String {
    val pattern = stringResource(R.string.discover_time_pattern)
    val locale = LocalConfiguration.current.locales[0]
    return stringResource(R.string.discover_basis, at.atZone(ZoneId.systemDefault()).format(DateTimeFormatter.ofPattern(pattern, locale)))
}
