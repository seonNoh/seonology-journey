package com.seonology.journey.feature.trips

import android.graphics.Bitmap
import android.graphics.BitmapFactory
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import com.google.android.gms.maps.CameraUpdateFactory
import com.google.android.gms.maps.model.BitmapDescriptorFactory
import com.google.android.gms.maps.model.CameraPosition
import com.google.android.gms.maps.model.Dot
import com.google.android.gms.maps.model.Gap
import com.google.android.gms.maps.model.JointType
import com.google.android.gms.maps.model.LatLng
import com.google.android.gms.maps.model.LatLngBounds
import com.google.android.gms.maps.model.RoundCap
import com.google.maps.android.compose.ComposeMapColorScheme
import com.google.maps.android.compose.GoogleMap
import com.google.maps.android.compose.MapEffect
import com.google.maps.android.compose.MapUiSettings
import com.google.maps.android.compose.MapsComposeExperimentalApi
import com.google.maps.android.compose.Marker
import com.google.maps.android.compose.Polyline
import com.google.maps.android.compose.rememberCameraPositionState
import com.google.maps.android.compose.rememberUpdatedMarkerState
import com.seonology.journey.core.designsystem.JourneyIcons
import com.seonology.journey.core.designsystem.JourneyTheme
import com.seonology.journey.core.designsystem.JourneyType
import com.seonology.journey.core.designsystem.StatusPill
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import java.io.File

data class MapPin(val id: String, val title: String, val lat: Double, val lng: Double)

internal fun pins(items: List<PlanItem>): List<MapPin> = items.mapNotNull { item -> item.card.geom?.let { MapPin(item.card.id, item.card.title, it.lat, it.lng) } }

object MapStart {
    data class View(val lat: Double, val lng: Double, val zoom: Float)

    /** 표시할 곳이 하나도 없을 때. 특정한 장소를 가리키지 않도록 일본 전체를 보여 준다. */
    private val JAPAN = View(36.5, 138.0, 5f)

    /** 고른 일정, 첫 일정, 현재 위치의 순서로 정한다. 일정이 여러 곳이면 지도가 뜬 뒤에 모두 보이게 맞춘다. */
    fun of(pins: List<MapPin>, selectedId: String?, me: Pair<Double, Double>?): View {
        val pin = pins.find { it.id == selectedId } ?: pins.firstOrNull()
        return when {
            pin != null -> View(pin.lat, pin.lng, 14f)
            me != null -> View(me.first, me.second, 14f)
            else -> JAPAN
        }
    }
}

/**
 * 일정, 두 사람의 위치, 이동 경로를 표시하는 지도. 지도를 쓸 수 없으면 저장된 그림을, 그림도 없으면 이유를 보여 준다.
 * 지도 키가 없는 빌드에서는 지도를 만들지 않는다.
 */
@Composable
internal fun TripMap(
    pins: List<MapPin>,
    mapsEnabled: Boolean,
    online: Boolean,
    snapshot: File?,
    modifier: Modifier = Modifier,
    selectedId: String? = null,
    me: Pair<Double, Double>? = null,
    partner: MapPin? = null,
    lines: List<MapLine> = emptyList(),
    onSelect: (String) -> Unit = {},
    onSnapshot: (Bitmap) -> Unit = {},
) {
    val c = JourneyTheme.colors
    Box(modifier.background(c.bgSoft), contentAlignment = Alignment.Center) {
        when {
            mapsEnabled && online -> {
                LiveMap(pins, selectedId, me, partner, lines, onSelect, onSnapshot)
                if (pins.isEmpty() && lines.isEmpty()) StatusPill(stringResource(R.string.map_no_pins), Modifier.align(Alignment.TopStart).padding(12.dp))
            }
            mapsEnabled && snapshot != null -> SavedMap(snapshot)
            else -> Text(
                stringResource(if (mapsEnabled) R.string.map_offline else R.string.map_no_key),
                Modifier.padding(24.dp),
                color = c.textSub, style = JourneyType.sub, textAlign = TextAlign.Center,
            )
        }
    }
}

@Composable
private fun SavedMap(file: File) {
    val image by produceState<ImageBitmap?>(null, file) {
        value = withContext(Dispatchers.IO) { BitmapFactory.decodeFile(file.path)?.asImageBitmap() }
    }
    Box(Modifier.fillMaxSize()) {
        image?.let { Image(it, stringResource(R.string.map_saved_image), Modifier.fillMaxSize(), contentScale = ContentScale.Crop) }
        StatusPill(stringResource(R.string.map_saved), Modifier.align(Alignment.TopStart).padding(12.dp), icon = JourneyIcons.CloudOff)
    }
}

@OptIn(MapsComposeExperimentalApi::class)
@Composable
private fun LiveMap(
    pins: List<MapPin>, selectedId: String?, me: Pair<Double, Double>?, partner: MapPin?, lines: List<MapLine>,
    onSelect: (String) -> Unit, onSnapshot: (Bitmap) -> Unit,
) {
    val camera = rememberCameraPositionState {
        val start = MapStart.of(pins, selectedId, me)
        position = CameraPosition.fromLatLngZoom(LatLng(start.lat, start.lng), start.zoom)
    }
    var loaded by remember { mutableStateOf(false) }
    // 일정이 없으면 이동 경로가 모두 보이게 맞춘다. 기록하는 동안 지도가 계속 움직이지 않도록 처음 한 번만 쓴다.
    val route = remember(pins.isEmpty(), lines.isEmpty()) { if (pins.isEmpty()) lines.flatMap { it.points } else emptyList() }
    val places = (pins.map { it.lat to it.lng } + route).distinct().map { (lat, lng) -> LatLng(lat, lng) }

    LaunchedEffect(loaded, places, me != null) {
        // CameraUpdateFactory는 지도가 뜬 뒤에만 쓸 수 있다.
        if (!loaded || pins.any { it.id == selectedId }) return@LaunchedEffect
        if (places.size > 1) {
            camera.animate(CameraUpdateFactory.newLatLngBounds(LatLngBounds.builder().apply { places.forEach(::include) }.build(), 96))
        } else {
            val start = MapStart.of(pins, selectedId, me)
            camera.animate(CameraUpdateFactory.newLatLngZoom(LatLng(start.lat, start.lng), start.zoom))
        }
    }
    LaunchedEffect(loaded, selectedId) {
        val pin = pins.find { it.id == selectedId } ?: return@LaunchedEffect
        if (loaded) camera.animate(CameraUpdateFactory.newLatLngZoom(LatLng(pin.lat, pin.lng), 15f))
    }

    GoogleMap(
        modifier = Modifier.fillMaxSize(),
        cameraPositionState = camera,
        uiSettings = MapUiSettings(zoomControlsEnabled = false, mapToolbarEnabled = false),
        mapColorScheme = if (JourneyTheme.colors.isDark) ComposeMapColorScheme.DARK else ComposeMapColorScheme.LIGHT,
        onMapLoaded = { loaded = true },
    ) {
        TrackLines(lines)
        pins.forEach { pin ->
            key(pin.id) {
                val selected = pin.id == selectedId
                Marker(
                    state = rememberUpdatedMarkerState(LatLng(pin.lat, pin.lng)),
                    title = pin.title,
                    icon = BitmapDescriptorFactory.defaultMarker(if (selected) BitmapDescriptorFactory.HUE_AZURE else BitmapDescriptorFactory.HUE_RED),
                    zIndex = if (selected) 1f else 0f,
                    onClick = {
                        onSelect(pin.id)
                        false // 제목 풍선도 띄운다
                    },
                )
            }
        }
        if (partner != null) {
            key("partner") {
                Marker(
                    state = rememberUpdatedMarkerState(LatLng(partner.lat, partner.lng)),
                    title = partner.title,
                    icon = BitmapDescriptorFactory.defaultMarker(BitmapDescriptorFactory.HUE_VIOLET),
                    zIndex = 2f,
                )
            }
        }
        if (me != null) {
            key("me") {
                Marker(
                    state = rememberUpdatedMarkerState(LatLng(me.first, me.second)),
                    title = stringResource(R.string.nearby_me),
                    icon = BitmapDescriptorFactory.defaultMarker(BitmapDescriptorFactory.HUE_GREEN),
                    zIndex = 2f,
                )
            }
        }
        // 다 그려진 지도를 저장해 인터넷이 없을 때 보여 준다.
        MapEffect(loaded, places) { map -> if (loaded && places.isNotEmpty()) map.snapshot { bitmap -> bitmap?.let(onSnapshot) } }
    }
}

/** 내 경로와 상대의 경로는 색으로 나눈다. 기록이 끊긴 사이는 점선이다. */
@Composable
private fun TrackLines(lines: List<MapLine>) {
    val c = JourneyTheme.colors
    val width = with(LocalDensity.current) { 4.dp.toPx() }
    lines.forEachIndexed { i, line ->
        key("line-$i") {
            Polyline(
                points = line.points.map { (lat, lng) -> LatLng(lat, lng) },
                color = if (line.mine) c.chart[0] else c.chart[1], // 상대의 위치를 나타내는 보라색 표시와 맞춘다
                pattern = if (line.gap) listOf(Dot(), Gap(width * 2)) else null,
                jointType = JointType.ROUND,
                startCap = RoundCap(),
                endCap = RoundCap(),
                width = width,
            )
        }
    }
}
