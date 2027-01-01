package com.seonology.journey.feature.places.map

import android.content.Context
import android.graphics.Canvas
import android.graphics.Paint
import androidx.annotation.DrawableRes
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.toArgb
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.core.content.ContextCompat
import androidx.core.graphics.createBitmap
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import com.google.android.gms.common.ConnectionResult
import com.google.android.gms.common.GoogleApiAvailability
import com.google.android.gms.maps.CameraUpdateFactory
import com.google.android.gms.maps.model.BitmapDescriptor
import com.google.android.gms.maps.model.BitmapDescriptorFactory
import com.google.android.gms.maps.model.CameraPosition
import com.google.android.gms.maps.model.LatLng
import com.google.android.gms.maps.model.LatLngBounds
import com.google.maps.android.compose.Circle
import com.google.maps.android.compose.ComposeMapColorScheme
import com.google.maps.android.compose.GoogleMap
import com.google.maps.android.compose.MapUiSettings
import com.google.maps.android.compose.Marker
import com.google.maps.android.compose.rememberCameraPositionState
import com.google.maps.android.compose.rememberUpdatedMarkerState
import com.seonology.journey.core.designsystem.JourneyColors
import com.seonology.journey.core.designsystem.JourneyIcons
import com.seonology.journey.core.designsystem.JourneyTheme
import com.seonology.journey.core.designsystem.JourneyType
import com.seonology.journey.feature.places.PlacePin
import com.seonology.journey.feature.places.PlacesMapContent
import com.seonology.journey.feature.places.PlacesMapState
import com.seonology.journey.feature.places.R
import com.seonology.journey.feature.places.nearby.online

/** 지도를 그릴 수 없는 이유 */
internal enum class MapBlock { NO_KEY, NO_SERVICE, OFFLINE }

/** 지도가 처음 보여 줄 범위 */
internal object MapStart {
    data class View(val lat: Double, val lng: Double, val zoom: Float)

    /** 표시할 곳이 하나도 없을 때. 특정한 장소를 가리키지 않도록 일본 전체를 보여 준다. */
    private val JAPAN = View(36.5, 138.0, 5f)

    /** 고른 핀, 첫 핀, 첫 구역, 현재 위치의 순서로 정한다. 여러 곳이면 지도가 뜬 뒤에 모두 보이게 맞춘다. */
    fun of(state: PlacesMapState): View {
        val pin = state.pins.find { it.id == state.selectedId } ?: state.pins.firstOrNull()
        val circle = state.circles.firstOrNull()
        return when {
            pin != null -> View(pin.lat, pin.lng, 14f)
            circle != null -> View(circle.lat, circle.lng, 15f)
            state.me != null -> View(state.me.first, state.me.second, 14f)
            else -> JAPAN
        }
    }

    /** 한 화면에 넣을 좌표. 핀이 있으면 현재 위치도 함께 보이게 한다. */
    fun points(state: PlacesMapState): List<Pair<Double, Double>> {
        val shown = state.pins.map { it.lat to it.lng } + state.circles.map { it.lat to it.lng }
        return (if (shown.isEmpty()) shown else shown + listOfNotNull(state.me)).distinct()
    }

    /** 지도 키, Google Play 서비스, 인터넷의 순서로 확인한다. */
    fun block(mapsEnabled: Boolean, service: Boolean, online: Boolean): MapBlock? = when {
        !mapsEnabled -> MapBlock.NO_KEY
        !service -> MapBlock.NO_SERVICE
        !online -> MapBlock.OFFLINE
        else -> null
    }
}

/**
 * 장소의 모든 화면이 쓰는 Google 지도. `:app`이 `PlacesNavigation.map`에 넘긴다.
 * 지도 키([mapsEnabled])나 Google Play 서비스가 없거나 인터넷이 없으면 지도를 만들지 않고 이유를 보여 준다.
 * 안내만 보일 때는 높이가 내용에 맞게 줄어들므로, 접은 화면에서는 부르는 쪽이 최대 높이만 정한다.
 */
class PlacesMap(private val mapsEnabled: Boolean) : PlacesMapContent {
    @Composable
    override fun Content(state: PlacesMapState, onSelect: (id: String) -> Unit, onLongPress: ((lat: Double, lng: Double) -> Unit)?, modifier: Modifier) {
        val context = LocalContext.current
        val service = remember(context, mapsEnabled) { mapsEnabled && context.hasPlayServices() }
        val online by remember(context) { context.online() }.collectAsStateWithLifecycle(null)
        // 연결 상태를 아직 모르면 안내가 잠깐 보였다가 사라지지 않도록 지도를 먼저 그린다.
        val block = MapStart.block(mapsEnabled, service, online ?: true)
        Box(modifier.background(JourneyTheme.colors.bgSoft), contentAlignment = Alignment.Center) {
            if (block == null) LiveMap(state, onSelect, onLongPress) else BlockedMap(block)
        }
    }
}

private fun Context.hasPlayServices(): Boolean = GoogleApiAvailability.getInstance().isGooglePlayServicesAvailable(this) !in
    setOf(ConnectionResult.SERVICE_MISSING, ConnectionResult.SERVICE_INVALID, ConnectionResult.SERVICE_DISABLED)

@Composable
private fun BlockedMap(block: MapBlock) = Text(
    stringResource(
        when (block) {
            MapBlock.NO_KEY -> R.string.discover_map_no_key
            MapBlock.NO_SERVICE -> R.string.discover_map_no_service
            MapBlock.OFFLINE -> R.string.discover_map_offline
        },
    ),
    Modifier.heightIn(min = 72.dp).padding(24.dp).testTag("map-blocked"),
    color = JourneyTheme.colors.textSub, style = JourneyType.sub, textAlign = TextAlign.Center,
)

@Composable
private fun LiveMap(state: PlacesMapState, onSelect: (id: String) -> Unit, onLongPress: ((lat: Double, lng: Double) -> Unit)?) {
    val c = JourneyTheme.colors
    val context = LocalContext.current
    val density = LocalDensity.current.density
    val camera = rememberCameraPositionState {
        val start = MapStart.of(state)
        position = CameraPosition.fromLatLngZoom(LatLng(start.lat, start.lng), start.zoom)
    }
    var loaded by remember { mutableStateOf(false) }
    val points = MapStart.points(state)
    val padding = (48 * density).toInt()

    LaunchedEffect(loaded, points) {
        // CameraUpdateFactory는 지도가 뜬 뒤에만 쓸 수 있다.
        if (!loaded || state.pins.any { it.id == state.selectedId }) return@LaunchedEffect
        if (points.size > 1) {
            val bounds = LatLngBounds.builder().apply { points.forEach { (lat, lng) -> include(LatLng(lat, lng)) } }.build()
            camera.animate(CameraUpdateFactory.newLatLngBounds(bounds, padding))
        } else {
            val start = MapStart.of(state)
            camera.animate(CameraUpdateFactory.newLatLngZoom(LatLng(start.lat, start.lng), start.zoom))
        }
    }
    LaunchedEffect(loaded, state.selectedId) {
        val pin = state.pins.find { it.id == state.selectedId } ?: return@LaunchedEffect
        if (loaded) camera.animate(CameraUpdateFactory.newLatLngZoom(LatLng(pin.lat, pin.lng), 15f))
    }

    GoogleMap(
        modifier = Modifier.fillMaxSize(),
        cameraPositionState = camera,
        uiSettings = MapUiSettings(zoomControlsEnabled = false, mapToolbarEnabled = false),
        mapColorScheme = if (c.isDark) ComposeMapColorScheme.DARK else ComposeMapColorScheme.LIGHT,
        onMapLongClick = { onLongPress?.invoke(it.latitude, it.longitude) },
        onMapLoaded = { loaded = true },
    ) {
        val icons = remember(context, density, c) { PinIcons(context, density, c) }
        state.circles.forEach { circle ->
            key(circle.id) {
                Circle(
                    center = LatLng(circle.lat, circle.lng), radius = circle.radiusM.toDouble(),
                    fillColor = c.brand.copy(alpha = 0.16f), strokeColor = c.brand, strokeWidth = 2 * density,
                )
            }
        }
        state.pins.forEach { pin ->
            key(pin.id) {
                val selected = pin.id == state.selectedId
                val drawn = pin.kind.icon() != null
                Marker(
                    state = rememberUpdatedMarkerState(LatLng(pin.lat, pin.lng)),
                    anchor = if (drawn) Offset(0.5f, 0.5f) else Offset(0.5f, 1f), // 동그라미는 가운데가, 기본 핀은 아래 끝이 좌표이다
                    title = pin.title,
                    icon = icons.of(pin.kind, selected),
                    zIndex = if (selected) 2f else 0f,
                    onClick = {
                        onSelect(pin.id)
                        false // 제목 풍선도 띄운다
                    },
                )
            }
        }
        state.me?.let { (lat, lng) ->
            key("me") {
                Marker(
                    state = rememberUpdatedMarkerState(LatLng(lat, lng)),
                    anchor = Offset(0.5f, 0.5f),
                    title = stringResource(R.string.discover_map_me),
                    icon = icons.me,
                    zIndex = 1f,
                )
            }
        }
    }
}

/** Journey가 가진 장소는 아이콘이 든 동그라미로, Google의 결과와 직접 찍은 위치는 Google의 기본 핀으로 그린다. */
@DrawableRes
private fun PlacePin.Kind.icon(): Int? = when (this) {
    PlacePin.Kind.VISITED -> JourneyIcons.Check
    PlacePin.Kind.WISHED -> JourneyIcons.Heart
    PlacePin.Kind.NEW -> JourneyIcons.Places
    PlacePin.Kind.GOOGLE, PlacePin.Kind.MARK -> null
}

/** 핀의 그림. 종류와 고른 상태마다 한 번만 그린다. 지도가 뜬 뒤에만 만들 수 있다. */
private class PinIcons(private val context: Context, private val density: Float, private val colors: JourneyColors) {
    private val made = HashMap<Pair<PlacePin.Kind, Boolean>, BitmapDescriptor>()

    val me: BitmapDescriptor by lazy { circle(20, colors.brand.toArgb(), null) }

    fun of(kind: PlacePin.Kind, selected: Boolean): BitmapDescriptor = made.getOrPut(kind to selected) {
        val icon = kind.icon()
        when {
            icon != null -> circle(if (selected) 44 else 32, (if (selected) colors.brand else colors.text).toArgb(), icon)
            kind == PlacePin.Kind.GOOGLE -> BitmapDescriptorFactory.defaultMarker(if (selected) BitmapDescriptorFactory.HUE_AZURE else BitmapDescriptorFactory.HUE_RED)
            else -> BitmapDescriptorFactory.defaultMarker(BitmapDescriptorFactory.HUE_VIOLET)
        }
    }

    /** 바탕색 테두리를 두른 동그라미. 크기는 dp이다. */
    private fun circle(size: Int, fill: Int, @DrawableRes icon: Int?): BitmapDescriptor {
        val pixels = (size * density).toInt()
        val bitmap = createBitmap(pixels, pixels)
        val canvas = Canvas(bitmap)
        val center = pixels / 2f
        val paint = Paint(Paint.ANTI_ALIAS_FLAG)
        canvas.drawCircle(center, center, center, paint.apply { color = colors.bg.toArgb() })
        canvas.drawCircle(center, center, center - 2 * density, paint.apply { color = fill })
        if (icon != null) {
            val inset = pixels / 4
            ContextCompat.getDrawable(context, icon)?.mutate()?.run {
                setTint((if (fill == colors.brand.toArgb()) colors.brandOn else colors.bg).toArgb())
                setBounds(inset, inset, pixels - inset, pixels - inset)
                draw(canvas)
            }
        }
        return BitmapDescriptorFactory.fromBitmap(bitmap)
    }
}
